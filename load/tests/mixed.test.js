import { buildOpenStepOptions } from "../config.js";
import { setupLoadContext } from "../flows/auth.js";
import { runMixedStep } from "../scenarios/mixed.js";

export const options = buildOpenStepOptions("mixed");

export function setup() {
  return setupLoadContext();
}

export default function (data) {
  runMixedStep(data);
}
