export const BASE_URL = (__ENV.BASE_URL || "http://app:8080").replace(/\/+$/, "");
export const AUTH_EMAIL = __ENV.AUTH_EMAIL || "demo_agent@matvey.local";
export const AUTH_PASSWORD = __ENV.AUTH_PASSWORD || "demo123";
export const RATE = Number(__ENV.RATE || "2");
export const DURATION = __ENV.DURATION || "30s";
export const LIMIT_MS = Number(__ENV.LIMIT_MS || "500");
export const REQUEST_TIMEOUT = __ENV.REQUEST_TIMEOUT || "30s";
export const BENCH_METRICS = __ENV.BENCH_METRICS !== undefined ? __ENV.BENCH_METRICS : "1";

const DEFAULT_PRE_VUS = Math.max(20, Math.ceil(RATE * 4));
const DEFAULT_MAX_VUS = Math.max(100, Math.ceil(RATE * 20));

export const PRE_ALLOCATED_VUS = __ENV.PRE_ALLOCATED_VUS
  ? Number(__ENV.PRE_ALLOCATED_VUS)
  : DEFAULT_PRE_VUS;
export const MAX_VUS = __ENV.MAX_VUS
  ? Number(__ENV.MAX_VUS)
  : Math.max(PRE_ALLOCATED_VUS, DEFAULT_MAX_VUS);

export function buildOpenStepOptions(operationTag) {
  return {
    setupTimeout: "120s",
    scenarios: {
      step: {
        executor: "constant-arrival-rate",
        // timeUnit: 10s allows fractional RPS (e.g. 0.5, 1.5, 2.5) with integer rate.
        rate: Math.max(1, Math.round(RATE * 10)),
        timeUnit: "10s",
        duration: DURATION,
        preAllocatedVUs: PRE_ALLOCATED_VUS,
        maxVUs: MAX_VUS,
      },
    },
    thresholds: {
      [`http_req_duration{operation:${operationTag}}`]: [`p(95)<${LIMIT_MS}`],
      [`http_req_failed{operation:${operationTag}}`]: ["rate<0.01"],
    },
  };
}
