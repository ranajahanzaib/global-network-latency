use analytics::{
    AnalysisSummary, AnomalyEvidence, ChangePointConfig, ChangePointConfigOutput,
    ChangePointEvidence, Config, IncidentConfig, IncidentConfigOutput, IncidentEvidence, analyze,
    detect_change_points, group_persistent_incidents, read_csv,
};
use serde::Serialize;
use std::{
    env,
    error::Error,
    fs,
    fs::File,
    io::BufReader,
    path::{Path, PathBuf},
};
use time::{OffsetDateTime, format_description::well_known::Rfc3339};

#[derive(Serialize)]
struct Report {
    schema_version: u8,
    generated_at_utc: String,
    source_file: String,
    source_kind: &'static str,
    method: &'static str,
    summary: AnalysisSummary,
    anomalies: Vec<AnomalyEvidence>,
    change_point_config: ChangePointConfigOutput,
    change_points: Vec<ChangePointEvidence>,
    incident_config: IncidentConfigOutput,
    incidents: Vec<IncidentEvidence>,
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
    let output = args
        .next()
        .map(PathBuf::from)
        .unwrap_or_else(|| PathBuf::from("analysis.json"));
    if args.next().is_some() {
        return Err("too many arguments".into());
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
    let incident_config = IncidentConfig::default();
    let incidents = group_persistent_incidents(&observations, &anomalies, incident_config);
    let generated = OffsetDateTime::now_utc().format(&Rfc3339)?;
    let report = Report {
        schema_version: 3,
        generated_at_utc: generated,
        source_file: input
            .file_name()
            .and_then(|n| n.to_str())
            .unwrap_or("unknown")
            .to_string(),
        source_kind: "GeoCables daily aggregate",
        method: "rolling prior median and MAD candidate detection, plus retrospective two-sided CUSUM level-shift confirmation",
        summary,
        anomalies,
        change_point_config: change_point_config.into(),
        change_points,
        incident_config: incident_config.into(),
        incidents,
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
    let file = File::create(&temp)?;
    serde_json::to_writer_pretty(file, value)?;
    fs::rename(temp, path)?;
    Ok(())
}
