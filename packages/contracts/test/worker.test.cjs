const test = require("node:test");
const assert = require("node:assert/strict");
const path = require("node:path");
const vm = require("node:vm");
const { buildSync } = require("esbuild");

test("validators bundle for a Worker without dynamic code generation", () => {
  const bundle = buildSync({ entryPoints: [path.join(__dirname, "../index.cjs")],
    bundle: true, write: false, platform: "browser", format: "iife", globalName: "Contracts" });
  const context = vm.createContext({ structuredClone }, { codeGeneration: { strings: false, wasm: false } });
  vm.runInContext(bundle.outputFiles[0].text, context);
  assert.equal(vm.runInContext('Contracts.validateContract("ApiHealth", {status:"ok", service:"api", generated_at_utc:"2026-01-01T00:00:00Z"}).valid', context), true);
  assert.equal(vm.runInContext('Contracts.validateContract("ApiHealth", {}).valid', context), false);
});
