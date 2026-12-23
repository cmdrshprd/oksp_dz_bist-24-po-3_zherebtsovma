import http from "k6/http";
import { BASE_URL, REQUEST_TIMEOUT } from "../config.js";
import { buildHeaders } from "../flows/auth.js";
import { checkSummary, recordEndpointMetrics } from "../validators/api.js";

export function runHeavyStep(data) {
  const res = http.get(`${BASE_URL}/api/summary`, {
    headers: buildHeaders(data.authHeader, false),
    timeout: REQUEST_TIMEOUT,
    tags: { operation: "heavy", endpoint: "summary" },
  });
  checkSummary(res);
  recordEndpointMetrics("summary", res);
  return res;
}
