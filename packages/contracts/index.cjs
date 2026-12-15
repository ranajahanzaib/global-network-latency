const validators = require("./validators.cjs");

function validateContract(name, value) {
  if (!Object.hasOwn(validators, name)) throw new Error("Unknown contract: " + name);
  const validate = validators[name];
  const valid = validate(value);
  return { valid, errors: valid ? [] : structuredClone(validate.errors || []) };
}

const endpoints = require("./endpoints.json");

function parseApiResponse(endpoint, value) {
  const name = endpoints[endpoint.split("?")[0]];
  if (!name) throw new Error("Unknown API endpoint: " + endpoint);
  if (!validateContract(name, value).valid) throw new Error("Invalid API response for " + endpoint.split("?")[0]);
  return value;
}

module.exports = { validateContract, parseApiResponse, endpoints };
