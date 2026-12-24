// Auth/connection-liveness logic for the GUI. Deliberately a plain (non-rune)
// module: App.svelte's own markup and reactive blocks branch on connection
// state directly, so the state stays in App's own local $state vars and this
// is state-free logic that mutates them via callbacks, the same way the
// other extracted domains report back through `notify`.
//
// Three connection states, matching what the user sees:
//   "connected"    — authenticated and the server is answering.
//   "reconnecting" — a network-level failure (server unreachable) is in
//                    progress; retried automatically. Distinct from a plain
//                    non-2xx response, which just means a request failed for
//                    some other reason (see markUnreachable below).
//   "logged-out"   — the token is invalid/expired, or the server has stayed
//                    unreachable for CLI_UNRESPONSIVE_TIMEOUT_MS; the login
//                    gate is shown and every locally-held credential is
//                    dropped.
import { apiFetch } from "./api.js";
import { withApiHeaders } from "../util/api-headers.js";
import { readJSON } from "../util/http-error.js";

const CLI_UNRESPONSIVE_TIMEOUT_MS = 5 * 60 * 1000;

export function createSessionController({ onTokenChange, onConnectionStateChange, getConnectionState }) {
  let unreachableSince = null;

  // Call when a request completes with an actual HTTP response (any status)
  // — i.e. the server is physically there and answering, so any prior
  // "unreachable" clock is no longer relevant even if this particular
  // request's status was an error for unrelated reasons.
  function markReachable() {
    unreachableSince = null;
    if (getConnectionState() === "reconnecting") {
      onConnectionStateChange("connected");
    }
  }

  // Call when a request fails at the network level (fetch rejects — refused
  // connection, DNS failure, etc.), which is the signature of the server
  // process being gone rather than merely slow or mid-operation.
  function markUnreachable() {
    if (getConnectionState() === "logged-out") return;
    const now = Date.now();
    if (unreachableSince === null) {
      unreachableSince = now;
    }
    onConnectionStateChange("reconnecting");
    if (now - unreachableSince > CLI_UNRESPONSIVE_TIMEOUT_MS) {
      unreachableSince = null;
      onTokenChange("");
      onConnectionStateChange("logged-out");
    }
  }

  // Call on an HTTP 401: the server is reachable, this session's credentials
  // just aren't valid (expired TTL, or the server restarted with a fresh
  // token) — that's an immediate logout, not a "keep retrying" case.
  function handleUnauthorized() {
    unreachableSince = null;
    onTokenChange("");
    onConnectionStateChange("logged-out");
  }

  // rawToken is the session token a user pasted, or the one-time code of the
  // address the browser was started with. The page goes on with the session id
  // of the answer; neither of the two is kept.
  let lastExchangeStatus = 0;
  let lastExchangeError = ""; // the words for an answer the page could not read
  async function exchangeToken(rawToken) {
    lastExchangeStatus = 0;
    lastExchangeError = "";
    try {
      // the header the server wants on it, whether or not the client is
      // configured (state/api.js)
      const res = await apiFetch("/api/auth/exchange", withApiHeaders({
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ token: rawToken })
      }));
      if (res.ok) {
        unreachableSince = null;
        let answer;
        try {
          answer = await readJSON(res);
        } catch (e) {
          // the server accepted the token but its answer is not one: that is
          // not a wrong token
          lastExchangeStatus = res.status;
          lastExchangeError = e.message;
          return false;
        }
        onTokenChange(answer.session || "");
        onConnectionStateChange("connected");
        return true;
      }
      // 429: too many wrong tokens from this address; the page says so
      // instead of calling a right token invalid
      lastExchangeStatus = res.status;
      return false;
    } catch (e) {
      lastExchangeStatus = 0;
      return false;
    }
  }

  // Logout kills the whole chemOrc server process (by design: a stray browser tab
  // left open with a live session is the bigger risk than an extra
  // confirmation click), the same graceful path used by `gui connect`'s
  // Ctrl-C handling. It's fire-and-forget: the server is
  // about to close its own listener, so a network error here just means it
  // won the race, not that the request failed.
  async function logout(currentToken) {
    try {
      await apiFetch("/api/shutdown", withApiHeaders({ method: "POST" }, currentToken));
    } catch (e) {
      // expected once the server actually stops
    }
    unreachableSince = null;
    onTokenChange("");
    onConnectionStateChange("logged-out");
  }

  return { markReachable, markUnreachable, handleUnauthorized, exchangeToken, exchangeStatus: () => lastExchangeStatus, exchangeError: () => lastExchangeError, logout };
}
