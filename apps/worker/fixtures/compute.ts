// Local fixture processor. It accepts only the synthetic daily fixture.
interface FixtureEnv { ARTIFACTS: R2Bucket }
export default {
  async fetch(request: Request, env: FixtureEnv): Promise<Response> {
    if (request.method !== "POST" || new URL(request.url).pathname !== "/jobs" ||
        request.headers.get("Authorization") !== "Bearer local-compute-token") return new Response(null, { status: 403 });
    const body = await request.json() as { runId: string; stage: string; inputKey: string; datasetId: string };
    if (!/^[0-9a-f-]{36}$/.test(body.runId) || body.datasetId !== "geocables-daily" ||
        !["normalization", "metadata-enrichment", "analytics-processing", "incident-reconciliation"].includes(body.stage) ||
        !body.inputKey.startsWith(`runs/${body.runId}/`)) return new Response(null, { status: 400 });
    const input = await env.ARTIFACTS.get(body.inputKey);
    if (!input || input.size > 8192) return new Response(null, { status: 400 });
    const outputKey = `runs/${body.runId}/${body.stage}`;
    const result: { outputKey: string; artifacts?: Record<string, string>; incidents?: unknown[] } = { outputKey };
    if (body.stage === "normalization") {
      const lines = (await input.text()).trim().split("\n");
      if (lines.length !== 2 || !lines[0].startsWith("observation_date,")) return new Response(null, { status: 400 });
      await env.ARTIFACTS.put(outputKey, JSON.stringify({ fixture: true, rows: lines.length - 1 }));
    } else {
      const previous = await input.text();
      await env.ARTIFACTS.put(outputKey, previous);
      if (body.stage === "analytics-processing") {
        const key = `runs/${body.runId}/sources.json`;
        const envelope = {
          data: [{ id: "geocables", name: "GeoCables", available: true, analysis_report: "fixture", coverage_report: "fixture" }],
          snapshot_id: body.runId, generated_at_utc: new Date().toISOString(),
          sources: ["GeoCables"], warnings: ["Synthetic local fixture"],
        };
        await env.ARTIFACTS.put(key, JSON.stringify(envelope));
        result.artifacts = { sources: key };
      }
      if (body.stage === "incident-reconciliation") result.incidents = [];
    }
    return Response.json(result);
  },
};
