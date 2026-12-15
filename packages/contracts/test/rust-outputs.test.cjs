const test = require("node:test");
const assert = require("node:assert/strict");
const { mkdtempSync, writeFileSync, readFileSync, rmSync } = require("node:fs");
const { tmpdir } = require("node:os");
const path = require("node:path");
const { spawnSync } = require("node:child_process");
const { validateContract } = require("../index.cjs");

test("Rust analytical reports satisfy shared contracts", () => {
  const dir = mkdtempSync(path.join(tmpdir(), "observatory-contracts-"));
  const root = path.resolve(__dirname, "../../..");
  function run(bin, input, contract) {
    const output = path.join(dir, bin + ".json");
    const result = spawnSync("cargo", ["run", "--quiet", "--locked", "--manifest-path",
      path.join(root, "analytics/Cargo.toml"), "--bin", bin, "--", input, output],
      { cwd: root, encoding: "utf8", timeout: 180000 });
    assert.equal(result.status, 0, result.stderr || result.error?.message);
    const report = JSON.parse(readFileSync(output, "utf8"));
    const validation = validateContract(contract, report);
    assert.equal(validation.valid, true, JSON.stringify(validation.errors.slice(0, 4)));
    return report;
  }
  try {
    const csv = path.join(dir, "latency.csv");
    let rows = "observation_date_utc,probe_id,probe_country,target,target_country,samples,median_rtt_ms,p90_rtt_ms,minimum_rtt_ms,average_hops,target_recheck\n";
    for (let day = 1; day <= 12; day++) {
      const median = day <= 6 ? 40 : 100;
      rows += `2026-01-${String(day).padStart(2, "0")},p,DE,target,US,20,${median},${median+20},20,8,false\n`;
    }
    writeFileSync(csv, rows);
    const analysis = run("analyze", csv, "RustAnalysis");
    assert.ok(analysis.anomalies.length > 0);
    assert.ok(analysis.advanced_detectors.signals.length > 0);
    const traces = path.join(dir, "traces.jsonl");
    const trace = { measurement_id: 1, probe_id: 2, timestamp_utc: "2026-01-01T00:00:00Z",
      address_family: 4, target: "target", destination_ip: "192.0.2.1", protocol: "ICMP",
      hops: [{ position: 1, responses: [{ address: "192.0.2.2", timeout: false }] }] };
    writeFileSync(traces, JSON.stringify(trace) + "\n" + JSON.stringify({
      ...trace, timestamp_utc: "2026-01-02T00:00:00Z",
      hops: [{ position: 1, responses: [{ address: "192.0.2.3", timeout: false }] }]
    }) + "\n");
    const paths = run("analyze_traceroutes", traces, "RustPathReport");
    assert.ok(paths.path_changes.length > 0);
    const exits = path.join(dir, "exits.jsonl");
    writeFileSync(exits, JSON.stringify({ observation_date_utc: "2026-01-01T00:00:00Z",
      probe_country: "DE", probe_id: "p", exit_asn: "AS64500", exit_network: "network",
      traces: 10, share_pct: 100 }) + "\n");
    run("analyze_exit_networks", exits, "RustExitReport");
  } finally { rmSync(dir, { recursive: true, force: true }); }
});
