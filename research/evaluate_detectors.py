"""Evaluate latency detector variants on chronologically held-out daily observations.

The synthetic perturbations in this report are controlled test cases, not real
incident labels. Unmodified observations in the holdout are unlabeled and are
never counted as true negatives or false positives.
"""
from __future__ import annotations

import argparse
import csv
import json
import math
import os
import statistics
from collections import defaultdict
from datetime import datetime, timezone
from pathlib import Path
from typing import Iterable


def median_absolute_deviation(values: list[float]) -> float:
    center = statistics.median(values)
    return statistics.median(abs(value - center) for value in values)


def _number(value: str | None) -> float | None:
    if value is None or not value.strip():
        return None
    number = float(value)
    return number if math.isfinite(number) and number >= 0 else None


def load_series(source: Path, minimum_samples: int = 5) -> dict[str, list[dict[str, object]]]:
    """Read usable daily aggregates grouped by the canonical source path key."""
    groups: dict[str, list[dict[str, object]]] = defaultdict(list)
    with source.open(newline="", encoding="utf-8-sig") as stream:
        for row in csv.DictReader(stream):
            value = _number(row.get("median_rtt_ms"))
            try:
                samples = int(row.get("samples", "0"))
                day = datetime.fromisoformat((row.get("observation_date_utc") or "")[:10]).date()
            except (ValueError, TypeError):
                continue
            if value is None or samples < minimum_samples:
                continue
            key = "|".join((row.get("probe_id", ""), row.get("target", ""), row.get("target_country", "")))
            groups[key].append({"day": day.isoformat(), "value": value, "samples": samples})
    return {key: sorted(rows, key=lambda row: str(row["day"])) for key, rows in groups.items()}


def _detector_flags(history: list[float], current: float, min_history: int,
                    fixed_center: float | None = None) -> dict[str, bool]:
    if len(history) < min_history:
        return {name: False for name in ("static_threshold", "rolling_median", "mad", "persistence")}
    center = statistics.median(history)
    static_center = fixed_center if fixed_center is not None else center
    static_increase = current - static_center
    static_ratio = current / static_center if static_center > 0 else None
    static = static_increase >= 10.0 and (static_ratio is None or static_ratio >= 1.5)
    increase = current - center
    ratio = current / center if center > 0 else None
    rolling = increase >= 10.0 and (ratio is None or ratio >= 1.5)
    mad = median_absolute_deviation(history)
    robust = increase >= 10.0 and (ratio is None or ratio >= 1.5)
    if mad > 0:
        robust = robust and increase >= 3.5 * 1.4826 * mad
    return {"static_threshold": static, "rolling_median": rolling, "mad": robust, "persistence": robust}


def evaluate(source: Path, *, minimum_history: int = 5, holdout_fraction: float = 0.3,
             minimum_samples: int = 5, minimum_series: int = 1) -> dict[str, object]:
    if not 0.1 <= holdout_fraction <= 0.5:
        raise ValueError("holdout_fraction must be between 0.1 and 0.5")
    groups = load_series(source, minimum_samples)
    split: dict[str, tuple[list[dict[str, object]], list[dict[str, object]]]] = {}
    for key, rows in groups.items():
        cut = max(minimum_history, math.floor(len(rows) * (1.0 - holdout_fraction)))
        if cut >= len(rows) or cut < minimum_history:
            continue
        split[key] = (rows[:cut], rows[cut:])

    scenarios = ("single_spike", "persistent_step")
    detectors = ("static_threshold", "rolling_median", "mad", "persistence")
    results = {scenario: {detector: {"cases": 0, "detected": 0, "detection_delays_days": []}
                          for detector in detectors} for scenario in scenarios}
    eligible = 0
    for key in sorted(split):
        history_rows, heldout = split[key]
        if len(heldout) < 2:
            continue
        eligible += 1
        history = [float(row["value"]) for row in history_rows]
        center = statistics.median(history)
        injection = max(20.0, center * 1.0)
        for scenario in scenarios:
            altered = [float(row["value"]) for row in heldout]
            if scenario == "single_spike":
                altered[0] = center + injection
                truth_end = 1
            else:
                altered[0] = center + injection
                altered[1] = center + injection
                truth_end = 2
            for detector in detectors:
                record = results[scenario][detector]
                record["cases"] += 1
                observed_history = history[:]
                consecutive = 0
                first_detect = None
                for index in range(truth_end):
                    flags = _detector_flags(observed_history[-14:], altered[index], minimum_history, center)
                    flag = flags[detector]
                    consecutive = consecutive + 1 if flag else 0
                    required = 2 if detector == "persistence" else 1
                    if consecutive >= required and first_detect is None:
                        first_detect = index
                    observed_history.append(altered[index])
                if first_detect is not None:
                    record["detected"] += 1
                    record["detection_delays_days"].append(first_detect + 1)

    if eligible < minimum_series:
        raise ValueError(f"only {eligible} path series have a chronological holdout with at least two days; need {minimum_series}")
    rendered = {}
    for scenario, by_detector in results.items():
        rendered[scenario] = {}
        for detector, values in by_detector.items():
            delays = values["detection_delays_days"]
            cases = int(values["cases"])
            detected = int(values["detected"])
            rendered[scenario][detector] = {
                "synthetic_cases": cases,
                "detected_cases": detected,
                "recall_on_injected_cases": detected / cases if cases else None,
                "median_detection_delay_days": statistics.median(delays) if delays else None,
            }
    dates = [str(row["day"]) for rows in groups.values() for row in rows]
    return {
        "schema_version": 1,
        "generated_at_utc": datetime.now(timezone.utc).isoformat(),
        "source_file": source.name,
        "source_kind": "GeoCables published daily aggregates",
        "evaluation_design": {
            "split": "chronological per path; earliest observations are history, latest observations are held out",
            "holdout_fraction": holdout_fraction,
            "minimum_history_days": minimum_history,
            "minimum_samples_per_day": minimum_samples,
            "eligible_path_series": eligible,
            "injection": "deterministic positive RTT step equal to max(20 ms, historical median); one-day spike or two-day persistent step",
            "labels": "only injected cases are labeled; real holdout observations have unknown labels",
            "limits": [
                "Synthetic-case recall is not real-world precision, recall, or calibration.",
                "No false-positive rate is estimated because unmodified holdout observations are unlabeled.",
                "Detector variants use the same simple thresholds for comparison and are not a substitute for the production Rust engine.",
                "Results depend on the source snapshot, short history, and selected synthetic anomaly magnitude.",
            ],
        },
        "observation_range_utc": {"from": min(dates) if dates else None, "to": max(dates) if dates else None},
        "results": rendered,
    }


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("input", type=Path, help="Normalized daily GeoCables CSV")
    parser.add_argument("output", nargs="?", type=Path, help="JSON report destination; defaults to stdout")
    parser.add_argument("--minimum-history", type=int, default=5)
    parser.add_argument("--minimum-series", type=int, default=1)
    parser.add_argument("--holdout-fraction", type=float, default=0.3)
    args = parser.parse_args()
    if args.minimum_history < 2 or args.minimum_series < 1:
        parser.error("minimum-history must be >= 2 and minimum-series must be >= 1")
    report = evaluate(args.input, minimum_history=args.minimum_history,
                      holdout_fraction=args.holdout_fraction, minimum_series=args.minimum_series)
    rendered = json.dumps(report, indent=2, allow_nan=False) + "\n"
    if args.output is None:
        print(rendered, end="")
    else:
        args.output.parent.mkdir(parents=True, exist_ok=True)
        temporary = args.output.with_suffix(args.output.suffix + ".tmp")
        temporary.write_text(rendered, encoding="utf-8")
        os.replace(temporary, args.output)
        print(f"wrote synthetic-injection evaluation report: {args.output}")


if __name__ == "__main__":
    main()
