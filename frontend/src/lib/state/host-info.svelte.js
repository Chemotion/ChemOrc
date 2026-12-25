// What the server says of its host (GET /api/system/info): the details of the
// side bar and the notices about the host, which are not errors of an action:
// they stay until the user dismisses them.
import { errorText, readJSON } from "../util/http-error.js";
import { apiFetch } from "./api.js";

export function createHostInfo({ onRead = () => {} }) {
  let info = $state(null);
  // why the host details could not be read ("" when they could, or not yet asked)
  let error = $state("");
  // what is dismissed for this page only, back on the next load: the critical
  // patches, the certificate warnings, and the text of the GitHub notice
  const dismissed = $state({ patches: false, certificates: false, github: "" });

  // A change to part of the host's answer. With no answer (not read yet, or
  // dropped at log-out) there is nothing to change: a part alone would show as
  // the whole answer.
  function patch(part) {
    if (info) info = { ...info, ...part };
  }

  async function fetchInfo() {
    try {
      const res = await apiFetch("/api/system/info");
      if (!res.ok) {
        let body = null;
        try {
          body = await readJSON(res);
        } catch (e) {
          body = null;
        }
        error = errorText(body, `The request failed (HTTP ${res.status}).`);
      }
      if (res.ok) {
        error = "";
        info = await readJSON(res);
        onRead();
      }
    } catch (e) {
      console.error(e);
      error = e.message;
    }
  }

  // clearOnServer: the server keeps these notices until it is told that the
  // user has seen them
  async function clearOnServer(request, part) {
    try {
      const res = await request();
      if (res.ok) patch(part); // else the server still has them
    } catch (e) {
      console.error(e);
    }
  }

  const dismiss = {
    patches: () => (dismissed.patches = true),
    certificates: () => (dismissed.certificates = true),
    // the server keeps this one while it holds: the text is remembered here
    github: () => (dismissed.github = info?.githubNotice || ""),
    cron: () => clearOnServer(() => apiFetch("/api/system/cron-failures/clear", { method: "POST" }), { cronFailures: [] }),
    images: () => clearOnServer(() => apiFetch("/api/system/known-bad-images/clear", { method: "POST" }), { knownBadImages: [] })
  };

  return {
    get info() {
      return info;
    },
    get error() {
      return error;
    },
    get dismissed() {
      return dismissed;
    },
    dismiss,
    patch,
    fetchInfo,
    // reset: the session ended
    reset() {
      info = null;
      error = "";
      Object.assign(dismissed, { patches: false, certificates: false, github: "" });
    }
  };
}
