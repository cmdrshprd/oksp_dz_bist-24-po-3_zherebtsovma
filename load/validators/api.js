import { check } from "k6";
import http from "k6/http";
import { Counter, Trend } from "k6/metrics";

export const businessConflicts = new Counter("business_conflicts");

// Expected 409 Conflict is permitted ONLY on mutations governed by ticket lifecycle rules.
export const expectedConflictCallback = http.expectedStatuses(200, 201, 409);

const endpointDurTrends = {
  tickets_list: new Trend("ep_dur_tickets_list", true),
  tickets_filtered: new Trend("ep_dur_tickets_filtered", true),
  ticket_card: new Trend("ep_dur_ticket_card", true),
  categories: new Trend("ep_dur_categories", true),
  create_comment: new Trend("ep_dur_create_comment", true),
  create_ticket: new Trend("ep_dur_create_ticket", true),
  update_status: new Trend("ep_dur_update_status", true),
  summary: new Trend("ep_dur_summary", true),
};

const endpointDbTrends = {
  tickets_list: new Trend("ep_db_tickets_list", true),
  tickets_filtered: new Trend("ep_db_tickets_filtered", true),
  ticket_card: new Trend("ep_db_ticket_card", true),
  categories: new Trend("ep_db_categories", true),
  create_comment: new Trend("ep_db_create_comment", true),
  create_ticket: new Trend("ep_db_create_ticket", true),
  update_status: new Trend("ep_db_update_status", true),
  summary: new Trend("ep_db_summary", true),
};

function readDbTimeMs(headers) {
  if (!headers) {
    return NaN;
  }
  const direct = headers["X-Db-Time-Ms"] || headers["X-DB-Time-Ms"] || headers["x-db-time-ms"];
  if (direct !== undefined) {
    return parseFloat(Array.isArray(direct) ? direct[0] : direct);
  }
  for (const key of Object.keys(headers)) {
    if (key.toLowerCase() === "x-db-time-ms") {
      const val = headers[key];
      return parseFloat(Array.isArray(val) ? val[0] : val);
    }
  }
  return NaN;
}

export function recordEndpointMetrics(endpoint, res) {
  const durTrend = endpointDurTrends[endpoint];
  if (durTrend) {
    durTrend.add(res.timings.duration);
  }
  const dbMs = readDbTimeMs(res.headers);
  const dbTrend = endpointDbTrends[endpoint];
  if (dbTrend && Number.isFinite(dbMs)) {
    dbTrend.add(dbMs);
  }
  if (res.status === 409) {
    businessConflicts.add(1);
  }
}

export function checkTicketsList(res) {
  return check(res, {
    "tickets list: status 200": (r) => r.status === 200,
    "tickets list: has items array": (r) => {
      try {
        const body = r.json();
        return body && Array.isArray(body.items) && typeof body.total === "number";
      } catch (_) {
        return false;
      }
    },
  });
}

export function checkTicketCard(res) {
  return check(res, {
    "ticket card: status 200": (r) => r.status === 200,
    "ticket card: has category and comments": (r) => {
      try {
        const body = r.json();
        return body && body.category && Array.isArray(body.comments);
      } catch (_) {
        return false;
      }
    },
  });
}

export function checkCategories(res) {
  return check(res, {
    "categories: status 200": (r) => r.status === 200,
    "categories: has items array": (r) => {
      try {
        const body = r.json();
        return body && Array.isArray(body.items);
      } catch (_) {
        return false;
      }
    },
  });
}

export function checkCreateComment(res) {
  return check(res, {
    "create comment: status 201 or 409": (r) => r.status === 201 || r.status === 409,
  });
}

export function checkCreateTicket(res) {
  return check(res, {
    "create ticket: status 201": (r) => r.status === 201,
    "create ticket: status is new": (r) => {
      try {
        const body = r.json();
        return body && body.status === "new" && typeof body.id === "number";
      } catch (_) {
        return false;
      }
    },
  });
}

export function checkUpdateStatus(res) {
  return check(res, {
    "update status: status 200 or 409": (r) => r.status === 200 || r.status === 409,
  });
}

export function checkSummary(res) {
  return check(res, {
    "summary: status 200": (r) => r.status === 200,
    "summary: has total_tickets > 0": (r) => {
      try {
        const body = r.json();
        return body && Array.isArray(body.categories) && body.total_tickets > 0;
      } catch (_) {
        return false;
      }
    },
  });
}
