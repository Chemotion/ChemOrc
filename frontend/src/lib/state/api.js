// The dashboard's client of chemOrc's API, and the only place that calls
// fetch. apiFetch takes a path below the server's root. Once App has called
// configureApi, a request for the server's /api/
//  - carries the GUI request header and, when one is held, the session;
//  - tells the session whether the server answers (401: logged out; no answer:
//    reconnecting), unless the page aborted it;
//  - is reported to the server's log when it fails (util/client-errors.js),
//    like the page's uncaught errors;
//  - if it changes something and the server's single-operation gate covers it
//    (util/gate-exempt-paths.js), counts as an operation of this page until its
//    answer's body is complete, and a "busy" answer is said on the page.
// The login exchange gets the header only. Without configureApi a request is
// sent as its caller wrote it.
import { withApiHeaders } from "../util/api-headers.js";
import { isGateExempt } from "../util/gate-exempt-paths.js";
import { errorText, isBusyAnswer, readJSON } from "../util/http-error.js";
import {
  CLIENT_LOG_PATH,
  createClientErrorReporter,
  failedCallDetails,
  installErrorListeners,
  isReportUrl,
  shouldReportStatus,
} from "../util/client-errors.js";

let backendUrl = "";
let client = null; // what configureApi was given

// configureApi returns the function that takes the configuration back.
// session: see state/session.js; operations: see
// state/operation-watch.svelte.js. It is configured with or without a token
// held: a reload after the token exchange has none, but is still
// authenticated by the httpOnly session cookie (the server falls back to the
// cookie whenever the Bearer token is absent, api/api.go), and its changing
// requests block the page all the same.
export function configureApi({ backendUrl: url = "", session, getToken, getConnectionState, operations, setError }) {
  backendUrl = url;
  // Errors of this page go to the server's log (util/client-errors.js). The
  // report is sent with fetch itself: apiFetch never sees it, so a failing
  // report can't report itself.
  const clientErrors = createClientErrorReporter({
    send: (payload) => globalThis.fetch(serverUrl(CLIENT_LOG_PATH), withApiHeaders({
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(payload)
    }, getToken()))
  });
  const removeErrorListeners = installErrorListeners(window, clientErrors.report);
  const mine = { session, getToken, getConnectionState, operations, setError, clientErrors };
  client = mine;
  return () => {
    removeErrorListeners();
    // only if nothing configured it again since
    if (client === mine) client = null;
  };
}

// serverUrl: the address of a path the server names, for a link or a window.
export function serverUrl(path) {
  return `${backendUrl}${path}`;
}

// instancePath: the path of an instance, followed by the given segments; every
// one of them is encoded, so it stays one segment. A query is the caller's to
// append.
export function instancePath(name, ...rest) {
  return "/api/instances/" + [name, ...rest].map((segment) => encodeURIComponent(segment)).join("/");
}

// the server's own API: no header or session id goes to another origin or to
// a tool's page whose path merely contains /api/
function isOwnApiUrl(url) {
  try {
    const u = new URL(url, window.location.href);
    return u.origin === window.location.origin && u.pathname.startsWith("/api/");
  } catch (e) {
    return false;
  }
}

export function apiFetch(path, init) {
  const url = serverUrl(path);
  if (!client || !isOwnApiUrl(url)) {
    return init === undefined ? globalThis.fetch(url) : globalThis.fetch(url, init);
  }
  const { session, getToken, getConnectionState, operations, setError, clientErrors } = client;
  // the server's CSRF guard wants the GUI request header on every
  // state-changing call (see util/api-headers.js)
  init = withApiHeaders(init, getToken());

  const method = (init.method || "GET").toUpperCase();
  const isAuthExchange = url.includes("/api/auth/exchange");
  // Track mutating requests so the UI can block while one runs, and surface
  // the backend's single-operation 409 as a readable message. GET requests
  // are exempt from that gate (see api/api.go) — they never receive a 409
  // from it — so only non-GET calls are tracked here. An operation already
  // running elsewhere is found by the watch
  // (state/operation-watch.svelte.js), which asks the exempt
  // /api/operations/current.
  const isMutating = method !== "GET" && method !== "OPTIONS" && !isAuthExchange && !isGateExempt(url);

  const p = globalThis.fetch(url, init);

  // A failed API call is reported with the server's reference for it. Not the
  // report itself, nor the login exchange; not a network failure while the
  // page already knows the server is unreachable.
  if (!isAuthExchange && !isReportUrl(url)) {
    const page = window.location.pathname;
    p.then(
      (res) => {
        if (shouldReportStatus(res.status)) clientErrors.report({ ...failedCallDetails({ method, url, res }), page });
      },
      (error) => {
        if (init.signal?.aborted) return; // stopped by the page itself
        if (getConnectionState() === "connected") clientErrors.report({ ...failedCallDetails({ method, url, error }), page });
      }
    );
  }

  // Centralized connection-liveness tracking (state/session.js): every call,
  // mutating or not, feeds the reconnect/logout state machine — a
  // network-level failure on a plain status-poll GET is just as much "the
  // server is gone" as one on a mutating request.
  if (!isAuthExchange) {
    p.then(
      (res) => {
        if (res.status === 401) {
          session.handleUnauthorized();
        } else {
          session.markReachable();
        }
      },
      // a request the page itself aborted says nothing about the server
      () => { if (!init.signal?.aborted) session.markUnreachable(); }
    );
  }

  if (!isMutating) {
    return p;
  }
  const finish = operations.begin();
  p.then((res) => {
    if (res.status === 409) {
      res.clone().json().then((d) => {
        // only the single-operation gate's answer means busy; any other 409
        // (a retired instance, a patch change that needs the admin's
        // agreement, an unsupported request) is the caller's to show
        if (!isBusyAnswer(d)) return;
        setError(
          d && d.operation
            ? `Another operation is already running (${d.title || d.operation}). Please wait for it to finish.`
            : "Another operation is already running. Please wait for it to finish."
        );
        // A busy answer only tells us "busy right now" — jumpstart the
        // authoritative watch loop (unless it's already running) so the
        // blocking overlay picks up the operation label and the UI
        // auto-refreshes once it ends.
        operations.wake();
      }).catch(() => {});
      finish();
      return;
    }
    // The operation is only over once the response body has been fully
    // produced — streamed docker output can run for minutes after the headers
    // arrive. Reading a clone in parallel detects completion without
    // disturbing the caller's own stream reader.
    try {
      const clone = res.clone();
      if (clone.body && clone.body.pipeTo) {
        clone.body.pipeTo(new WritableStream()).then(finish, finish);
      } else {
        finish();
      }
    } catch (e) {
      finish();
    }
  }, finish);
  return p;
}

// sendJSON: a request with a JSON body.
export function sendJSON(path, method, body) {
  return apiFetch(path, { method, headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
}

// getJSON: the parsed body of a GET, or an Error carrying the server's error.
export async function getJSON(path) {
  const res = await apiFetch(path);
  if (res.ok) return readJSON(res);
  let data = null;
  try {
    data = await readJSON(res);
  } catch (e) {
    data = null;
  }
  throw new Error(errorText(data, `The request failed (HTTP ${res.status}).`));
}
