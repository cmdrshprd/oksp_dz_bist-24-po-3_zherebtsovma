import { buildOpenStepOptions } from "../config.js";
import { setupHeavyContext } from "../flows/auth.js";
import { runHeavyStep } from "../scenarios/heavy.js";

export const options = buildOpenStepOptions("heavy");

export function setup() {
  return setupHeavyContext();
}

export default function (data) {
  runHeavyStep(data);
}
