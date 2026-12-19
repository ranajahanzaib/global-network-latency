const validators = require("./validators.cjs");

function validateContract(name, value) {
  if (!Object.hasOwn(validators, name)) throw new Error("Unknown contract: " + name);
  const validate = validators[name];
  const valid = validate(value);
  return { valid, errors: valid ? [] : structuredClone(validate.errors || []) };
}

const endpoints = require("./endpoints.json");

function resolveEndpoint(endpoint) {
  const route = endpoint.split("?")[0];
  if (Object.hasOwn(endpoints, route)) return route;
  const parts = route.split("/");
  return Object.keys(endpoints).find(pattern => {
    const template = pattern.split("/");
    return template.length === parts.length && template.every((segment, i) =>
      segment.startsWith("{") && segment.endsWith("}")
        ? parts[i].length > 0 && parts[i].length <= 512 : segment === parts[i]);
  });
}

function parseApiResponse(endpoint, value) {
  const name = endpoints[resolveEndpoint(endpoint)];
  if (!name) throw new Error("Unknown API endpoint: " + endpoint);
  if (!validateContract(name, value).valid) throw new Error("Invalid API response for " + endpoint.split("?")[0]);
  return value;
}

module.exports = { validateContract, parseApiResponse, endpoints, resolveEndpoint };
