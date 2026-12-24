// Following the admin accounts given with new instances: which instances were
// created with one, and saying how setting it up ended. The words are in
// admin-report.js; this keeps what is still to be said and asks the server
// (GET /api/instances/{name}/setup).
import { adminReport, watchAdmin } from "./admin-report.js";
import { readJSON } from "../util/http-error.js";
import { apiFetch, instancePath } from "./api.js";

export function createAdminFollowUp({ notify }) {
  // the instances created with an admin account: when their setup ends
  // without word of it, the server restarted and the details were dropped
  const asked = new Set();
  // those whose result is being waited for after a start
  const followed = new Set();

  let session = 0; // the log-outs so far: what an earlier session follows ends

  function say(name, report) {
    if (report.error) notify.setError(report.error);
    if (report.success) notify.setSuccess(report.success);
    if (report.settled) asked.delete(name);
  }

  return {
    // noteAsked: the instance was created with an admin account, or the
    // server says one is pending (known again after a reload of the page:
    // its result is still to be said)
    noteAsked: (name) => asked.add(name),
    // setupEnded: the images of the instance are there; `done` says so, and
    // what is known of the account goes with it
    setupEnded(name, admin, done) {
      const report = adminReport(name, "setup", asked.has(name), admin);
      notify.setSuccess(report.note ? `${done} ${report.note}` : done);
      say(name, report);
    },
    // afterStart: the account given at creation is set up in the background
    // once the ELN answers; its result is said when it comes, without
    // holding up the page.
    async afterStart(name) {
      if (!asked.has(name) || followed.has(name)) return;
      followed.add(name);
      const mine = session;
      let gone = false;
      const read = async () => {
        const res = await apiFetch(instancePath(name, "setup"));
        if (res.ok) return readJSON(res);
        // the server says so when there is no such instance (any more); any
        // other refusal says nothing about the account: ask again
        if (res.status === 400) gone = true;
        throw new Error(`HTTP ${res.status}`);
      };
      const admin = await watchAdmin(read, { stopped: () => gone || mine !== session });
      if (mine !== session) return;
      followed.delete(name);
      if (gone) {
        asked.delete(name);
        return;
      }
      say(name, adminReport(name, "start", true, admin));
    },
    // reset: the session ended (or the page is left); nothing of it is
    // followed, said or kept
    reset() {
      session += 1;
      asked.clear();
      followed.clear();
    }
  };
}
