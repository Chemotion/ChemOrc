// The requests the server's single-operation gate lets through (see
// gateExemptPaths in api/operations.go; a test keeps the two lists equal).
// They never end in a "busy" answer, so the page does not block its screen
// while one is on the way.

// The paths are given below the API's own root.
const API_ROOT = "/api";

export const GATE_EXEMPT_PATHS = [
  "/auth/exchange",
  "/auth/login-code",
  "/shutdown",
  "/system/cron-failures/clear",
  "/system/known-bad-images/clear",
  "/system/credentials/acknowledge",
  "/system/credentials/download",
  "/system/client-log",
  "/operations/current/cancel-pull",
  "/system/address-check",
];

export const GATE_EXEMPT_PREFIXES = ["/system/onboarding/"];

// isGateExempt: the url (absolute or a path, with or without a query) is one
// of the exempt requests.
export function isGateExempt(url) {
  let path = String(url || "");
  const origin = path.match(/^https?:\/\/[^/]+/);
  if (origin) path = path.slice(origin[0].length);
  path = path.split(/[?#]/)[0];
  if (!path.startsWith(API_ROOT + "/")) return false;
  path = path.slice(API_ROOT.length);
  return GATE_EXEMPT_PATHS.includes(path) || GATE_EXEMPT_PREFIXES.some((p) => path.startsWith(p));
}
