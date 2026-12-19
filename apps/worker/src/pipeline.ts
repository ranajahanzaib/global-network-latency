import contractEndpoints from "../../../packages/contracts/endpoints.json";
export const stages = [
  "source-ingestion", "normalization", "metadata-enrichment",
  "analytics-processing", "incident-reconciliation", "artifact-publication",
] as const;
export type Stage = typeof stages[number];
export type Parameters = { measurementId?: number; start?: string; stop?: string };
export type Job = { runId: string; stage: Stage };
export type StageResult = {
  outputKey: string;
  sourceVersion?: string;
  sourceUrl?: string;
  artifacts?: Record<string, string>;
  incidents?: { id: string; summary: Record<string, unknown> }[];
};
export type RuntimeEnv = Env & { ADMIN_TOKEN?: string; COMPUTE_TOKEN?: string };
export const endpoints = new Set([
  "overview", "latency", "latency/options", "anomalies", "incidents",
  "paths/changes", "route-events", "exit-networks", "coverage", "map/coverage",
  "compare/sources", "paths", "sources", "data-quality", "pipeline/status",
  "methodology", "research/evaluation",
]);
export function resolveRoute(route: string): string | undefined {
  if (Object.hasOwn(contractEndpoints, route)) return route;
  const parts = route.split("/");
  return Object.keys(contractEndpoints).find(pattern => {
    const template = pattern.split("/");
    return template.length === parts.length && template.every((segment, i) =>
      segment.startsWith("{") && segment.endsWith("}")
        ? parts[i].length > 0 && parts[i].length <= 1536 : segment === parts[i]);
  });
}
export const validId = (value: string) => /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/.test(value);
export const now = () => new Date().toISOString();
export function object(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}
export function validateParameters(dataset: string, input: unknown): Parameters {
  if (!object(input) || Object.keys(input).some(k => !["measurementId", "start", "stop"].includes(k))) {
    throw new Error("Invalid parameters");
  }
  if (dataset.startsWith("ripe-")) {
    const { measurementId, start, stop } = input;
    if (typeof measurementId !== "number" || !Number.isSafeInteger(measurementId) || measurementId < 1 ||
        typeof start !== "string" || typeof stop !== "string" ||
        !/^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ$/.test(start) ||
        !/^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ$/.test(stop)) throw new Error("Invalid measurement window");
    const duration = Date.parse(stop) - Date.parse(start);
    if (!Number.isFinite(duration) || duration <= 0 || duration > 7 * 86400000 ||
        new Date(start).toISOString().slice(0, 19) !== start.slice(0, 19) ||
        new Date(stop).toISOString().slice(0, 19) !== stop.slice(0, 19)) throw new Error("Invalid measurement window");
    return { measurementId, start, stop };
  }
  if (Object.keys(input).length) throw new Error("Unexpected parameters");
  return {};
}
export async function readJSON(message: Request | Response, max = 1_000_000): Promise<unknown> {
  if (!message.body) throw new Error("Missing body");
  const reader = message.body.getReader();
  const chunks: Uint8Array[] = [];
  let size = 0;
  try {
    for (;;) {
      const { done, value } = await reader.read();
      if (done) break;
      size += value.byteLength;
      if (size > max) { await reader.cancel(); throw new Error("Body too large"); }
      chunks.push(value);
    }
  } finally { reader.releaseLock(); }
  const bytes = new Uint8Array(size);
  let offset = 0;
  for (const chunk of chunks) { bytes.set(chunk, offset); offset += chunk.byteLength; }
  return JSON.parse(new TextDecoder().decode(bytes));
}
export function computeURL(env: RuntimeEnv): string {
  const url = new URL(env.COMPUTE_URL);
  if (url.username || url.password || url.search || url.hash || url.pathname !== "/" ||
      (url.protocol !== "https:" && !(env.ENVIRONMENT === "local" && url.protocol === "http:" &&
        ["localhost", "127.0.0.1"].includes(url.hostname)))) throw new Error("Invalid compute origin");
  return url.origin;
}
export function computeHeaders(env: RuntimeEnv): Headers {
  if (!env.COMPUTE_TOKEN) throw new Error("Compute token is not configured");
  return new Headers({ "Content-Type": "application/json", Authorization: `Bearer ${env.COMPUTE_TOKEN}` });
}
function sourceURL(dataset: string, params: Parameters): string {
  const paths: Record<string, string> = {
    "geocables-daily": "geocables-latency-daily.csv",
    "geocables-events": "geocables-route-events.csv",
    "geocables-exit-networks": "geocables-exit-networks-daily.csv",
  };
  if (paths[dataset]) return `https://geocables.com/data/${paths[dataset]}`;
  if (!["ripe-ping", "ripe-traceroute"].includes(dataset) || !params.measurementId || !params.start || !params.stop) {
    throw new Error("Unknown source");
  }
  const url = new URL(`https://atlas.ripe.net/api/v2/measurements/${params.measurementId}/results/`);
  url.search = new URLSearchParams({
    start: String(Date.parse(params.start) / 1000), stop: String(Date.parse(params.stop) / 1000), format: "txt",
  }).toString();
  return url.toString();
}
async function reserveRaw(env: RuntimeEnv, id: string, bytes: number): Promise<void> {
  const result = await env.DB.prepare(
    "UPDATE processing_runs SET raw_bytes_reserved = max(raw_bytes_reserved, ?) WHERE id = ? AND (SELECT coalesce(sum(raw_bytes_reserved), 0) FROM processing_runs WHERE id != ?) + max(raw_bytes_reserved, ?) < 5000000000"
  ).bind(bytes, id, id, bytes).run();
  if (!result.meta.changes) throw new Error("Raw archive capacity exceeded");
}
async function ingest(env: RuntimeEnv, id: string, dataset: string, params: Parameters): Promise<StageResult> {
  const key = `runs/${id}/raw`;
  if (env.ENVIRONMENT === "local" && dataset === "geocables-daily") {
    const fixture = await env.ARTIFACTS.get("fixtures/daily.csv");
    if (!fixture) throw new Error("Local fixture missing");
    await reserveRaw(env, id, fixture.size);
    const stored = await env.ARTIFACTS.put(key, fixture.body);
    if (!stored) throw new Error("Local fixture storage failed");
    return { outputKey: key, sourceVersion: stored.etag, sourceUrl: "local:fixtures/daily.csv" };
  }
  const existing = await env.ARTIFACTS.head(key);
  if (existing) return { outputKey: key, sourceVersion: existing.etag, sourceUrl: sourceURL(dataset, params) };
  const response = await fetch(sourceURL(dataset, params), { redirect: "manual", headers: { "Accept-Encoding": "identity" } });
  const length = Number(response.headers.get("Content-Length"));
  if (!response.ok || !response.body || !Number.isSafeInteger(length) || length < 1 || length > 100_000_000) {
    await response.body?.cancel();
    throw new Error("Source must return a bounded response with a content length");
  }
  await reserveRaw(env, id, length);
  const stream = new FixedLengthStream(length);
  const [stored] = await Promise.all([
    env.ARTIFACTS.put(key, stream.readable, { onlyIf: new Headers({ "If-None-Match": "*" }) }),
    response.body.pipeTo(stream.writable),
  ]);
  const result = stored ?? await env.ARTIFACTS.head(key);
  if (!result) throw new Error("Source storage failed");
  return { outputKey: key, sourceVersion: result.etag, sourceUrl: sourceURL(dataset, params) };
}
function validKey(key: unknown, runId: string): key is string {
  return typeof key === "string" && key.startsWith(`runs/${runId}/`) &&
    /^[a-zA-Z0-9_./-]+$/.test(key) && !key.split("/").some(p => p === "." || p === ".." || p === "");
}
function parseResult(value: unknown, runId: string): StageResult {
  if (!object(value) || !validKey(value.outputKey, runId)) throw new Error("Invalid compute output");
  const result: StageResult = { outputKey: value.outputKey };
  if (value.artifacts !== undefined) {
    if (!object(value.artifacts) || Object.keys(value.artifacts).length > endpoints.size) throw new Error("Invalid artifacts");
    result.artifacts = {};
    for (const [endpoint, key] of Object.entries(value.artifacts)) {
      if (!endpoints.has(endpoint) || !validKey(key, runId)) throw new Error("Invalid artifact");
      result.artifacts[endpoint] = key;
    }
  }
  if (value.incidents !== undefined) {
    if (!Array.isArray(value.incidents) || value.incidents.length > 1000) throw new Error("Invalid incidents");
    result.incidents = value.incidents.map((item: unknown) => {
      if (!object(item) || typeof item.id !== "string" || !/^[a-zA-Z0-9_-]{1,100}$/.test(item.id) ||
          !object(item.summary)) throw new Error("Invalid incident");
      return { id: item.id, summary: item.summary };
    });
  }
  return result;
}
type RunRow = { id: string; dataset_id: string; parameters_json: string; status: string };
async function stageResult(env: RuntimeEnv, id: string, stage: Stage): Promise<StageResult | null> {
  const row = await env.DB.prepare("SELECT result_json FROM run_stages WHERE run_id = ? AND stage = ?")
    .bind(id, stage).first<{ result_json: string }>();
  return row ? JSON.parse(row.result_json) as StageResult : null;
}
async function publish(env: RuntimeEnv, run: RunRow): Promise<void> {
  const source = await stageResult(env, run.id, "source-ingestion");
  const analytics = await stageResult(env, run.id, "analytics-processing");
  const reconciliation = await stageResult(env, run.id, "incident-reconciliation");
  if (!source?.sourceVersion || !analytics?.artifacts || !reconciliation) throw new Error("Incomplete run");
  const artifacts = { ...analytics.artifacts, ...reconciliation.artifacts };
  if (!Object.keys(artifacts).length) throw new Error("No published artifacts");
  for (const key of Object.values(artifacts)) {
    if (!await env.ARTIFACTS.head(key)) throw new Error("Missing artifact");
  }
  const timestamp = now();
  const dataset = await env.DB.prepare("SELECT attribution FROM datasets WHERE id = ?")
    .bind(run.dataset_id).first<{ attribution: string }>();
  if (!dataset) throw new Error("Unknown dataset");
  const manifest = JSON.stringify({ artifacts, sourceVersion: source.sourceVersion,
    sourceKey: source.outputKey, sourceUrl: source.sourceUrl, attribution: dataset.attribution });
  const statements = [
    env.DB.prepare("INSERT OR IGNORE INTO snapshots (id, dataset_id, run_id, manifest_json, published_at_utc) VALUES (?, ?, ?, ?, ?)")
      .bind(run.id, run.dataset_id, run.id, manifest, timestamp),
    env.DB.prepare("INSERT OR IGNORE INTO incident_summaries (snapshot_id, incident_id, summary_json) SELECT ?, json_extract(value, '$.id'), json_extract(value, '$.summary') FROM json_each(?)")
      .bind(run.id, JSON.stringify(reconciliation.incidents ?? [])),
    env.DB.prepare("UPDATE datasets SET active_snapshot_id = ? WHERE id = ? AND EXISTS (SELECT 1 FROM processing_runs WHERE id = ? AND status != 'published')")
      .bind(run.id, run.dataset_id, run.id),
    env.DB.prepare("INSERT INTO checkpoints (dataset_id, snapshot_id, source_version, updated_at_utc) SELECT ?, ?, ?, ? FROM datasets WHERE id = ? AND active_snapshot_id = ? ON CONFLICT(dataset_id) DO UPDATE SET snapshot_id=excluded.snapshot_id, source_version=excluded.source_version, updated_at_utc=excluded.updated_at_utc")
      .bind(run.dataset_id, run.id, source.sourceVersion, timestamp, run.dataset_id, run.id),
    env.DB.prepare("UPDATE processing_runs SET status = 'published', updated_at_utc = ? WHERE id = ?").bind(timestamp, run.id),
  ];
  await env.DB.batch(statements);
}
export async function processJob(env: RuntimeEnv, job: Job): Promise<void> {
  if (!validId(job.runId) || !stages.includes(job.stage)) throw new Error("Invalid job");
  const run = await env.DB.prepare("SELECT * FROM processing_runs WHERE id = ?").bind(job.runId).first<RunRow>();
  if (!run) throw new Error("Unknown run");
  if (run.status === "published") return;
  const index = stages.indexOf(job.stage);
  if (job.stage === "artifact-publication") { await publish(env, run); return; }
  let result = await stageResult(env, run.id, job.stage);
  if (!result) {
    await env.DB.prepare("UPDATE processing_runs SET status = 'processing', updated_at_utc = ? WHERE id = ?")
      .bind(now(), run.id).run();
    if (index === 0) {
      result = await ingest(env, run.id, run.dataset_id, validateParameters(run.dataset_id, JSON.parse(run.parameters_json)));
    } else {
      const previous = await stageResult(env, run.id, stages[index - 1]);
      if (!previous) throw new Error("Previous stage incomplete");
      const response = await fetch(`${computeURL(env)}/jobs`, {
        method: "POST", headers: computeHeaders(env), signal: AbortSignal.timeout(120000),
        body: JSON.stringify({ runId: run.id, datasetId: run.dataset_id, stage: job.stage,
          inputKey: previous.outputKey, outputPrefix: `runs/${run.id}/`, idempotencyKey: `${run.id}/${job.stage}` }),
        redirect: "manual",
      });
      if (!response.ok) { await response.body?.cancel(); throw new Error("Compute failed"); }
      result = parseResult(await readJSON(response), run.id);
      if (!await env.ARTIFACTS.head(result.outputKey)) throw new Error("Missing stage output");
    }
    await env.DB.prepare("INSERT OR IGNORE INTO run_stages (run_id, stage, result_json, completed_at_utc) VALUES (?, ?, ?, ?)")
      .bind(run.id, job.stage, JSON.stringify(result), now()).run();
  }
  await env.JOBS.send({ runId: run.id, stage: stages[index + 1] } satisfies Job);
}
