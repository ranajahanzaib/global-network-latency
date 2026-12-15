use serde::{Deserialize, Serialize};
use std::collections::BTreeMap;
use std::io::Read;

pub mod exit_networks;
pub mod path;
pub mod path_evidence;

#[derive(Debug, Clone, Deserialize)]
pub struct LatencyObservation {
    pub observation_date_utc: String,
    pub probe_id: String,
    pub probe_country: String,
    pub target: String,
    pub target_country: String,
    pub samples: u64,
    pub median_rtt_ms: Option<f64>,
    pub p90_rtt_ms: Option<f64>,
    pub minimum_rtt_ms: Option<f64>,
    pub average_hops: Option<f64>,
    pub target_recheck: bool,
}

#[derive(Debug, Clone, Copy)]
pub struct Config {
    pub baseline_points: usize,
    pub minimum_baseline_points: usize,
    pub minimum_samples_per_day: u64,
    pub minimum_absolute_increase_ms: f64,
    pub minimum_relative_increase: f64,
    pub robust_z_threshold: f64,
    pub persistence_observations: usize,
}

impl Default for Config {
    fn default() -> Self {
        Self {
            baseline_points: 14,
            minimum_baseline_points: 5,
            minimum_samples_per_day: 5,
            minimum_absolute_increase_ms: 10.0,
            minimum_relative_increase: 1.5,
            robust_z_threshold: 3.5,
            persistence_observations: 3,
        }
    }
}

#[derive(Debug, Clone, Serialize)]
pub struct AnomalyEvidence {
    pub path_id: String,
    pub observation_date_utc: String,
    pub probe_id: String,
    pub target: String,
    pub target_country: String,
    pub current_median_rtt_ms: f64,
    pub baseline_median_rtt_ms: f64,
    pub baseline_mad_ms: f64,
    pub robust_z_score: Option<f64>,
    pub relative_increase: Option<f64>,
    pub historical_points: usize,
    pub current_samples: u64,
    pub prior_samples: u64,
    pub p90_rtt_ms: Option<f64>,
    pub average_hops: Option<f64>,
    pub target_recheck: bool,
    pub consecutive_anomalous_observations: usize,
    pub classification: String,
}

#[derive(Debug, Clone, Serialize)]
pub struct AnalysisSummary {
    pub observations_read: usize,
    pub observations_with_median: usize,
    pub observations_with_missing_median: usize,
    pub observation_from_utc: Option<String>,
    pub observation_to_utc: Option<String>,
    pub paths_analyzed: usize,
    pub observations_without_sufficient_baseline: usize,
    pub anomalies: usize,
    pub change_points: usize,
    pub persistent_incidents: usize,
    pub recovered_incidents: usize,
    pub config: ConfigOutput,
}

#[derive(Debug, Clone, Copy)]
pub struct IncidentConfig {
    pub minimum_candidate_days: usize,
    pub recovery_confirmation_days: usize,
    pub recovery_absolute_tolerance_ms: f64,
    pub recovery_relative_tolerance: f64,
    pub minimum_samples_per_day: u64,
}

impl Default for IncidentConfig {
    fn default() -> Self {
        Self {
            minimum_candidate_days: 3,
            recovery_confirmation_days: 3,
            recovery_absolute_tolerance_ms: 10.0,
            recovery_relative_tolerance: 0.2,
            minimum_samples_per_day: 5,
        }
    }
}

#[derive(Debug, Clone, Serialize)]
pub struct IncidentConfigOutput {
    pub minimum_candidate_days: usize,
    pub recovery_confirmation_days: usize,
    pub recovery_absolute_tolerance_ms: f64,
    pub recovery_relative_tolerance: f64,
    pub minimum_samples_per_day: u64,
}

impl From<IncidentConfig> for IncidentConfigOutput {
    fn from(c: IncidentConfig) -> Self {
        Self {
            minimum_candidate_days: c.minimum_candidate_days,
            recovery_confirmation_days: c.recovery_confirmation_days,
            recovery_absolute_tolerance_ms: c.recovery_absolute_tolerance_ms,
            recovery_relative_tolerance: c.recovery_relative_tolerance,
            minimum_samples_per_day: c.minimum_samples_per_day,
        }
    }
}

#[derive(Debug, Clone, Serialize)]
pub struct IncidentEvidence {
    pub incident_id: String,
    pub path_id: String,
    pub probe_id: String,
    pub target: String,
    pub target_country: String,
    pub candidate_start_utc: String,
    pub candidate_end_utc: String,
    pub candidate_days: usize,
    pub baseline_median_rtt_ms: f64,
    pub peak_median_rtt_ms: f64,
    pub recovery_status: &'static str,
    pub recovery_start_utc: Option<String>,
    pub recovery_end_utc: Option<String>,
    pub recovery_median_rtt_ms: Option<f64>,
}

#[derive(Debug, Clone, Serialize)]
pub struct ConfigOutput {
    pub baseline_points: usize,
    pub minimum_baseline_points: usize,
    pub minimum_samples_per_day: u64,
    pub minimum_absolute_increase_ms: f64,
    pub minimum_relative_increase: f64,
    pub robust_z_threshold: f64,
    pub persistence_observations: usize,
}

#[derive(Debug, Clone, Copy)]
pub struct ChangePointConfig {
    pub minimum_samples_per_day: u64,
    pub minimum_segment_points: usize,
    pub minimum_absolute_shift_ms: f64,
    pub scale_floor_ms: f64,
    pub drift_fraction_of_scale: f64,
    pub threshold_scale: f64,
}

impl Default for ChangePointConfig {
    fn default() -> Self {
        Self {
            minimum_samples_per_day: 5,
            minimum_segment_points: 5,
            minimum_absolute_shift_ms: 10.0,
            scale_floor_ms: 2.0,
            drift_fraction_of_scale: 0.5,
            threshold_scale: 4.0,
        }
    }
}

#[derive(Debug, Clone, Serialize)]
pub struct ChangePointEvidence {
    pub path_id: String,
    pub probe_id: String,
    pub target: String,
    pub target_country: String,
    pub detection_date_utc: String,
    pub direction: String,
    pub baseline_start_utc: String,
    pub baseline_end_utc: String,
    pub confirmation_start_utc: String,
    pub confirmation_end_utc: String,
    pub baseline_median_rtt_ms: f64,
    pub confirmation_median_rtt_ms: f64,
    pub absolute_shift_ms: f64,
    pub relative_shift: Option<f64>,
    pub baseline_points: usize,
    pub confirmation_points: usize,
    pub cusum_statistic_ms: f64,
    pub cusum_threshold_ms: f64,
    pub baseline_scale_ms: f64,
    pub detection_mode: &'static str,
}

#[derive(Debug, Clone, Serialize)]
pub struct ChangePointConfigOutput {
    pub minimum_samples_per_day: u64,
    pub minimum_segment_points: usize,
    pub minimum_absolute_shift_ms: f64,
    pub scale_floor_ms: f64,
    pub drift_fraction_of_scale: f64,
    pub threshold_scale: f64,
}

impl From<ChangePointConfig> for ChangePointConfigOutput {
    fn from(c: ChangePointConfig) -> Self {
        Self {
            minimum_samples_per_day: c.minimum_samples_per_day,
            minimum_segment_points: c.minimum_segment_points,
            minimum_absolute_shift_ms: c.minimum_absolute_shift_ms,
            scale_floor_ms: c.scale_floor_ms,
            drift_fraction_of_scale: c.drift_fraction_of_scale,
            threshold_scale: c.threshold_scale,
        }
    }
}

impl From<Config> for ConfigOutput {
    fn from(c: Config) -> Self {
        Self {
            baseline_points: c.baseline_points,
            minimum_baseline_points: c.minimum_baseline_points,
            minimum_samples_per_day: c.minimum_samples_per_day,
            minimum_absolute_increase_ms: c.minimum_absolute_increase_ms,
            minimum_relative_increase: c.minimum_relative_increase,
            robust_z_threshold: c.robust_z_threshold,
            persistence_observations: c.persistence_observations,
        }
    }
}

pub fn read_csv<R: Read>(reader: R) -> Result<Vec<LatencyObservation>, csv::Error> {
    csv::Reader::from_reader(reader).deserialize().collect()
}

pub fn median(values: &[f64]) -> Option<f64> {
    if values.is_empty() || values.iter().any(|v| !v.is_finite()) {
        return None;
    }
    let mut sorted = values.to_vec();
    sorted.sort_by(f64::total_cmp);
    let middle = sorted.len() / 2;
    Some(if sorted.len() % 2 == 0 {
        (sorted[middle - 1] + sorted[middle]) / 2.0
    } else {
        sorted[middle]
    })
}

pub fn median_absolute_deviation(values: &[f64]) -> Option<f64> {
    let center = median(values)?;
    let deviations: Vec<f64> = values.iter().map(|v| (v - center).abs()).collect();
    median(&deviations)
}

pub fn analyze(
    observations: &[LatencyObservation],
    config: Config,
) -> (AnalysisSummary, Vec<AnomalyEvidence>) {
    let mut grouped: BTreeMap<String, Vec<&LatencyObservation>> = BTreeMap::new();
    let mut with_median = 0;
    for observation in observations {
        if observation.median_rtt_ms.is_some() {
            with_median += 1;
        }
        let key = path_id(observation);
        grouped.entry(key).or_default().push(observation);
    }

    let mut anomalies = Vec::new();
    let mut insufficient = 0;
    for (path, mut series) in grouped {
        series.sort_by(|a, b| a.observation_date_utc.cmp(&b.observation_date_utc));
        let mut usable: Vec<&LatencyObservation> = Vec::new();
        let mut flags = vec![false; series.len()];
        let mut baselines = vec![None; series.len()];

        for (i, current) in series.iter().enumerate() {
            if let Some(value) = current.median_rtt_ms.filter(|v| v.is_finite() && *v >= 0.0) {
                if current.samples >= config.minimum_samples_per_day
                    && usable.len() >= config.minimum_baseline_points
                {
                    let history = &usable[usable.len().saturating_sub(config.baseline_points)..];
                    let values: Vec<f64> = history.iter().filter_map(|o| o.median_rtt_ms).collect();
                    if values.len() >= config.minimum_baseline_points {
                        let base = median(&values).unwrap_or(0.0);
                        let mad = median_absolute_deviation(&values).unwrap_or(0.0);
                        let delta = value - base;
                        let relative = if base > 0.0 { Some(value / base) } else { None };
                        let robust_scale = mad * 1.4826;
                        let robust_z = if robust_scale > 0.0 {
                            Some(delta / robust_scale)
                        } else {
                            None
                        };
                        let threshold = config
                            .minimum_absolute_increase_ms
                            .max(config.robust_z_threshold * robust_scale);
                        let relative_gate = relative.map_or(base == 0.0 && value > 0.0, |r| {
                            r >= config.minimum_relative_increase
                        });
                        let anomalous = delta >= threshold && relative_gate;
                        flags[i] = anomalous;
                        if anomalous {
                            baselines[i] = Some((
                                base,
                                mad,
                                robust_z,
                                relative,
                                history.len(),
                                history.iter().map(|o| o.samples).sum(),
                            ));
                        }
                    }
                } else if current.samples >= config.minimum_samples_per_day {
                    insufficient += 1;
                }
                if current.samples >= config.minimum_samples_per_day && !flags[i] {
                    usable.push(current);
                }
            }
        }

        for i in 0..series.len() {
            if let Some((base, mad, z, relative, count, prior_samples)) = baselines[i] {
                let mut start = i;
                while start > 0 && flags[start - 1] {
                    start -= 1;
                }
                let mut end = i + 1;
                while end < flags.len() && flags[end] {
                    end += 1;
                }
                let run_so_far = i - start + 1;
                let run_total = end - start;
                let current = series[i];
                anomalies.push(AnomalyEvidence {
                    path_id: path.clone(),
                    observation_date_utc: current.observation_date_utc.clone(),
                    probe_id: current.probe_id.clone(),
                    target: current.target.clone(),
                    target_country: current.target_country.clone(),
                    current_median_rtt_ms: current.median_rtt_ms.unwrap_or_default(),
                    baseline_median_rtt_ms: base,
                    baseline_mad_ms: mad,
                    robust_z_score: z,
                    relative_increase: relative,
                    historical_points: count,
                    current_samples: current.samples,
                    prior_samples,
                    p90_rtt_ms: current.p90_rtt_ms,
                    average_hops: current.average_hops,
                    target_recheck: current.target_recheck,
                    consecutive_anomalous_observations: run_so_far,
                    classification: if run_total >= config.persistence_observations {
                        "persistent"
                    } else {
                        "transient"
                    }
                    .into(),
                });
            }
        }
    }

    let mut observation_dates: Vec<&str> = observations
        .iter()
        .map(|o| o.observation_date_utc.as_str())
        .collect();
    observation_dates.sort_unstable();
    let summary = AnalysisSummary {
        observations_read: observations.len(),
        observations_with_median: with_median,
        observations_with_missing_median: observations.len() - with_median,
        observation_from_utc: observation_dates.first().map(|s| (*s).to_string()),
        observation_to_utc: observation_dates.last().map(|s| (*s).to_string()),
        paths_analyzed: observations
            .iter()
            .map(path_id)
            .collect::<std::collections::BTreeSet<_>>()
            .len(),
        observations_without_sufficient_baseline: insufficient,
        anomalies: anomalies.len(),
        change_points: 0,
        persistent_incidents: 0,
        recovered_incidents: 0,
        config: config.into(),
    };
    let incidents = group_persistent_incidents(observations, &anomalies, IncidentConfig::default());
    let mut summary = summary;
    summary.persistent_incidents = incidents.len();
    summary.recovered_incidents = incidents
        .iter()
        .filter(|incident| incident.recovery_status == "recovered_in_snapshot")
        .count();
    (summary, anomalies)
}

/// Groups sustained latency candidates and looks for a later, consecutive
/// return to the incident's pre-change baseline range.
pub fn group_persistent_incidents(
    observations: &[LatencyObservation],
    anomalies: &[AnomalyEvidence],
    config: IncidentConfig,
) -> Vec<IncidentEvidence> {
    let mut candidates: BTreeMap<String, Vec<&AnomalyEvidence>> = BTreeMap::new();
    let mut source_series: BTreeMap<String, Vec<&LatencyObservation>> = BTreeMap::new();
    for anomaly in anomalies {
        candidates
            .entry(anomaly.path_id.clone())
            .or_default()
            .push(anomaly);
    }
    for observation in observations {
        source_series
            .entry(path_id(observation))
            .or_default()
            .push(observation);
    }

    let mut incidents = Vec::new();
    for (path, mut rows) in candidates {
        rows.sort_by(|a, b| a.observation_date_utc.cmp(&b.observation_date_utc));
        let mut start = 0;
        while start < rows.len() {
            let mut end = start + 1;
            while end < rows.len()
                && is_next_day(
                    &rows[end - 1].observation_date_utc,
                    &rows[end].observation_date_utc,
                )
            {
                end += 1;
            }
            let run = &rows[start..end];
            if run.len() >= config.minimum_candidate_days {
                let first = run[0];
                let last = run[run.len() - 1];
                let peak = run
                    .iter()
                    .max_by(|a, b| a.current_median_rtt_ms.total_cmp(&b.current_median_rtt_ms))
                    .copied()
                    .unwrap_or(first);
                let mut recovery: Vec<&LatencyObservation> = Vec::new();
                let mut recovery_start: Option<String> = None;
                if let Some(series) = source_series.get_mut(&path) {
                    series.sort_by(|a, b| a.observation_date_utc.cmp(&b.observation_date_utc));
                    for observation in series.iter().copied().filter(|observation| {
                        observation.observation_date_utc > last.observation_date_utc
                    }) {
                        let is_daily = recovery.last().map_or_else(
                            || {
                                is_next_day(
                                    &last.observation_date_utc,
                                    &observation.observation_date_utc,
                                )
                            },
                            |previous| {
                                is_next_day(
                                    &previous.observation_date_utc,
                                    &observation.observation_date_utc,
                                )
                            },
                        );
                        let within_baseline = observation.samples >= config.minimum_samples_per_day
                            && observation.median_rtt_ms.is_some_and(|value| {
                                let tolerance = config.recovery_absolute_tolerance_ms.max(
                                    first.baseline_median_rtt_ms
                                        * config.recovery_relative_tolerance,
                                );
                                (value - first.baseline_median_rtt_ms).abs() <= tolerance
                            });
                        if !is_daily || !within_baseline {
                            recovery.clear();
                            recovery_start = None;
                            if within_baseline {
                                recovery_start = Some(observation.observation_date_utc.clone());
                                recovery.push(observation);
                            }
                        } else {
                            if recovery.is_empty() {
                                recovery_start = Some(observation.observation_date_utc.clone());
                            }
                            recovery.push(observation);
                        }
                        if recovery.len() >= config.recovery_confirmation_days {
                            break;
                        }
                    }
                }
                let recovered = recovery.len() >= config.recovery_confirmation_days;
                incidents.push(IncidentEvidence {
                    incident_id: format!("{}@{}", path, first.observation_date_utc),
                    path_id: path.clone(),
                    probe_id: first.probe_id.clone(),
                    target: first.target.clone(),
                    target_country: first.target_country.clone(),
                    candidate_start_utc: first.observation_date_utc.clone(),
                    candidate_end_utc: last.observation_date_utc.clone(),
                    candidate_days: run.len(),
                    baseline_median_rtt_ms: first.baseline_median_rtt_ms,
                    peak_median_rtt_ms: peak.current_median_rtt_ms,
                    recovery_status: if recovered {
                        "recovered_in_snapshot"
                    } else {
                        "no_recovery_evidence_in_snapshot"
                    },
                    recovery_start_utc: recovered.then(|| recovery_start.clone()).flatten(),
                    recovery_end_utc: recovered
                        .then(|| recovery.last().map(|row| row.observation_date_utc.clone()))
                        .flatten(),
                    recovery_median_rtt_ms: recovered.then(|| {
                        median(
                            &recovery
                                .iter()
                                .filter_map(|row| row.median_rtt_ms)
                                .collect::<Vec<_>>(),
                        )
                        .unwrap_or_default()
                    }),
                });
            }
            start = end;
        }
    }
    incidents.sort_by(|a, b| a.candidate_start_utc.cmp(&b.candidate_start_utc));
    incidents
}

/// Detects retrospective level shifts using a two-sided CUSUM over daily RTTs.
/// A detected transition is reported only when a full post-change confirmation
/// segment supports a median shift; this output uses future evidence by design.
pub fn detect_change_points(
    observations: &[LatencyObservation],
    config: ChangePointConfig,
) -> Vec<ChangePointEvidence> {
    let mut grouped: BTreeMap<String, Vec<&LatencyObservation>> = BTreeMap::new();
    for observation in observations {
        grouped
            .entry(path_id(observation))
            .or_default()
            .push(observation);
    }
    let mut evidence = Vec::new();
    for (path, mut series) in grouped {
        series.sort_by(|a, b| a.observation_date_utc.cmp(&b.observation_date_utc));
        let mut start = 0;
        while start < series.len() {
            while start < series.len() && !eligible(series[start], config.minimum_samples_per_day) {
                start += 1;
            }
            if start >= series.len() {
                break;
            }
            let mut end = start + 1;
            while end < series.len()
                && eligible(series[end], config.minimum_samples_per_day)
                && is_next_day(
                    series[end - 1].observation_date_utc.as_str(),
                    series[end].observation_date_utc.as_str(),
                )
            {
                end += 1;
            }
            let run = &series[start..end];
            let m = config.minimum_segment_points;
            if m > 0 && run.len() >= m.saturating_mul(2) {
                let mut baseline_values: Vec<f64> =
                    run[..m].iter().filter_map(|o| o.median_rtt_ms).collect();
                let mut baseline = median(&baseline_values).unwrap_or(0.0);
                let mut scale = scale_for(&baseline_values, config.scale_floor_ms);
                let mut positive = 0.0_f64;
                let mut negative = 0.0_f64;
                let mut i = m;
                while i + m <= run.len() {
                    let current = run[i].median_rtt_ms.unwrap_or(baseline);
                    let drift = config.drift_fraction_of_scale * scale;
                    positive = (positive + current - baseline - drift).max(0.0);
                    negative = (negative + current - baseline + drift).min(0.0);
                    let statistic = positive.max(-negative);
                    let threshold = config
                        .minimum_absolute_shift_ms
                        .max(config.threshold_scale * scale * (m as f64).sqrt());
                    if statistic < threshold {
                        i += 1;
                        continue;
                    }
                    let confirmation: Vec<f64> = run[i..i + m]
                        .iter()
                        .filter_map(|o| o.median_rtt_ms)
                        .collect();
                    let after = median(&confirmation).unwrap_or(baseline);
                    let shift = after - baseline;
                    if confirmation.len() == m && shift.abs() >= config.minimum_absolute_shift_ms {
                        let before_start = run[i - m];
                        let before_end = run[i - 1];
                        let after_start = run[i];
                        let after_end = run[i + m - 1];
                        evidence.push(ChangePointEvidence {
                            path_id: path.clone(),
                            probe_id: run[i].probe_id.clone(),
                            target: run[i].target.clone(),
                            target_country: run[i].target_country.clone(),
                            detection_date_utc: run[i].observation_date_utc.clone(),
                            direction: if shift > 0.0 { "increase" } else { "decrease" }.into(),
                            baseline_start_utc: before_start.observation_date_utc.clone(),
                            baseline_end_utc: before_end.observation_date_utc.clone(),
                            confirmation_start_utc: after_start.observation_date_utc.clone(),
                            confirmation_end_utc: after_end.observation_date_utc.clone(),
                            baseline_median_rtt_ms: baseline,
                            confirmation_median_rtt_ms: after,
                            absolute_shift_ms: shift,
                            relative_shift: if baseline > 0.0 {
                                Some(shift / baseline)
                            } else {
                                None
                            },
                            baseline_points: baseline_values.len(),
                            confirmation_points: confirmation.len(),
                            cusum_statistic_ms: statistic,
                            cusum_threshold_ms: threshold,
                            baseline_scale_ms: scale,
                            detection_mode: "retrospective",
                        });
                        baseline_values = confirmation;
                        baseline = after;
                        scale = scale_for(&baseline_values, config.scale_floor_ms);
                        positive = 0.0;
                        negative = 0.0;
                        i += m;
                    } else {
                        positive = 0.0;
                        negative = 0.0;
                        i += 1;
                    }
                }
            }
            start = end.max(start + 1);
        }
    }
    evidence
}

fn eligible(observation: &LatencyObservation, min_samples: u64) -> bool {
    observation.samples >= min_samples
        && observation
            .median_rtt_ms
            .is_some_and(|value| value.is_finite() && value >= 0.0)
}

fn scale_for(values: &[f64], floor: f64) -> f64 {
    (median_absolute_deviation(values).unwrap_or(0.0) * 1.4826).max(floor)
}

fn is_next_day(previous: &str, current: &str) -> bool {
    fn day_number(value: &str) -> Option<i64> {
        let mut parts = value.get(0..10)?.split('-');
        let year = parts.next()?.parse::<i64>().ok()?;
        let month = parts.next()?.parse::<i64>().ok()?;
        let day = parts.next()?.parse::<i64>().ok()?;
        if !(1..=12).contains(&month) || !(1..=31).contains(&day) {
            return None;
        }
        let y = year - if month <= 2 { 1 } else { 0 };
        let era = y.div_euclid(400);
        let year_of_era = y - era * 400;
        let adjusted_month = month + if month > 2 { -3 } else { 9 };
        let day_of_year = (153 * adjusted_month + 2) / 5 + day - 1;
        let day_of_era = year_of_era * 365 + year_of_era / 4 - year_of_era / 100 + day_of_year;
        Some(era * 146_097 + day_of_era)
    }
    day_number(current)
        .zip(day_number(previous))
        .is_some_and(|(c, p)| c == p + 1)
}

fn path_id(observation: &LatencyObservation) -> String {
    format!(
        "{}|{}|{}",
        observation.probe_id, observation.target, observation.target_country
    )
}

#[cfg(test)]
mod tests {
    use super::*;

    fn observation(day: &str, median: Option<f64>, samples: u64) -> LatencyObservation {
        LatencyObservation {
            observation_date_utc: day.into(),
            probe_id: "KZ-01".into(),
            probe_country: "KZ".into(),
            target: "Frankfurt".into(),
            target_country: "DE".into(),
            samples,
            median_rtt_ms: median,
            p90_rtt_ms: None,
            minimum_rtt_ms: None,
            average_hops: Some(7.0),
            target_recheck: false,
        }
    }

    #[test]
    fn median_and_mad_handle_even_and_odd_samples() {
        assert_eq!(median(&[1.0, 4.0, 2.0]), Some(2.0));
        assert_eq!(median(&[1.0, 4.0, 2.0, 3.0]), Some(2.5));
        assert_eq!(median_absolute_deviation(&[1.0, 2.0, 3.0]), Some(1.0));
        assert_eq!(median(&[]), None);
    }

    #[test]
    fn null_medians_do_not_enter_the_baseline() {
        let observations = vec![
            observation("2026-01-01", Some(40.0), 10),
            observation("2026-01-02", None, 10),
            observation("2026-01-03", Some(42.0), 10),
        ];
        let (summary, findings) = analyze(
            &observations,
            Config {
                minimum_baseline_points: 1,
                baseline_points: 5,
                ..Config::default()
            },
        );
        assert_eq!(summary.observations_with_median, 2);
        assert!(findings.is_empty());
    }

    #[test]
    fn spike_is_compared_only_to_prior_observations() {
        let mut observations: Vec<_> = (1..=6)
            .map(|day| {
                observation(
                    &format!("2026-01-{day:02}"),
                    Some(40.0 + (day % 2) as f64),
                    10,
                )
            })
            .collect();
        observations.push(observation("2026-01-07", Some(100.0), 10));
        let (summary, findings) = analyze(
            &observations,
            Config {
                minimum_baseline_points: 5,
                ..Config::default()
            },
        );
        assert_eq!(summary.anomalies, 1);
        assert_eq!(findings[0].observation_date_utc, "2026-01-07");
        assert_eq!(findings[0].classification, "transient");
        assert!(findings[0].relative_increase.unwrap() > 1.5);
    }

    #[test]
    fn consecutive_outliers_are_labeled_persistent() {
        let mut observations: Vec<_> = (1..=6)
            .map(|day| {
                observation(
                    &format!("2026-01-{day:02}"),
                    Some(40.0 + (day % 2) as f64),
                    10,
                )
            })
            .collect();
        observations
            .extend((7..=9).map(|day| observation(&format!("2026-01-{day:02}"), Some(100.0), 10)));
        let (_, findings) = analyze(
            &observations,
            Config {
                minimum_baseline_points: 5,
                ..Config::default()
            },
        );
        assert_eq!(findings.len(), 3);
        assert!(findings.iter().all(|f| f.classification == "persistent"));
    }

    #[test]
    fn persistent_candidate_groups_as_incident_and_confirms_recovery() {
        let mut observations: Vec<_> = (1..=6)
            .map(|day| observation(&format!("2026-01-{day:02}"), Some(40.0), 10))
            .collect();
        observations
            .extend((7..=9).map(|day| observation(&format!("2026-01-{day:02}"), Some(100.0), 10)));
        observations
            .extend((10..=12).map(|day| observation(&format!("2026-01-{day:02}"), Some(44.0), 10)));
        let (summary, anomalies) = analyze(&observations, Config::default());
        let incidents =
            group_persistent_incidents(&observations, &anomalies, IncidentConfig::default());
        assert_eq!(summary.persistent_incidents, 1);
        assert_eq!(summary.recovered_incidents, 1);
        assert_eq!(incidents[0].candidate_start_utc, "2026-01-07");
        assert_eq!(incidents[0].candidate_end_utc, "2026-01-09");
        assert_eq!(incidents[0].recovery_status, "recovered_in_snapshot");
        assert_eq!(
            incidents[0].recovery_start_utc.as_deref(),
            Some("2026-01-10")
        );
        assert_eq!(incidents[0].recovery_end_utc.as_deref(), Some("2026-01-12"));
    }

    #[test]
    fn missing_recovery_day_does_not_confirm_recovery() {
        let mut observations: Vec<_> = (1..=6)
            .map(|day| observation(&format!("2026-01-{day:02}"), Some(40.0), 10))
            .collect();
        observations
            .extend((7..=9).map(|day| observation(&format!("2026-01-{day:02}"), Some(100.0), 10)));
        observations.push(observation("2026-01-10", Some(42.0), 10));
        observations.push(observation("2026-01-12", Some(43.0), 10));
        observations.push(observation("2026-01-13", Some(41.0), 10));
        let (_, anomalies) = analyze(&observations, Config::default());
        let incidents =
            group_persistent_incidents(&observations, &anomalies, IncidentConfig::default());
        assert_eq!(incidents.len(), 1);
        assert_eq!(
            incidents[0].recovery_status,
            "no_recovery_evidence_in_snapshot"
        );
    }

    #[test]
    fn zero_baseline_never_divides_by_zero() {
        let observations = vec![
            observation("2026-01-01", Some(0.0), 10),
            observation("2026-01-02", Some(0.0), 10),
            observation("2026-01-03", Some(20.0), 10),
        ];
        let (_, findings) = analyze(
            &observations,
            Config {
                minimum_baseline_points: 2,
                ..Config::default()
            },
        );
        assert_eq!(findings.len(), 1);
        assert_eq!(findings[0].robust_z_score, None);
    }

    #[test]
    fn retrospective_cusum_confirms_a_sustained_level_shift() {
        let mut observations: Vec<_> = (1..=5)
            .map(|day| observation(&format!("2026-01-{day:02}"), Some(40.0), 10))
            .collect();
        observations
            .extend((6..=10).map(|day| observation(&format!("2026-01-{day:02}"), Some(90.0), 10)));
        let changes = detect_change_points(&observations, ChangePointConfig::default());
        assert_eq!(changes.len(), 1);
        assert_eq!(changes[0].detection_date_utc, "2026-01-06");
        assert_eq!(changes[0].direction, "increase");
        assert_eq!(changes[0].baseline_median_rtt_ms, 40.0);
        assert_eq!(changes[0].confirmation_median_rtt_ms, 90.0);
        assert_eq!(changes[0].detection_mode, "retrospective");
    }

    #[test]
    fn two_sided_cusum_also_reports_sustained_decreases() {
        let mut observations: Vec<_> = (1..=5)
            .map(|day| observation(&format!("2026-01-{day:02}"), Some(90.0), 10))
            .collect();
        observations
            .extend((6..=10).map(|day| observation(&format!("2026-01-{day:02}"), Some(40.0), 10)));
        let changes = detect_change_points(&observations, ChangePointConfig::default());
        assert_eq!(changes.len(), 1);
        assert_eq!(changes[0].direction, "decrease");
        assert_eq!(changes[0].absolute_shift_ms, -50.0);
    }

    #[test]
    fn cusum_rejects_a_single_day_spike_and_breaks_on_missing_days() {
        let mut spike: Vec<_> = (1..=5)
            .map(|day| observation(&format!("2026-01-{day:02}"), Some(40.0), 10))
            .collect();
        spike.push(observation("2026-01-06", Some(100.0), 10));
        spike.extend((7..=11).map(|day| observation(&format!("2026-01-{day:02}"), Some(40.0), 10)));
        assert!(detect_change_points(&spike, ChangePointConfig::default()).is_empty());

        let mut gap: Vec<_> = (1..=5)
            .map(|day| observation(&format!("2026-01-{day:02}"), Some(40.0), 10))
            .collect();
        gap.extend((7..=11).map(|day| observation(&format!("2026-01-{day:02}"), Some(90.0), 10)));
        assert!(detect_change_points(&gap, ChangePointConfig::default()).is_empty());
    }
}
