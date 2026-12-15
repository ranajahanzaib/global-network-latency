"""Conservative, daily cross-source validation of selected target cohorts."""
from __future__ import annotations

import csv
import hashlib
import ipaddress
import json
import math
import statistics
from collections import defaultdict, deque
from datetime import date, datetime, timedelta, timezone
from pathlib import Path
from typing import Any

TIERS = ("directly_comparable", "closely_comparable", "geographic_proxy",
         "insufficient_match", "incompatible")
ELIGIBLE = set(TIERS[:3])
STATES = ("degraded", "within_baseline", "below_baseline", "unavailable")


def _number(value: Any) -> float | None:
    try:
        result = float(value)
    except (TypeError, ValueError):
        return None
    return result if math.isfinite(result) and result >= 0 else None


def _utc(value: str) -> date:
    try:
        timestamp = datetime.fromisoformat(value.replace("Z", "+00:00"))
        if timestamp.tzinfo is None:
            raise ValueError("timestamp has no timezone")
        return timestamp.astimezone(timezone.utc).date()
    except (ValueError, AttributeError) as error:
        raise ValueError(f"invalid UTC timestamp {value!r}") from error


def _profile(value: Any) -> dict[str, Any]:
    if value is None:
        return {}
    if not isinstance(value, dict):
        raise ValueError("source profile must be an object")
    for field in ("target_identity", "protocol", "method", "target_type", "aggregation",
                  "destination_country", "provenance"):
        if field in value and (not isinstance(value[field], str) or not value[field].strip()):
            raise ValueError(f"{field} must be a nonempty string")
    if value.get("address_family") not in (None, 4, 6):
        raise ValueError("address_family must be 4 or 6")
    if value.get("anycast") is not None and not isinstance(value["anycast"], bool):
        raise ValueError("anycast must be boolean")
    cadence = value.get("cadence_seconds")
    if cadence is not None and (isinstance(cadence, bool) or not isinstance(cadence, (int, float))
                                or not math.isfinite(cadence) or cadence <= 0):
        raise ValueError("cadence_seconds must be positive")
    points = value.get("points", {})
    if not isinstance(points, dict):
        raise ValueError("points must map native IDs to identity/network objects")
    for point in points.values():
        if not isinstance(point, dict) or any(
            field in point and not isinstance(point[field], str) for field in ("identity", "network")
        ):
            raise ValueError("invalid point identity or network")
    return value


def _address(value: Any) -> str | None:
    try:
        return str(ipaddress.ip_address(value)) if isinstance(value, str) else None
    except ValueError:
        return None


def _digest(path: Path) -> str:
    with path.open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


def _cohort(values: list[float], points: set[str], profile: dict[str, Any],
            observed: dict[str, set[Any]], observed_probe_count: int) -> dict[str, Any]:
    mapped = [profile.get("points", {}).get(point, {}) for point in sorted(points)]
    identities = {p["identity"] for p in mapped if p.get("identity")}
    networks = {p["network"] for p in mapped if p.get("network")}
    descriptors = {}
    ambiguous = []
    for field in ("target_identity", "address_family", "protocol", "method", "cadence_seconds",
                  "target_type", "anycast", "aggregation", "destination_country"):
        supplied = profile.get(field)
        actual = observed.get(field, set())
        if supplied is not None and actual and supplied not in actual:
            raise ValueError(f"conflicting {field} metadata in a source cohort")
        if len(actual) > 1:
            ambiguous.append(field)
            descriptors[field] = None
        else:
            descriptors[field] = next(iter(actual), supplied)
    return {
        "value_ms": statistics.median(values) if values else None,
        "probe_count": len(points),
        "observed_probe_count": observed_probe_count,
        "point_identities": sorted(identities),
        "network_identities": sorted(networks),
        "all_points_identified": bool(points) and all(p.get("identity") for p in mapped),
        "all_networks_identified": bool(points) and all(p.get("network") for p in mapped),
        "descriptors": descriptors,
        "metadata_provenance": profile.get("provenance"),
        "ambiguous_fields": ambiguous,
    }


def classify(left: dict[str, Any] | None, right: dict[str, Any] | None) -> tuple[str, str]:
    if not left or not right or left["value_ms"] is None or right["value_ms"] is None:
        return "insufficient_match", "one or both daily values are unavailable"
    if left.get("ambiguous_fields") or right.get("ambiguous_fields"):
        return "insufficient_match", "a source cohort contains conflicting measurement metadata"
    a, b = left["descriptors"], right["descriptors"]
    for field in ("target_identity", "address_family", "protocol", "method", "target_type",
                  "anycast", "destination_country", "aggregation"):
        if a.get(field) is not None and b.get(field) is not None and a[field] != b[field]:
            return "incompatible", f"conflicting {field}"
    required = ("target_identity", "address_family", "protocol", "method", "target_type",
                "anycast", "aggregation", "destination_country", "cadence_seconds")
    verified = (bool(left.get("metadata_provenance")) and bool(right.get("metadata_provenance"))
                and all(a.get(field) is not None and b.get(field) is not None for field in required))
    same_networks = (left["all_networks_identified"] and right["all_networks_identified"]
                     and left["network_identities"] == right["network_identities"])
    same_point = (left["all_points_identified"] and right["all_points_identified"]
                  and len(left["point_identities"]) == 1
                  and left["point_identities"] == right["point_identities"]
                  and left["probe_count"] == right["probe_count"] == 1)
    same_cadence = a.get("cadence_seconds") is not None and a.get("cadence_seconds") == b.get("cadence_seconds")
    if verified and same_point and same_networks and same_cadence:
        return "directly_comparable", "verified point, network, target and measurement metadata match"
    if verified and same_networks:
        return "closely_comparable", "verified target and measurement metadata match within source network cohort"
    return "geographic_proxy", "source country and UTC day match; exact paths or targets are unverified"


def pearson(pairs: list[tuple[float, float]]) -> float | None:
    if len(pairs) < 3:
        return None
    x, y = zip(*pairs)
    try:
        return statistics.correlation(x, y)
    except statistics.StatisticsError:
        return None


def _state(value: float, baseline: float | None) -> str:
    if baseline is None or baseline <= 0:
        return "unavailable"
    delta = value - baseline
    if delta >= 10 and delta / baseline >= 0.25:
        return "degraded"
    if delta <= -10 and -delta / baseline >= 0.25:
        return "below_baseline"
    return "within_baseline"


def episodes(points: list[tuple[date, str]]) -> list[dict[str, Any]]:
    """Confirm after two consecutive days. Missing days never confirm recovery."""
    result: list[dict[str, Any]] = []
    active: dict[str, Any] | None = None
    pending: date | None = None
    recovery: date | None = None
    previous: date | None = None
    for day, state in points:
        consecutive = previous is not None and day - previous == timedelta(days=1)
        if not consecutive or state == "unavailable":
            pending = recovery = None
        if active is None:
            if state == "degraded":
                if pending is not None and consecutive:
                    active = {"first_abnormal": pending.isoformat(), "detected": day.isoformat(),
                              "recovery": None, "recovery_confirmed": None, "last_observed": day.isoformat(),
                              "status": "ongoing", "coverage_gap": False}
                    result.append(active)
                    pending = None
                else:
                    pending = day
            else:
                pending = None
        else:
            if not consecutive or state == "unavailable":
                active["coverage_gap"] = True
            if state != "unavailable":
                active["last_observed"] = day.isoformat()
                active["status"] = "ongoing"
            else:
                active["status"] = "insufficient_data"
            if state in ("within_baseline", "below_baseline"):
                if recovery is not None and consecutive:
                    active["recovery"] = recovery.isoformat()
                    active["recovery_confirmed"] = day.isoformat()
                    active["status"] = "recovered"
                    active = None
                    recovery = None
                else:
                    recovery = day
            else:
                recovery = None
        previous = day
    return result


def event_overlap(left: list[dict[str, Any]], right: list[dict[str, Any]]) -> list[dict[str, Any]]:
    remaining = set(range(len(right)))
    matches: list[dict[str, Any]] = []
    for event in left:
        start = date.fromisoformat(event["first_abnormal"])
        end = date.fromisoformat(event["recovery"] or event["last_observed"])
        candidates = []
        for index in remaining:
            other = right[index]
            a = max(start, date.fromisoformat(other["first_abnormal"]))
            b = min(end, date.fromisoformat(other["recovery"] or other["last_observed"]))
            if a <= b:
                candidates.append(((b - a).days + 1, -index, index))
        if not candidates:
            matches.append({"geocables": event, "ripe_atlas": None, "status": "geocables_only",
                            "detection_difference_days": None, "recovery_difference_days": None,
                            "recovery_agreement": None})
            continue
        index = max(candidates)[2]
        remaining.remove(index)
        other = right[index]
        def difference(field: str) -> int | None:
            return ((date.fromisoformat(other[field]) - date.fromisoformat(event[field])).days
                    if event[field] and other[field] else None)
        recovery_difference = difference("recovery_confirmed")
        matches.append({"geocables": event, "ripe_atlas": other, "status": "overlap",
                        "detection_difference_days": difference("detected"),
                        "recovery_difference_days": recovery_difference,
                        "recovery_agreement": abs(recovery_difference) <= 1 if recovery_difference is not None else None})
    for index in sorted(remaining):
        matches.append({"geocables": None, "ripe_atlas": right[index], "status": "ripe_atlas_only",
                        "detection_difference_days": None, "recovery_difference_days": None,
                            "recovery_agreement": None})
    return matches


def validate_sources(geo_path: Path, ripe_path: Path, geo_target: str, ripe_target: str,
                     metadata: dict[str, Any] | None = None, *, window: int = 7,
                     minimum_history: int = 3) -> dict[str, Any]:
    if window < minimum_history or minimum_history < 3:
        raise ValueError("baseline requires at least 3 days and a window at least that large")
    metadata = metadata or {}
    profiles = [_profile(metadata.get("geocables")), _profile(metadata.get("ripe_atlas"))]
    # Each source retains native probe identities until explicit metadata maps them.
    values: list[dict[tuple[date, str], dict[str, list[float]]]] = [
        defaultdict(lambda: defaultdict(list)), defaultdict(lambda: defaultdict(list))]
    observed: list[dict[tuple[date, str], dict[str, set[Any]]]] = [
        defaultdict(lambda: defaultdict(set)), defaultdict(lambda: defaultdict(set))]
    with geo_path.open(newline="", encoding="utf-8-sig") as stream:
        for row in csv.DictReader(stream):
            if (row.get("target") or "").strip().casefold() != geo_target.casefold():
                continue
            country = (row.get("probe_country") or "").strip().upper()
            point = (row.get("probe_id") or "").strip()
            if len(country) != 2 or not country.isascii() or not country.isalpha() or not point:
                continue
            key = (_utc(row.get("observation_date_utc") or ""), country)
            group = values[0][key][point]
            value = _number(row.get("median_rtt_ms"))
            if value is not None:
                group.append(value)
            dest = (row.get("target_country") or "").strip().upper()
            if dest and dest != "XX":
                observed[0][key]["destination_country"].add(dest)
    with ripe_path.open(encoding="utf-8") as stream:
        for line_number, line in enumerate(stream, 1):
            if not line.strip():
                continue
            try:
                row = json.loads(line)
            except json.JSONDecodeError as error:
                raise ValueError(f"invalid RIPE JSON on line {line_number}") from error
            if row.get("target") != ripe_target:
                continue
            country = str(row.get("probe_country") or "").strip().upper()
            if len(country) != 2 or not country.isascii() or not country.isalpha():
                raise ValueError("RIPE records are missing probe_country")
            point = str(row.get("probe_id") or "").strip()
            if not point:
                raise ValueError("RIPE record is missing probe_id")
            key = (_utc(row.get("timestamp_utc") or ""), country)
            group = values[1][key][point]
            group.extend(v for v in (_number(item) for item in (row.get("rtt_ms") or [])) if v is not None)
            address = _address(row.get("destination_ip"))
            if address:
                observed[1][key]["target_identity"].add(address)
                observed[1][key]["address_family"].add(ipaddress.ip_address(address).version)
            if row.get("address_family") in (4, 6):
                observed[1][key]["address_family"].add(row["address_family"])
            observed[1][key]["method"].add("ping")
    cohorts: list[dict[tuple[date, str], dict[str, Any]]] = [{}, {}]
    for index in (0, 1):
        profile = profiles[index]
        for key, points in values[index].items():
            usable = {point: samples for point, samples in points.items() if samples}
            if index == 0:
                samples = [sample for group in usable.values() for sample in group]
            else:
                samples = [statistics.median(group) for group in usable.values()]
            evidence = dict(observed[index][key])
            evidence.setdefault("aggregation", set()).add("daily_median")
            cohorts[index][key] = _cohort(samples, set(usable), profile, evidence, len(points))
    keys = sorted(set(cohorts[0]) | set(cohorts[1]))
    rows = []
    by_country: dict[str, list[dict[str, Any]]] = defaultdict(list)
    histories: dict[tuple[str, str], deque[tuple[date, float, float]]] = defaultdict(deque)
    for day, country in keys:
        key = (day, country)
        left, right = cohorts[0].get(key), cohorts[1].get(key)
        tier, reason = classify(left, right)
        a = left["value_ms"] if left else None
        b = right["value_ms"] if right else None
        history = histories[(country, tier)]
        while history and history[0][0] < day - timedelta(days=window):
            history.popleft()
        base_a = statistics.median(item[1] for item in history) if len(history) >= minimum_history else None
        base_b = statistics.median(item[2] for item in history) if len(history) >= minimum_history else None
        eligible = tier in ELIGIBLE
        norm_a = (a / base_a - 1) * 100 if eligible and base_a and a is not None else None
        norm_b = (b / base_b - 1) * 100 if eligible and base_b and b is not None else None
        state_a = _state(a, base_a) if eligible and a is not None else "unavailable"
        state_b = _state(b, base_b) if eligible and b is not None else "unavailable"
        row = {"date_utc": day.isoformat(), "country": country, "tier": tier, "reason": reason,
               "geocables": left, "ripe_atlas": right,
               "coverage": {"geocables_usable_probes": left["probe_count"] if left else None,
                            "ripe_usable_probes": right["probe_count"] if right else None,
                            "ripe_minus_geocables_usable_probes": right["probe_count"] - left["probe_count"]
                            if left and right else None},
               "baseline_aligned_days": len(history),
               "geocables_baseline_ms": base_a if eligible else None,
               "ripe_baseline_ms": base_b if eligible else None,
               "difference_ms": b - a if eligible else None,
               "relative_difference_pct": (b - a) / a * 100 if eligible and a else None,
               "geocables_change_pct": norm_a, "ripe_change_pct": norm_b,
               "change_difference_pct_points": norm_b - norm_a if norm_a is not None and norm_b is not None else None,
               "geocables_state": state_a, "ripe_state": state_b}
        rows.append(row)
        by_country[country].append(row)
        if eligible:
            histories[(country, tier)].append((day, a, b))
    matrix = {a: {b: 0 for b in STATES} for a in STATES}
    tier_counts = {tier: 0 for tier in TIERS}
    for row in rows:
        matrix[row["geocables_state"]][row["ripe_state"]] += 1
        tier_counts[row["tier"]] += 1
    series = []
    for country, days in sorted(by_country.items()):
        paired = [(r["geocables"]["value_ms"], r["ripe_atlas"]["value_ms"])
                  for r in days if r["tier"] in ELIGIBLE]
        normalized = [(r["geocables_change_pct"], r["ripe_change_pct"])
                      for r in days if r["geocables_change_pct"] is not None and r["ripe_change_pct"] is not None]
        source_events = [episodes([(date.fromisoformat(r["date_utc"]), r[field]) for r in days])
                         for field in ("geocables_state", "ripe_state")]
        tier_series = {}
        for tier in TIERS[:3]:
            selected = [r for r in days if r["tier"] == tier]
            tier_pairs = [(r["geocables"]["value_ms"], r["ripe_atlas"]["value_ms"]) for r in selected]
            tier_normalized = [(r["geocables_change_pct"], r["ripe_change_pct"]) for r in selected
                               if r["geocables_change_pct"] is not None and r["ripe_change_pct"] is not None]
            tier_series[tier] = {"paired_days": len(tier_pairs), "correlation": pearson(tier_pairs),
                                 "normalized_correlation": pearson(tier_normalized)}
        series.append({"country": country, "paired_days": len(paired), "by_tier": tier_series,
                       "tier_counts": {tier: sum(r["tier"] == tier for r in days) for tier in TIERS},
                       "correlation": pearson(paired), "normalized_correlation": pearson(normalized),
                       "geocables_events": source_events[0], "ripe_events": source_events[1],
                       "event_overlap": event_overlap(*source_events)})
    return {
        "schema_version": 1, "tiers": tier_counts, "baseline_window_days": window,
        "minimum_aligned_history": minimum_history,
        "methods": {"scope": "Country/day cohorts. Geographic proxies do not establish exact route agreement.",
                    "baseline": "Prior aligned days in the same comparability tier within the calendar window; median per source.",
                    "events": "At least 10 ms and 25% above baseline for two consecutive UTC days; two consecutive nondegraded days confirm recovery. Recovery confirmations within one day agree.",
                    "correlation": "Pearson on aligned eligible days, requiring at least three pairs and nonconstant series.",
                    "timing": "Daily resolution. Gaps cannot confirm recovery. Disagreement remains visible."},
        "source_attribution": {"geocables": "https://geocables.com/dataset (CC BY 4.0)",
                               "ripe_atlas": "https://atlas.ripe.net/"},
        "inputs": {"geocables_sha256": _digest(geo_path), "ripe_sha256": _digest(ripe_path),
                   "metadata": metadata},
        "agreement_matrix": matrix, "country_series": series, "aligned_days": rows,
    }
