use analytics::path::{
    AtlasTrace, FingerprintLevel, PathChangeCandidate, find_path_changes, fingerprint, path_id,
};
use serde::Serialize;
use std::{
    collections::BTreeSet,
    env,
    error::Error,
    fs::{self, File},
    io::{BufRead, BufReader},
    path::{Path, PathBuf},
};
use time::{OffsetDateTime, format_description::well_known::Rfc3339};

#[derive(Serialize)]
struct Report {
    schema_version: u8,
    generated_at_utc: String,
    source_file: String,
    source_kind: &'static str,
    fingerprint_level: FingerprintLevel,
    summary: Summary,
    path_changes: Vec<PathChangeCandidate>,
}

#[derive(Serialize)]
struct Summary {
    traces_read: usize,
    paths_analyzed: usize,
    unique_fingerprints: usize,
    path_change_candidates: usize,
    first_trace_utc: String,
    last_trace_utc: String,
}

fn main() {
    if let Err(error) = run() {
        eprintln!("traceroute analysis failed: {error}");
        std::process::exit(1);
    }
}

fn run() -> Result<(), Box<dyn Error>> {
    let mut args = env::args().skip(1);
    let input =
        PathBuf::from(args.next().ok_or(
            "usage: cargo run --bin analyze_traceroutes -- <normalized.jsonl> [report.json]",
        )?);
    let output = args
        .next()
        .map(PathBuf::from)
        .unwrap_or_else(|| PathBuf::from("path-analysis.json"));
    if args.next().is_some() {
        return Err("too many arguments".into());
    }
    let file = File::open(&input)?;
    let mut traces = Vec::new();
    for (line_number, line) in BufReader::new(file).lines().enumerate() {
        let line = line?;
        if line.trim().is_empty() {
            continue;
        }
        traces.push(serde_json::from_str::<AtlasTrace>(&line).map_err(|error| {
            format!(
                "invalid normalized traceroute on line {}: {error}",
                line_number + 1
            )
        })?);
    }
    if traces.is_empty() {
        return Err("input contains no normalized traceroutes".into());
    }
    let level = FingerprintLevel::Ip;
    let paths: BTreeSet<_> = traces.iter().map(path_id).collect();
    let fingerprints: BTreeSet<_> = traces
        .iter()
        .map(|trace| fingerprint(trace, level).sha256)
        .collect();
    let path_changes = find_path_changes(&traces, level);
    let mut timestamps: Vec<_> = traces
        .iter()
        .map(|trace| trace.timestamp_utc.as_str())
        .collect();
    timestamps.sort_by(|left, right| {
        match (
            OffsetDateTime::parse(left, &Rfc3339),
            OffsetDateTime::parse(right, &Rfc3339),
        ) {
            (Ok(left), Ok(right)) => left.cmp(&right),
            _ => left.cmp(right),
        }
    });
    let report = Report {
        schema_version: 1,
        generated_at_utc: OffsetDateTime::now_utc().format(&Rfc3339)?,
        source_file: input
            .file_name()
            .and_then(|value| value.to_str())
            .unwrap_or("unknown")
            .to_owned(),
        source_kind: "RIPE Atlas traceroute results",
        fingerprint_level: level,
        summary: Summary {
            traces_read: traces.len(),
            paths_analyzed: paths.len(),
            unique_fingerprints: fingerprints.len(),
            path_change_candidates: path_changes.len(),
            first_trace_utc: timestamps.first().unwrap_or(&"").to_string(),
            last_trace_utc: timestamps.last().unwrap_or(&"").to_string(),
        },
        path_changes,
    };
    atomic_json(&output, &report)?;
    println!(
        "compared {} traces across {} paths; {} route-change candidates written to {}",
        report.summary.traces_read,
        report.summary.paths_analyzed,
        report.summary.path_change_candidates,
        output.display()
    );
    Ok(())
}

fn atomic_json<T: Serialize>(path: &Path, value: &T) -> Result<(), Box<dyn Error>> {
    let parent = path
        .parent()
        .filter(|directory| !directory.as_os_str().is_empty())
        .unwrap_or(Path::new("."));
    fs::create_dir_all(parent)?;
    let temporary = path.with_extension(format!("{}.tmp", std::process::id()));
    serde_json::to_writer_pretty(File::create(&temporary)?, value)?;
    fs::rename(temporary, path)?;
    Ok(())
}
