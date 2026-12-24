import { readJSON } from "./http-error.js";
import { apiFetch } from "../state/api.js";
// The check of a web address as it is typed (POST /api/system/address-check
// {address} -> {ok, reason}). The server owns the rules; this only asks, after
// a short pause in the typing, and keeps the answer for the newest text.

export const ADDRESS_CHECK_DELAY_MS = 300;
// what an address field starts with: the user completes it or deletes it
export const ADDRESS_PREFIX = "https://";

// untouched: nothing but a scheme has been typed yet, so there is nothing to
// check (and nothing to complain about)
export const addressUntouched = (text) => /^\s*(https?:\/\/)?\s*$/i.test(text || "");

// askAddress asks the server about one address: {ok, reason, publicHost}
// (publicHost: a host name the reverse proxy can route, not this machine's). A request that
// fails (no answer, no such check) says nothing against the address:
// {ok: true, reason: ""}, and the server's own checks at the save still apply.
// `signal` stops a request whose answer is no longer wanted.
export async function askAddress(address, signal) {
  try {
    const res = await apiFetch("/api/system/address-check", {
      signal,
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ address })
    });
    if (!res.ok) return { ok: true, reason: "", publicHost: false };
    const data = await readJSON(res);
    return { ok: data.ok !== false, reason: data.ok === false ? data.reason || "This address is not valid." : "", publicHost: data.publicHost === true };
  } catch {
    return { ok: true, reason: "", publicHost: false };
  }
}
