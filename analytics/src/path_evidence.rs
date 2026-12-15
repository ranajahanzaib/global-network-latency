//! Canonical path evidence and conservative geographic estimates.
use crate::path::AtlasTrace;
use serde::{Deserialize, Serialize};
use sha2::{Digest, Sha256};
use std::collections::{BTreeMap, BTreeSet};

#[derive(Debug, Clone, Copy, Deserialize)]
pub struct Coordinates {
    pub latitude: f64,
    pub longitude: f64,
}

impl Coordinates {
    fn valid(self) -> bool {
        self.latitude.is_finite()
            && self.longitude.is_finite()
            && (-90.0..=90.0).contains(&self.latitude)
            && (-180.0..=180.0).contains(&self.longitude)
    }

    fn token(self) -> String {
        format!("{:.6},{:.6}", self.latitude + 0.0, self.longitude + 0.0)
    }
}

/// Explicit, externally supplied locations. No location is derived from an ID.
#[derive(Debug, Deserialize)]
pub struct LocationSnapshot {
    pub source: String,
    pub snapshot_utc: String,
    #[serde(default)]
    pub addresses: BTreeMap<String, Coordinates>,
    #[serde(default)]
    pub probes: BTreeMap<u64, Coordinates>,
    #[serde(default)]
    pub asns: BTreeMap<String, u32>,
}

impl LocationSnapshot {
    /// Add explicit address-to-ASN evidence where the trace has no ASN.
    pub fn enrich(&self, trace: &mut AtlasTrace) {
        for response in trace.hops.iter_mut().flat_map(|hop| &mut hop.responses) {
            if response.asn.is_none() {
                response.asn = response
                    .address
                    .as_ref()
                    .and_then(|address| self.asns.get(address))
                    .map(|asn| format!("AS{asn}"));
            }
        }
    }

    pub fn validate(&self) -> Result<(), String> {
        use time::{OffsetDateTime, format_description::well_known::Rfc3339};
        if self.source.trim().is_empty()
            || OffsetDateTime::parse(&self.snapshot_utc, &Rfc3339).is_err()
            || self.asns.values().any(|asn| *asn == 0)
            || self
                .addresses
                .values()
                .chain(self.probes.values())
                .any(|c| !c.valid())
        {
            return Err(
                "enrichment requires a source, RFC3339 timestamp, valid coordinates and nonzero ASNs".into(),
            );
        }
        Ok(())
    }
}

#[derive(Debug, Serialize)]
pub struct Signature {
    pub canonical: String,
    pub sha256: String,
}

impl Signature {
    fn new(tokens: Vec<String>) -> Self {
        let canonical = tokens.join(">>");
        let sha256 = Sha256::digest(canonical.as_bytes())
            .iter()
            .map(|b| format!("{b:02x}"))
            .collect();
        Self { canonical, sha256 }
    }
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize)]
pub struct AsnTransition {
    pub from: u32,
    pub to: u32,
}

#[derive(Debug, Serialize)]
pub struct LoopCandidate {
    pub asn: u32,
    pub first_position: usize,
    pub repeated_position: usize,
}

#[derive(Debug, Serialize)]
pub struct DetourEstimate {
    pub total_hops: usize,
    pub geolocated_hops: usize,
    pub direct_km: Option<f64>,
    pub estimated_path_km: Option<f64>,
    pub stretch_ratio: Option<f64>,
}

#[derive(Debug, Serialize)]
pub struct TraceEvidence {
    pub path_id: String,
    pub timestamp_utc: String,
    pub asn_signature: Signature,
    pub hop_position_signature: Signature,
    pub geographic_signature: Signature,
    pub asn_transitions: Vec<AsnTransition>,
    pub loop_candidates: Vec<LoopCandidate>,
    pub detour: DetourEstimate,
}

fn parse_asn(value: &str) -> Option<u32> {
    let value = value.trim();
    let digits = if value.get(..2).is_some_and(|s| s.eq_ignore_ascii_case("AS")) {
        &value[2..]
    } else {
        value
    };
    digits.parse::<u32>().ok().filter(|n| *n > 0)
}

fn grouped(trace: &AtlasTrace) -> BTreeMap<usize, Vec<&crate::path::HopResponse>> {
    let mut hops = BTreeMap::new();
    for hop in &trace.hops {
        if (1..=255).contains(&hop.position) {
            hops.entry(hop.position)
                .or_insert_with(Vec::new)
                .extend(&hop.responses);
        }
    }
    hops
}

fn token(values: BTreeSet<String>) -> String {
    if values.is_empty() {
        "?".into()
    } else {
        format!("[{}]", values.into_iter().collect::<Vec<_>>().join("|"))
    }
}

fn distance(a: Coordinates, b: Coordinates) -> f64 {
    let dlat = (b.latitude - a.latitude).to_radians();
    let dlon = (b.longitude - a.longitude).to_radians();
    let h = (dlat / 2.0).sin().powi(2)
        + a.latitude.to_radians().cos()
            * b.latitude.to_radians().cos()
            * (dlon / 2.0).sin().powi(2);
    2.0 * 6371.0088 * h.clamp(0.0, 1.0).sqrt().asin()
}

pub fn analyze_trace(trace: &AtlasTrace, locations: Option<&LocationSnapshot>) -> TraceEvidence {
    let hops = grouped(trace);
    let maximum = hops.keys().next_back().copied().unwrap_or(0);
    let mut asn_tokens = Vec::new();
    let mut position_tokens = Vec::new();
    let mut geo_tokens = Vec::new();
    let mut transitions = BTreeSet::new();
    let mut loops = Vec::new();
    let mut seen = BTreeMap::new();
    let mut previous = None;
    let mut located = Vec::new();

    for position in 1..=maximum {
        let responses = hops.get(&position).map(Vec::as_slice).unwrap_or(&[]);
        let asns: BTreeSet<_> = responses
            .iter()
            .filter_map(|r| r.asn.as_deref().and_then(parse_asn))
            .collect();
        asn_tokens.push(token(asns.iter().map(|n| format!("AS{n}")).collect()));
        let ips = responses
            .iter()
            .filter_map(|r| r.address.as_deref())
            .map(str::trim)
            .filter(|s| !s.is_empty())
            .map(str::to_owned)
            .collect();
        position_tokens.push(format!("{position}:{}", token(ips)));

        // Only unambiguous adjacent ASNs support a transition or a loop candidate.
        let current = if asns.len() == 1
            && !responses.is_empty()
            && responses
                .iter()
                .all(|r| r.asn.as_deref().and_then(parse_asn).is_some())
        {
            asns.first().copied()
        } else {
            None
        };
        if let Some(asn) = current {
            if let Some(prior) = previous {
                if prior != asn {
                    transitions.insert(AsnTransition {
                        from: prior,
                        to: asn,
                    });
                    if let Some(first_position) = seen.get(&asn) {
                        loops.push(LoopCandidate {
                            asn,
                            first_position: *first_position,
                            repeated_position: position,
                        });
                    }
                }
            }
            seen.entry(asn).or_insert(position);
        } else {
            // A gap or multipath makes continuity uncertain.
            seen.clear();
        }
        previous = current;

        let coordinates: Vec<_> = responses
            .iter()
            .filter_map(|r| {
                r.address
                    .as_ref()
                    .and_then(|ip| locations.and_then(|l| l.addresses.get(ip)))
                    .copied()
            })
            .collect();
        let values: BTreeSet<_> = coordinates.iter().map(|c| c.token()).collect();
        geo_tokens.push(token(values.clone()));
        // Multiple distinct locations or an unknown response cannot define a single path.
        if coordinates.len() == responses.len() && values.len() == 1 {
            located.push(coordinates[0]);
        }
    }
    let origin = locations
        .and_then(|l| l.probes.get(&trace.probe_id))
        .copied();
    let destination = trace
        .destination_ip
        .as_ref()
        .and_then(|ip| locations.and_then(|l| l.addresses.get(ip)))
        .copied();
    let direct = origin.zip(destination).map(|(a, b)| distance(a, b));
    let estimated = if maximum > 0 && located.len() == maximum {
        origin.zip(destination).map(|(mut last, end)| {
            let mut length = 0.0;
            for next in &located {
                length += distance(last, *next);
                last = *next;
            }
            length + distance(last, end)
        })
    } else {
        None
    };
    TraceEvidence {
        path_id: crate::path::path_id(trace),
        timestamp_utc: trace.timestamp_utc.clone(),
        asn_signature: Signature::new(asn_tokens),
        hop_position_signature: Signature::new(position_tokens),
        geographic_signature: Signature::new(geo_tokens),
        asn_transitions: transitions.into_iter().collect(),
        loop_candidates: loops,
        detour: DetourEstimate {
            total_hops: maximum,
            geolocated_hops: located.len(),
            direct_km: direct,
            estimated_path_km: estimated,
            stretch_ratio: estimated
                .zip(direct)
                .and_then(|(path, direct)| (direct > 0.0).then_some(path / direct)),
        },
    }
}

#[derive(Debug, Clone, Serialize)]
pub struct SignatureComparisons {
    pub asn: Option<crate::path::PathSimilarity>,
    pub asn_membership_jaccard: Option<f64>,
    pub hop_position: crate::path::PathSimilarity,
    pub geographic: Option<crate::path::PathSimilarity>,
}

pub fn compare_signatures(
    before: &AtlasTrace,
    after: &AtlasTrace,
    locations: Option<&LocationSnapshot>,
) -> SignatureComparisons {
    let before = analyze_trace(before, locations);
    let after = analyze_trace(after, locations);
    let compare_known = |left: &Signature, right: &Signature| {
        let known = |signature: &Signature| {
            signature
                .canonical
                .split(">>")
                .any(|token| !token.is_empty() && !token.ends_with('?'))
        };
        (known(left) && known(right))
            .then(|| crate::path::compare_canonical(&left.canonical, &right.canonical))
    };
    let members = |signature: &Signature| -> BTreeSet<String> {
        signature
            .canonical
            .split(">>")
            .filter_map(|token| token.strip_prefix('[')?.strip_suffix(']'))
            .flat_map(|token| token.split('|'))
            .map(str::to_owned)
            .collect()
    };
    let left = members(&before.asn_signature);
    let right = members(&after.asn_signature);
    let union = left.union(&right).count();
    SignatureComparisons {
        asn_membership_jaccard: (!left.is_empty() && !right.is_empty())
            .then(|| left.intersection(&right).count() as f64 / union as f64),
        asn: compare_known(&before.asn_signature, &after.asn_signature),
        hop_position: crate::path::compare_canonical(
            &before.hop_position_signature.canonical,
            &after.hop_position_signature.canonical,
        ),
        geographic: compare_known(&before.geographic_signature, &after.geographic_signature),
    }
}

#[derive(Debug, Clone, Serialize)]
pub struct TransitionComparison {
    pub added: Vec<AsnTransition>,
    pub removed: Vec<AsnTransition>,
    pub jaccard_similarity: Option<f64>,
}

pub fn compare_transitions(before: &AtlasTrace, after: &AtlasTrace) -> TransitionComparison {
    let left: BTreeSet<_> = analyze_trace(before, None)
        .asn_transitions
        .into_iter()
        .collect();
    let right: BTreeSet<_> = analyze_trace(after, None)
        .asn_transitions
        .into_iter()
        .collect();
    let union = left.union(&right).count();
    TransitionComparison {
        added: right.difference(&left).cloned().collect(),
        removed: left.difference(&right).cloned().collect(),
        jaccard_similarity: (union > 0)
            .then(|| left.intersection(&right).count() as f64 / union as f64),
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::path::{HopResponse, TraceHop};

    fn trace(asns: &[Option<&str>]) -> AtlasTrace {
        AtlasTrace {
            measurement_id: 1,
            probe_id: 2,
            timestamp_utc: "2026-01-01T00:00:00Z".into(),
            address_family: 4,
            target: None,
            destination_ip: Some("192.0.2.9".into()),
            protocol: None,
            hops: asns
                .iter()
                .enumerate()
                .map(|(i, asn)| TraceHop {
                    position: i + 1,
                    error: None,
                    responses: vec![HopResponse {
                        address: Some(format!("192.0.2.{}", i + 1)),
                        asn: asn.map(str::to_owned),
                        rtt_ms: None,
                        timeout: false,
                        late: false,
                        errors: vec![],
                    }],
                })
                .collect(),
        }
    }

    #[test]
    fn canonical_asns_and_loop_candidates_respect_gaps() {
        let evidence = analyze_trace(
            &trace(&[
                Some("as64500"),
                Some("64501"),
                Some("AS64500"),
                None,
                Some("AS64501"),
            ]),
            None,
        );
        assert_eq!(
            evidence.asn_signature.canonical,
            "[AS64500]>>[AS64501]>>[AS64500]>>?>>[AS64501]"
        );
        assert_eq!(evidence.loop_candidates.len(), 1);
        assert_eq!(evidence.loop_candidates[0].repeated_position, 3);
        assert_eq!(evidence.asn_transitions.len(), 2);
        assert!(evidence.detour.estimated_path_km.is_none());
    }

    #[test]
    fn locations_require_complete_unambiguous_hops_and_endpoints() {
        let trace = trace(&[Some("1"), Some("2")]);
        let point = |longitude| Coordinates {
            latitude: 0.0,
            longitude,
        };
        let mut locations = LocationSnapshot {
            source: "test fixture".into(),
            snapshot_utc: "2026-01-01T00:00:00Z".into(),
            probes: [(2, point(0.0))].into_iter().collect(),
            asns: BTreeMap::new(),
            addresses: [
                ("192.0.2.1".into(), point(1.0)),
                ("192.0.2.2".into(), point(2.0)),
                ("192.0.2.9".into(), point(3.0)),
            ]
            .into_iter()
            .collect(),
        };
        assert!(locations.validate().is_ok());
        let detour = analyze_trace(&trace, Some(&locations)).detour;
        assert_eq!(detour.geolocated_hops, 2);
        assert!((detour.stretch_ratio.unwrap() - 1.0).abs() < 1e-9);
        locations.addresses.remove("192.0.2.2");
        let detour = analyze_trace(&trace, Some(&locations)).detour;
        assert_eq!(detour.geolocated_hops, 1);
        assert!(detour.direct_km.is_some());
        assert!(detour.estimated_path_km.is_none());
        locations.probes.insert(2, point(181.0));
        assert!(locations.validate().is_err());
    }

    #[test]
    fn enrichment_is_explicit_and_preserves_observed_asns() {
        let mut trace = trace(&[None, Some("AS7")]);
        let locations = LocationSnapshot {
            source: "test fixture".into(),
            snapshot_utc: "2026-01-01T00:00:00Z".into(),
            addresses: BTreeMap::new(),
            probes: BTreeMap::new(),
            asns: [("192.0.2.1".into(), 6), ("192.0.2.2".into(), 8)]
                .into_iter()
                .collect(),
        };
        locations.enrich(&mut trace);
        assert_eq!(trace.hops[0].responses[0].asn.as_deref(), Some("AS6"));
        assert_eq!(trace.hops[1].responses[0].asn.as_deref(), Some("AS7"));
    }

    #[test]
    fn multipath_does_not_establish_a_loop_or_detour() {
        let mut trace = trace(&[Some("1"), Some("2"), Some("1")]);
        let mut alternate = trace.hops[1].responses[0].clone();
        alternate.asn = Some("3".into());
        alternate.address = Some("192.0.2.4".into());
        trace.hops[1].responses.push(alternate);
        let point = |longitude| Coordinates {
            latitude: 0.0,
            longitude,
        };
        let locations = LocationSnapshot {
            source: "test fixture".into(),
            snapshot_utc: "2026-01-01T00:00:00Z".into(),
            probes: [(2, point(0.0))].into_iter().collect(),
            asns: BTreeMap::new(),
            addresses: (1..=4)
                .chain([9])
                .map(|n| (format!("192.0.2.{n}"), point(n as f64)))
                .collect(),
        };
        let evidence = analyze_trace(&trace, Some(&locations));
        assert!(evidence.loop_candidates.is_empty());
        assert!(evidence.asn_transitions.is_empty());
        assert_eq!(evidence.detour.geolocated_hops, 2);
        assert!(evidence.detour.estimated_path_km.is_none());
    }

    #[test]
    fn signature_comparison_distinguishes_order_and_membership() {
        let comparison = compare_signatures(
            &trace(&[Some("1"), Some("2")]),
            &trace(&[Some("2"), Some("1")]),
            None,
        );
        assert_eq!(comparison.asn_membership_jaccard, Some(1.0));
        assert_eq!(comparison.asn.unwrap().edit_distance, 2);
        assert!(comparison.geographic.is_none());
    }

    #[test]
    fn transition_comparison_preserves_direction_and_absence() {
        let a = trace(&[Some("1"), Some("2")]);
        let b = trace(&[Some("2"), Some("1")]);
        let comparison = compare_transitions(&a, &b);
        assert_eq!(comparison.added, vec![AsnTransition { from: 2, to: 1 }]);
        assert_eq!(comparison.removed, vec![AsnTransition { from: 1, to: 2 }]);
        assert_eq!(comparison.jaccard_similarity, Some(0.0));
        assert_eq!(
            compare_transitions(&trace(&[None]), &trace(&[None])).jaccard_similarity,
            None
        );
    }
}
