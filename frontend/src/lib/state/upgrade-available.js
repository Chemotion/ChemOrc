import { readJSON } from "../util/http-error.js";
import { apiFetch } from "./api.js";
// Whether this chemOrc ships an ELN newer than the instance's, from the list
// GET /api/system/compose-sources?for=upgrade gives (the instance's own
// version is marked current): a selectable source with a version that is not
// current and not the user's own file. Returns the highest such version, or
// "" when there is none.
// Semantic version order: the numbers first, then a release above its own
// pre-releases (4.0.3-rc.1 < 4.0.3), pre-release parts compared as numbers
// where they are numbers (rc.2 < rc.10).
function split(v) {
  // the pre-release is everything after the first hyphen (4.0.3-rc-1)
  const text = String(v);
  const dash = text.indexOf("-");
  const core = dash < 0 ? text : text.slice(0, dash);
  const pre = dash < 0 ? "" : text.slice(dash + 1);
  return { core: core.split(".").map((p) => parseInt(p, 10) || 0), pre: pre ? pre.split(".") : [] };
}

function comparePre(a, b) {
  if (!a.length || !b.length) return b.length - a.length; // none = the release, higher
  for (let i = 0; i < Math.max(a.length, b.length); i++) {
    if (a[i] === undefined) return -1;
    if (b[i] === undefined) return 1;
    const na = /^\d+$/.test(a[i]) ? Number(a[i]) : NaN;
    const nb = /^\d+$/.test(b[i]) ? Number(b[i]) : NaN;
    const d = !isNaN(na) && !isNaN(nb) ? na - nb : a[i].localeCompare(b[i]);
    if (d !== 0) return d;
  }
  return 0;
}

function newerThan(a, b) {
  const x = split(a);
  const y = split(b);
  for (let i = 0; i < Math.max(x.core.length, y.core.length); i++) {
    const d = (x.core[i] || 0) - (y.core[i] || 0);
    if (d !== 0) return d > 0;
  }
  return comparePre(x.pre, y.pre) > 0;
}

export function newerELNVersion(list) {
  let best = "";
  for (const s of (list && list.sources) || []) {
    if (!s.selectable || !s.version || s.current || s.kind === "own") continue;
    if (!best || newerThan(s.version, best)) best = s.version;
  }
  return best;
}

// The state of the Upgrade entry: `known` is false until the list is read or
// when it can't be (the entry then stays as it always was).
export async function readUpgradeAvailability(instance) {
  try {
    const res = await apiFetch(`/api/system/compose-sources?for=upgrade&instance=${encodeURIComponent(instance)}`);
    if (!res.ok) return { known: false, version: "" };
    return { known: true, version: newerELNVersion(await readJSON(res)) };
  } catch {
    return { known: false, version: "" };
  }
}
