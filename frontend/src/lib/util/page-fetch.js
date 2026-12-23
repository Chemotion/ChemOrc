// The page's own window.fetch, around the browser's: every request to chemOrc's
// API carries the session and the GUI header, tells the session whether the
// server answers, blocks the page while it changes something, shows the
// server's "busy" answer, and is reported to the server's log when it fails.
// Requests to anything else pass through untouched.
import { withApiHeaders } from "./api-headers.js";
import { isGateExempt } from "./gate-exempt-paths.js";
import { isBusyAnswer } from "./http-error.js";
import {
  CLIENT_LOG_PATH,
  createClientErrorReporter,
  failedCallDetails,
  installErrorListeners,
  isReportUrl,
  shouldReportStatus,
} from "./client-errors.js";

function isOwnApiUrl(url) {
  try {
    const u = new URL(url, window.location.href);
    return u.origin === window.location.origin && u.pathname.startsWith("/api/");
  } catch (e) {
    return false;
  }
}

// installPageFetch returns the function that takes the wrapper off again.
// session: see state/session.js; operations: see
// state/operation-watch.svelte.js. It is installed with or without a token
// held: a reload after the token exchange has none, but is still
// authenticated by the httpOnly session cookie (the server falls back to the
// cookie whenever the Bearer token is absent, api/api.go), and its changing
// requests block the page all the same.
export function installPageFetch({ backendUrl, session, getToken, getConnectionState, operations, setError }) {
  if (!window.fetch) return () => {};
  const originalFetch = window.fetch;
  // Errors of this page go to the server's log (lib/util/client-errors.js).
  // The report is sent with the original fetch: the wrapper below never
  // sees it, so a failing report can't report itself.
  const clientErrors = createClientErrorReporter({
    send: (payload) => originalFetch(`${backendUrl}${CLIENT_LOG_PATH}`, withApiHeaders({
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(payload)
    }, getToken()))
  });
  const removeErrorListeners = installErrorListeners(window, clientErrors.report);
  const wrappedFetch = function(input, init) {
    init = init || {};
    const url = typeof input === "string" ? input : (input && input.url) || "";
    // chemOrc's own API only: no header or session id goes to another origin
    // or to a tool's page whose path merely contains /api/
    const isApi = isOwnApiUrl(url);
    if (isApi) {
      // the server's CSRF guard wants the GUI request header on every
      // state-changing call (see lib/util/api-headers.js)
      init = withApiHeaders(init, getToken());
    }

    const method = ((init && init.method) || "GET").toUpperCase();
    const isAuthExchange = url.includes("/api/auth/exchange");
    // Track mutating requests so the UI can block while one runs, and
    // surface the backend's single-operation 409 as a readable message.
    // GET requests are exempt from that gate (see api/api.go) — they
    // never receive a 409 from it — so only non-GET calls are tracked
    // here. An operation already running elsewhere is found by the watch
    // (state/operation-watch.svelte.js), which asks the exempt
    // /api/operations/current.
    const isMutating = method !== "GET" && method !== "OPTIONS" &&
      isApi && !isAuthExchange && !isGateExempt(url);

    const p = originalFetch(input, init);

    // A failed API call is reported with the server's reference for it.
    // Not the report itself, nor the login exchange; not a network
    // failure while the page already knows the server is unreachable.
    if (isApi && !isAuthExchange && !isReportUrl(url)) {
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

    // Centralized connection-liveness tracking (lib/state/session.js): every
    // /api/ call, mutating or not, feeds the reconnect/logout state
    // machine — a network-level failure on a plain status-poll GET is
    // just as much "the server is gone" as one on a mutating request.
    if (isApi && !isAuthExchange) {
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
          // only the single-operation gate's answer means busy; any other
          // 409 (a retired instance, a patch change that needs the admin's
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
      // produced — streamed docker output can run for minutes after the
      // headers arrive. Reading a clone in parallel detects completion
      // without disturbing the caller's own stream reader.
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
  };
  window.fetch = wrappedFetch;
  return () => {
    removeErrorListeners();
    // only if nothing re-wrapped it since
    if (window.fetch === wrappedFetch) window.fetch = originalFetch;
  };
}
