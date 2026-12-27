// Telemetry and the mailing list, on the Advanced page.
import { reportError, readJSON } from "../util/http-error.js";
import { runRequest } from "../util/run-request.js";
import { createLoad } from "./load-state.svelte.js";
import { apiFetch, getJSON, sendJSON } from "./api.js";

// view is what the page gets
export function createTelemetry({ notify }) {
  // Telemetry (the CLI's `system telemetry`): the state and the exact report
  // that would be sent, both from /api/system/telemetry.
  let telemetry = $state(null);
  let telemetryPreview = $state(null);
  let telemetryPrivacyUrl = $state("");
  const telemetryLoad = createLoad();
  let telemetryLoaded = $state(false);
  // The mailing list (the CLI's `system telemetry register`): only offered
  // when an address can be sent; the address typed is kept in the form only.
  let registerAvailable = $state(false);
  let registerEmail = $state("");

  function fetchTelemetry() {
    return telemetryLoad.load(
      () => getJSON("/api/system/telemetry"),
      (data) => {
        telemetry = data.state || null;
        telemetryPreview = data.preview || null;
        telemetryPrivacyUrl = data.privacyUrl || "";
        registerAvailable = data.registerAvailable === true;
        telemetryLoaded = true;
      }
    );
  }

  async function setTelemetry(action, success, failure) {
    await runRequest(notify, async () => {
      const res = await apiFetch(`/api/system/telemetry/${action}`, { method: "POST" });
      const data = await readJSON(res);
      if (res.ok) {
        notify.setSuccess(success(data));
        await fetchTelemetry();
      } else {
        reportError(res, data, notify.setError, failure);
      }
    });
  }

  function enableTelemetry() {
    return setTelemetry("enable", () => "Telemetry is on", "Failed to enable telemetry");
  }

  function disableTelemetry() {
    return setTelemetry(
      "disable",
      (data) =>
        data.noticeDelivered
          ? "Telemetry is off; the withdrawal notice was delivered"
          : "Telemetry is off; the withdrawal notice could not be delivered",
      "Failed to disable telemetry"
    );
  }

  // registerForMailingList sends the address in the form, alone; a failed
  // delivery is said, not thrown. The form is emptied once it was sent.
  async function registerForMailingList() {
    await runRequest(notify, async () => {
      const res = await sendJSON("/api/system/telemetry/register", "POST", { email: registerEmail.trim() });
      const data = await readJSON(res);
      if (!res.ok) {
        reportError(res, data, notify.setError, "Failed to register for the mailing list");
      } else if (data.sent) {
        registerEmail = "";
        notify.setSuccess("Thank you. The address was sent; it will be added to the Chemotion ELN mailing list");
      } else if (data.dryRun) {
        notify.setSuccess("Dry run: the address would be sent; nothing was sent");
      } else {
        notify.setError("The address could not be sent; please try again later");
      }
    });
  }

  function reset() {
    telemetryLoad.reset();
    telemetry = null;
    telemetryPreview = null;
    telemetryLoaded = false;
    registerAvailable = false;
    registerEmail = "";
  }

  const view = {
    get telemetryLoaded() {
      return telemetryLoaded;
    },
    get telemetry() {
      return telemetry;
    },
    get telemetryPreview() {
      return telemetryPreview;
    },
    get telemetryPrivacyUrl() {
      return telemetryPrivacyUrl;
    },
    get loadingTelemetry() {
      return telemetryLoad.loading;
    },
    get telemetryError() {
      return telemetryLoad.error;
    },
    get registerAvailable() {
      return registerAvailable;
    },
    get registerEmail() {
      return registerEmail;
    },
    set registerEmail(v) {
      registerEmail = v;
    },
    fetchTelemetry,
    enableTelemetry,
    disableTelemetry,
    registerForMailingList
  };

  return { view, reset };
}
