import exec from "k6/execution";
import http from "k6/http";
import { BASE_URL, REQUEST_TIMEOUT } from "../config.js";
import { buildHeaders } from "../flows/auth.js";
import {
  checkCategories,
  checkCreateComment,
  checkCreateTicket,
  checkSummary,
  checkTicketCard,
  checkTicketsList,
  checkUpdateStatus,
  expectedConflictCallback,
  recordEndpointMetrics,
} from "../validators/api.js";

const STATUSES = ["new", "in_progress", "closed"];

function getParams(authHeader, operationTag, endpoint) {
  return {
    headers: buildHeaders(authHeader, false),
    timeout: REQUEST_TIMEOUT,
    tags: { operation: operationTag, endpoint },
  };
}

function postParams(authHeader, operationTag, endpoint, allowConflict) {
  const params = {
    headers: buildHeaders(authHeader, true),
    timeout: REQUEST_TIMEOUT,
    tags: { operation: operationTag, endpoint },
  };
  if (allowConflict) {
    params.responseCallback = expectedConflictCallback;
  }
  return params;
}

export function callTicketsList(data, operationTag, iter) {
  const page = 1 + (iter % 5);
  const res = http.get(
    `${BASE_URL}/api/tickets?page=${page}&size=20`,
    getParams(data.authHeader, operationTag, "tickets_list"),
  );
  checkTicketsList(res);
  recordEndpointMetrics("tickets_list", res);
  return res;
}

export function callTicketsFiltered(data, operationTag, iter) {
  const status = STATUSES[iter % STATUSES.length];
  const categoryId = data.categoryIds[iter % data.categoryIds.length];
  const res = http.get(
    `${BASE_URL}/api/tickets?page=1&size=20&status=${status}&category_id=${categoryId}`,
    getParams(data.authHeader, operationTag, "tickets_filtered"),
  );
  checkTicketsList(res);
  recordEndpointMetrics("tickets_filtered", res);
  return res;
}

export function callTicketCard(data, operationTag) {
  const id = 1 + Math.floor(Math.random() * data.maxTicketId);
  const res = http.get(
    `${BASE_URL}/api/tickets/${id}`,
    getParams(data.authHeader, operationTag, "ticket_card"),
  );
  checkTicketCard(res);
  recordEndpointMetrics("ticket_card", res);
  return res;
}

export function callCategories(data, operationTag) {
  const res = http.get(
    `${BASE_URL}/api/categories`,
    getParams(data.authHeader, operationTag, "categories"),
  );
  checkCategories(res);
  recordEndpointMetrics("categories", res);
  return res;
}

export function callCreateComment(data, operationTag, iter) {
  const ticketId = data.commentPool[iter % data.commentPool.length];
  const payload = JSON.stringify({
    body: `Комментарий нагрузочного теста #${iter}`,
  });
  const res = http.post(
    `${BASE_URL}/api/tickets/${ticketId}/comments`,
    payload,
    postParams(data.authHeader, operationTag, "create_comment", true),
  );
  checkCreateComment(res);
  recordEndpointMetrics("create_comment", res);
  return res;
}

export function callCreateTicket(data, operationTag, iter) {
  const categoryId = data.categoryIds[iter % data.categoryIds.length];
  const payload = JSON.stringify({
    title: `Нагрузочная заявка #${iter}`,
    description: `Описание заявки, созданной k6 на итерации ${iter}`,
    category_id: categoryId,
  });
  const res = http.post(
    `${BASE_URL}/api/tickets`,
    payload,
    postParams(data.authHeader, operationTag, "create_ticket", false),
  );
  checkCreateTicket(res);
  recordEndpointMetrics("create_ticket", res);
  return res;
}

export function callUpdateStatus(data, operationTag, iter) {
  const isPromote = iter % 2 === 0;
  const idx = Math.floor(iter / 2);
  let ticketId;
  let targetStatus;
  if (isPromote) {
    ticketId = data.newPool[idx % data.newPool.length];
    targetStatus = "in_progress";
  } else {
    ticketId = data.closePool[idx % data.closePool.length];
    targetStatus = "closed";
  }
  const payload = JSON.stringify({ status: targetStatus });
  const res = http.patch(
    `${BASE_URL}/api/tickets/${ticketId}/status`,
    payload,
    postParams(data.authHeader, operationTag, "update_status", true),
  );
  checkUpdateStatus(res);
  recordEndpointMetrics("update_status", res);
  return res;
}

export function callSummary(data, operationTag) {
  const res = http.get(
    `${BASE_URL}/api/summary`,
    getParams(data.authHeader, operationTag, "summary"),
  );
  checkSummary(res);
  recordEndpointMetrics("summary", res);
  return res;
}

// Locked load profile (sum of weights = 100):
// tickets_list: 25, tickets_filtered: 15, ticket_card: 25, categories: 10,
// create_comment: 12, create_ticket: 5, update_status: 6, summary: 2.
export function runMixedStep(data) {
  const iter = exec.scenario.iterationInTest;
  const r = Math.floor(Math.random() * 100);

  if (r < 25) {
    return callTicketsList(data, "mixed", iter);
  }
  if (r < 40) {
    return callTicketsFiltered(data, "mixed", iter);
  }
  if (r < 65) {
    return callTicketCard(data, "mixed");
  }
  if (r < 75) {
    return callCategories(data, "mixed");
  }
  if (r < 87) {
    return callCreateComment(data, "mixed", iter);
  }
  if (r < 92) {
    return callCreateTicket(data, "mixed", iter);
  }
  if (r < 98) {
    return callUpdateStatus(data, "mixed", iter);
  }
  return callSummary(data, "mixed");
}
