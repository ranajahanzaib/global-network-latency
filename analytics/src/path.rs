//! RIPE Atlas traceroute fingerprints and evidence-backed route comparisons.
use serde::{Deserialize, Serialize};
use sha2::{Digest, Sha256};
use std::{
    cmp::Ordering,
    collections::{BTreeMap, BTreeSet},
};
use time::{OffsetDateTime, format_description::well_known::Rfc3339};

#[derive(Debug, Clone, Deserialize)]
pub struct AtlasTrace {
    pub measurement_id: u64,
    pub probe_id: u64,
    pub timestamp_utc: String,
    pub address_family: u8,
    pub target: Option<String>,
    pub destination_ip: Option<String>,
    pub protocol: Option<String>,
    #[serde(default)]
    pub hops: Vec<TraceHop>,
}

#[derive(Debug, Clone, Deserialize)]
pub struct TraceHop {
    pub position: usize,
    pub error: Option<String>,
    #[serde(default)]
    pub responses: Vec<HopResponse>,
}

#[derive(Debug, Clone, Deserialize)]
pub struct HopResponse {
    pub address: Option<String>,
    pub asn: Option<String>,
    pub rtt_ms: Option<f64>,
    #[serde(default)]
    pub timeout: bool,
    #[serde(default)]
    pub late: bool,
    #[serde(default)]
    pub errors: Vec<String>,
}

#[derive(Debug, Clone, Copy, Deserialize, Serialize, PartialEq, Eq)]
#[serde(rename_all = "snake_case")]
pub enum FingerprintLevel {
    Ip,
    Asn,
}

#[derive(Debug, Clone, Serialize, PartialEq, Eq)]
pub struct PathFingerprint {
    pub level: FingerprintLevel,
    pub sha256: String,
    pub canonical: String,
    pub hop_count: usize,
}

#[derive(Debug, Clone, Serialize)]
pub struct PathSimilarity {
    pub edit_distance: usize,
    pub edit_similarity: f64,
    pub longest_common_subsequence_length: usize,
    pub sequence_similarity: f64,
    pub jaccard_similarity: f64,
    pub hop_count_difference: isize,
}

#[derive(Debug, Clone, Serialize)]
pub struct PathChangeCandidate {
    pub path_id: String,
    pub measurement_id: u64,
    pub probe_id: u64,
    pub destination: String,
    pub address_family: u8,
    pub protocol: Option<String>,
    pub before_timestamp_utc: String,
    pub after_timestamp_utc: String,
    pub before: PathFingerprint,
    pub after: PathFingerprint,
    pub similarity: PathSimilarity,
    pub asn_transition_comparison: crate::path_evidence::TransitionComparison,
    pub signature_comparisons: crate::path_evidence::SignatureComparisons,
    pub classification: &'static str,
}

pub fn fingerprint(trace: &AtlasTrace, level: FingerprintLevel) -> PathFingerprint {
    let maximum = trace.hops.iter().map(|hop| hop.position).max().unwrap_or(0);
    let mut tokens = Vec::with_capacity(maximum);
    for position in 1..=maximum {
        let mut values = BTreeSet::new();
        for hop in trace.hops.iter().filter(|hop| hop.position == position) {
            for response in &hop.responses {
                let value = match level {
                    FingerprintLevel::Ip => response.address.as_deref(),
                    FingerprintLevel::Asn => response.asn.as_deref(),
                }
                .map(str::trim)
                .filter(|value| !value.is_empty());
                if let Some(value) = value {
                    values.insert(value.to_owned());
                }
            }
        }
        if values.is_empty() {
            tokens.push("?".to_owned());
        } else {
            tokens.push(format!(
                "[{}]",
                values.into_iter().collect::<Vec<_>>().join("|")
            ));
        }
    }
    let canonical = tokens.join(">>");
    let digest = Sha256::digest(canonical.as_bytes());
    let sha256 = digest.iter().map(|byte| format!("{byte:02x}")).collect();
    PathFingerprint {
        level,
        sha256,
        canonical,
        hop_count: maximum,
    }
}

pub fn compare(before: &PathFingerprint, after: &PathFingerprint) -> PathSimilarity {
    let mut result = compare_canonical(&before.canonical, &after.canonical);
    result.hop_count_difference = after.hop_count as isize - before.hop_count as isize;
    result
}

pub fn compare_canonical(before: &str, after: &str) -> PathSimilarity {
    let left = tokens(before);
    let right = tokens(after);
    let longest = left.len().max(right.len());
    let distance = edit_distance(&left, &right);
    let lcs = lcs_length(&left, &right);
    let left_set: BTreeSet<_> = left.iter().filter(|token| !token.ends_with('?')).collect();
    let right_set: BTreeSet<_> = right.iter().filter(|token| !token.ends_with('?')).collect();
    let union = left_set.union(&right_set).count();
    let intersection = left_set.intersection(&right_set).count();
    PathSimilarity {
        edit_distance: distance,
        edit_similarity: if longest == 0 {
            1.0
        } else {
            1.0 - distance as f64 / longest as f64
        },
        longest_common_subsequence_length: lcs,
        sequence_similarity: if longest == 0 {
            1.0
        } else {
            lcs as f64 / longest as f64
        },
        jaccard_similarity: if union == 0 {
            1.0
        } else {
            intersection as f64 / union as f64
        },
        hop_count_difference: right.len() as isize - left.len() as isize,
    }
}

pub fn find_path_changes(
    traces: &[AtlasTrace],
    level: FingerprintLevel,
) -> Vec<PathChangeCandidate> {
    find_path_changes_with_locations(traces, level, None)
}

pub fn find_path_changes_with_locations(
    traces: &[AtlasTrace],
    level: FingerprintLevel,
    locations: Option<&crate::path_evidence::LocationSnapshot>,
) -> Vec<PathChangeCandidate> {
    let mut grouped: BTreeMap<String, Vec<&AtlasTrace>> = BTreeMap::new();
    for trace in traces {
        grouped.entry(path_id(trace)).or_default().push(trace);
    }
    let mut changes = Vec::new();
    for (id, mut series) in grouped {
        series.sort_by(|a, b| compare_timestamps(&a.timestamp_utc, &b.timestamp_utc));
        for pair in series.windows(2) {
            let before = fingerprint(pair[0], level);
            let after = fingerprint(pair[1], level);
            if before.sha256 == after.sha256 {
                continue;
            }
            changes.push(PathChangeCandidate {
                path_id: id.clone(),
                measurement_id: pair[1].measurement_id,
                probe_id: pair[1].probe_id,
                destination: pair[1]
                    .destination_ip
                    .clone()
                    .or_else(|| pair[1].target.clone())
                    .unwrap_or_default(),
                address_family: pair[1].address_family,
                protocol: pair[1].protocol.clone(),
                before_timestamp_utc: pair[0].timestamp_utc.clone(),
                after_timestamp_utc: pair[1].timestamp_utc.clone(),
                similarity: compare(&before, &after),
                asn_transition_comparison: crate::path_evidence::compare_transitions(
                    pair[0], pair[1],
                ),
                signature_comparisons: crate::path_evidence::compare_signatures(
                    pair[0], pair[1], locations,
                ),
                before,
                after,
                classification: "route_change_candidate",
            });
        }
    }
    changes
}

fn compare_timestamps(left: &str, right: &str) -> Ordering {
    match (
        OffsetDateTime::parse(left, &Rfc3339),
        OffsetDateTime::parse(right, &Rfc3339),
    ) {
        (Ok(left), Ok(right)) => left.cmp(&right),
        _ => left.cmp(right),
    }
}

pub fn path_id(trace: &AtlasTrace) -> String {
    format!(
        "ripe-atlas|{}|{}|{}|{}|{}|{}",
        trace.measurement_id,
        trace.probe_id,
        trace.address_family,
        trace.protocol.as_deref().unwrap_or("unknown"),
        trace.destination_ip.as_deref().unwrap_or("unknown"),
        trace.target.as_deref().unwrap_or("unknown"),
    )
}

fn tokens(value: &str) -> Vec<String> {
    if value.is_empty() {
        Vec::new()
    } else {
        value.split(">>").map(str::to_owned).collect()
    }
}

fn edit_distance(left: &[String], right: &[String]) -> usize {
    let mut previous: Vec<usize> = (0..=right.len()).collect();
    for (i, left_token) in left.iter().enumerate() {
        let mut current = Vec::with_capacity(right.len() + 1);
        current.push(i + 1);
        for (j, right_token) in right.iter().enumerate() {
            current.push(if left_token == right_token {
                previous[j]
            } else {
                1 + previous[j].min(previous[j + 1]).min(current[j])
            });
        }
        previous = current;
    }
    previous[right.len()]
}

fn lcs_length(left: &[String], right: &[String]) -> usize {
    let mut previous = vec![0; right.len() + 1];
    for left_token in left {
        let mut current = vec![0; right.len() + 1];
        for (j, right_token) in right.iter().enumerate() {
            current[j + 1] = if left_token == right_token {
                previous[j] + 1
            } else {
                current[j].max(previous[j + 1])
            };
        }
        previous = current;
    }
    previous[right.len()]
}

#[cfg(test)]
mod tests {
    use super::*;

    fn trace(timestamp: &str, second_hop: &str) -> AtlasTrace {
        AtlasTrace {
            measurement_id: 100,
            probe_id: 200,
            timestamp_utc: timestamp.to_owned(),
            address_family: 4,
            target: Some("example.net".to_owned()),
            destination_ip: Some("192.0.2.1".to_owned()),
            protocol: Some("ICMP".to_owned()),
            hops: vec![
                TraceHop {
                    position: 1,
                    error: None,
                    responses: vec![HopResponse {
                        address: Some("192.0.2.254".to_owned()),
                        asn: Some("AS64500".to_owned()),
                        rtt_ms: Some(1.0),
                        timeout: false,
                        late: false,
                        errors: Vec::new(),
                    }],
                },
                TraceHop {
                    position: 2,
                    error: None,
                    responses: vec![HopResponse {
                        address: Some(second_hop.to_owned()),
                        asn: None,
                        rtt_ms: Some(2.0),
                        timeout: false,
                        late: false,
                        errors: Vec::new(),
                    }],
                },
                TraceHop {
                    position: 3,
                    error: None,
                    responses: vec![HopResponse {
                        address: Some("192.0.2.1".to_owned()),
                        asn: Some("AS64501".to_owned()),
                        rtt_ms: Some(3.0),
                        timeout: false,
                        late: false,
                        errors: Vec::new(),
                    }],
                },
            ],
        }
    }

    #[test]
    fn fingerprint_sorts_multiple_replies_and_preserves_unknown_positions() {
        let mut a = trace("2026-01-01T00:00:00Z", "198.51.100.2");
        a.hops[0].responses.push(HopResponse {
            address: Some("198.51.100.1".to_owned()),
            asn: None,
            rtt_ms: Some(1.2),
            timeout: false,
            late: false,
            errors: Vec::new(),
        });
        a.hops[1].responses.clear();
        a.hops[1].responses.push(HopResponse {
            address: None,
            asn: None,
            rtt_ms: None,
            timeout: true,
            late: false,
            errors: Vec::new(),
        });
        let fingerprint = fingerprint(&a, FingerprintLevel::Ip);
        assert_eq!(
            fingerprint.canonical,
            "[192.0.2.254|198.51.100.1]>>?>>[192.0.2.1]"
        );
        assert_eq!(fingerprint.sha256.len(), 64);
    }

    #[test]
    fn path_comparison_reports_sequence_and_hop_differences() {
        let before = fingerprint(
            &trace("2026-01-01T00:00:00Z", "192.0.2.10"),
            FingerprintLevel::Ip,
        );
        let after = fingerprint(
            &trace("2026-01-02T00:00:00Z", "192.0.2.20"),
            FingerprintLevel::Ip,
        );
        let comparison = compare(&before, &after);
        assert_eq!(comparison.edit_distance, 1);
        assert!((comparison.edit_similarity - 2.0 / 3.0).abs() < 1e-9);
        assert_eq!(comparison.hop_count_difference, 0);
    }

    #[test]
    fn only_same_measurement_paths_are_compared_for_transitions() {
        let mut a = trace("2026-01-01T00:00:00Z", "192.0.2.10");
        let mut b = trace("2026-01-02T00:00:00Z", "192.0.2.20");
        b.hops[0].responses.reverse();
        let mut other = trace("2026-01-02T00:00:00Z", "192.0.2.20");
        other.probe_id = 201;
        a.timestamp_utc = "2026-01-01T00:00:00Z".to_owned();
        let changes = find_path_changes(&[a, b, other], FingerprintLevel::Ip);
        assert_eq!(changes.len(), 1);
        assert_eq!(changes[0].classification, "route_change_candidate");
    }

    #[test]
    fn timestamp_order_respects_fractional_seconds() {
        assert_eq!(
            compare_timestamps("2026-01-01T00:00:00Z", "2026-01-01T00:00:00.500Z"),
            Ordering::Less
        );
        assert_eq!(
            compare_timestamps("2026-01-01T00:00:01+00:00", "2026-01-01T00:00:00Z"),
            Ordering::Greater
        );
    }
}
