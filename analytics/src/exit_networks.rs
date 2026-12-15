//! Exit-network intelligence from GeoCables measurement-point observations.
use serde::{Deserialize, Serialize};
use std::collections::{BTreeMap, BTreeSet};
use time::{Date, OffsetDateTime, format_description::well_known::Rfc3339};

#[derive(Debug, Clone, Deserialize)]
pub struct ExitObservation {
    pub observation_date_utc: String,
    pub probe_country: String,
    pub probe_id: String,
    pub exit_asn: String,
    pub exit_network: String,
    pub traces: u64,
    pub share_pct: f64,
}

#[derive(Debug, Clone, Copy, Serialize)]
pub struct DateRange {
    #[serde(serialize_with = "serialize_date")]
    pub start: Date,
    #[serde(serialize_with = "serialize_date")]
    pub end: Date,
}

fn serialize_date<S: serde::Serializer>(date: &Date, serializer: S) -> Result<S::Ok, S::Error> {
    serializer.serialize_str(&date.to_string())
}

impl DateRange {
    pub fn parse(value: &str) -> Result<Self, String> {
        let (start, end) = value
            .split_once(':')
            .ok_or("expected YYYY-MM-DD:YYYY-MM-DD")?;
        let start = parse_date(start)?;
        let end = parse_date(end)?;
        if start > end {
            return Err("date range ends before it starts".into());
        }
        Ok(Self { start, end })
    }

    fn contains(self, date: Date) -> bool {
        self.start <= date && date <= self.end
    }
}

fn parse_date(value: &str) -> Result<Date, String> {
    let parts: Vec<_> = value.split('-').collect();
    if parts.len() != 3 || parts[0].len() != 4 || parts[1].len() != 2 || parts[2].len() != 2 {
        return Err("expected YYYY-MM-DD".into());
    }
    let year = parts[0].parse::<i32>().map_err(|_| "invalid year")?;
    let month = parts[1].parse::<u8>().map_err(|_| "invalid month")?;
    let day = parts[2].parse::<u8>().map_err(|_| "invalid day")?;
    Date::from_calendar_date(year, month.try_into().map_err(|_| "invalid month")?, day)
        .map_err(|_| "invalid date".into())
}

/// None is the explicit unclassified category.
type Counts = BTreeMap<Option<u32>, NetworkCount>;

#[derive(Debug, Clone, Default)]
struct NetworkCount {
    traces: u64,
    names: BTreeSet<String>,
}

#[derive(Debug, Clone, Serialize)]
pub struct RankedNetwork {
    pub asn: Option<u32>,
    pub names: Vec<String>,
    pub traces: u64,
    pub observed_share: f64,
}

#[derive(Debug, Clone, Serialize)]
pub struct Composition {
    pub observed_traces: u64,
    pub networks: Vec<RankedNetwork>,
    pub shannon_entropy_bits: f64,
    pub hhi: f64,
}

#[derive(Debug, Clone, Serialize)]
pub struct ProbeDay {
    pub date: String,
    pub country: String,
    pub probe_id: String,
    pub reported_share_pct_sum: f64,
    pub reported_share_status: &'static str,
    pub composition: Composition,
}

#[derive(Debug, Clone, Serialize)]
pub struct CountryDay {
    pub date: String,
    pub country: String,
    pub observed_probes: usize,
    pub composition: Composition,
}

#[derive(Debug, Clone, Serialize)]
pub struct NetworkChange {
    pub asn: Option<u32>,
    pub before_share: f64,
    pub after_share: f64,
    pub change: &'static str,
}

#[derive(Debug, Clone, Serialize)]
pub struct DistributionChange {
    pub jensen_shannon_bits: f64,
    pub networks: Vec<NetworkChange>,
}

#[derive(Debug, Clone, Serialize)]
pub struct DailyChange {
    pub country: String,
    pub probe_id: String,
    pub before_date: String,
    pub after_date: String,
    pub consecutive_days: bool,
    pub comparison: DistributionChange,
}

#[derive(Debug, Clone, Serialize)]
pub struct RangeChange {
    pub country: String,
    pub probe_id: String,
    pub before_observed_days: usize,
    pub after_observed_days: usize,
    pub comparison: Option<DistributionChange>,
}

#[derive(Debug, Serialize)]
pub struct CountryRangeChange {
    pub country: String,
    pub before_observed_probe_days: usize,
    pub after_observed_probe_days: usize,
    pub comparison: Option<DistributionChange>,
}

#[derive(Debug, Serialize)]
pub struct CountryDailyChange {
    pub country: String,
    pub before_date: String,
    pub after_date: String,
    pub consecutive_days: bool,
    pub before_observed_probes: usize,
    pub after_observed_probes: usize,
    pub comparison: DistributionChange,
}

#[derive(Debug, Serialize)]
pub struct RangeComparison {
    pub before: DateRange,
    pub after: DateRange,
    pub probes: Vec<RangeChange>,
    pub countries: Vec<CountryRangeChange>,
}

#[derive(Debug, Serialize)]
pub struct ExitReport {
    pub schema_version: u8,
    pub source_attribution: &'static str,
    pub source_file: String,
    pub normalized_sha256: String,
    pub source_manifest: Option<serde_json::Value>,
    pub share_basis: &'static str,
    pub probe_days: Vec<ProbeDay>,
    pub country_days: Vec<CountryDay>,
    pub daily_changes: Vec<DailyChange>,
    pub country_daily_changes: Vec<CountryDailyChange>,
    pub range_comparison: Option<RangeComparison>,
}

#[derive(Debug, Default)]
struct Group {
    counts: Counts,
    reported_pct: f64,
    rows: usize,
}

fn parse_asn(value: &str) -> Result<Option<u32>, String> {
    let value = value.trim();
    if value.is_empty()
        || value.eq_ignore_ascii_case("unknown")
        || value.eq_ignore_ascii_case("unclassified")
        || value.eq_ignore_ascii_case("AS0")
    {
        return Ok(None);
    }
    let digits = value
        .get(..2)
        .filter(|prefix| prefix.eq_ignore_ascii_case("AS"))
        .map(|_| &value[2..])
        .ok_or("invalid ASN")?;
    let asn = digits.parse::<u32>().map_err(|_| "invalid ASN")?;
    Ok((asn != 0).then_some(asn))
}

fn add_count(counts: &mut Counts, asn: Option<u32>, item: &NetworkCount) -> Result<(), String> {
    let entry = counts.entry(asn).or_default();
    entry.traces = entry
        .traces
        .checked_add(item.traces)
        .ok_or("trace count overflow")?;
    entry.names.extend(item.names.iter().cloned());
    Ok(())
}

fn merge_counts(target: &mut Counts, source: &Counts) -> Result<(), String> {
    for (asn, count) in source {
        add_count(target, *asn, count)?;
    }
    Ok(())
}

fn composition(counts: &Counts) -> Result<Composition, String> {
    let total = counts
        .values()
        .try_fold(0u64, |sum, n| sum.checked_add(n.traces))
        .ok_or("trace count overflow")?;
    if total == 0 {
        return Err("empty distribution".into());
    }
    let mut networks: Vec<_> = counts
        .iter()
        .map(|(asn, count)| RankedNetwork {
            asn: *asn,
            names: count.names.iter().cloned().collect(),
            traces: count.traces,
            observed_share: count.traces as f64 / total as f64,
        })
        .collect();
    if !counts.contains_key(&None) {
        networks.push(RankedNetwork {
            asn: None,
            names: vec![],
            traces: 0,
            observed_share: 0.0,
        });
    }
    networks.sort_by(|a, b| b.traces.cmp(&a.traces).then(a.asn.cmp(&b.asn)));
    let entropy = networks
        .iter()
        .filter(|n| n.observed_share > 0.0)
        .map(|n| -n.observed_share * n.observed_share.log2())
        .sum();
    let hhi = networks.iter().map(|n| n.observed_share.powi(2)).sum();
    Ok(Composition {
        observed_traces: total,
        networks,
        shannon_entropy_bits: entropy,
        hhi,
    })
}

fn compare_counts(before: &Counts, after: &Counts) -> Result<DistributionChange, String> {
    let left = composition(before)?;
    let right = composition(after)?;
    let shares = |c: Composition| -> BTreeMap<_, _> {
        c.networks
            .into_iter()
            .map(|n| (n.asn, n.observed_share))
            .collect()
    };
    let left = shares(left);
    let right = shares(right);
    let keys: BTreeSet<_> = left.keys().chain(right.keys()).copied().collect();
    let mut divergence = 0.0;
    let mut networks = Vec::new();
    for asn in keys {
        let p = left.get(&asn).copied().unwrap_or(0.0);
        let q = right.get(&asn).copied().unwrap_or(0.0);
        let m = (p + q) / 2.0;
        if p > 0.0 {
            divergence += 0.5 * p * (p / m).log2();
        }
        if q > 0.0 {
            divergence += 0.5 * q * (q / m).log2();
        }
        let change = if asn.is_none() {
            "unclassified"
        } else if p == 0.0 && q > 0.0 {
            "emerging"
        } else if p > 0.0 && q == 0.0 {
            "disappearing"
        } else if p == q {
            "stable"
        } else {
            "changed"
        };
        networks.push(NetworkChange {
            asn,
            before_share: p,
            after_share: q,
            change,
        });
    }
    Ok(DistributionChange {
        jensen_shannon_bits: divergence.clamp(0.0, 1.0),
        networks,
    })
}

#[derive(Debug, Default)]
pub struct ExitAnalyzer {
    groups: BTreeMap<(Date, String, String), Group>,
}

impl ExitAnalyzer {
    pub fn add(&mut self, row: ExitObservation) -> Result<(), String> {
        let timestamp = OffsetDateTime::parse(&row.observation_date_utc, &Rfc3339)
            .map_err(|_| "invalid observation timestamp")?;
        if timestamp.offset() != time::UtcOffset::UTC || timestamp.time() != time::Time::MIDNIGHT {
            return Err("expected UTC daily observation".into());
        }
        if row.probe_id.trim().is_empty()
            || row.probe_country.len() != 2
            || !row.probe_country.bytes().all(|c| c.is_ascii_uppercase())
            || row.exit_network.trim().is_empty()
            || row.traces == 0
            || !row.share_pct.is_finite()
            || !(0.0..=100.0).contains(&row.share_pct)
        {
            return Err("invalid exit observation".into());
        }
        let asn = parse_asn(&row.exit_asn)?;
        let key = (timestamp.date(), row.probe_country, row.probe_id);
        let group = self.groups.entry(key).or_default();
        if group.counts.contains_key(&asn) {
            return Err("duplicate date, country, probe and ASN".into());
        }
        group.counts.insert(
            asn,
            NetworkCount {
                traces: row.traces,
                names: [row.exit_network].into_iter().collect(),
            },
        );
        group.reported_pct += row.share_pct;
        group.rows += 1;
        Ok(())
    }

    pub fn report(
        self,
        source_file: String,
        normalized_sha256: String,
        source_manifest: Option<serde_json::Value>,
        ranges: Option<(DateRange, DateRange)>,
    ) -> Result<ExitReport, String> {
        if self.groups.is_empty() {
            return Err("no exit observations".into());
        }
        if let Some((before, after)) = ranges {
            if before.end >= after.start {
                return Err("comparison ranges must be ordered and nonoverlapping".into());
            }
        }
        let mut probe_days = Vec::new();
        let mut country_groups: BTreeMap<(Date, String), (Counts, usize)> = BTreeMap::new();
        let mut previous: BTreeMap<(String, String), (Date, &Counts)> = BTreeMap::new();
        let mut daily_changes = Vec::new();
        let mut range_groups: BTreeMap<(String, String), (Counts, usize, Counts, usize)> =
            BTreeMap::new();
        let mut country_ranges: BTreeMap<String, (Counts, usize, Counts, usize)> = BTreeMap::new();
        for ((date, country, probe), group) in &self.groups {
            // Published percentages are rounded to two decimals in the source.
            let tolerance = group.rows as f64 * 0.005 + 1e-8;
            let status = if (group.reported_pct - 100.0).abs() <= tolerance {
                "consistent_with_rounding"
            } else if group.reported_pct < 100.0 {
                "below_100"
            } else {
                "above_100"
            };
            probe_days.push(ProbeDay {
                date: date.to_string(),
                country: country.clone(),
                probe_id: probe.clone(),
                reported_share_pct_sum: group.reported_pct,
                reported_share_status: status,
                composition: composition(&group.counts)?,
            });
            let country_group = country_groups.entry((*date, country.clone())).or_default();
            merge_counts(&mut country_group.0, &group.counts)?;
            country_group.1 += 1;
            let key = (country.clone(), probe.clone());
            if let Some((prior_date, prior)) = previous.insert(key.clone(), (*date, &group.counts))
            {
                daily_changes.push(DailyChange {
                    country: country.clone(),
                    probe_id: probe.clone(),
                    before_date: prior_date.to_string(),
                    after_date: date.to_string(),
                    consecutive_days: (*date - prior_date).whole_days() == 1,
                    comparison: compare_counts(prior, &group.counts)?,
                });
            }
            if let Some((before, after)) = ranges {
                let entry = range_groups.entry(key).or_default();
                let country_entry = country_ranges.entry(country.clone()).or_default();
                if before.contains(*date) {
                    merge_counts(&mut entry.0, &group.counts)?;
                    entry.1 += 1;
                    merge_counts(&mut country_entry.0, &group.counts)?;
                    country_entry.1 += 1;
                }
                if after.contains(*date) {
                    merge_counts(&mut entry.2, &group.counts)?;
                    entry.3 += 1;
                    merge_counts(&mut country_entry.2, &group.counts)?;
                    country_entry.3 += 1;
                }
            }
        }
        let mut country_daily_changes = Vec::new();
        let mut previous_country: BTreeMap<&str, (Date, &Counts, usize)> = BTreeMap::new();
        for ((date, country), (counts, probes)) in &country_groups {
            if let Some((prior_date, prior_counts, prior_probes)) =
                previous_country.insert(country, (*date, counts, *probes))
            {
                country_daily_changes.push(CountryDailyChange {
                    country: country.clone(),
                    before_date: prior_date.to_string(),
                    after_date: date.to_string(),
                    consecutive_days: (*date - prior_date).whole_days() == 1,
                    before_observed_probes: prior_probes,
                    after_observed_probes: *probes,
                    comparison: compare_counts(prior_counts, counts)?,
                });
            }
        }
        let country_days = country_groups
            .into_iter()
            .map(|((date, country), (counts, observed_probes))| {
                Ok(CountryDay {
                    date: date.to_string(),
                    country,
                    observed_probes,
                    composition: composition(&counts)?,
                })
            })
            .collect::<Result<Vec<_>, String>>()?;
        let range_comparison = if let Some((before, after)) = ranges {
            let mut probes = Vec::new();
            for ((country, probe_id), (left, n, right, m)) in range_groups {
                if n == 0 && m == 0 {
                    continue;
                }
                let comparison = if n > 0 && m > 0 {
                    Some(compare_counts(&left, &right)?)
                } else {
                    None
                };
                probes.push(RangeChange {
                    country,
                    probe_id,
                    before_observed_days: n,
                    after_observed_days: m,
                    comparison,
                });
            }
            let mut countries = Vec::new();
            for (country, (left, n, right, m)) in country_ranges {
                if n == 0 && m == 0 {
                    continue;
                }
                let comparison = if n > 0 && m > 0 {
                    Some(compare_counts(&left, &right)?)
                } else {
                    None
                };
                countries.push(CountryRangeChange {
                    country,
                    before_observed_probe_days: n,
                    after_observed_probe_days: m,
                    comparison,
                });
            }
            Some(RangeComparison {
                before,
                after,
                probes,
                countries,
            })
        } else {
            None
        };
        Ok(ExitReport {
            schema_version: 1,
            source_attribution: "GeoCables https://geocables.com/dataset (CC BY 4.0)",
            source_file,
            normalized_sha256,
            source_manifest,
            share_basis: "Observed trace counts per measurement point; country totals pool observed probes. Shares describe observed traces only.",
            probe_days,
            country_days,
            daily_changes,
            country_daily_changes,
            range_comparison,
        })
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn row(day: &str, probe: &str, asn: &str, traces: u64, share: f64) -> ExitObservation {
        ExitObservation {
            observation_date_utc: format!("{day}T00:00:00Z"),
            probe_country: "KZ".into(),
            probe_id: probe.into(),
            exit_asn: asn.into(),
            exit_network: asn.into(),
            traces,
            share_pct: share,
        }
    }

    #[test]
    fn metrics_use_observed_counts_and_keep_unknown() {
        let mut analyzer = ExitAnalyzer::default();
        analyzer
            .add(row("2026-01-01", "p", "AS1", 50, 40.0))
            .unwrap();
        analyzer
            .add(row("2026-01-01", "p", "unknown", 50, 40.0))
            .unwrap();
        let report = analyzer
            .report("fixture".into(), "hash".into(), None, None)
            .unwrap();
        let day = &report.probe_days[0];
        assert_eq!(day.reported_share_status, "below_100");
        assert_eq!(day.composition.observed_traces, 100);
        assert!((day.composition.shannon_entropy_bits - 1.0).abs() < 1e-9);
        assert!((day.composition.hhi - 0.5).abs() < 1e-9);
        assert!(
            day.composition
                .networks
                .iter()
                .any(|n| n.asn.is_none() && n.traces == 50)
        );
    }

    #[test]
    fn changes_and_ranges_expose_missing_days_and_probe_coverage() {
        let mut analyzer = ExitAnalyzer::default();
        for observation in [
            row("2026-01-01", "p", "AS1", 10, 100.0),
            row("2026-01-03", "p", "AS2", 20, 100.0),
            row("2026-01-03", "q", "AS2", 5, 100.0),
        ] {
            analyzer.add(observation).unwrap();
        }
        let ranges = (
            DateRange::parse("2026-01-01:2026-01-02").unwrap(),
            DateRange::parse("2026-01-03:2026-01-04").unwrap(),
        );
        let report = analyzer
            .report("fixture".into(), "hash".into(), None, Some(ranges))
            .unwrap();
        let change = &report.daily_changes[0];
        assert!(!change.consecutive_days);
        assert!((change.comparison.jensen_shannon_bits - 1.0).abs() < 1e-9);
        assert!(
            change
                .comparison
                .networks
                .iter()
                .any(|n| n.change == "emerging" && n.asn == Some(2))
        );
        assert!(
            change
                .comparison
                .networks
                .iter()
                .any(|n| n.change == "disappearing" && n.asn == Some(1))
        );
        assert_eq!(report.country_daily_changes[0].before_observed_probes, 1);
        assert_eq!(report.country_daily_changes[0].after_observed_probes, 2);
        let comparison = report.range_comparison.unwrap();
        assert_eq!(comparison.countries[0].after_observed_probe_days, 2);
        assert!(
            comparison
                .probes
                .iter()
                .find(|p| p.probe_id == "q")
                .unwrap()
                .comparison
                .is_none()
        );
    }

    #[test]
    fn rejects_duplicates_invalid_values_and_overlapping_ranges() {
        let mut analyzer = ExitAnalyzer::default();
        analyzer
            .add(row("2026-01-01", "p", "AS1", 1, 100.0))
            .unwrap();
        assert!(
            analyzer
                .add(row("2026-01-01", "p", "AS1", 1, 100.0))
                .is_err()
        );
        assert!(
            analyzer
                .add(row("2026-01-01", "p", "bad", 1, 100.0))
                .is_err()
        );
        assert!(
            analyzer
                .add(row("2026-01-01", "p", "AS2", 1, f64::NAN))
                .is_err()
        );
        assert!(DateRange::parse("2026-02-30:2026-03-01").is_err());
        let range = DateRange::parse("2026-01-01:2026-01-02").unwrap();
        assert!(
            analyzer
                .report("fixture".into(), "hash".into(), None, Some((range, range)))
                .is_err()
        );
    }

    #[test]
    fn pooled_country_counts_weight_by_traces() {
        let mut analyzer = ExitAnalyzer::default();
        analyzer
            .add(row("2026-01-01", "p", "AS1", 90, 100.0))
            .unwrap();
        analyzer
            .add(row("2026-01-01", "q", "AS2", 10, 100.0))
            .unwrap();
        let report = analyzer
            .report("fixture".into(), "hash".into(), None, None)
            .unwrap();
        let composition = &report.country_days[0].composition;
        assert_eq!(composition.networks[0].asn, Some(1));
        assert!((composition.networks[0].observed_share - 0.9).abs() < 1e-9);
        assert!((composition.hhi - 0.82).abs() < 1e-9);
    }
}
