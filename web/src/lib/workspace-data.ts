import "server-only";
import { createHash } from "node:crypto";
import { createReadStream } from "node:fs";
import { createInterface } from "node:readline";
import { readFile, readdir, stat } from "node:fs/promises";
import path from "node:path";
import { parseApiResponse } from "@observatory/contracts";

type RecordValue = Record<string, unknown>;
export type ViewData = { state: "ready"; value: unknown; snapshot?: string; truncated?: boolean } | { state: "unavailable" };
const unavailable: ViewData = { state: "unavailable" };
export function record(value: unknown): RecordValue {
  return value && typeof value === "object" && !Array.isArray(value) ? value as RecordValue : {};
}
export function rows(value: unknown): RecordValue[] {
  return Array.isArray(value) ? value.filter(v => v && typeof v === "object" && !Array.isArray(v)).map(record) : [];
}
export function text(value: unknown): string {
  return typeof value === "string" || typeof value === "number" ? String(value) : "";
}
export function anomalyId(row: RecordValue): string {
  return createHash("sha256").update(JSON.stringify([
    row.observation_date_utc, row.path_id, row.probe_id, row.target, row.target_country,
  ])).digest("hex").slice(0, 24);
}
const root = () => path.resolve(/* turbopackIgnore: true */ process.env.OBSERVATORY_DATA_DIR ?? path.join(process.cwd(), "..", "data"));
async function readLatest(directory: string, pattern: RegExp, jsonLines = false): Promise<ViewData> {
  try {
    const dir = path.join(root(), directory);
    const name = (await readdir(dir)).filter(n => pattern.test(n)).sort().at(-1);
    if (!name) return unavailable;
    const file = path.join(dir, name);
    if ((await stat(file)).size > 64_000_000) return unavailable;
    const content = await readFile(file, "utf8");
    if (jsonLines) {
      const lines = content.split(/\r?\n/).filter(Boolean);
      return { state: "ready", value: lines.slice(0, 10000).map(line => JSON.parse(line)), snapshot: name, truncated: lines.length > 10000 };
    }
    return { state: "ready", value: JSON.parse(content), snapshot: name };
  } catch { return unavailable; }
}
async function local(endpoint: string): Promise<ViewData> {
  if (endpoint === "overview") return readLatest("analysis", /^\d{8}\.json$/);
  if (endpoint === "coverage" || endpoint === "map/coverage" || endpoint === "data-quality") {
    const result = await readLatest("analysis", /^duckdb-coverage-\d{8}\.json$/);
    if (result.state !== "ready") return result;
    const value = record(result.value);
    if (endpoint === "map/coverage") return { ...result, value: value.probe_country_coverage ?? [] };
    if (endpoint === "data-quality") return { ...result, value: {
      summary: value.summary, daily_coverage: value.daily_coverage, quantile_scope: value.quantile_scope,
    } };
    return result;
  }
  if (endpoint === "paths") return readLatest("analysis", /^path-analysis\.json$/);
  if (endpoint === "exit-networks") return readLatest("analysis", /^exit-networks\.json$/);
  if (endpoint === "compare/sources") return readLatest("analysis", /^cross-source-comparison\.json$/);
  if (endpoint === "route-events") return readLatest("normalized", /^geocables-route-events-.+\.jsonl$/, true);
  if (endpoint === "latency/options") {
    try {
      const dir = path.join(root(), "normalized");
      const name = (await readdir(dir)).filter(n => /^geocables-latency-daily-.+\.csv$/.test(n)).sort().at(-1);
      if (!name || (await stat(path.join(dir, name))).size > 250_000_000) return unavailable;
      const stream = createInterface({ input: createReadStream(path.join(dir, name)), crlfDelay: Infinity });
      const probes = new Map<string, string>();
      let header: string[] | null = null, pending = "";
      for await (const line of stream) {
        pending += (pending ? "\n" : "") + line;
        if (pending.length > 1_000_000) { stream.close(); return unavailable; }
        let parsed: string[][];
        try { parsed = csvRows(pending); } catch { continue; }
        const row = parsed[0] ?? [];
        pending = "";
        if (!header) { header = row; continue; }
        const probe = header.indexOf("probe_id"), country = header.indexOf("probe_country");
        if (probe < 0 || country < 0) { stream.close(); return unavailable; }
        if (row[probe]) probes.set(row[probe], row[country] ?? "");
      }
      if (pending || !header) return unavailable;
      return { state: "ready", value: { probes: [...probes].map(([id, c]) => ({ id, country: c })) }, snapshot: name };
    } catch { return unavailable; }
  }
  return unavailable;
}
function csvRows(content: string): string[][] {
  const result: string[][] = [];
  let row: string[] = [], cell = "", quoted = false;
  for (let i = 0; i < content.length; i++) {
    const c = content[i];
    if (c === '"') {
      if (quoted && content[i + 1] === '"') { cell += '"'; i++; }
      else quoted = !quoted;
    } else if (!quoted && c === ",") { row.push(cell); cell = ""; }
    else if (!quoted && c === "\n") { row.push(cell.replace(/\r$/, "")); result.push(row); row = []; cell = ""; }
    else cell += c;
  }
  if (quoted) throw new Error("Invalid CSV");
  if (cell || row.length) { row.push(cell); result.push(row); }
  return result;
}
export async function load(endpoint: string): Promise<ViewData> {
  const origin = process.env.OBSERVATORY_API_URL?.replace(/\/+$/, "");
  if (!origin) return local(endpoint);
  if (endpoint === "route-events") {
    try {
      const items: RecordValue[] = [];
      let cursor = "", snapshot = "";
      for (let page = 0; page < 10; page++) {
        const query = new URLSearchParams({ limit: "1000" });
        if (cursor) query.set("cursor", cursor);
        const response = await fetch(`${origin}/api/v1/route-events?${query}`, { cache: "no-store", signal: AbortSignal.timeout(15000) });
        if (!response.ok) return unavailable;
        const body = record(await response.json());
        parseApiResponse("route-events", body);
        const id = text(body.snapshot_id);
        if (snapshot && snapshot !== id) return unavailable;
        snapshot = id;
        const data = record(body.data);
        items.push(...rows(data.items));
        cursor = text(record(data.pagination).next_cursor);
        if (!cursor) break;
      }
      return { state: "ready", value: items, snapshot, truncated: Boolean(cursor) };
    } catch { return unavailable; }
  }
  try {
    const response = await fetch(`${origin}/api/v1/${endpoint}`, { cache: "no-store", signal: AbortSignal.timeout(15000) });
    if (!response.ok) return unavailable;
    const body = record(await response.json());
    parseApiResponse(endpoint, body);
    if (!("data" in body)) return unavailable;
    return { state: "ready", value: body.data, snapshot: text(body.snapshot_id) || undefined };
  } catch { return unavailable; }
}
