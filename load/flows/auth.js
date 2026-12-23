import encoding from "k6/encoding";
import http from "k6/http";
import { AUTH_EMAIL, AUTH_PASSWORD, BASE_URL, BENCH_METRICS, REQUEST_TIMEOUT } from "../config.js";

export function makeAuthHeader() {
  return `Basic ${encoding.b64encode(`${AUTH_EMAIL}:${AUTH_PASSWORD}`)}`;
}

export function buildHeaders(authHeader, isJson = false) {
  const headers = {
    Authorization: authHeader,
  };
  if (isJson) {
    headers["Content-Type"] = "application/json";
  }
  if (BENCH_METRICS === "1") {
    headers["X-Bench-Metrics"] = "1";
  }
  return headers;
}

function setupGet(url, authHeader) {
  return http.get(url, {
    headers: buildHeaders(authHeader, false),
    timeout: REQUEST_TIMEOUT,
    tags: { operation: "setup" },
  });
}

function fetchTicketIds(authHeader, query) {
  const res = setupGet(`${BASE_URL}/api/tickets?${query}`, authHeader);
  if (res.status !== 200) {
    throw new Error(`setup failed fetching tickets (${query}): status=${res.status} body=${res.body}`);
  }
  const body = res.json();
  if (!body || !Array.isArray(body.items)) {
    throw new Error(`setup invalid tickets payload (${query})`);
  }
  return body.items.map((item) => item.id);
}

export function setupHeavyContext() {
  const authHeader = makeAuthHeader();
  const meRes = setupGet(`${BASE_URL}/api/me`, authHeader);
  if (meRes.status !== 200) {
    throw new Error(`setup login /api/me failed: status=${meRes.status} body=${meRes.body}`);
  }
  const me = meRes.json();
  if (!me || me.role !== "agent") {
    throw new Error(`setup expected agent role, got: ${me && me.role}`);
  }
  return { authHeader };
}

export function setupLoadContext() {
  const base = setupHeavyContext();
  const authHeader = base.authHeader;

  const catRes = setupGet(`${BASE_URL}/api/categories`, authHeader);
  if (catRes.status !== 200) {
    throw new Error(`setup /api/categories failed: status=${catRes.status}`);
  }
  const catBody = catRes.json();
  const categoryIds = (catBody && Array.isArray(catBody.items))
    ? catBody.items.map((c) => c.id)
    : [];
  if (categoryIds.length === 0) {
    throw new Error("setup found no categories");
  }

  // Reserve page 1 of in_progress exclusively for comments so status updates never close them.
  const commentPool = fetchTicketIds(authHeader, "status=in_progress&page=1&size=100");
  if (commentPool.length === 0) {
    throw new Error("setup found no in_progress tickets for commentPool");
  }

  // Collect up to 300 'new' tickets for new -> in_progress transitions.
  let newPool = [];
  for (let p = 1; p <= 3; p += 1) {
    const ids = fetchTicketIds(authHeader, `status=new&page=${p}&size=100`);
    newPool = newPool.concat(ids);
  }
  if (newPool.length === 0) {
    throw new Error("setup found no new tickets for newPool");
  }

  // Collect up to 300 'in_progress' tickets from pages 2-4 (disjoint from commentPool).
  let closePool = [];
  for (let p = 2; p <= 4; p += 1) {
    const ids = fetchTicketIds(authHeader, `status=in_progress&page=${p}&size=100`);
    closePool = closePool.concat(ids);
  }
  if (closePool.length === 0) {
    throw new Error("setup found no in_progress tickets for closePool");
  }

  const totalRes = setupGet(`${BASE_URL}/api/tickets?page=1&size=1`, authHeader);
  let maxTicketId = 60000;
  if (totalRes.status === 200) {
    const totalBody = totalRes.json();
    if (totalBody && typeof totalBody.total === "number" && totalBody.total > 0) {
      maxTicketId = totalBody.total;
    }
  }

  return {
    authHeader,
    categoryIds,
    commentPool,
    newPool,
    closePool,
    maxTicketId,
  };
}
