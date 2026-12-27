// What the Backups page says in a few words: whether each kind of backups is
// fine (the status cards), and the present value of each folded setting. It
// reads the backups state and only words it; what is not known is said to be
// unknown, and is never counted as fine.

import { joinSnapshots, joinArchives } from "./backup-join.js";
import { periodOf, periodWhen } from "./schedule-periods.js";

const KINDS = { snapshot: "snapshots", archive: "archives" };

// ageWords says a duration in its largest whole unit, as the server does.
export function ageWords(ms) {
  const unit = (n, word) => `${n} ${word}${n === 1 ? "" : "s"}`;
  if (ms >= 86400000) return unit(Math.floor(ms / 86400000), "day");
  if (ms >= 3600000) return unit(Math.floor(ms / 3600000), "hour");
  return unit(Math.max(0, Math.floor(ms / 60000)), "minute");
}

export const localTime = (t) => (t && Date.parse(t) ? new Date(t).toLocaleString() : "");

// halves says how far the two lists of a kind are read: "ok", "loading",
// "failed", or for the remote place "none" (it lists nothing of its own).
export function halves(backups, kind, locked = false) {
  const snap = kind === "snapshot";
  const loaded = snap ? backups.snapshotsLoaded : backups.archivesLoaded;
  const localError = snap ? backups.snapshotsError : backups.archivesError;
  const localLoading = snap ? backups.snapshotsLoading : backups.archivesLoading;
  const local = localError ? "failed" : localLoading && !loaded ? "loading" : loaded ? "ok" : "loading";
  const place = placeInfo(backups, kind, locked);
  let remote = "none";
  if (place.state === "loading" || place.state === "failed") remote = place.state;
  else if (place.state === "ok" && backups.listsRemote(kind)) {
    if (backups.remoteError(kind)) remote = "failed";
    else remote = backups.remoteLoaded(kind) && !backups.remoteLoading(kind) ? "ok" : "loading";
  }
  return { local, remote, place };
}

// rowsOf joins what was read of a kind, one row per backup. What was read
// before stays while it is read again.
export function rowsOf(backups, kind, locked = false) {
  const { place } = halves(backups, kind, locked);
  const loaded = kind === "snapshot" ? backups.snapshotsLoaded : backups.archivesLoaded;
  const error = kind === "snapshot" ? backups.snapshotsError : backups.archivesError;
  const local = loaded && !error ? (kind === "snapshot" ? backups.backupsList : backups.archivesList) : null;
  const listed = place.state === "ok" && backups.listsRemote(kind) && backups.remoteLoaded(kind) && !backups.remoteError(kind);
  const remote = listed ? backups.remoteList(kind) : null;
  return (kind === "snapshot" ? joinSnapshots : joinArchives)(local, remote);
}

// placeInfo: where a kind is kept. state: "locked" (not asked for before the
// upgrade), "loading", "failed", "problem" (stored, but not readable) or "ok".
export function placeInfo(backups, kind, locked = false) {
  if (locked) return { state: "locked" };
  const controller = backups.places[kind];
  const place = controller.state.place;
  if (place && place.problem) return { state: "problem", problem: place.problem };
  if (place) return { state: "ok", remote: place.location || "", local: !place.location || !!place.local };
  return controller.error ? { state: "failed", error: controller.error } : { state: "loading" };
}

export function placeWords(info) {
  if (info.state === "locked") return "unknown until the instance is upgraded";
  if (info.state === "loading") return "reading…";
  if (info.state === "failed" || info.state === "problem") return "unknown";
  if (!info.remote) return "on this computer";
  return info.local ? `on this computer and at ${info.remote}` : `only at ${info.remote}`;
}

// cronWords: "daily at 2:00" for a job's expression, the expression itself
// for one that is none of its periods.
export function cronWords(backups, job, cron) {
  const periods = backups.periods;
  const period = periodOf(periods, job, cron, true);
  if (period === "custom") return `on a custom schedule (${cron})`;
  const when = periodWhen(periods, job, period);
  return when ? `${period} ${when.startsWith("at ") || when.startsWith("day ") ? when : `on ${when}`}` : period;
}

const enabledOf = (s, kind) => !!s && (kind === "snapshot" ? s.snapshotEnabled : s.archiveEnabled);
const cronOf = (s, kind) => (kind === "snapshot" ? s.snapshotCron : s.archiveCron);

// scheduleInfo: the runs of a kind, by the instance's own schedule and the
// one of all instances. state: "on", "off" or "unknown".
export function scheduleInfo(backups, kind) {
  const own = backups.savedSchedule;
  const all = backups.allScheduleLoaded ? backups.allSchedule : null;
  if (!own) return { state: "unknown", words: backups.scheduleError ? "unknown" : "reading…" };
  const words = [];
  if (enabledOf(own, kind)) words.push(cronWords(backups, kind, cronOf(own, kind)));
  if (enabledOf(all, kind)) words.push(`${cronWords(backups, kind, cronOf(all, kind))}, with all instances`);
  if (words.length) return { state: "on", words: words.join("; ") };
  if (!all) return { state: "unknown", words: "none of its own; the schedule of all instances is not known" };
  return { state: "off", words: "no schedule" };
}

// cleanUpOf: when a place is cleaned up: {state: "on" | "off" | "unknown",
// words}.
export function cleanUpOf(backups, place) {
  const own = backups.savedSchedule;
  if (!own) return { state: "unknown", words: "clean-up time not read" };
  const job = backups.pruneJob(place);
  if (own.prunes[place]?.enabled) return { state: "on", words: `cleaned up ${cronWords(backups, job, own.prunes[place].cron)}` };
  if (place.endsWith("-local")) {
    const kind = place.split("-")[0];
    if (!backups.allScheduleLoaded) return { state: "unknown", words: "clean-up of all instances not known" };
    const all = backups.allSchedule;
    const prune = all.prunes?.[place];
    if (enabledOf(all, kind) && prune?.enabled) return { state: "on", words: `cleaned up ${cronWords(backups, job, prune.cron)}, with all instances` };
  }
  return { state: "off", words: "no clean-up scheduled" };
}

// placesOf: the places of a kind in use, as far as known.
export function placesOf(backups, kind, locked = false) {
  const info = placeInfo(backups, kind, locked);
  const places = [];
  if (kind === "snapshot" || info.state === "locked" || (info.state === "ok" && info.local)) places.push(`${kind}-local`);
  if (info.state === "ok" && info.remote) places.push(`${kind}-remote`);
  return places;
}

export const placeName = (place) => (place.endsWith("remote") ? "at the remote place" : "on this computer");

// lastCheck: what the last verification found. state: "intact", "damaged",
// "never" or "unknown".
function lastCheck(backups, kind, rows, local) {
  if (kind === "archive") {
    const check = backups.archiveVerification;
    if (check) return { state: check.ok ? "intact" : "damaged", time: check.time, reason: check.reason };
    if (backups.verificationError) return { state: "unknown" };
    return backups.verificationLoading || local !== "ok" ? { state: "unknown" } : { state: "never" };
  }
  if (local !== "ok") return { state: "unknown" };
  const checked = rows.filter((r) => r.verified);
  const damaged = checked.find((r) => !r.verified.ok);
  if (damaged) return { state: "damaged", time: damaged.verified.time, reason: damaged.verified.reason, stamp: damaged.stamp };
  const latest = checked.map((r) => r.verified.time).sort((a, b) => Date.parse(b) - Date.parse(a))[0];
  return latest ? { state: "intact", time: latest } : { state: "never" };
}

function lastBackup(backups, kind, { local, remote }, rows, freshness, now) {
  const times = rows.filter((r) => kind === "archive" || r.fullHere || r.fullThere).map((r) => r.time);
  if (freshness) times.push(freshness[kind]);
  const newest = times.map((t) => Date.parse(t || "")).filter(Boolean).sort((a, b) => b - a)[0];
  const read = local === "ok" && (remote === "ok" || remote === "none");
  if (newest) {
    const words = `${ageWords(now - newest)} ago, ${new Date(newest).toLocaleString()}`;
    return { known: true, words: read ? words : `${words} (not every list was read)` };
  }
  if (read) return { known: true, words: "none yet" };
  if (local === "loading" || remote === "loading") return { known: false, words: "reading…" };
  return { known: false, words: "unknown" };
}

// statusOf is the card of one kind. A warning is {id, text, section | tab}:
// the folded setting, or the list, its link leads to.
export function statusOf(backups, kind, { locked = false, retired = false, freshness = null, now = Date.now() } = {}) {
  const read = halves(backups, kind, locked);
  const { place } = read;
  const rows = rowsOf(backups, kind, locked);
  const schedule = scheduleInfo(backups, kind);
  const check = lastCheck(backups, kind, rows, read.local);
  const many = KINDS[kind];
  const warnings = [];
  const warn = (id, text, to) => warnings.push({ id, text, ...to });
  const supported = backups.backupScheduleSupported;

  if (!retired && supported) {
    if (schedule.state === "off") warn("no-schedule", `No ${many} are scheduled.`, { section: "schedule", link: "Set a schedule" });
    else if (freshness && freshness[`${kind}Overdue`]) {
      warn("overdue", `The last ${kind === "snapshot" ? "full snapshot" : "archive"} is much older than the schedule says.`, { section: "schedule", link: "See the schedule" });
    }
  }
  if (check.state === "damaged") {
    const what = kind === "snapshot" ? `Snapshot ${check.stamp}` : "The archive";
    warn("damaged", `${what} was found damaged.`, { tab: kind, link: "Show the list" });
  }
  if (place.state === "ok" && !place.remote) {
    warn("one-place", `The ${many} are kept only on this computer.`, { section: "places", link: "Add a remote place" });
  }
  // what is not scheduled does not pile up by itself
  if (!retired && supported && schedule.state === "on") {
    const never = placesOf(backups, kind, locked).filter((p) => cleanUpOf(backups, p).state === "off");
    if (never.length) {
      warn("no-clean-up", `Old ${many} ${never.map(placeName).join(" and ")} are never deleted on a schedule.`, { section: "kept", link: "Set a clean-up" });
    }
  }
  const unchecked = rows.some((r) => r.where === "unknown");
  if (place.state === "ok" && (read.remote === "failed" || unchecked)) {
    warn("remote", `The remote place of the ${many} did not answer.`, { section: "places", link: "See the remote place" });
  }
  if (place.state === "problem") {
    warn("place-problem", `The remote place of the ${many} can't be read: ${place.problem}`, { section: "places", link: "See the remote place" });
  }
  if (kind === "snapshot") {
    const e = backups.encryption;
    const missing = (e && e.enabled && !e.keyStored) || rows.some((r) => r.keyMissing);
    if (missing) warn("key", "A key of encrypted snapshots is not on this computer.", { section: "encryption", link: "See the key" });
  }

  const where = placeWords(place);
  const checkWords = { intact: "intact", damaged: "damaged", never: "never", unknown: "unknown" }[check.state];
  return {
    kind,
    last: lastBackup(backups, kind, read, rows, freshness, now).words,
    schedule: retired ? "none: the instance is retired" : !supported ? "not available on this system" : schedule.words,
    where,
    check: { state: check.state, words: check.time ? `${checkWords}, checked ${localTime(check.time)}` : checkWords },
    warnings
  };
}

// The present value of each folded setting, in one line.

export function scheduleSummary(backups) {
  if (!backups.savedSchedule) return backups.scheduleError ? "Could not be loaded" : "Reading…";
  if (!backups.backupScheduleSupported) return "Not available on this system";
  const one = (kind) => {
    const info = scheduleInfo(backups, kind);
    return `${KINDS[kind]} ${info.state === "off" ? "off" : info.words}`;
  };
  const text = `${one("snapshot")}, ${one("archive")}`;
  return text.charAt(0).toUpperCase() + text.slice(1);
}

export function placesSummary(backups, locked = false) {
  const one = (kind) => {
    const info = placeInfo(backups, kind, locked);
    const folder = backups.folders[kind];
    const chosen = folder.state.folder?.chosen ? ` (in ${folder.state.folder.folder})` : "";
    const many = KINDS[kind];
    if (info.state === "failed" || folder.error) return `${many}: could not be loaded`;
    if (info.state === "problem") return `${many}: the remote place can't be read`;
    if (info.state === "loading") return `${many}: reading…`;
    if (!info.remote) return `${many} on this computer${chosen}`;
    return info.local ? `${many} here${chosen} and at ${info.remote}` : `${many} only at ${info.remote}`;
  };
  if (locked) return "Not read until the instance is upgraded";
  const text = `${one("snapshot")}, ${one("archive")}`;
  return text.charAt(0).toUpperCase() + text.slice(1);
}

export function keptSummary(backups, locked = false) {
  const entries = ["snapshot", "archive"].flatMap((kind) =>
    placesOf(backups, kind, locked).map((place) => {
      const retention = backups.retentionOf(place)?.retention;
      let numbers = backups.retentionErrorOf(place) ? "could not be loaded" : "reading…";
      if (retention) numbers = `${retention.keepDays} days, ${retention.keepWeekly} a week, ${retention.keepMonthly} months`;
      return { name: `${KINDS[kind]} ${placeName(place)}`, text: `${numbers}; ${cleanUpOf(backups, place).words}` };
    })
  );
  if (!entries.length) return "Reading…";
  const same = entries.every((e) => e.text === entries[0].text);
  const text = same ? entries[0].text : entries.map((e) => `${e.name}: ${e.text}`).join(" · ");
  return text.charAt(0).toUpperCase() + text.slice(1);
}

export function encryptionSummary(backups, locked = false) {
  if (locked) return "Not read until the instance is upgraded";
  if (backups.encryptionError) return "Could not be loaded";
  const e = backups.encryption;
  if (!e) return "Reading…";
  if (!e.enabled) return "New snapshots are not encrypted";
  return `New snapshots are encrypted with key ${e.keyId}${e.keyStored ? "" : " (not on this computer)"}`;
}
