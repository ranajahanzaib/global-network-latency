use analytics::{
    AnalysisSummary, AnomalyEvidence, ChangePointConfig, ChangePointConfigOutput,
    ChangePointEvidence, Config, IncidentConfig, IncidentConfigOutput, IncidentEvidence, analyze,
    detect_change_points, read_csv,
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
    change_point_config: ChangePointConfigOutput,
    change_points: Vec<ChangePointEvidence>,
    incident_config: IncidentConfigOutput,
    incidents: Vec<IncidentEvidence>,
    suspected_incidents: Vec<IncidentEvidence>,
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
    while let Some(arg) = args.next() {
        if !arg.starts_with("--") && !output_set {
            output = PathBuf::from(arg);
            output_set = true;
            continue;
        }
        let value = args.next().ok_or("incident option requires a value")?;
        match arg.as_str() {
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

    let file = File::open(&input)?;
    let observations = read_csv(BufReader::new(file))?;
    if observations.is_empty() {
        return Err("input contains no normalized observations".into());
    }
    let (mut summary, anomalies) = analyze(&observations, Config::default());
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
        schema_version: 4,
        generated_at_utc: generated,
        source_file: input
            .file_name()
            .and_then(|n| n.to_str())
            .unwrap_or("unknown")
            .to_string(),
        source_kind: "GeoCables daily aggregate",
        source_attribution: "GeoCables https://geocables.com/dataset (CC BY 4.0)",
        method: "rolling prior median and MAD candidate detection, plus retrospective two-sided CUSUM level-shift confirmation",
        summary,
        anomalies,
        change_point_config: change_point_config.into(),
        change_points,
        incident_config: incident_config.into(),
        incidents,
        suspected_incidents,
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
