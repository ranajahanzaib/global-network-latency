import "server-only";
import { anomalyId, load, record, rows, text, type ViewData } from "./workspace-data";

export const sections = {
  map: "Global map", paths: "Path explorer", "route-changes": "Route changes",
  anomalies: "Anomalies", incidents: "Incidents", regions: "Regions",
  "exit-networks": "Exit networks", compare: "Source comparison", replay: "Replay",
  probes: "Probes", "data-quality": "Data quality", methodology: "Methodology", settings: "Settings",
} as const;
export type Section = keyof typeof sections;
type Fields = { label: string; value: unknown }[];
export type Item = { id: string; title: string; description: string; fields: Fields; href?: string; raw: Record<string, unknown> };
export type View = { items: Item[]; available: boolean; snapshots: string[]; truncated: boolean; note: string };
const fields = (values: Record<string, unknown>): Fields => Object.entries(values).map(([label, value]) => ({ label, value }));
const ready = (data: ViewData) => data.state === "ready" ? data.value : null;
function item(id: string, title: string, description: string, values: Record<string, unknown>, raw: Record<string, unknown>, href?: string): Item {
  return { id, title, description, fields: fields(values), raw, href };
}
function link(section: string, id: string) { return `/${section}/${encodeURIComponent(id)}`; }
function anomalyItems(value: unknown): Item[] {
  return rows(record(value).anomalies).map(r => {
    const id = anomalyId(r);
    return item(id, text(r.target) || "Unknown target", text(r.observation_date_utc),
      { Probe: r.probe_id, Classification: r.classification, "Current median (ms)": r.current_median_rtt_ms,
        "Baseline median (ms)": r.baseline_median_rtt_ms, "Historical points": r.historical_points }, r, link("anomalies", id));
  });
}
function incidentItems(value: unknown): Item[] {
  return rows(record(value).incidents).filter(r => text(r.incident_id)).map(r =>
    item(text(r.incident_id), text(r.target), text(r.candidate_start_utc),
      { Probe: r.probe_id, Country: r.target_country, State: r.state, "Candidate days": r.candidate_days,
        Recovery: r.recovery_status }, r, link("incidents", text(r.incident_id))));
}
function pathItems(value: unknown): Item[] {
  return rows(record(value).path_changes).filter(r => text(r.path_id)).map((r, i) =>
    item(`${text(r.path_id)}:${i}`, `Probe ${text(r.probe_id)} → ${text(r.destination)}`, text(r.after_timestamp_utc),
      { Classification: r.classification, "Before (UTC)": r.before_timestamp_utc,
        "Address family": r.address_family, "Sequence similarity": record(r.similarity).sequence_similarity },
      r, link("paths", text(r.path_id))));
}
function pathExplorerItems(value: unknown): Item[] {
  const report = record(value);
  const evidence = rows(report.trace_evidence);
  const changes = rows(report.path_changes);
  const grouped = new Map<string, Record<string, unknown>[]>();
  for (const trace of evidence) {
    const id = text(trace.path_id);
    if (id) {
      const group = grouped.get(id) ?? [];
      group.push(trace);
      grouped.set(id, group);
    }
  }
  for (const change of changes) {
    const id = text(change.path_id);
    if (id && !grouped.has(id)) grouped.set(id, []);
  }
  const byPath = new Map<string, Record<string, unknown>[]>();
  for (const change of changes) {
    const id = text(change.path_id);
    const group = byPath.get(id) ?? [];
    group.push(change);
    byPath.set(id, group);
  }
  return [...grouped].map(([id, traces]) => {
    const candidates = byPath.get(id) ?? [];
    const dates = traces.map(trace => text(trace.timestamp_utc)).filter(Boolean).sort();
    return item(id, `Path ${id}`, dates.at(-1) ?? text(candidates[0]?.after_timestamp_utc),
      { "Trace records": traces.length, "Change candidates": candidates.length,
        "First trace (UTC)": dates[0], "Last trace (UTC)": dates.at(-1) },
      { path_id: id, trace_evidence: traces.slice(-50), path_changes: candidates.slice(-50),
        evidence_truncated: traces.length > 50 || candidates.length > 50 }, link("paths", id));
  });
}
function eventItems(value: unknown): Item[] {
  return rows(Array.isArray(value) ? value : record(value).items).map((r, i) => item(`event-${i}`, `${text(r.source_city)} → ${text(r.target_city)}`,
    text(r.detected_at_utc), { Type: r.event_type, Severity: r.severity, Cable: r.cable_name,
      "Current RTT (ms)": r.rtt_current_ms, "Baseline RTT (ms)": r.rtt_baseline_ms }, r));
}
function countryItems(value: unknown): Item[] {
  return rows(value).filter(r => /^[A-Z]{2}$/.test(text(r.country_code))).map(r =>
    item(text(r.country_code), text(r.country_code), "Source country coverage",
      { "Measurement points": r.measurement_points, Observations: r.observations }, r, link("regions", text(r.country_code))));
}
function probeItems(value: unknown): Item[] {
  return rows(record(value).probes).filter(r => text(r.id)).map(r => {
    const id = `geo:${text(r.id)}`;
    return item(id, text(r.id), "GeoCables measurement point", { Country: r.country, Source: "GeoCables" }, r, link("probes", id));
  });
}
function exitItems(value: unknown): Item[] {
  return rows(record(value).probe_days).map((r, i) => {
    const c = record(r.composition);
    return item(`exit-${i}`, `Probe ${text(r.probe_id)}`, text(r.date),
      { Country: r.country, "Observed traces": c.observed_traces, "Reported share status": r.reported_share_status,
        "Entropy (bits)": c.shannon_entropy_bits, Networks: c.networks }, r);
  });
}
function comparisonItems(value: unknown): Item[] {
  return rows(record(value).comparisons).map((r, i) => item(`comparison-${i}`, text(r.probe_country), text(r.date_utc),
    { "GeoCables median (ms)": record(r.geocables).median_of_path_daily_medians_ms,
      "RIPE median (ms)": record(r.ripe_atlas).median_of_probe_daily_medians_ms,
      "Difference (ms)": r.ripe_minus_geocables_ms }, r));
}
function qualityItems(value: unknown): Item[] {
  return rows(record(value).daily_coverage).map(r => item(text(r.observation_date), text(r.observation_date), "Daily coverage",
    { Rows: r.rows, "Missing median rows": r.missing_median_rows, "Measurement points": r.measurement_points }, r));
}
const notes: Record<Section, string> = {
  map: "Country shading represents observed measurement points. Probe locations are unavailable.",
  paths: "Observed Atlas paths and their change candidates. Missing hops and load balancing can affect comparisons.",
  "route-changes": "Source route events and independently calculated path changes are shown separately.",
  anomalies: "Statistical candidates from daily aggregates do not establish a cause.",
  incidents: "Incident states reflect evidence within the analyzed snapshot.",
  regions: "Country coverage describes observed measurement points. It does not estimate national Internet health.",
  "exit-networks": "Shares describe observed traces at each measurement point. They do not represent country wide market share.",
  compare: "Country and day cohorts may differ in probes and destinations.",
  replay: "Chronological evidence from available snapshots. Dates are displayed in UTC.",
  probes: "Source identifiers and country metadata do not establish precise probe coordinates.",
  "data-quality": "Missing measurements remain missing. Daily counts describe the published snapshot.",
  methodology: "Methods and interpretation of the observatory's research outputs.",
  settings: "Preferences are stored in this browser.",
};
export async function loadView(section: Section): Promise<View> {
  let inputs: ViewData[] = [];
  let items: Item[] = [];
  switch (section) {
    case "map": case "regions":
      inputs = [await load("map/coverage")]; items = countryItems(ready(inputs[0])); break;
    case "paths":
      inputs = [await load("paths")]; items = pathExplorerItems(ready(inputs[0])); break;
    case "route-changes":
      inputs = await Promise.all([load("paths"), load("route-events")]);
      items = [...pathItems(ready(inputs[0])).map(i => ({ ...i, description: `Atlas path change · ${i.description}` })),
        ...eventItems(ready(inputs[1])).map(i => ({ ...i, description: `GeoCables event · ${i.description}` }))]; break;
    case "anomalies": case "incidents":
      inputs = [await load("overview")];
      items = section === "anomalies" ? anomalyItems(ready(inputs[0])) : incidentItems(ready(inputs[0])); break;
    case "exit-networks":
      inputs = [await load("exit-networks")]; items = exitItems(ready(inputs[0])); break;
    case "compare":
      inputs = [await load("compare/sources")]; items = comparisonItems(ready(inputs[0])); break;
    case "probes":
      inputs = [await load("latency/options")]; items = probeItems(ready(inputs[0])); break;
    case "data-quality":
      inputs = [await load("data-quality")]; items = qualityItems(ready(inputs[0])); break;
    case "replay": {
      inputs = await Promise.all([load("overview"), load("paths"), load("route-events")]);
      items = [...anomalyItems(ready(inputs[0])).map(i => ({ ...i, description: `Anomaly · ${i.description}` })),
        ...incidentItems(ready(inputs[0])).map(i => ({ ...i, description: `Incident · ${i.description}` })),
        ...pathItems(ready(inputs[1])).map(i => ({ ...i, description: `Path change · ${i.description}` })),
        ...eventItems(ready(inputs[2])).map(i => ({ ...i, description: `Upstream event · ${i.description}` }))];
      break;
    }
    case "methodology":
      inputs = [await load("methodology")];
      items = Object.entries(record(ready(inputs[0]))).filter(([, value]) => typeof value === "string")
        .map(([name, value]) => item(name, name.replaceAll("_", " "), text(value), {}, { description: value }));
      break;
    default: break;
  }
  const date = (i: Item) => i.description.match(/\d{4}-\d\d-\d\d/)?.[0] ?? "";
  if (section === "replay" || section === "route-changes") items.sort((a, b) => date(b).localeCompare(date(a)));
  return { items, available: inputs.some(i => i.state === "ready"), note: notes[section],
    snapshots: inputs.flatMap(i => i.state === "ready" && i.snapshot ? [i.snapshot] : []),
    truncated: inputs.some(i => i.state === "ready" && i.truncated) ||
      (section === "route-changes" || section === "replay") && inputs.some(i => i.state === "unavailable") };
}
