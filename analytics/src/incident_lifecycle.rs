//! Snapshot-bounded candidate incident lifecycle and evidence-based path grouping.
use crate::{
    AnomalyEvidence, IncidentConfig, IncidentEvidence, LatencyObservation, median, path_id,
};
use serde::Serialize;
use std::collections::{BTreeMap, BTreeSet};
use time::{Date, Duration, Month};

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize)]
#[serde(rename_all = "snake_case")]
pub enum IncidentState {
    Suspected,
    Detected,
    Ongoing,
    Improving,
    Recovered,
    InsufficientData,
}

#[derive(Debug, Clone, Serialize)]
pub struct IncidentTransition {
    pub date_utc: String,
    pub state: IncidentState,
    pub median_rtt_ms: Option<f64>,
    pub reason: &'static str,
}

#[derive(Debug, Clone, Serialize)]
pub struct CandidateDay {
    pub date_utc: String,
    pub median_rtt_ms: f64,
    pub baseline_median_rtt_ms: f64,
    pub samples: u64,
}

#[derive(Debug, Clone, Serialize)]
pub struct PathIncidentEvidence {
    pub path_id: String,
    pub probe_id: String,
    pub source_country: String,
    pub target: String,
    pub target_country: String,
    pub candidate_start_utc: String,
    pub candidate_end_utc: String,
    pub baseline_median_rtt_ms: f64,
    pub peak_median_rtt_ms: f64,
    pub peak_date_utc: String,
    pub confirmed: bool,
    pub state: IncidentState,
    pub candidate_evidence: Vec<CandidateDay>,
    pub recovery_start_utc: Option<String>,
    pub recovery_end_utc: Option<String>,
    pub recovery_median_rtt_ms: Option<f64>,
    pub state_history: Vec<IncidentTransition>,
}

fn date(value: &str) -> Option<Date> {
    let mut parts = value.get(..10)?.split('-');
    let year = parts.next()?.parse().ok()?;
    let month = Month::try_from(parts.next()?.parse::<u8>().ok()?).ok()?;
    let day = parts.next()?.parse().ok()?;
    if parts.next().is_some() {
        return None;
    }
    Date::from_calendar_date(year, month, day).ok()
}

impl PathIncidentEvidence {
    fn transition(
        &mut self,
        day: Date,
        state: IncidentState,
        value: Option<f64>,
        reason: &'static str,
    ) {
        if self
            .state_history
            .last()
            .is_none_or(|last| last.state != state)
        {
            self.state_history.push(IncidentTransition {
                date_utc: day.to_string(),
                state,
                median_rtt_ms: value,
                reason,
            });
        }
        self.state = state;
    }
}

struct Active {
    evidence: PathIncidentEvidence,
    consecutive_candidates: usize,
    last_candidate: Date,
    recovery: Vec<(Date, f64)>,
}

impl Active {
    fn missing(&mut self, day: Date) {
        self.consecutive_candidates = 0;
        self.recovery.clear();
        self.evidence.transition(
            day,
            IncidentState::InsufficientData,
            None,
            "missing_or_under_sampled",
        );
    }
}

fn assess_path(
    path: &str,
    series: BTreeMap<Date, Option<&LatencyObservation>>,
    candidates: &BTreeMap<Date, &AnomalyEvidence>,
    snapshot_end: Date,
    config: IncidentConfig,
) -> Vec<PathIncidentEvidence> {
    let mut results = Vec::new();
    let mut active: Option<Active> = None;
    let mut previous: Option<Date> = None;
    for (day, observation) in series {
        if let Some(prior) = previous {
            if day - prior > Duration::days(1) {
                if let Some(current) = active.as_mut() {
                    current.missing(prior + Duration::days(1));
                    if !current.evidence.confirmed {
                        results.push(active.take().unwrap().evidence);
                    }
                }
            }
        }
        previous = Some(day);
        let valid = observation.and_then(|row| {
            row.median_rtt_ms
                .filter(|v| v.is_finite() && *v >= 0.0)
                .filter(|_| row.samples >= config.minimum_samples_per_day)
                .map(|value| (row, value))
        });
        let Some((row, value)) = valid else {
            if let Some(current) = active.as_mut() {
                current.missing(day);
                if !current.evidence.confirmed {
                    results.push(active.take().unwrap().evidence);
                }
            }
            continue;
        };
        let candidate = candidates.get(&day).filter(|a| {
            a.current_median_rtt_ms.is_finite()
                && a.baseline_median_rtt_ms.is_finite()
                && a.baseline_median_rtt_ms >= 0.0
        });
        if let Some(candidate) = candidate {
            if active.is_none() {
                let mut evidence = PathIncidentEvidence {
                    path_id: path.into(),
                    probe_id: row.probe_id.clone(),
                    source_country: row.probe_country.clone(),
                    target: row.target.clone(),
                    target_country: row.target_country.clone(),
                    candidate_start_utc: day.to_string(),
                    candidate_end_utc: day.to_string(),
                    baseline_median_rtt_ms: candidate.baseline_median_rtt_ms,
                    peak_median_rtt_ms: value,
                    peak_date_utc: day.to_string(),
                    confirmed: false,
                    state: IncidentState::Suspected,
                    candidate_evidence: vec![],
                    recovery_start_utc: None,
                    recovery_end_utc: None,
                    recovery_median_rtt_ms: None,
                    state_history: vec![],
                };
                evidence.transition(
                    day,
                    IncidentState::Suspected,
                    Some(value),
                    "first_anomaly_candidate",
                );
                active = Some(Active {
                    evidence,
                    consecutive_candidates: 0,
                    last_candidate: day,
                    recovery: vec![],
                });
            }
            let current = active.as_mut().unwrap();
            current.consecutive_candidates = if current.consecutive_candidates > 0
                && day - current.last_candidate == Duration::days(1)
            {
                current.consecutive_candidates + 1
            } else {
                1
            };
            current.last_candidate = day;
            current.recovery.clear();
            current.evidence.candidate_end_utc = day.to_string();
            current.evidence.candidate_evidence.push(CandidateDay {
                date_utc: day.to_string(),
                median_rtt_ms: value,
                baseline_median_rtt_ms: candidate.baseline_median_rtt_ms,
                samples: row.samples,
            });
            if value > current.evidence.peak_median_rtt_ms {
                current.evidence.peak_median_rtt_ms = value;
                current.evidence.peak_date_utc = day.to_string();
            }
            if !current.evidence.confirmed
                && current.consecutive_candidates >= config.minimum_candidate_days.max(1)
            {
                current.evidence.confirmed = true;
                current.evidence.transition(
                    day,
                    IncidentState::Detected,
                    Some(value),
                    "consecutive_candidates_confirmed",
                );
            } else if current.evidence.confirmed {
                current.evidence.transition(
                    day,
                    IncidentState::Ongoing,
                    Some(value),
                    "candidate_observed",
                );
            }
            continue;
        }
        let Some(current) = active.as_mut() else {
            continue;
        };
        if !current.evidence.confirmed {
            results.push(active.take().unwrap().evidence);
            continue;
        }
        current.consecutive_candidates = 0;
        if value > current.evidence.peak_median_rtt_ms {
            current.evidence.peak_median_rtt_ms = value;
            current.evidence.peak_date_utc = day.to_string();
        }
        let baseline = current.evidence.baseline_median_rtt_ms;
        let tolerance = config
            .recovery_absolute_tolerance_ms
            .max(baseline * config.recovery_relative_tolerance);
        let within = value <= baseline + tolerance;
        if within {
            current.recovery.push((day, value));
        } else {
            current.recovery.clear();
        }
        if current.recovery.len() >= config.recovery_confirmation_days.max(1) {
            current.evidence.recovery_start_utc =
                current.recovery.first().map(|(d, _)| d.to_string());
            current.evidence.recovery_end_utc = Some(day.to_string());
            current.evidence.recovery_median_rtt_ms =
                median(&current.recovery.iter().map(|(_, v)| *v).collect::<Vec<_>>());
            current.evidence.transition(
                day,
                IncidentState::Recovered,
                Some(value),
                "recovery_hysteresis_confirmed",
            );
            results.push(active.take().unwrap().evidence);
        } else {
            let excess = (current.evidence.peak_median_rtt_ms - baseline).max(0.0);
            let improving = within
                || (excess > 0.0
                    && value
                        <= current.evidence.peak_median_rtt_ms
                            - excess * config.improvement_fraction.clamp(0.0, 1.0));
            current.evidence.transition(
                day,
                if improving {
                    IncidentState::Improving
                } else {
                    IncidentState::Ongoing
                },
                Some(value),
                if improving {
                    "latency_improving"
                } else {
                    "elevated_or_recovery_unconfirmed"
                },
            );
        }
    }
    if let Some(mut current) = active {
        if let Some(last) = previous {
            if last < snapshot_end {
                current.missing(last + Duration::days(1));
            }
        }
        results.push(current.evidence);
    }
    results
}

fn combined_state(states: impl Iterator<Item = IncidentState>) -> IncidentState {
    let states: Vec<_> = states.collect();
    if states.iter().all(|s| *s == IncidentState::Recovered) {
        return IncidentState::Recovered;
    }
    for state in [
        IncidentState::Ongoing,
        IncidentState::Detected,
        IncidentState::Improving,
        IncidentState::InsufficientData,
        IncidentState::Suspected,
    ] {
        if states.contains(&state) {
            return state;
        }
    }
    IncidentState::InsufficientData
}

fn combine(mut paths: Vec<PathIncidentEvidence>) -> IncidentEvidence {
    paths.sort_by(|a, b| {
        a.candidate_start_utc
            .cmp(&b.candidate_start_utc)
            .then(a.path_id.cmp(&b.path_id))
    });
    let first = &paths[0];
    let start = first.candidate_start_utc.clone();
    let end = paths
        .iter()
        .map(|p| p.candidate_end_utc.clone())
        .max()
        .unwrap();
    let dates: BTreeSet<_> = paths
        .iter()
        .flat_map(|p| p.candidate_evidence.iter().map(|d| &d.date_utc))
        .collect();
    let probes: BTreeSet<_> = paths.iter().map(|p| p.probe_id.clone()).collect();
    let confirmed = paths.iter().all(|p| p.confirmed);
    let state = combined_state(paths.iter().map(|p| p.state));
    let recovered = state == IncidentState::Recovered;
    let mut changes: BTreeMap<String, Vec<(usize, IncidentState)>> = BTreeMap::new();
    for (index, path) in paths.iter().enumerate() {
        for step in &path.state_history {
            changes
                .entry(step.date_utc.clone())
                .or_default()
                .push((index, step.state));
        }
    }
    let mut current = BTreeMap::new();
    let mut history: Vec<IncidentTransition> = Vec::new();
    for (day, updates) in changes {
        for (index, state) in updates {
            current.insert(index, state);
        }
        let state = combined_state(current.values().copied());
        if history.last().is_none_or(|last| last.state != state) {
            history.push(IncidentTransition {
                date_utc: day,
                state,
                median_rtt_ms: None,
                reason: "combined_path_states",
            });
        }
    }
    if paths.len() == 1 {
        history = first.state_history.clone();
    }
    IncidentEvidence {
        incident_id: format!("{}@{}", first.path_id, start),
        path_id: first.path_id.clone(),
        probe_id: first.probe_id.clone(),
        target: first.target.clone(),
        target_country: first.target_country.clone(),
        candidate_start_utc: start.clone(),
        candidate_end_utc: end.clone(),
        candidate_days: dates.len(),
        baseline_median_rtt_ms: median(
            &paths
                .iter()
                .map(|p| p.baseline_median_rtt_ms)
                .collect::<Vec<_>>(),
        )
        .unwrap(),
        peak_median_rtt_ms: paths
            .iter()
            .map(|p| p.peak_median_rtt_ms)
            .max_by(f64::total_cmp)
            .unwrap(),
        recovery_status: if recovered {
            "recovered_in_snapshot"
        } else {
            "no_recovery_evidence_in_snapshot"
        },
        recovery_start_utc: recovered
            .then(|| {
                paths
                    .iter()
                    .filter_map(|p| p.recovery_start_utc.clone())
                    .min()
            })
            .flatten(),
        recovery_end_utc: recovered
            .then(|| {
                paths
                    .iter()
                    .filter_map(|p| p.recovery_end_utc.clone())
                    .max()
            })
            .flatten(),
        recovery_median_rtt_ms: recovered
            .then(|| {
                median(
                    &paths
                        .iter()
                        .filter_map(|p| p.recovery_median_rtt_ms)
                        .collect::<Vec<_>>(),
                )
            })
            .flatten(),
        state,
        confirmed,
        source_country: first.source_country.clone(),
        affected_probe_ids: probes.into_iter().collect(),
        summary: format!(
            "{} observed path(s) with candidate evidence from {} through {}; state {:?}.",
            paths.len(),
            start,
            end,
            state
        ),
        paths,
        state_history: history,
    }
}

/// Assess all candidates. Confirmed overlapping paths share a source country and target.
pub fn assess_incidents(
    observations: &[LatencyObservation],
    anomalies: &[AnomalyEvidence],
    config: IncidentConfig,
) -> Vec<IncidentEvidence> {
    let mut series: BTreeMap<(String, String), BTreeMap<Date, Option<&LatencyObservation>>> =
        BTreeMap::new();
    let mut snapshot_end = None;
    for row in observations {
        if let Some(day) = date(&row.observation_date_utc) {
            snapshot_end = Some(snapshot_end.map_or(day, |last: Date| last.max(day)));
            series
                .entry((path_id(row), row.probe_country.clone()))
                .or_default()
                .entry(day)
                .and_modify(|entry| *entry = None)
                .or_insert(Some(row));
        }
    }
    let Some(snapshot_end) = snapshot_end else {
        return vec![];
    };
    let mut flags: BTreeMap<String, BTreeMap<Date, &AnomalyEvidence>> = BTreeMap::new();
    for anomaly in anomalies {
        if let Some(day) = date(&anomaly.observation_date_utc) {
            flags
                .entry(anomaly.path_id.clone())
                .or_default()
                .insert(day, anomaly);
        }
    }
    let mut paths = Vec::new();
    for ((path, _country), rows) in series {
        if let Some(candidates) = flags.get(&path) {
            paths.extend(assess_path(&path, rows, candidates, snapshot_end, config));
        }
    }
    // Join only confirmed paths sharing an actual candidate day and scope.
    fn root(parents: &mut [usize], mut i: usize) -> usize {
        while parents[i] != i {
            parents[i] = parents[parents[i]];
            i = parents[i];
        }
        i
    }
    let mut parents: Vec<_> = (0..paths.len()).collect();
    let mut seen: BTreeMap<(String, String, String, String), usize> = BTreeMap::new();
    for (index, path) in paths.iter().enumerate().filter(|(_, p)| p.confirmed) {
        for candidate in &path.candidate_evidence {
            let key = (
                path.source_country.clone(),
                path.target.clone(),
                path.target_country.clone(),
                candidate.date_utc.clone(),
            );
            if let Some(other) = seen.insert(key, index) {
                let a = root(&mut parents, index);
                let b = root(&mut parents, other);
                parents[a] = b;
            }
        }
    }
    let mut groups: BTreeMap<usize, Vec<PathIncidentEvidence>> = BTreeMap::new();
    for (index, path) in paths.into_iter().enumerate() {
        let parent = root(&mut parents, index);
        groups.entry(parent).or_default().push(path);
    }
    let mut incidents: Vec<_> = groups.into_values().map(combine).collect();
    incidents.sort_by(|a, b| {
        a.candidate_start_utc
            .cmp(&b.candidate_start_utc)
            .then(a.incident_id.cmp(&b.incident_id))
    });
    incidents
}

#[cfg(test)]
mod tests {
    use super::*;

    fn row(
        day: u8,
        probe: &str,
        country: &str,
        target: &str,
        value: Option<f64>,
    ) -> LatencyObservation {
        LatencyObservation {
            observation_date_utc: format!("2026-01-{day:02}"),
            probe_id: probe.into(),
            probe_country: country.into(),
            target: target.into(),
            target_country: "US".into(),
            samples: 10,
            median_rtt_ms: value,
            p90_rtt_ms: None,
            minimum_rtt_ms: None,
            average_hops: None,
            target_recheck: false,
        }
    }

    fn anomaly(row: &LatencyObservation) -> AnomalyEvidence {
        AnomalyEvidence {
            path_id: path_id(row),
            observation_date_utc: row.observation_date_utc.clone(),
            probe_id: row.probe_id.clone(),
            target: row.target.clone(),
            target_country: row.target_country.clone(),
            current_median_rtt_ms: row.median_rtt_ms.unwrap(),
            baseline_median_rtt_ms: 40.0,
            baseline_mad_ms: 0.0,
            robust_z_score: None,
            relative_increase: Some(2.5),
            historical_points: 5,
            current_samples: 10,
            prior_samples: 50,
            p90_rtt_ms: None,
            average_hops: None,
            target_recheck: false,
            consecutive_anomalous_observations: 1,
            classification: "persistent".into(),
        }
    }

    #[test]
    fn lifecycle_tracks_improvement_gaps_and_recovery_hysteresis() {
        let mut rows = Vec::new();
        for day in 1..=4 {
            rows.push(row(day, "p", "DE", "dns", Some(100.0)));
        }
        rows.extend([
            row(5, "p", "DE", "dns", Some(65.0)),
            row(6, "p", "DE", "dns", Some(42.0)),
            row(7, "p", "DE", "dns", None),
            row(8, "p", "DE", "dns", Some(42.0)),
            row(9, "p", "DE", "dns", Some(41.0)),
            row(10, "p", "DE", "dns", Some(40.0)),
        ]);
        let flags: Vec<_> = rows[..4].iter().map(anomaly).collect();
        let incidents = assess_incidents(&rows, &flags, IncidentConfig::default());
        assert_eq!(incidents.len(), 1);
        let incident = &incidents[0];
        assert_eq!(incident.state, IncidentState::Recovered);
        let states: Vec<_> = incident.state_history.iter().map(|s| s.state).collect();
        assert_eq!(
            states,
            vec![
                IncidentState::Suspected,
                IncidentState::Detected,
                IncidentState::Ongoing,
                IncidentState::Improving,
                IncidentState::InsufficientData,
                IncidentState::Improving,
                IncidentState::Recovered
            ]
        );
        assert_eq!(incident.recovery_start_utc.as_deref(), Some("2026-01-08"));
        assert_eq!(incident.recovery_end_utc.as_deref(), Some("2026-01-10"));
    }

    #[test]
    fn merges_only_shared_candidate_days_and_scope() {
        let mut rows = Vec::new();
        for (probe, country, target) in [
            ("a", "DE", "dns"),
            ("b", "DE", "dns"),
            ("c", "FR", "dns"),
            ("d", "DE", "other"),
        ] {
            for day in 1..=3 {
                rows.push(row(day, probe, country, target, Some(100.0)));
            }
            if probe != "b" {
                for day in 4..=6 {
                    rows.push(row(day, probe, country, target, Some(40.0)));
                }
            }
        }
        let flags: Vec<_> = rows
            .iter()
            .filter(|r| r.median_rtt_ms == Some(100.0))
            .map(anomaly)
            .collect();
        let incidents = assess_incidents(&rows, &flags, IncidentConfig::default());
        assert_eq!(incidents.len(), 3);
        let merged = incidents.iter().find(|i| i.paths.len() == 2).unwrap();
        assert_eq!(merged.affected_probe_ids, vec!["a", "b"]);
        assert_eq!(merged.state, IncidentState::InsufficientData);
        assert!(merged.recovery_end_utc.is_none());
    }

    #[test]
    fn unconfirmed_candidates_and_custom_recovery_are_separate() {
        let rows = vec![
            row(1, "p", "DE", "dns", Some(100.0)),
            row(2, "p", "DE", "dns", Some(40.0)),
            row(3, "p", "DE", "dns", Some(40.0)),
            row(4, "p", "DE", "dns", Some(100.0)),
            row(5, "p", "DE", "dns", Some(100.0)),
            row(6, "p", "DE", "dns", Some(40.0)),
        ];
        let flags: Vec<_> = rows
            .iter()
            .filter(|r| r.median_rtt_ms == Some(100.0))
            .map(anomaly)
            .collect();
        let cfg = IncidentConfig {
            minimum_candidate_days: 2,
            recovery_confirmation_days: 1,
            ..Default::default()
        };
        let incidents = assess_incidents(&rows, &flags, cfg);
        assert_eq!(incidents.len(), 2);
        assert_eq!(incidents[0].state, IncidentState::Suspected);
        assert!(!incidents[0].confirmed);
        assert_eq!(incidents[1].state, IncidentState::Recovered);
        assert_eq!(incidents[1].recovery_end_utc.as_deref(), Some("2026-01-06"));
        assert_eq!(
            crate::group_persistent_incidents(&rows, &flags, cfg).len(),
            1
        );
    }

    #[test]
    fn duplicate_days_and_missing_observations_never_confirm() {
        let rows = vec![
            row(1, "p", "DE", "dns", Some(100.0)),
            row(2, "p", "DE", "dns", Some(100.0)),
            row(2, "p", "DE", "dns", Some(100.0)),
            row(3, "p", "DE", "dns", Some(100.0)),
        ];
        let flags: Vec<_> = rows.iter().map(anomaly).collect();
        let incidents = assess_incidents(&rows, &flags, IncidentConfig::default());
        assert!(incidents.iter().all(|i| !i.confirmed));
        assert!(
            incidents
                .iter()
                .any(|i| i.state == IncidentState::InsufficientData)
        );
    }
}
