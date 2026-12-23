import { setupLoadContext } from "../flows/auth.js";
import {
  callCategories,
  callCreateComment,
  callCreateTicket,
  callSummary,
  callTicketCard,
  callTicketsFiltered,
  callTicketsList,
  callUpdateStatus,
} from "../scenarios/mixed.js";

export const options = {
  setupTimeout: "120s",
  vus: 1,
  iterations: 1,
  thresholds: {
    "http_req_failed{operation:smoke}": ["rate==0"],
  },
};

export function setup() {
  return setupLoadContext();
}

export default function (data) {
  callTicketsList(data, "smoke", 0);
  callTicketsFiltered(data, "smoke", 0);
  callTicketCard(data, "smoke");
  callCategories(data, "smoke");
  callCreateComment(data, "smoke", 0);
  callCreateTicket(data, "smoke", 0);
  callUpdateStatus(data, "smoke", 0);
  callSummary(data, "smoke");
}
