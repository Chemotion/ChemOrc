// Whether this chemOrc ships an ELN newer than the instance's, from the list
// GET /api/system/compose-sources?for=upgrade gives (the instance's own
// version is marked current): a selectable source with a version that is not
// current and not the user's own file. Returns the highest such version, or
// "" when there is none.
const parts = (v) => String(v).split(/[.-]/).map((p) => parseInt(p, 10) || 0);

function newerThan(a, b) {
  const x = parts(a);
  const y = parts(b);
  for (let i = 0; i < Math.max(x.length, y.length); i++) {
    const d = (x[i] || 0) - (y[i] || 0);
    if (d !== 0) return d > 0;
  }
  return false;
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
    const res = await fetch(`/api/system/compose-sources?for=upgrade&instance=${encodeURIComponent(instance)}`);
    if (!res.ok) return { known: false, version: "" };
    return { known: true, version: newerELNVersion(await res.json()) };
  } catch {
    return { known: false, version: "" };
  }
}
