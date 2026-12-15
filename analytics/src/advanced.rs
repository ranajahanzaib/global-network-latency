//! Additional snapshot-bounded statistical evidence.
use crate::{
    AnomalyEvidence, LatencyObservation, baseline::daily_timestamp, median, path_id, segmentation,
};
use serde::Serialize;
use std::collections::{BTreeMap, BTreeSet, VecDeque};
use time::{Date, Duration};

#[derive(Debug, Clone, Copy, Serialize)]
pub struct DetectorConfig {
    pub minimum_samples: u64,
    pub window_days: i64,
    pub minimum_history: usize,
    pub online_drift_ms: f64,
    pub online_threshold_ms: f64,
    pub segment_minimum: usize,
    pub segment_penalty_ms2: f64,
    pub tail_increase_ms: f64,
    pub tail_ratio: f64,
    pub stable_median_ms: f64,
    pub stable_median_fraction: f64,
    pub hop_change: f64,
    pub hop_fraction: f64,
    pub coverage_fraction: f64,
}

impl Default for DetectorConfig {
    fn default() -> Self {
        Self {
            minimum_samples: 5,
            window_days: 14,
            minimum_history: 5,
            online_drift_ms: 2.0,
            online_threshold_ms: 20.0,
            segment_minimum: 5,
            segment_penalty_ms2: 100.0,
            tail_increase_ms: 10.0,
            tail_ratio: 1.3,
            stable_median_ms: 5.0,
            stable_median_fraction: 0.1,
            hop_change: 2.0,
            hop_fraction: 0.2,
            coverage_fraction: 0.5,
        }
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Serialize)]
#[serde(rename_all = "snake_case")]
pub enum SignalKind {
    Median,
    OnlineShift,
    OfflineShift,
    TailDivergence,
    HopChange,
}

#[derive(Debug, Clone, Serialize)]
pub struct ScoreFactor {
    pub name: &'static str,
    pub value: Option<f64>,
    pub weight: f64,
    pub contribution: Option<f64>,
}

#[derive(Debug, Clone, Serialize)]
pub struct EvidenceScore {
    pub score: Option<f64>,
    pub available_weight: f64,
    pub factors: Vec<ScoreFactor>,
}

fn score(
    history: usize,
    samples: u64,
    deviation: f64,
    persistence: usize,
    probes: Option<usize>,
    quality: f64,
) -> EvidenceScore {
    let factors = [
        (
            "baseline_maturity",
            Some((history as f64 / 14.0).min(1.0)),
            0.20,
        ),
        ("sample_count", Some((samples as f64 / 20.0).min(1.0)), 0.15),
        ("deviation", Some((deviation.abs() / 2.0).min(1.0)), 0.20),
        (
            "persistence",
            Some((persistence as f64 / 3.0).min(1.0)),
            0.15,
        ),
        (
            "independent_probes",
            probes.map(|p| (p as f64 / 3.0).min(1.0)),
            0.10,
        ),
        ("independent_sources", None, 0.05),
        ("path_change_evidence", None, 0.05),
        ("geographic_reliability", None, 0.05),
        ("data_quality", Some(quality), 0.05),
    ];
    let factors: Vec<_> = factors
        .into_iter()
        .map(|(name, value, weight)| ScoreFactor {
            name,
            value,
            weight,
            contribution: value.map(|v| v * weight),
        })
        .collect();
    let available_weight: f64 = factors
        .iter()
        .filter(|f| f.value.is_some())
        .map(|f| f.weight)
        .sum();
    let total: f64 = factors.iter().filter_map(|f| f.contribution).sum();
    EvidenceScore {
        score: (available_weight > 0.0).then(|| total / available_weight),
        available_weight,
        factors,
    }
}

#[derive(Debug, Clone, Serialize)]
pub struct Signal {
    pub path_id: String,
    pub date_utc: String,
    pub probe_id: String,
    pub probe_country: String,
    pub target: String,
    pub target_country: String,
    pub kind: SignalKind,
    pub unit: &'static str,
    pub detection_mode: &'static str,
    pub retrospective_window: Option<(String, String)>,
    pub baseline: f64,
    pub current: f64,
    pub history_points: usize,
    pub samples: u64,
    pub target_recheck: bool,
    pub persistence: usize,
    pub evidence_score: EvidenceScore,
}

#[derive(Debug, Clone, Serialize)]
pub struct CoverageFinding {
    pub path_id: String,
    pub start_utc: String,
    pub end_utc: String,
    pub kind: &'static str,
    pub baseline_samples: f64,
    pub observed_samples: Option<u64>,
    pub history_points: usize,
}

#[derive(Debug, Clone, Serialize)]
pub struct ClusterMember {
    pub path_id: String,
    pub date_utc: String,
    pub kinds: Vec<SignalKind>,
}

#[derive(Debug, Clone, Serialize)]
pub struct SignalCluster {
    pub date_utc: String,
    pub paths: usize,
    pub independent_probes: usize,
    pub members: Vec<ClusterMember>,
    pub links: Vec<ClusterLink>,
    pub evidence_score: EvidenceScore,
}

#[derive(Debug, Clone, Serialize)]
pub struct ClusterLink {
    pub path_a: String,
    pub path_b: String,
    pub basis: &'static str,
    pub value: String,
}

#[derive(Debug, Serialize)]
pub struct AdvancedReport {
    pub config: DetectorConfig,
    pub signals: Vec<Signal>,
    pub coverage: Vec<CoverageFinding>,
    pub clusters: Vec<SignalCluster>,
}

fn valid(value: Option<f64>) -> Option<f64> {
    value.filter(|v| v.is_finite() && *v >= 0.0)
}

fn make_signal(
    row: &LatencyObservation,
    day: Date,
    kind: SignalKind,
    baseline: f64,
    current: f64,
    history: usize,
) -> Signal {
    let deviation = (current - baseline) / baseline.abs().max(1.0);
    Signal {
        path_id: path_id(row),
        date_utc: day.to_string(),
        probe_id: row.probe_id.clone(),
        probe_country: row.probe_country.clone(),
        target: row.target.clone(),
        target_country: row.target_country.clone(),
        kind,
        unit: if kind == SignalKind::HopChange {
            "hops"
        } else {
            "ms"
        },
        detection_mode: if kind == SignalKind::OfflineShift {
            "retrospective"
        } else {
            "prior_only"
        },
        retrospective_window: None,
        baseline,
        current,
        history_points: history,
        samples: row.samples,
        persistence: 1,
        target_recheck: row.target_recheck,
        evidence_score: score(
            history,
            row.samples,
            deviation,
            1,
            None,
            quality(row.samples, row.target_recheck),
        ),
    }
}

fn quality(samples: u64, recheck: bool) -> f64 {
    if samples < 5 {
        0.0
    } else if recheck {
        0.5
    } else {
        1.0
    }
}

pub fn detect(
    observations: &[LatencyObservation],
    anomalies: &[AnomalyEvidence],
) -> AdvancedReport {
    let config = DetectorConfig::default();
    let mut grouped: BTreeMap<String, BTreeMap<Date, &LatencyObservation>> = BTreeMap::new();
    let mut last_day = None;
    for row in observations {
        if let Some(day) = daily_timestamp(&row.observation_date_utc).map(|t| t.date()) {
            grouped.entry(path_id(row)).or_default().insert(day, row);
            last_day = Some(last_day.map_or(day, |last: Date| last.max(day)));
        }
    }
    let mut signals = Vec::new();
    let mut coverage = Vec::new();
    let candidates: BTreeMap<_, _> = anomalies
        .iter()
        .filter_map(|a| {
            daily_timestamp(&a.observation_date_utc).map(|t| ((a.path_id.clone(), t.date()), a))
        })
        .collect();
    for (path, series) in grouped {
        let mut history: VecDeque<(Date, &LatencyObservation)> = VecDeque::new();
        let mut run = Vec::new();
        let mut previous = None;
        for (&day, &row) in &series {
            if let Some(prev) = previous {
                if day - prev > Duration::days(1) {
                    finish_run(&run, config, &mut signals);
                    run.clear();
                    add_missing(
                        &path,
                        prev + Duration::days(1),
                        day - Duration::days(1),
                        None,
                        &history,
                        config,
                        &mut coverage,
                    );
                }
            }
            previous = Some(day);
            while history
                .front()
                .is_some_and(|(d, _)| day - *d > Duration::days(config.window_days))
            {
                history.pop_front();
            }
            if row.samples == 0 {
                add_missing(&path, day, day, Some(0), &history, config, &mut coverage);
            } else if history.len() >= config.minimum_history {
                let samples: Vec<_> = history.iter().map(|(_, r)| r.samples as f64).collect();
                let base = median(&samples).unwrap();
                if (row.samples as f64) < base * config.coverage_fraction {
                    coverage.push(CoverageFinding {
                        path_id: path.clone(),
                        start_utc: day.to_string(),
                        end_utc: day.to_string(),
                        kind: "declining_samples",
                        baseline_samples: base,
                        observed_samples: Some(row.samples),
                        history_points: history.len(),
                    });
                }
            }
            if let Some(a) = candidates.get(&(path.clone(), day)) {
                signals.push(make_signal(
                    row,
                    day,
                    SignalKind::Median,
                    a.baseline_median_rtt_ms,
                    a.current_median_rtt_ms,
                    a.historical_points,
                ));
            }
            if row.samples >= config.minimum_samples {
                if let (Some(m), Some(p90)) = (valid(row.median_rtt_ms), valid(row.p90_rtt_ms)) {
                    let medians: Vec<_> = history
                        .iter()
                        .filter_map(|(_, r)| valid(r.median_rtt_ms))
                        .collect();
                    let tails: Vec<_> = history
                        .iter()
                        .filter_map(|(_, r)| valid(r.p90_rtt_ms))
                        .collect();
                    if medians.len() >= config.minimum_history
                        && tails.len() >= config.minimum_history
                    {
                        let base_m = median(&medians).unwrap();
                        let base_t = median(&tails).unwrap();
                        if (m - base_m).abs()
                            <= config
                                .stable_median_ms
                                .max(base_m * config.stable_median_fraction)
                            && p90 - base_t >= config.tail_increase_ms
                            && p90 >= base_t * config.tail_ratio
                        {
                            signals.push(make_signal(
                                row,
                                day,
                                SignalKind::TailDivergence,
                                base_t,
                                p90,
                                tails.len(),
                            ));
                        }
                    }
                }
                if let Some(hops) = valid(row.average_hops) {
                    let prior: Vec<_> = history
                        .iter()
                        .filter_map(|(_, r)| valid(r.average_hops))
                        .collect();
                    if prior.len() >= config.minimum_history {
                        let base = median(&prior).unwrap();
                        if (hops - base).abs() >= config.hop_change.max(base * config.hop_fraction)
                        {
                            signals.push(make_signal(
                                row,
                                day,
                                SignalKind::HopChange,
                                base,
                                hops,
                                prior.len(),
                            ));
                        }
                    }
                }
            }
            if row.samples >= config.minimum_samples && valid(row.median_rtt_ms).is_some() {
                run.push((day, row));
            } else {
                finish_run(&run, config, &mut signals);
                run.clear();
            }
            if row.samples >= config.minimum_samples && valid(row.median_rtt_ms).is_some() {
                history.push_back((day, row));
            }
        }
        finish_run(&run, config, &mut signals);
        if let (Some(prev), Some(end)) = (previous, last_day) {
            if prev < end {
                add_missing(
                    &path,
                    prev + Duration::days(1),
                    end,
                    None,
                    &history,
                    config,
                    &mut coverage,
                );
            }
        }
    }
    signals
        .sort_by(|a, b| (&a.path_id, &a.date_utc, a.kind).cmp(&(&b.path_id, &b.date_utc, b.kind)));
    let mut runs: BTreeMap<(String, SignalKind), (Date, usize)> = BTreeMap::new();
    for signal in &mut signals {
        let day = daily_timestamp(&signal.date_utc).unwrap().date();
        let entry = runs
            .entry((signal.path_id.clone(), signal.kind))
            .or_insert((day, 0));
        entry.1 = if day - entry.0 == Duration::days(1) {
            entry.1 + 1
        } else {
            1
        };
        entry.0 = day;
        signal.persistence = entry.1;
        signal.evidence_score = score(
            signal.history_points,
            signal.samples,
            (signal.current - signal.baseline) / signal.baseline.abs().max(1.0),
            signal.persistence,
            None,
            quality(signal.samples, signal.target_recheck),
        );
    }
    let clusters = cluster(&signals);
    AdvancedReport {
        config,
        signals,
        coverage,
        clusters,
    }
}

fn add_missing(
    path: &str,
    start: Date,
    end: Date,
    observed_samples: Option<u64>,
    history: &VecDeque<(Date, &LatencyObservation)>,
    config: DetectorConfig,
    output: &mut Vec<CoverageFinding>,
) {
    let samples: Vec<_> = history
        .iter()
        .filter(|(d, _)| start - *d <= Duration::days(config.window_days))
        .map(|(_, r)| r.samples as f64)
        .collect();
    if samples.len() >= config.minimum_history {
        output.push(CoverageFinding {
            path_id: path.into(),
            start_utc: start.to_string(),
            end_utc: end.to_string(),
            kind: "missing_coverage",
            baseline_samples: median(&samples).unwrap(),
            observed_samples,
            history_points: samples.len(),
        });
    }
}

fn finish_run(
    run: &[(Date, &LatencyObservation)],
    config: DetectorConfig,
    signals: &mut Vec<Signal>,
) {
    let values: Vec<_> = run.iter().map(|(_, r)| r.median_rtt_ms.unwrap()).collect();
    for shift in segmentation::page_hinkley(
        &values,
        config.minimum_history,
        config.online_drift_ms,
        config.online_threshold_ms,
    ) {
        let (day, row) = run[shift.index];
        signals.push(make_signal(
            row,
            day,
            SignalKind::OnlineShift,
            shift.baseline,
            shift.current,
            shift.prior_points,
        ));
    }
    for shift in segmentation::pelt(&values, config.segment_minimum, config.segment_penalty_ms2) {
        let (day, row) = run[shift.index];
        let mut signal = make_signal(
            row,
            day,
            SignalKind::OfflineShift,
            shift.before_mean,
            shift.after_mean,
            shift.index - shift.before_start,
        );
        signal.retrospective_window = Some((
            run[shift.before_start].0.to_string(),
            run[shift.after_end - 1].0.to_string(),
        ));
        signals.push(signal);
    }
}

fn cluster(signals: &[Signal]) -> Vec<SignalCluster> {
    let mut members: BTreeMap<(String, String), Vec<&Signal>> = BTreeMap::new();
    for signal in signals {
        members
            .entry((signal.date_utc.clone(), signal.path_id.clone()))
            .or_default()
            .push(signal);
    }
    let entries: Vec<_> = members.into_iter().collect();
    let mut parents: Vec<usize> = (0..entries.len()).collect();
    fn root(parents: &mut [usize], mut i: usize) -> usize {
        while parents[i] != i {
            parents[i] = parents[parents[i]];
            i = parents[i];
        }
        i
    }
    let mut groups: BTreeMap<(String, &'static str, String), usize> = BTreeMap::new();
    let mut links = Vec::new();
    for (i, ((day, _), observations)) in entries.iter().enumerate() {
        let row = observations[0];
        let mut scopes = Vec::new();
        for (scope, country) in [
            ("source_country", &row.probe_country),
            ("target_country", &row.target_country),
        ] {
            let code = country.to_ascii_uppercase();
            if code.len() == 2
                && code != "XX"
                && code != "ZZ"
                && code.bytes().all(|c| c.is_ascii_alphabetic())
            {
                scopes.push((scope, code));
            }
        }
        if !row.target.is_empty() {
            scopes.push(("target_label", row.target.clone()));
        }
        if !row.probe_id.is_empty() {
            scopes.push(("probe", row.probe_id.clone()));
        }
        for (scope, value) in scopes {
            let key = (day.clone(), scope, value.clone());
            if let Some(&other) = groups.get(&key) {
                let a = root(&mut parents, i);
                let b = root(&mut parents, other);
                if a != b {
                    parents[a] = b;
                    links.push((
                        i,
                        ClusterLink {
                            path_a: entries[i].0.1.clone(),
                            path_b: entries[other].0.1.clone(),
                            basis: scope,
                            value,
                        },
                    ));
                }
            } else {
                groups.insert(key, i);
            }
        }
    }
    let mut components: BTreeMap<usize, Vec<usize>> = BTreeMap::new();
    for i in 0..entries.len() {
        components.entry(root(&mut parents, i)).or_default().push(i);
    }
    let mut component_links: BTreeMap<usize, Vec<ClusterLink>> = BTreeMap::new();
    for (i, link) in links {
        component_links
            .entry(root(&mut parents, i))
            .or_default()
            .push(link);
    }
    let mut result = Vec::new();
    for (component, indices) in components.into_iter().filter(|(_, v)| v.len() >= 2) {
        let probes: BTreeSet<_> = indices.iter().map(|&i| &entries[i].1[0].probe_id).collect();
        let mut cluster_members = Vec::new();
        let (mut history, mut samples, mut deviation, mut persistence, mut quality_sum) =
            (0, 0u64, 0.0, 0, 0.0);
        for &i in &indices {
            let ((day, path), rows) = &entries[i];
            let row = rows[0];
            history += row.history_points;
            samples = samples.saturating_add(row.samples);
            quality_sum += quality(row.samples, row.target_recheck);
            persistence += rows.iter().map(|s| s.persistence).max().unwrap_or(1);
            deviation += rows
                .iter()
                .map(|s| (s.current - s.baseline).abs() / s.baseline.abs().max(1.0))
                .max_by(f64::total_cmp)
                .unwrap_or(0.0);
            cluster_members.push(ClusterMember {
                path_id: path.clone(),
                date_utc: day.clone(),
                kinds: rows
                    .iter()
                    .map(|s| s.kind)
                    .collect::<BTreeSet<_>>()
                    .into_iter()
                    .collect(),
            });
        }
        let count = indices.len();
        result.push(SignalCluster {
            date_utc: entries[indices[0]].0.0.clone(),
            paths: count,
            independent_probes: probes.len(),
            members: cluster_members,
            links: component_links.remove(&component).unwrap_or_default(),
            evidence_score: score(
                history / count,
                samples / count as u64,
                deviation / count as f64,
                persistence / count,
                Some(probes.len()),
                quality_sum / count as f64,
            ),
        });
    }
    result.sort_by(|a, b| {
        (&a.date_utc, &a.members[0].path_id).cmp(&(&b.date_utc, &b.members[0].path_id))
    });
    result
}

#[cfg(test)]
mod tests {
    use super::*;

    fn row(probe: &str, day: usize) -> LatencyObservation {
        LatencyObservation {
            observation_date_utc: format!("2026-01-{day:02}"),
            probe_id: probe.into(),
            probe_country: "DE".into(),
            target: "target".into(),
            target_country: "US".into(),
            samples: 20,
            median_rtt_ms: Some(40.0),
            p90_rtt_ms: Some(if day == 8 { 100.0 } else { 60.0 }),
            minimum_rtt_ms: None,
            average_hops: Some(if day == 8 { 12.0 } else { 8.0 }),
            target_recheck: false,
        }
    }

    #[test]
    fn tail_hops_coverage_and_clusters_preserve_distinct_observations() {
        let mut rows = Vec::new();
        for day in 1..=12 {
            rows.push(row("p2", day));
            if day != 10 {
                let mut observation = row("p1", day);
                if day == 9 {
                    observation.samples = 2;
                }
                if day == 11 {
                    observation.samples = 0;
                }
                rows.push(observation);
            }
        }
        let report = detect(&rows, &[]);
        assert_eq!(
            report
                .signals
                .iter()
                .filter(|s| s.kind == SignalKind::TailDivergence)
                .count(),
            2
        );
        assert_eq!(
            report
                .signals
                .iter()
                .filter(|s| s.kind == SignalKind::HopChange)
                .count(),
            2
        );
        assert_eq!(report.clusters.len(), 1);
        let cluster = &report.clusters[0];
        assert_eq!(
            (
                cluster.paths,
                cluster.independent_probes,
                cluster.members.len()
            ),
            (2, 2, 2)
        );
        assert!(cluster.members.iter().all(|m| m.kinds.len() == 2));
        assert!(
            report
                .coverage
                .iter()
                .any(|c| c.kind == "declining_samples" && c.observed_samples == Some(2))
        );
        assert!(
            report
                .coverage
                .iter()
                .any(|c| c.start_utc == "2026-01-10" && c.observed_samples.is_none())
        );
        assert!(
            report
                .coverage
                .iter()
                .any(|c| c.start_utc == "2026-01-11" && c.observed_samples == Some(0))
        );
        let score = &cluster.evidence_score;
        assert!(score.score.is_some_and(|s| (0.0..=1.0).contains(&s)));
        assert!(
            score
                .factors
                .iter()
                .any(|f| f.name == "independent_sources" && f.contribution.is_none())
        );
        assert!(
            (score
                .factors
                .iter()
                .filter_map(|f| f.contribution)
                .sum::<f64>()
                / score.available_weight
                - score.score.unwrap())
            .abs()
                < 1e-9
        );
    }

    #[test]
    fn shifts_are_split_at_missing_days_and_offline_evidence_is_labeled() {
        let mut rows: Vec<_> = (1..=15)
            .filter(|&day| day != 8)
            .map(|day| {
                let mut r = row("p", day);
                r.median_rtt_ms = Some(if day >= 14 { 100.0 } else { 40.0 });
                r
            })
            .collect();
        let report = detect(&rows, &[]);
        assert!(
            report
                .signals
                .iter()
                .any(|s| s.kind == SignalKind::OnlineShift && s.detection_mode == "prior_only")
        );
        assert!(
            !report
                .signals
                .iter()
                .any(|s| s.kind == SignalKind::OfflineShift)
        );
        rows.extend((16..=19).map(|day| {
            let mut r = row("p", day);
            r.median_rtt_ms = Some(100.0);
            r
        }));
        let report = detect(&rows, &[]);
        let shift = report
            .signals
            .iter()
            .find(|s| s.kind == SignalKind::OfflineShift)
            .unwrap();
        assert_eq!(shift.detection_mode, "retrospective");
        assert!(shift.retrospective_window.is_some());
    }
}
