// Patch feed state: the dashboard's side of the "Patches:" line of
// `instance check status`. The backend computes everything (GET
// /api/instances/:name, patchFeed: the offers of the last feed check, the
// number of local patches, when it was checked); this only words it. Only a
// critical patch the instance lacks gets the red emphasis, as in the CLI.

// describePatchFeed turns the backend's patchFeed into
// { checked, offers: [{ id, version, severity, critical, state, label }],
//   localPatches, localWarning }, or null when the feed was never checked.
export function describePatchFeed(f) {
  if (!f) return null;
  const offers = (f.offers || []).map((o) => {
    const severity = o.chainSeverity || o.severity || "";
    const applied = o.applied || 0;
    let state = "available";
    let label = "available";
    if (applied >= o.version) {
      state = "applied";
      label = `v${applied} applied`;
    } else if (applied > 0) {
      state = "update";
      label = `v${applied} applied, v${o.version} available`;
    }
    return {
      id: o.id,
      version: o.version,
      subject: o.subject || "",
      severity,
      // Red as the CLI's red line: the patch's own severity is critical
      // and the instance still lacks it (a critical one it requires only
      // raises the shown chain severity).
      critical: o.severity === "critical" && applied < o.version,
      state,
      label
    };
  });
  const local = f.localPatches || 0;
  return {
    checked: f.checked || "",
    offers,
    localPatches: local,
    localWarning: local > 0 ? `${local} local patch(es), check compatibility yourself.` : ""
  };
}
