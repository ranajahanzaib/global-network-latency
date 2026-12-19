const test = require("node:test");
const assert = require("node:assert/strict");
const schema = require("../schema.json");
const fixtures = require("./fixtures/canonical.json");
const { validateContract, parseApiResponse, endpoints, resolveEndpoint } = require("../index.cjs");

test("all canonical entities validate and reject incomplete or unknown fields", () => {
  assert.equal(Object.keys(fixtures).length, 22);
  for (const [name, record] of Object.entries(fixtures)) {
    assert.equal(validateContract(name, record).valid, true, name);
    const { id, ...withoutId } = record;
    assert.equal(validateContract(name, withoutId).valid, false, name);
    assert.equal(validateContract(name, { ...record, unexpected: true }).valid, false, name);
  }
});

test("timestamps, nulls and measurement bounds are enforced", () => {
  const observation = fixtures.LatencyObservation;
  assert.equal(validateContract("LatencyObservation", { ...observation, rtt_ms: null }).valid, true);
  assert.equal(validateContract("LatencyObservation", { ...observation, rtt_ms: -1 }).valid, false);
  assert.equal(validateContract("LatencyObservation", { ...observation, observed_at_utc: "2026-01-01T01:00:00+01:00" }).valid, false);
  assert.equal(validateContract("MeasurementPoint", { ...fixtures.MeasurementPoint, latitude: 91 }).valid, false);
  assert.equal(validateContract("ExitNetworkObservation", { ...fixtures.ExitNetworkObservation, share_pct: 101 }).valid, false);
  assert.throws(() => validateContract("Unknown", {}));
});

test("every endpoint resolves to a generated contract and rejects invalid responses", () => {
  for (const [endpoint, name] of Object.entries(endpoints)) {
    assert.ok(schema.definitions[name], endpoint);
    assert.throws(() => parseApiResponse(endpoint, {}));
  }
  assert.deepEqual(parseApiResponse("sources?limit=1", { data: [] }), { data: [] });
  assert.throws(() => parseApiResponse("sources", { data: [{ id: "geocables" }] }));
  assert.throws(() => parseApiResponse("map/coverage", { data: [{ country_code: "DE", measurement_points: -1, observations: 1 }] }));
  assert.deepEqual(parseApiResponse("map/coverage", { data: [{ country_code: null, measurement_points: 1, observations: 2 }] }).data.length, 1);
  assert.throws(() => parseApiResponse("missing", { data: [] }));
});

test("resource routes resolve templates and validate their response", () => {
  assert.equal(resolveEndpoint("paths/changes"), "paths/changes");
  assert.equal(resolveEndpoint("paths/ripe-atlas%7C1/history?limit=2"), "paths/{id}/history");
  assert.equal(resolveEndpoint("incidents/abc/recovery"), "incidents/{id}/recovery");
  assert.equal(resolveEndpoint("paths/a/unknown"), undefined);
  const response = { data: { resource: "path/history", items: [], summary: {} } };
  assert.deepEqual(parseApiResponse("paths/abc/history", response), response);
  assert.throws(() => parseApiResponse("paths/abc/history", { data: { items: [] } }));
});
