use analytics::exit_networks::{DateRange, ExitAnalyzer, ExitObservation};
use sha2::{Digest, Sha256};
use std::{
    env,
    error::Error,
    fs::{self, File},
    io::{BufRead, BufReader, BufWriter, Write},
    path::{Path, PathBuf},
};

fn main() {
    if let Err(error) = run() {
        eprintln!("exit-network analysis failed: {error}");
        std::process::exit(1);
    }
}

fn run() -> Result<(), Box<dyn Error>> {
    let mut args = env::args().skip(1);
    let input = PathBuf::from(args.next().ok_or(
        "usage: analyze_exit_networks <normalized.jsonl> <report.json> [--manifest file] [--before start:end --after start:end]"
    )?);
    let output = PathBuf::from(args.next().ok_or("missing report path")?);
    let mut manifest = None;
    let mut before = None;
    let mut after = None;
    while let Some(flag) = args.next() {
        let value = args.next().ok_or("option requires a value")?;
        match flag.as_str() {
            "--manifest" if manifest.is_none() => manifest = Some(PathBuf::from(value)),
            "--before" if before.is_none() => before = Some(DateRange::parse(&value)?),
            "--after" if after.is_none() => after = Some(DateRange::parse(&value)?),
            _ => return Err(format!("unknown or repeated option {flag}").into()),
        }
    }
    let ranges = match (before, after) {
        (Some(before), Some(after)) => Some((before, after)),
        (None, None) => None,
        _ => return Err("--before and --after must be supplied together".into()),
    };
    let manifest = manifest.or_else(|| {
        let path = input.with_extension("manifest.json");
        path.is_file().then_some(path)
    });
    let manifest = manifest
        .map(|path| -> Result<_, Box<dyn Error>> {
            Ok(serde_json::from_reader::<_, serde_json::Value>(
                File::open(path)?,
            )?)
        })
        .transpose()?;
    let mut reader = BufReader::new(File::open(&input)?);
    let mut hasher = Sha256::new();
    let mut analyzer = ExitAnalyzer::default();
    let mut line = Vec::new();
    let mut number = 0;
    loop {
        line.clear();
        if reader.read_until(b'\n', &mut line)? == 0 {
            break;
        }
        number += 1;
        hasher.update(&line);
        if line.iter().all(u8::is_ascii_whitespace) {
            continue;
        }
        let row: ExitObservation = serde_json::from_slice(&line)
            .map_err(|error| format!("invalid JSON on line {number}: {error}"))?;
        analyzer
            .add(row)
            .map_err(|error| format!("line {number}: {error}"))?;
    }
    let digest = hasher
        .finalize()
        .iter()
        .map(|b| format!("{b:02x}"))
        .collect();
    let source_file = input
        .file_name()
        .and_then(|s| s.to_str())
        .unwrap_or("unknown")
        .to_owned();
    let report = analyzer.report(source_file, digest, manifest, ranges)?;
    let parent = output
        .parent()
        .filter(|p| !p.as_os_str().is_empty())
        .unwrap_or(Path::new("."));
    fs::create_dir_all(parent)?;
    let temporary = output.with_extension(format!("{}.tmp", std::process::id()));
    let result = (|| -> Result<(), Box<dyn Error>> {
        let mut writer = BufWriter::new(File::create(&temporary)?);
        serde_json::to_writer_pretty(&mut writer, &report)?;
        writer.flush()?;
        fs::rename(&temporary, &output)?;
        Ok(())
    })();
    if result.is_err() {
        let _ = fs::remove_file(&temporary);
    }
    result?;
    println!(
        "wrote {} probe-days and {} daily comparisons to {}",
        report.probe_days.len(),
        report.daily_changes.len(),
        output.display()
    );
    Ok(())
}
