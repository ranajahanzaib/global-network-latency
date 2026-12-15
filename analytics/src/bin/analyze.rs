use analytics::baseline::{BaselineConfig, SeasonalMode, daily_timestamp};
use analytics::{
    AnalysisSummary, AnomalyEvidence, BaselineEvidence, ChangePointConfig, ChangePointConfigOutput,
    ChangePointEvidence, Config, IncidentConfig, IncidentConfigOutput, IncidentEvidence,
    analyze_with_baselines, detect_change_points, read_csv,
};
use serde::Serialize;
use std::{
    env,
    error::Error,
    fs,
    fs::File,
    io::{BufReader, BufWriter, Write},
    path::{Path, PathBuf},
};
use time::{OffsetDateTime, format_description::well_known::Rfc3339};

#[derive(Serialize)]
struct Report {
    schema_version: u8,
    generated_at_utc: String,
    source_file: String,
    source_kind: &'static str,
    source_attribution: &'static str,
    method: &'static str,
    summary: AnalysisSummary,
    anomalies: Vec<AnomalyEvidence>,
    baseline_config: BaselineConfig,
    baseline_evidence: Vec<BaselineEvidence>,
    change_point_config: ChangePointConfigOutput,
    change_points: Vec<ChangePointEvidence>,
    incident_config: IncidentConfigOutput,
    incidents: Vec<IncidentEvidence>,
    suspected_incidents: Vec<IncidentEvidence>,
    advanced_detectors: analytics::advanced::AdvancedReport,
}

fn main() {
    if let Err(error) = run() {
        eprintln!("analysis failed: {error}");
        std::process::exit(1);
    }
}

fn run() -> Result<(), Box<dyn Error>> {
    let mut args = env::args().skip(1);
    let input = PathBuf::from(
        args.next()
            .ok_or("usage: cargo run --bin analyze -- <normalized.csv> [report.json]")?,
    );
    let mut output = PathBuf::from("analysis.json");
    let mut output_set = false;
    let mut incident_config = IncidentConfig::default();
    let mut baseline_config = BaselineConfig::default();
    while let Some(arg) = args.next() {
        if !arg.starts_with("--") && !output_set {
            output = PathBuf::from(arg);
            output_set = true;
            continue;
        }
        let value = args.next().ok_or("option requires a value")?;
        match arg.as_str() {
            "--baseline-days" => baseline_config.window_days = value.parse()?,
            "--baseline-min-points" => baseline_config.minimum_points = value.parse()?,
            "--baseline-alpha" => baseline_config.alpha = value.parse()?,
            "--baseline-lower-quantile" => baseline_config.lower_quantile = value.parse()?,
            "--baseline-upper-quantile" => baseline_config.upper_quantile = value.parse()?,
            "--baseline-seasonal-min" => baseline_config.minimum_seasonal_points = value.parse()?,
            "--baseline-seasonal" => {
                baseline_config.seasonal = match value.as_str() {
                    "none" => SeasonalMode::None,
                    "day-of-week" => SeasonalMode::DayOfWeek,
                    "hour-of-day" => SeasonalMode::HourOfDay,
                    _ => {
                        return Err(
                            "baseline seasonal mode must be none, day-of-week, or hour-of-day"
                                .into(),
                        );
                    }
                }
            }
            "--incident-min-days" => incident_config.minimum_candidate_days = value.parse()?,
            "--recovery-days" => incident_config.recovery_confirmation_days = value.parse()?,
            "--recovery-absolute-ms" => {
                incident_config.recovery_absolute_tolerance_ms = value.parse()?
            }
            "--recovery-relative" => incident_config.recovery_relative_tolerance = value.parse()?,
            "--improvement-fraction" => incident_config.improvement_fraction = value.parse()?,
            "--incident-min-samples" => incident_config.minimum_samples_per_day = value.parse()?,
            _ => return Err(format!("unknown option {arg}").into()),
        }
    }
    if incident_config.minimum_candidate_days == 0
        || incident_config.recovery_confirmation_days == 0
        || incident_config.minimum_samples_per_day == 0
        || !incident_config.recovery_absolute_tolerance_ms.is_finite()
        || incident_config.recovery_absolute_tolerance_ms < 0.0
        || !incident_config.recovery_relative_tolerance.is_finite()
        || incident_config.recovery_relative_tolerance < 0.0
        || !incident_config.improvement_fraction.is_finite()
        || !(0.0..=1.0).contains(&incident_config.improvement_fraction)
        || incident_config.improvement_fraction == 0.0
    {
        return Err("invalid incident thresholds".into());
    }
    baseline_config.recovery_days = incident_config.recovery_confirmation_days;
    baseline_config.recovery_absolute_tolerance_ms = incident_config.recovery_absolute_tolerance_ms;
    baseline_config.recovery_relative_tolerance = incident_config.recovery_relative_tolerance;
    baseline_config.validate()?;
    if baseline_config.seasonal == SeasonalMode::HourOfDay {
        return Err("hour-of-day baselines require hourly measurements; this command reads daily aggregates".into());
    }

    let file = File::open(&input)?;
    let observations = read_csv(BufReader::new(file))?;
    if observations.is_empty() {
        return Err("input contains no normalized observations".into());
    }
    let mut days = std::collections::HashSet::new();
    for row in &observations {
        let day =
            daily_timestamp(&row.observation_date_utc).ok_or("invalid UTC observation date")?;
        if !days.insert((&row.probe_id, &row.target, &row.target_country, day)) {
            return Err("duplicate path and UTC day in daily aggregates".into());
        }
    }
    let config = Config {
        baseline_points: baseline_config.window_days as usize,
        minimum_baseline_points: baseline_config.minimum_points,
        ..Config::default()
    };
    let (mut summary, anomalies, baseline_evidence) =
        analyze_with_baselines(&observations, config, baseline_config);
    let advanced_detectors = analytics::advanced::detect(&observations, &anomalies);
    let change_point_config = ChangePointConfig::default();
    let change_points = detect_change_points(&observations, change_point_config);
    summary.change_points = change_points.len();
    let (incidents, suspected_incidents): (Vec<_>, Vec<_>) =
        analytics::incident_lifecycle::assess_incidents(&observations, &anomalies, incident_config)
            .into_iter()
            .partition(|incident| incident.confirmed);
    summary.persistent_incidents = incidents.len();
    summary.recovered_incidents = incidents
        .iter()
        .filter(|incident| {
            incident.state == analytics::incident_lifecycle::IncidentState::Recovered
        })
        .count();
    let generated = OffsetDateTime::now_utc().format(&Rfc3339)?;
    let report = Report {
        schema_version: 6,
        generated_at_utc: generated,
        source_file: input
            .file_name()
            .and_then(|n| n.to_str())
            .unwrap_or("unknown")
            .to_string(),
        source_kind: "GeoCables daily aggregate",
        source_attribution: "GeoCables https://geocables.com/dataset (CC BY 4.0)",
        method: "calendar-window prior median and MAD candidates with seasonal selection and incident protection, plus retrospective two-sided CUSUM level-shift confirmation",
        summary,
        anomalies,
        baseline_config,
        baseline_evidence,
        change_point_config: change_point_config.into(),
        change_points,
        incident_config: incident_config.into(),
        incidents,
        suspected_incidents,
        advanced_detectors,
    };
    atomic_json(&output, &report)?;
    println!(
        "processed {} observations across {} paths; {} anomaly candidates and {} retrospective change points written to {}",
        report.summary.observations_read,
        report.summary.paths_analyzed,
        report.summary.anomalies,
        report.summary.change_points,
        output.display()
    );
    Ok(())
}

fn atomic_json<T: Serialize>(path: &Path, value: &T) -> Result<(), Box<dyn Error>> {
    let parent = path
        .parent()
        .filter(|p| !p.as_os_str().is_empty())
        .unwrap_or(Path::new("."));
    fs::create_dir_all(parent)?;
    let temp = path.with_extension(format!("{}.tmp", std::process::id()));
    let mut file = BufWriter::new(File::create(&temp)?);
    serde_json::to_writer_pretty(&mut file, value)?;
    file.flush()?;
    fs::rename(temp, path)?;
    Ok(())
}
