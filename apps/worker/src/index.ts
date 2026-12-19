import {
  computeHeaders, computeURL, endpoints, now, object, processJob, readJSON, resolveRoute,
  stages, validId, validateParameters,
} from "./pipeline";
import type { Job, RuntimeEnv } from "./pipeline";

function json(value: unknown, status = 200): Response {
  return Response.json(value, { status, headers: { "Cache-Control": "no-store" } });
}
function error(status: number, code: string): Response { return json({ error: code }, status); }
async function authorized(request: Request, env: RuntimeEnv): Promise<boolean> {
  if (!env.ADMIN_TOKEN) return false;
  const actual = request.headers.get("Authorization") ?? "";
  const expected = `Bearer ${env.ADMIN_TOKEN}`;
  const encode = new TextEncoder();
  const [a, b] = await Promise.all([actual, expected].map(value =>
    crypto.subtle.digest("SHA-256", encode.encode(value))));
  const x = new Uint8Array(a), y = new Uint8Array(b);
  let difference = 0;
  for (let i = 0; i < x.length; i++) difference |= x[i] ^ y[i];
  return difference === 0;
}
function validateQuery(url: URL): void {
  const allowed = new Set(["dataset", "probe_id", "target_country", "target", "metric",
    "date_from", "date_to", "limit", "cursor", "sort", "resource", "format", "left", "right", "classification", "state"]);
  for (const [key, value] of url.searchParams) {
    if (!allowed.has(key) || url.searchParams.getAll(key).length !== 1 || value.length > 512) throw new Error();
    if (key === "limit" && (!/^\d+$/.test(value) || +value < 1 || +value > 1000)) throw new Error();
    if (["date_from", "date_to"].includes(key) &&
        (!/^\d{4}-\d\d-\d\d$/.test(value) || !Number.isFinite(Date.parse(value)) ||
         new Date(value).toISOString().slice(0, 10) !== value)) throw new Error();
    if (key === "target_country" && !/^[A-Z]{2}$/.test(value)) throw new Error();
    if (key === "metric" && !["median", "p90", "minimum", "hops"].includes(value)) throw new Error();
    if (key === "sort" && !["date_asc", "date_desc"].includes(value)) throw new Error();
  }
  const from = url.searchParams.get("date_from"), to = url.searchParams.get("date_to");
  if (from && to && (Date.parse(to) < Date.parse(from) || Date.parse(to) - Date.parse(from) > 365 * 86400000)) throw new Error();
}
async function admin(request: Request, env: RuntimeEnv, url: URL): Promise<Response> {
  if (!await authorized(request, env)) return error(401, "unauthorized");
  if (url.search) return error(400, "invalid_query");
  if (request.method === "POST" && url.pathname === "/admin/runs") {
    let body: unknown;
    try { body = await readJSON(request, 8192); } catch { return error(400, "invalid_body"); }
    if (!object(body) || typeof body.datasetId !== "string") return error(400, "invalid_body");
    const dataset = await env.DB.prepare("SELECT id FROM datasets WHERE id = ?").bind(body.datasetId).first();
    if (!dataset) return error(404, "unknown_dataset");
    let parameters;
    try { parameters = validateParameters(body.datasetId, body.parameters ?? {}); } catch { return error(400, "invalid_parameters"); }
    const id = crypto.randomUUID(), timestamp = now();
    try {
      await env.DB.prepare("INSERT INTO processing_runs (id,dataset_id,parameters_json,status,created_at_utc,updated_at_utc) VALUES (?,?,?,'queued',?,?)")
        .bind(id, body.datasetId, JSON.stringify(parameters), timestamp, timestamp).run();
    } catch { return error(409, "dataset_run_active"); }
    try { await env.JOBS.send({ runId: id, stage: "source-ingestion" } satisfies Job); }
    catch { return json({ error: "queue_unavailable", runId: id }, 503); }
    return json({ runId: id, status: "queued" }, 202);
  }
  const match = /^\/admin\/runs\/([0-9a-f-]+)(\/resume)?$/.exec(url.pathname);
  if (!match || !validId(match[1])) return error(404, "not_found");
  const run = await env.DB.prepare("SELECT id,status FROM processing_runs WHERE id = ?")
    .bind(match[1]).first<{ id: string; status: string }>();
  if (!run) return error(404, "unknown_run");
  if (request.method === "GET" && !match[2]) return json(run);
  if (request.method !== "POST" || !match[2]) return error(405, "method_not_allowed");
  if (run.status === "published") return error(409, "already_published");
  const completed = await env.DB.prepare("SELECT stage FROM run_stages WHERE run_id = ?")
    .bind(run.id).all<{ stage: string }>();
  const next = stages.find(stage => !completed.results.some(r => r.stage === stage)) ?? "artifact-publication";
  try {
    await env.DB.prepare("UPDATE processing_runs SET status = 'queued', updated_at_utc = ? WHERE id = ?")
      .bind(now(), run.id).run();
  } catch { return error(409, "dataset_run_active"); }
  await env.JOBS.send({ runId: run.id, stage: next } satisfies Job);
  return json({ runId: run.id, stage: next }, 202);
}
async function gateway(request: Request, env: RuntimeEnv, ctx: ExecutionContext, url: URL): Promise<Response> {
  if (request.method !== "GET") return error(405, "method_not_allowed");
  const endpoint = url.pathname.slice("/api/v1/".length);
  const route = resolveRoute(endpoint);
  if (!route) return error(404, "not_found");
  try { validateQuery(url); } catch { return error(400, "invalid_query"); }
  const dataset = url.searchParams.get("dataset") ?? "geocables-daily";
  url.searchParams.delete("dataset");
  const active = await env.DB.prepare(
    "SELECT s.id,s.manifest_json FROM datasets d JOIN snapshots s ON s.id = d.active_snapshot_id WHERE d.id = ?"
  ).bind(dataset).first<{ id: string; manifest_json: string }>();
  if (!active) return error(503, "snapshot_unavailable");
  const manifest = JSON.parse(active.manifest_json) as { artifacts: Record<string, string> };
  const key = manifest.artifacts[endpoint];
  if (!url.search && key && endpoints.has(endpoint)) {
    const cacheURL = new URL(request.url);
    cacheURL.pathname = `/cache/${active.id}/${endpoint}`;
    cacheURL.search = "";
    const cacheKey = new Request(cacheURL.toString());
    const cached = await caches.default.match(cacheKey);
    if (cached) return cached;
    const artifact = await env.ARTIFACTS.get(key);
    if (!artifact) return error(503, "artifact_unavailable");
    if (artifact.size > 32_000_000) { await artifact.body.cancel(); return error(503, "artifact_too_large"); }
    const response = new Response(artifact.body, { headers: {
      "Content-Type": "application/json", "Cache-Control": "public, max-age=60",
      "X-Snapshot-Id": active.id, "ETag": artifact.httpEtag,
    } });
    ctx.waitUntil(caches.default.put(cacheKey, response.clone()));
    return response;
  }
  if (!env.COMPUTE_URL || !env.COMPUTE_TOKEN) return error(503, "compute_unavailable");
  const upstream = new URL(`${computeURL(env)}/api/v1/${endpoint}`);
  upstream.search = url.search;
  const headers = computeHeaders(env);
  headers.set("X-Observatory-Dataset", dataset);
  headers.set("X-Observatory-Snapshot", active.id);
  const response = await fetch(upstream, { headers, redirect: "manual", signal: AbortSignal.timeout(30000) });
  return new Response(response.body, { status: response.status, headers: {
    "Content-Type": response.headers.get("Content-Type") ?? "application/json", "Cache-Control": "no-store", "X-Snapshot-Id": active.id,
    ...(response.headers.has("Content-Disposition") ? { "Content-Disposition": response.headers.get("Content-Disposition")! } : {}),
    ...(response.headers.has("X-Next-Cursor") ? { "X-Next-Cursor": response.headers.get("X-Next-Cursor")! } : {}),
  } });
}
export default {
  async fetch(request: Request, env: RuntimeEnv, ctx: ExecutionContext): Promise<Response> {
    try {
      const url = new URL(request.url);
      if (url.pathname === "/health" && request.method === "GET") {
        await env.DB.prepare("SELECT 1").first();
        return json({ status: "ok" });
      }
      if (url.pathname.startsWith("/admin/")) return await admin(request, env, url);
      if (url.pathname.startsWith("/api/v1/")) return await gateway(request, env, ctx, url);
      return error(404, "not_found");
    } catch (cause) {
      console.error(JSON.stringify({ event: "request_failed", error: String(cause) }));
      return error(503, "service_unavailable");
    }
  },
  async queue(batch: MessageBatch<unknown>, env: RuntimeEnv): Promise<void> {
    for (const message of batch.messages) {
      try {
        const body = message.body;
        if (!object(body) || typeof body.runId !== "string" || typeof body.stage !== "string" ||
            !validId(body.runId) || !stages.some(stage => stage === body.stage)) {
          console.error(JSON.stringify({ event: "invalid_job", id: message.id }));
          message.ack();
          continue;
        }
        await processJob(env, body as Job);
        message.ack();
      } catch (cause) {
        console.error(JSON.stringify({ event: "job_failed", id: message.id, attempts: message.attempts, error: String(cause) }));
        if (message.attempts >= 6 && object(message.body) && typeof message.body.runId === "string" && validId(message.body.runId)) {
          await env.DB.prepare("UPDATE processing_runs SET status = 'failed', updated_at_utc = ? WHERE id = ? AND status != 'published'")
            .bind(now(), message.body.runId).run();
        }
        message.retry();
      }
    }
  },
};
