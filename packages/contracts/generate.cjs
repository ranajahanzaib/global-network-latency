const fs = require("node:fs/promises");
const path = require("node:path");
const { compile } = require("json-schema-to-typescript");
const Ajv = require("ajv");
const addFormats = require("ajv-formats");
const standaloneCode = require("ajv/dist/standalone").default;
const schema = require("./schema.json");

async function main() {
  const types = await compile(schema, "ObservatoryContracts", {
    bannerComment: "/* Generated from schema.json. Run pnpm generate to update. */",
    additionalProperties: false,
  });
  const declarations = `
export interface ContractValidation {
  valid: boolean;
  errors: Array<{ instancePath: string; schemaPath: string; keyword: string; params: Record<string, unknown>; message?: string }>;
}
export declare function validateContract(name: keyof ObservatoryContracts, value: unknown): ContractValidation;
export declare function parseApiResponse<T = unknown>(endpoint: string, value: unknown): ApiEnvelope & { data: T };
export declare const endpoints: Readonly<Record<string, string>>;
export declare function resolveEndpoint(endpoint: string): string | undefined;
`;
  const ajv = new Ajv({ allErrors: true, strict: true, code: { source: true } });
  addFormats(ajv);
  ajv.addSchema(schema);
  const refs = Object.fromEntries(Object.keys(schema.definitions).map(
    (name) => [name, schema.$id + "#/definitions/" + name]
  ));
  const validators = "/* Generated from schema.json. Run pnpm generate to update. */\n" + standaloneCode(ajv, refs) + "\n";
  for (const [name, output] of [["index.d.ts", types + declarations], ["validators.cjs", validators]]) {
    const file = path.join(__dirname, name);
    if (process.argv.includes("--check")) {
      if (await fs.readFile(file, "utf8") !== output) throw new Error(name + " is out of date");
    } else await fs.writeFile(file, output);
  }
}

main().catch((error) => { console.error(error.message); process.exitCode = 1; });
