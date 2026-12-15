// Headers every dashboard request to the chemOrc API carries.
//
// The server refuses a state-changing API request that has neither this
// header nor a Bearer token (CSRF guard, api/csrf.go; the name is
// core.GUIRequestHeader, the value core.NameCLI): a form post or a no-cors
// fetch from another page can't add a custom header, and a cross-origin
// fetch could only after a CORS preflight the server never grants. Like
// "Authorization", it is part of the wire protocol, not a setting.
export const GUI_REQUEST_HEADER = "X-Requested-With";
export const GUI_REQUEST_VALUE = "chemOrc";

// withApiHeaders returns a copy of fetch's `init` with the GUI request header
// and, when a pairing token is held, its Bearer header added — unless the
// caller set them already. Accepts every form fetch takes for `headers`.
export function withApiHeaders(init, apiToken) {
  const out = { ...(init || {}) };
  const headers = new Headers(out.headers || {});
  if (!headers.has(GUI_REQUEST_HEADER)) {
    headers.set(GUI_REQUEST_HEADER, GUI_REQUEST_VALUE);
  }
  if (apiToken && !headers.has("Authorization")) {
    headers.set("Authorization", `Bearer ${apiToken}`);
  }
  out.headers = headers;
  return out;
}
