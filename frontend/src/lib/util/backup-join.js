// One row per backup, wherever it is kept: what the lists on this computer
// and at the remote place say, joined. A snapshot set here and there has the
// same stamp; an archive and its copy have the same key (the server's), each
// with an ID of its own.
//
// A list that was not read (still loading, failed, or there is no remote
// place) is null: the rows of the other one are still made, and they say of
// the missing half only what the list that was read says of it.

// whereOf: "here", "there", "both", "unsent" (here, not yet at the remote
// place) or "unknown" (the remote place could not be read).
function whereOf(local, remote) {
  if (local && remote) return "both";
  if (remote) return remote.where === "both" ? "both" : "there";
  if (local.where === "") return "unknown";
  return local.where || "here";
}

// verdicts: the places the next clean-up deletes the backup from, and the
// reasons of the ones it stays at. An archive kept only at the remote place
// is listed as a local one, with that place's verdict.
function verdicts(local, remote) {
  const goes = [];
  const stays = [];
  const add = (entry, place) => (entry.keep ? stays : goes).push({ place, reason: entry.full === false && place === "remote" ? "not complete" : entry.reason || "" });
  if (local) add(local, local.where === "there" ? "remote" : "local");
  if (remote) add(remote, "remote");
  return { goes, stays };
}

function pair(localList, remoteList, localKey, remoteKey) {
  const rows = new Map();
  for (const local of localList || []) rows.set(localKey(local), { local, remote: null });
  for (const remote of remoteList || []) {
    const key = remoteKey(remote);
    const row = rows.get(key);
    if (row && !row.remote) row.remote = remote;
    // two sets sent with one stamp: each has its own row
    else rows.set(row ? `${key}/${remote.id}` : key, { local: null, remote });
  }
  return [...rows.entries()];
}

const newestFirst = (a, b) => (Date.parse(b.time) || 0) - (Date.parse(a.time) || 0) || String(b.key).localeCompare(String(a.key));

// joinSnapshots: local is the list of this computer, remote that of the
// remote place.
export function joinSnapshots(local, remote) {
  return pair(local, remote, (s) => s.timestampStr, (s) => s.stamp)
    .map(([key, { local: here, remote: there }]) => {
      const one = here || there;
      return {
        key,
        stamp: here ? here.timestampStr : there.stamp,
        time: one.time,
        elnVersion: (here && here.elnVersion) || (there && there.elnVersion) || "",
        encrypted: !!one.encrypted,
        keyId: (here && here.keyId) || "",
        keyMissing: !!(here && here.encrypted && !here.keyPresent),
        fullHere: !!(here && here.full),
        fullThere: !!(there && there.full),
        incomplete: !!(here && here.incomplete),
        verified: (here && here.verified) || null,
        local: here,
        remote: there,
        where: whereOf(here, there),
        ...verdicts(here, there)
      };
    })
    .sort(newestFirst);
}

// joinArchives: as joinSnapshots, for the archives.
export function joinArchives(local, remote) {
  const keyOf = (a) => a.key || a.id;
  return pair(local, remote, keyOf, keyOf)
    .map(([key, { local: here, remote: there }]) => {
      const one = here || there;
      return {
        key,
        id: one.id,
        time: one.time,
        hostname: one.hostname,
        local: here,
        remote: there,
        where: whereOf(here, there),
        ...verdicts(here, there)
      };
    })
    .sort(newestFirst);
}
