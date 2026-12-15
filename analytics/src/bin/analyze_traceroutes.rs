use analytics::path::{
    AtlasTrace, FingerprintLevel, PathChangeCandidate, find_path_changes_with_locations,
    fingerprint, path_id,
};
use analytics::path_evidence::{LocationSnapshot, TraceEvidence, analyze_trace};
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
    source_attribution: &'static str,
    enrichment_source: Option<String>,
    enrichment_snapshot_utc: Option<String>,
    trace_evidence: Vec<TraceEvidence>,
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
    let mut output = PathBuf::from("path-analysis.json");
    let mut locations_path = None;
    let mut output_set = false;
    while let Some(arg) = args.next() {
        if arg == "--locations" {
            if locations_path.is_some() {
                return Err("duplicate --locations".into());
            }
            locations_path = Some(PathBuf::from(
                args.next().ok_or("--locations requires a JSON file")?,
            ));
        } else if !output_set && !arg.starts_with("--") {
            output = PathBuf::from(arg);
            output_set = true;
        } else {
            return Err("usage: analyze_traceroutes <normalized.jsonl> [report.json] [--locations locations.json]".into());
        }
    }
    let locations: Option<LocationSnapshot> = locations_path
        .map(|path| -> Result<_, Box<dyn Error>> {
            let snapshot: LocationSnapshot = serde_json::from_reader(File::open(path)?)?;
            snapshot.validate()?;
            Ok(snapshot)
        })
        .transpose()?;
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
    if traces
        .iter()
        .flat_map(|trace| &trace.hops)
        .any(|hop| !(1..=255).contains(&hop.position))
    {
        return Err("hop positions must be between 1 and 255".into());
    }
    if let Some(snapshot) = &locations {
        for trace in &mut traces {
            snapshot.enrich(trace);
        }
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
    let path_changes = find_path_changes_with_locations(&traces, level, locations.as_ref());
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
        schema_version: 2,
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
        source_attribution: "RIPE Atlas https://atlas.ripe.net/",
        enrichment_source: locations.as_ref().map(|l| l.source.clone()),
        enrichment_snapshot_utc: locations.as_ref().map(|l| l.snapshot_utc.clone()),
        trace_evidence: traces
            .iter()
            .map(|trace| analyze_trace(trace, locations.as_ref()))
            .collect(),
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
