use analytics::path::{
    AtlasTrace, FingerprintLevel, HopResponse, TraceHop, compare, find_path_changes, fingerprint,
};
use analytics::{
    Config, IncidentConfig, LatencyObservation, analyze, detect_change_points,
    group_persistent_incidents, median, median_absolute_deviation,
};
use proptest::prelude::*;

fn finite_rtts(min_len: usize, max_len: usize) -> impl Strategy<Value = Vec<f64>> {
    prop::collection::vec(0.0f64..10_000.0f64, min_len..=max_len)
}

fn day_string(day_index: usize) -> String {
    // Valid calendar dates across 2026-01..2026-03 for deterministic multi-day series.
    let month = 1 + (day_index / 28);
    let day = 1 + (day_index % 28);
    format!("2026-{month:02}-{day:02}")
}

fn arb_observation(day_index: usize) -> impl Strategy<Value = LatencyObservation> {
    (
        prop::option::of(0.0f64..5_000.0f64),
        0u64..100u64,
        any::<bool>(),
    )
        .prop_map(move |(med, samples, recheck)| LatencyObservation {
            observation_date_utc: day_string(day_index),
            probe_id: "probe-1".to_owned(),
            probe_country: "DE".to_owned(),
            target: "target-1".to_owned(),
            target_country: "US".to_owned(),
            samples,
            median_rtt_ms: med,
            p90_rtt_ms: med.map(|m| m * 1.2),
            minimum_rtt_ms: med.map(|m| m * 0.8),
            average_hops: Some(10.0),
            target_recheck: recheck,
        })
}

fn arb_observations(max_days: usize) -> impl Strategy<Value = Vec<LatencyObservation>> {
    (1..=max_days).prop_flat_map(|len| (0..len).map(arb_observation).collect::<Vec<_>>())
}

fn arb_response() -> impl Strategy<Value = HopResponse> {
    (
        prop::option::of(prop_oneof![
            Just("192.0.2.1".to_owned()),
            Just("192.0.2.2".to_owned()),
            Just("198.51.100.1".to_owned()),
            Just("203.0.113.5".to_owned()),
            Just("".to_owned()),
        ]),
        prop::option::of(prop_oneof![
            Just("AS64500".to_owned()),
            Just("AS64501".to_owned()),
            Just("AS64502".to_owned()),
            Just("".to_owned()),
        ]),
        prop::option::of(0.1f64..500.0f64),
        any::<bool>(),
    )
        .prop_map(|(address, asn, rtt_ms, timeout)| HopResponse {
            address,
            asn,
            rtt_ms,
            timeout,
            late: false,
            errors: Vec::new(),
        })
}

fn arb_trace(timestamp: String, probe_id: u64) -> impl Strategy<Value = AtlasTrace> {
    prop::collection::vec(
        (
            1usize..=8usize,
            prop::collection::vec(arb_response(), 0..=3),
        ),
        0..=8,
    )
    .prop_map(move |hops| AtlasTrace {
        measurement_id: 1000,
        probe_id,
        timestamp_utc: timestamp.clone(),
        address_family: 4,
        target: Some("example.net".to_owned()),
        destination_ip: Some("192.0.2.1".to_owned()),
        protocol: Some("ICMP".to_owned()),
        hops: hops
            .into_iter()
            .map(|(position, responses)| TraceHop {
                position,
                error: None,
                responses,
            })
            .collect(),
    })
}

proptest! {
    #[test]
    fn median_is_bounded_and_permutation_invariant(values in finite_rtts(1, 64)) {
        let m = median(&values).expect("finite non-empty slice has a median");
        let min = values.iter().copied().fold(f64::INFINITY, f64::min);
        let max = values.iter().copied().fold(f64::NEG_INFINITY, f64::max);
        prop_assert!(m >= min && m <= max);

        let mut reversed = values.clone();
        reversed.reverse();
        prop_assert_eq!(median(&reversed), Some(m));
    }

    #[test]
    fn median_respects_affine_transforms(
        values in finite_rtts(1, 32),
        shift in -1000.0f64..1000.0f64,
        scale in 0.01f64..100.0f64,
    ) {
        let base = median(&values).unwrap();
        let shifted: Vec<f64> = values.iter().map(|v| v + shift).collect();
        let scaled: Vec<f64> = values.iter().map(|v| v * scale).collect();

        let shifted_median = median(&shifted).unwrap();
        let scaled_median = median(&scaled).unwrap();
        prop_assert!((shifted_median - (base + shift)).abs() < 1e-9);
        prop_assert!((scaled_median - (base * scale)).abs() < 1e-6);
    }

    #[test]
    fn median_rejects_non_finite_values(
        mut values in finite_rtts(0, 16),
        bad in prop_oneof![Just(f64::NAN), Just(f64::INFINITY), Just(f64::NEG_INFINITY)],
    ) {
        values.push(bad);
        prop_assert_eq!(median(&values), None);
        prop_assert_eq!(median_absolute_deviation(&values), None);
    }

    #[test]
    fn mad_is_non_negative_translation_invariant_and_scale_equivariant(
        values in finite_rtts(1, 32),
        shift in -500.0f64..500.0f64,
        scale in 0.01f64..50.0f64,
    ) {
        let mad = median_absolute_deviation(&values).unwrap();
        prop_assert!(mad >= 0.0 && mad.is_finite());

        let mut reversed = values.clone();
        reversed.reverse();
        prop_assert_eq!(median_absolute_deviation(&reversed), Some(mad));

        let shifted: Vec<f64> = values.iter().map(|v| v + shift).collect();
        let scaled: Vec<f64> = values.iter().map(|v| v * scale).collect();

        let shifted_mad = median_absolute_deviation(&shifted).unwrap();
        let scaled_mad = median_absolute_deviation(&scaled).unwrap();
        prop_assert!((shifted_mad - mad).abs() < 1e-7);
        prop_assert!((scaled_mad - mad * scale).abs() < 1e-5);
    }

    #[test]
    fn mad_is_zero_for_constant_slices(value in 0.0f64..10_000.0f64, len in 1usize..=32usize) {
        let slice = vec![value; len];
        prop_assert_eq!(median(&slice), Some(value));
        prop_assert_eq!(median_absolute_deviation(&slice), Some(0.0));
    }

    #[test]
    fn analyze_preserves_missing_medians_and_avoids_non_finite_scores(
        observations in arb_observations(30),
    ) {
        let cfg = Config::default();
        let (summary, anomalies) = analyze(&observations, cfg);

        prop_assert_eq!(summary.observations_read, observations.len());
        prop_assert_eq!(
            summary.observations_with_median + summary.observations_with_missing_median,
            summary.observations_read
        );
        prop_assert_eq!(summary.anomalies, anomalies.len());
        prop_assert!(summary.recovered_incidents <= summary.persistent_incidents);

        for anomaly in &anomalies {
            prop_assert!(anomaly.current_median_rtt_ms.is_finite());
            prop_assert!(anomaly.baseline_median_rtt_ms.is_finite());
            prop_assert!(anomaly.baseline_mad_ms.is_finite());
            prop_assert!(anomaly.historical_points >= cfg.minimum_baseline_points);
            if let Some(z) = anomaly.robust_z_score {
                prop_assert!(z.is_finite());
            }
            if let Some(rel) = anomaly.relative_increase {
                prop_assert!(rel.is_finite());
            }
        }

        let incidents = group_persistent_incidents(&observations, &anomalies, IncidentConfig::default());
        for incident in &incidents {
            prop_assert!(incident.baseline_median_rtt_ms.is_finite());
            prop_assert!(incident.peak_median_rtt_ms.is_finite());
            prop_assert!(incident.candidate_days >= IncidentConfig::default().minimum_candidate_days);
        }

        let cps = detect_change_points(&observations, Default::default());
        for cp in &cps {
            prop_assert!(cp.baseline_median_rtt_ms.is_finite());
            prop_assert!(cp.confirmation_median_rtt_ms.is_finite());
            prop_assert!(cp.absolute_shift_ms.is_finite());
            prop_assert!(cp.cusum_statistic_ms.is_finite());
        }
    }

    #[test]
    fn zero_baseline_never_produces_non_finite_scores(
        baseline_len in 5usize..=14usize,
        current_rtt in 0.0f64..1_000.0f64,
    ) {
        let mut observations: Vec<LatencyObservation> = (0..baseline_len)
            .map(|i| LatencyObservation {
                observation_date_utc: day_string(i),
                probe_id: "probe-zero".to_owned(),
                probe_country: "DE".to_owned(),
                target: "target-zero".to_owned(),
                target_country: "US".to_owned(),
                samples: 10,
                median_rtt_ms: Some(0.0),
                p90_rtt_ms: Some(0.0),
                minimum_rtt_ms: Some(0.0),
                average_hops: Some(5.0),
                target_recheck: false,
            })
            .collect();
        observations.push(LatencyObservation {
            observation_date_utc: day_string(baseline_len),
            probe_id: "probe-zero".to_owned(),
            probe_country: "DE".to_owned(),
            target: "target-zero".to_owned(),
            target_country: "US".to_owned(),
            samples: 10,
            median_rtt_ms: Some(current_rtt),
            p90_rtt_ms: Some(current_rtt),
            minimum_rtt_ms: Some(current_rtt),
            average_hops: Some(5.0),
            target_recheck: false,
        });

        let (_, anomalies) = analyze(&observations, Config::default());
        for anomaly in anomalies {
            prop_assert_eq!(anomaly.relative_increase, None);
            prop_assert_eq!(anomaly.robust_z_score, None);
        }
    }

    #[test]
    fn path_similarity_is_symmetric_bounded_and_reflexive(
        a in arb_trace("2026-01-01T00:00:00Z".to_owned(), 1),
        b in arb_trace("2026-01-02T00:00:00Z".to_owned(), 1),
        level in prop_oneof![Just(FingerprintLevel::Ip), Just(FingerprintLevel::Asn)],
    ) {
        let fp_a = fingerprint(&a, level);
        let fp_b = fingerprint(&b, level);

        prop_assert_eq!(fp_a.sha256.len(), 64);
        prop_assert_eq!(fp_b.sha256.len(), 64);
        if fp_a.hop_count > 0 {
            prop_assert_eq!(fp_a.canonical.split(">>").count(), fp_a.hop_count);
        }

        let self_cmp = compare(&fp_a, &fp_a);
        prop_assert_eq!(self_cmp.edit_distance, 0);
        prop_assert_eq!(self_cmp.hop_count_difference, 0);
        prop_assert!((self_cmp.edit_similarity - 1.0).abs() < 1e-12);
        prop_assert!((self_cmp.sequence_similarity - 1.0).abs() < 1e-12);
        prop_assert!((self_cmp.jaccard_similarity - 1.0).abs() < 1e-12);

        let ab = compare(&fp_a, &fp_b);
        let ba = compare(&fp_b, &fp_a);
        prop_assert_eq!(ab.edit_distance, ba.edit_distance);
        prop_assert_eq!(
            ab.longest_common_subsequence_length,
            ba.longest_common_subsequence_length
        );
        prop_assert_eq!(ab.hop_count_difference, -ba.hop_count_difference);
        prop_assert!((ab.edit_similarity - ba.edit_similarity).abs() < 1e-12);
        prop_assert!((ab.sequence_similarity - ba.sequence_similarity).abs() < 1e-12);
        prop_assert!((ab.jaccard_similarity - ba.jaccard_similarity).abs() < 1e-12);

        for sim in [ab.edit_similarity, ab.sequence_similarity, ab.jaccard_similarity] {
            prop_assert!((0.0..=1.0).contains(&sim) && sim.is_finite());
        }
    }

    #[test]
    fn fingerprint_is_invariant_to_within_hop_response_order(
        mut trace in arb_trace("2026-01-01T00:00:00Z".to_owned(), 1),
        level in prop_oneof![Just(FingerprintLevel::Ip), Just(FingerprintLevel::Asn)],
    ) {
        let first = fingerprint(&trace, level);
        for hop in &mut trace.hops {
            hop.responses.reverse();
        }
        trace.hops.reverse();
        let second = fingerprint(&trace, level);
        prop_assert_eq!(first, second);
    }

    #[test]
    fn find_path_changes_never_emits_identical_fingerprints(
        t1 in arb_trace("2026-01-01T00:00:00Z".to_owned(), 1),
        t2 in arb_trace("2026-01-02T00:00:00Z".to_owned(), 1),
        t3 in arb_trace("2026-01-02T00:00:00Z".to_owned(), 2),
        level in prop_oneof![Just(FingerprintLevel::Ip), Just(FingerprintLevel::Asn)],
    ) {
        let changes = find_path_changes(&[t1, t2, t3], level);
        for change in changes {
            prop_assert_ne!(change.before.sha256, change.after.sha256);
            prop_assert_eq!(change.probe_id, 1);
        }
    }
}
