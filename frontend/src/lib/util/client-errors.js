// Errors the dashboard's page meets reach the server's log (chem_orc.log,
// `iface` "dashboard") through POST /api/system/client-log: an uncaught error,
// an unhandled promise rejection, an API call that got an error status or no
// answer. The report carries the failed call's reference (the server's
// X-Chemorc-Ref header), so the browser's side and the server's lines for the
// same call can be put together.
//
// A report must never make more reports. Three things keep it so: the
// request that carries a report is sent with the page's original fetch, which
// the failed-call hook doesn't see; the hook skips the report's own URL
// anyway; and a report that fails is dropped, not retried. On top of that a
// page stuck in an error loop is rate-limited here (the server limits too).

export const CLIENT_LOG_PATH = "/api/system/client-log";
export const REF_HEADER = "X-Chemorc-Ref";

const MAX_MESSAGE = 1000;
const MAX_STACK = 3000;
// the server's own busy / login / throttle answers are not page errors
const ROUTINE_STATUSES = [401, 409, 429];

export function isReportUrl(url) {
  return typeof url === "string" && url.includes(CLIENT_LOG_PATH);
}

// shouldReportStatus: a failed call worth a report.
export function shouldReportStatus(status) {
  return status >= 400 && !ROUTINE_STATUSES.includes(status);
}

function cut(text, max) {
  const s = text == null ? "" : String(text);
  return s.length > max ? s.slice(0, max) : s;
}

// createClientErrorReporter: `send(payload)` posts one report and returns its
// promise; its failure is ignored. At most `maxPerWindow` reports go out per
// `windowMs`, and an identical report within `repeatMs` of the last is skipped.
export function createClientErrorReporter({ send, now = () => Date.now(), maxPerWindow = 10, windowMs = 60000, repeatMs = 5000 }) {
  let windowStart = 0;
  let sent = 0;
  let lastKey = "";
  let lastAt = 0;
  let busy = false;

  // report returns true when a report was sent.
  function report(details) {
    if (busy) return false; // an error while reporting is not reported
    busy = true;
    try {
      const t = now();
      if (t - windowStart >= windowMs) {
        windowStart = t;
        sent = 0;
      }
      const payload = {
        kind: details.kind,
        message: cut(details.message, MAX_MESSAGE),
        stack: cut(details.stack, MAX_STACK),
        page: details.page || "",
        method: details.method || "",
        url: details.url || "",
        status: details.status || 0,
        ref: details.ref || "",
      };
      const key = [payload.kind, payload.message, payload.method, payload.url, payload.status].join("|");
      if (key === lastKey && t - lastAt < repeatMs) return false;
      lastKey = key;
      lastAt = t;
      if (sent >= maxPerWindow) return false;
      sent += 1;
      const result = send(payload);
      if (result && typeof result.catch === "function") result.catch(() => {});
      return true;
    } catch (e) {
      return false; // reporting must never throw into the page
    } finally {
      busy = false;
    }
  }

  return { report };
}

// failedCallDetails: the report of a failed call: with `res` one that got an
// error status, with `error` one that got no answer.
export function failedCallDetails({ method, url, res, error }) {
  if (error) {
    return { kind: "network", method, url, message: (error && error.message) || "request failed" };
  }
  return {
    kind: "api",
    method,
    url,
    status: res.status,
    ref: (res.headers && res.headers.get && res.headers.get(REF_HEADER)) || "",
    message: res.statusText || `HTTP ${res.status}`,
  };
}

// installErrorListeners: report uncaught errors and unhandled rejections of
// `win`; returns the function that removes them. A failed load of an image or
// script (an event on an element, not on the window) is not an error of the
// page's code and is skipped.
export function installErrorListeners(win, report) {
  const page = () => (win.location && win.location.pathname) || "";
  const onError = (event) => {
    if (event.target && event.target.nodeType) return; // an element failed to load
    report({
      kind: "error",
      message: event.message || (event.error && event.error.message) || "error",
      stack: event.error && event.error.stack,
      page: page(),
    });
  };
  const onRejection = (event) => {
    const reason = event.reason;
    report({
      kind: "rejection",
      message: (reason && reason.message) || String(reason),
      stack: reason && reason.stack,
      page: page(),
    });
  };
  win.addEventListener("error", onError);
  win.addEventListener("unhandledrejection", onRejection);
  return () => {
    win.removeEventListener("error", onError);
    win.removeEventListener("unhandledrejection", onRejection);
  };
}
