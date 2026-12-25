import "@testing-library/jest-dom";
import { render, screen, fireEvent, waitFor, within } from "@testing-library/svelte";
import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import BackupsView from "./BackupsView.svelte";
import { createBackupsState } from "../state/backups.svelte.js";
import { selectedInstance, selectedInstanceRetired, selectedInstanceUpgradeRequired, selectedInstanceBackupFreshness, loading } from "../state/app-state.js";
import { ask } from "../state/ask.svelte.js";

vi.mock("../state/ask.svelte.js", () => ({ ask: vi.fn(async () => true), askText: vi.fn(async () => "") }));

const json = (data, status = 200) => Promise.resolve(new Response(JSON.stringify(data), { status }));
const AT = "s3:https://s3.example.org/bucket/eln";
const PERIODS = {
  snapshot: { daily: "0 2 * * *", weekly: "0 2 * * 0" },
  archive: { daily: "0 3 * * *" },
  prune: { daily: "0 4 * * *", weekly: "0 4 * * 0" },
  prune_remote: { daily: "15 4 * * *" }
};
const RETENTION = { retention: { keepDays: 7, keepWeekly: 4, keepMonthly: 6 }, defaults: { keepDays: 7, keepWeekly: 4, keepMonthly: 6 }, weeklyUntilDays: 30 };

const card = (kind) => screen.getByTestId("status-" + kind);
const warnings = (kind) => [...card(kind).querySelectorAll("[data-warning]")].map((w) => w.getAttribute("data-warning"));
const list = () => within(document.getElementById("snapshots-section"));
const row = (name) => document.querySelector(`tr[data-backup="${name}"]`);

let server;
let calls;
let notify;
let restored;
let backups;

// what the fake server has; a test changes it before start()
function defaults() {
  return {
    snapshots: [
      { timestampStr: "20261220-020000", time: "2026-12-20T02:00:00Z", full: true, keep: true, reason: "newest", elnVersion: "4.0.2", where: "here" },
      { timestampStr: "20261101-020000", time: "2026-11-01T02:00:00Z", full: true, keep: false, reason: "older than 7 days", elnVersion: "4.0.1", where: "here" }
    ],
    archives: [{ id: "abcdef0123", key: "h@1", time: "2026-12-20T03:00:00Z", hostname: "h", keep: true, reason: "newest", where: "here" }],
    remoteSnapshots: [],
    remoteArchives: [],
    place: { snapshot: { location: "", local: true }, archive: { location: "", local: true } },
    encryption: { enabled: false, keyId: "", keyStored: false, warning: "Lose the key and they are lost." },
    schedule: {
      supported: true,
      snapshotEnabled: true,
      snapshotCron: "0 2 * * *",
      archiveEnabled: false,
      archiveCron: "",
      prunes: { "snapshot-local": { enabled: true, cron: "0 4 * * *" } },
      periods: PERIODS,
      pruneJobs: { "snapshot-local": "prune", "snapshot-remote": "prune_remote", "archive-local": "prune", "archive-remote": "prune" },
      pruneDefaults: { "snapshot-local": "daily" }
    },
    all: { supported: true, snapshotEnabled: false, archiveEnabled: false, prunes: {} },
    answers: {}
  };
}

function answer(url, options = {}) {
  const method = options.method || "GET";
  const path = url.replace("/api/instances/inst/", "");
  calls.push({ method, path, body: options.body ? JSON.parse(options.body) : undefined });
  const own = server.answers[`${method} ${path}`];
  if (own) return typeof own === "function" ? own() : own;
  if (url === "/api/system/backups/schedule") return json({ ...server.all, periods: PERIODS, pruneJobs: server.schedule.pruneJobs });
  if (path === "backups?type=snapshot") return json(server.snapshots);
  if (path === "backups?type=archive") return json(server.archives);
  if (path === "backups?type=remote-snapshot") return json(server.remoteSnapshots);
  if (path === "backups?type=remote-archive") return json(server.remoteArchives);
  if (path === "backups/location?kind=snapshot") return json(server.place.snapshot);
  if (path === "backups/location") return json(server.place.archive);
  if (path === "backups/schedule" && method === "GET") return json(server.schedule);
  if (path.startsWith("backups/retention") && method === "GET") return json(RETENTION);
  if (path === "backups/encryption") return json(server.encryption);
  if (path === "backups/verify") return json({});
  if (path.startsWith("backups/folder")) return json({ kind: "snapshot", folder: "/w/backup", chosen: false, size: "1 KiB" });
  return json({ status: "success", message: "done" });
}

async function start() {
  render(BackupsView, {
    backups,
    onOpenRestoreBackupModal() {},
    onExecuteRestoreArchive: (id, remote) => restored.push({ id, remote }),
    onRestoreSnapshot: (stamp) => restored.push({ stamp })
  });
  await backups.fetchBackupsList();
  await backups.fetchBackupSchedule();
  await backups.fetchBackupEncryption();
  await backups.fetchPlaces();
  await backups.fetchBackupRetention();
  await backups.fetchAllInstancesSchedule();
}

beforeEach(() => {
  selectedInstance.set("inst");
  selectedInstanceRetired.set(null);
  selectedInstanceUpgradeRequired.set("");
  selectedInstanceBackupFreshness.set(null);
  loading.set(false);
  server = defaults();
  calls = [];
  restored = [];
  notify = { setLoading() {}, setError: vi.fn(), setSuccess: vi.fn() };
  backups = createBackupsState({ notify, getSelectedInstance: () => "inst", getCurrentPage: () => "backups" });
  ask.mockReset().mockResolvedValue(true);
  globalThis.fetch = vi.fn(answer);
});
afterEach(() => {
  selectedInstanceRetired.set(null);
  selectedInstanceBackupFreshness.set(null);
  vi.unstubAllGlobals();
});

const atBoth = () => {
  server.place.snapshot = { location: AT, local: true };
  server.remoteSnapshots = [
    { id: "r1", stamp: "20261220-020000", time: "2026-12-20T02:00:00Z", full: true, keep: true, reason: "newest", where: "both" },
    { id: "r0", stamp: "20261001-020000", time: "2026-10-01T02:00:00Z", full: true, keep: false, reason: "past the rules there", where: "there" }
  ];
  server.snapshots = server.snapshots.map((s, i) => ({ ...s, where: i ? "unsent" : "both" }));
};

describe("the status of each kind", () => {
  it("says when, where and checked, and warns only of what is wrong", async () => {
    await start();
    expect(card("snapshot")).toHaveTextContent("daily at 2:00");
    expect(card("snapshot")).toHaveTextContent("on this computer");
    expect(card("snapshot")).toHaveTextContent("never");
    expect(warnings("snapshot")).toEqual(["one-place"]);
    expect(warnings("archive")).toEqual(["no-schedule", "one-place"]);
  });

  it("has no warning when both kinds are scheduled, cleaned up and kept twice", async () => {
    atBoth();
    server.place.archive = { location: AT + "-a", local: true };
    server.schedule.archiveEnabled = true;
    server.schedule.archiveCron = "0 3 * * *";
    for (const place of ["snapshot-local", "snapshot-remote", "archive-local", "archive-remote"]) server.schedule.prunes[place] = { enabled: true, cron: "0 4 * * *" };
    await start();
    await waitFor(() => expect(card("snapshot")).toHaveTextContent(`on this computer and at ${AT}`));
    await waitFor(() => expect(warnings("snapshot")).toEqual([]));
    expect(warnings("archive")).toEqual([]);
  });

  it("counts the schedule and clean-up of all instances", async () => {
    server.schedule.snapshotEnabled = false;
    server.schedule.prunes = {};
    server.all = { supported: true, snapshotEnabled: true, snapshotCron: "0 2 * * 0", prunes: { "snapshot-local": { enabled: true, cron: "0 4 * * 0" } } };
    await start();
    expect(card("snapshot")).toHaveTextContent("weekly on Sunday at 2:00, with all instances");
    expect(warnings("snapshot")).toEqual(["one-place"]);
  });

  it("says unknown, not fine and not missing, for what could not be read", async () => {
    server.answers["GET backups?type=snapshot"] = () => json({ error: "no docker" }, 500);
    server.answers["GET backups/schedule"] = () => json({ error: "no crontab" }, 500);
    server.answers["GET backups/location?kind=snapshot"] = () => json({ error: "bad yaml" }, 500);
    await start();
    expect(card("snapshot")).toHaveTextContent(/Last backup\s*unknown/);
    expect(card("snapshot")).toHaveTextContent(/Runs\s*unknown/);
    expect(card("snapshot")).toHaveTextContent(/Kept\s*unknown/);
    expect(card("snapshot")).toHaveTextContent(/Last check\s*unknown/);
    expect(warnings("snapshot")).toEqual([]);
  });

  it("warns of overdue backups, damage, a silent remote place, a missing key and a missing clean-up", async () => {
    atBoth();
    server.snapshots[0] = { ...server.snapshots[0], where: "", encrypted: true, keyId: "k1", keyPresent: false, verified: { ok: false, time: "2026-12-21T00:00:00Z", reason: "truncated" } };
    server.answers["GET backups?type=remote-snapshot"] = () => json({ error: "no route" }, 502);
    server.schedule.prunes = {};
    selectedInstanceBackupFreshness.set({ instance: "inst", snapshot: "2026-12-20T02:00:00Z", snapshotOverdue: true });
    await start();
    await waitFor(() => expect(warnings("snapshot")).toEqual(["overdue", "damaged", "no-clean-up", "remote", "key"]));
    expect(card("snapshot")).toHaveTextContent("Old snapshots on this computer and at the remote place are never deleted on a schedule.");
    expect(card("snapshot")).toHaveTextContent("Snapshot 20261220-020000 was found damaged.");
  });

  it("opens the setting a warning leads to, and moves the focus there", async () => {
    await start();
    const section = document.getElementById("settings-places");
    expect(section.open).toBe(false);
    await fireEvent.click(within(card("snapshot")).getByRole("button", { name: "Add a remote place (snapshots)" }));
    await waitFor(() => expect(section.open).toBe(true));
    expect(document.activeElement).toBe(section.querySelector("summary"));
  });

  it("warns of no schedule of a retired instance no more", async () => {
    selectedInstanceRetired.set({ since: "2026-12-07", replacedBy: "fresh" });
    server.schedule.snapshotEnabled = false;
    await start();
    expect(card("snapshot")).toHaveTextContent("none: the instance is retired");
    expect(warnings("snapshot")).toEqual(["one-place"]);
    await waitFor(() => expect(document.getElementById("prune-snapshot-local-select")).toBeDisabled());
  });

  it("says that scheduling is not available, without asking for a schedule", async () => {
    server.schedule = { ...server.schedule, supported: false, snapshotEnabled: false };
    await start();
    expect(screen.getByText(/Backup scheduling is not available on this system/)).toBeInTheDocument();
    expect(card("snapshot")).toHaveTextContent("not available on this system");
    expect(warnings("snapshot")).toEqual(["one-place"]);
  });
});

describe("the list", () => {
  it("has one row for a set here and there, and says what the next clean-up deletes where", async () => {
    atBoth();
    await start();
    await waitFor(() => expect(row("20261001-020000")).not.toBeNull());
    expect(document.querySelectorAll('tr[data-backup="20261220-020000"]')).toHaveLength(1);
    expect(row("20261220-020000")).toHaveTextContent("both");
    expect(row("20261101-020000")).toHaveTextContent("this computer, not sent yet");
    expect(row("20261101-020000")).toHaveTextContent("deleted by the next clean-up");
    expect(row("20261101-020000")).toHaveTextContent("on this computer: older than 7 days");
    expect(row("20261001-020000")).toHaveTextContent("at the remote place: past the rules there");
    expect(screen.getByRole("tab", { name: "Snapshots 3" })).toHaveAttribute("aria-selected", "true");
  });

  it("shows what is here at once while the remote place is read, then what it failed with", async () => {
    atBoth();
    let fail;
    server.answers["GET backups?type=remote-snapshot"] = () => new Promise((resolve) => (fail = resolve));
    await start();
    expect(row("20261220-020000")).not.toBeNull();
    expect(list().getByRole("status")).toHaveTextContent("Reading the remote place…");
    server.answers["GET backups?type=remote-snapshot"] = undefined;
    fail(new Response(JSON.stringify({ error: "no route" }), { status: 502 }));
    expect(await list().findByText(/at the remote place could not be listed\. no route/)).toBeInTheDocument();
    expect(row("20261220-020000")).not.toBeNull();
    await fireEvent.click(list().getByRole("button", { name: "Try again" }));
    await waitFor(() => expect(row("20261001-020000")).not.toBeNull());
  });

  it("shows the remote place's sets when this computer's list fails, never an empty list", async () => {
    atBoth();
    server.answers["GET backups?type=snapshot"] = () => json({ error: "docker down" }, 500);
    await start();
    await waitFor(() => expect(row("20261001-020000")).not.toBeNull());
    expect(list().getByText(/The snapshots could not be loaded\. docker down/)).toBeInTheDocument();
    expect(list().queryByText(/No snapshots of/)).toBeNull();
  });

  it("says nothing is there only when both lists said so", async () => {
    atBoth();
    server.snapshots = [];
    server.answers["GET backups?type=remote-snapshot"] = () => json({ error: "no route" }, 502);
    await start();
    expect(await list().findByText(/could not be listed/)).toBeInTheDocument();
    expect(list().queryByText(/No snapshots of/)).toBeNull();
  });

  it("restores from this computer when the set is here, else from the remote place", async () => {
    atBoth();
    await start();
    await waitFor(() => expect(row("20261001-020000")).not.toBeNull());
    await fireEvent.click(screen.getByRole("button", { name: "Restore 20261220-020000" }));
    await fireEvent.click(screen.getByRole("button", { name: "Restore 20261001-020000" }));
    expect(restored).toEqual([{ stamp: "20261220-020000" }, { id: "", remote: { kind: "snapshot", stamp: "20261001-020000", location: AT } }]);
  });

  it("says why a database-only or incomplete set can't be restored", async () => {
    server.snapshots = [
      { timestampStr: "20261220-020000", full: false, keep: true, reason: "database only", where: "here" },
      { timestampStr: "20261219-020000", full: false, incomplete: true, keep: true, reason: "incomplete", where: "here" }
    ];
    await start();
    expect(row("20261220-020000")).toHaveTextContent("Database only: can't be restored on its own");
    expect(row("20261219-020000")).toHaveTextContent("Incomplete: can't be restored");
    expect(screen.queryByRole("button", { name: /^Restore 2026/ })).toBeNull();
    expect(screen.getByRole("button", { name: "Verify 20261220-020000" })).toBeEnabled();
  });

  it("switches between its tabs with the arrow keys", async () => {
    await start();
    const [snapshots, archives] = screen.getAllByRole("tab");
    await fireEvent.keyDown(snapshots, { key: "ArrowRight" });
    await waitFor(() => expect(archives).toHaveAttribute("aria-selected", "true"));
    expect(document.activeElement).toBe(archives);
    expect(row("abcdef01")).not.toBeNull();
    expect(row("20261220-020000")).toBeNull();
    await fireEvent.keyDown(archives, { key: "ArrowRight" });
    await waitFor(() => expect(snapshots).toHaveAttribute("aria-selected", "true"));
  });

  it("restores an archive kept in both places once, from here", async () => {
    server.place.archive = { location: AT, local: true };
    server.archives[0].where = "both";
    server.remoteArchives = [{ id: "999999999", key: "h@1", time: "2026-12-20T03:00:00Z", hostname: "h", keep: true, reason: "newest", where: "both" }];
    await start();
    await fireEvent.click(screen.getByRole("tab", { name: /Archives/ }));
    await waitFor(() => expect(row("abcdef01")).toHaveTextContent("both"));
    expect(document.querySelectorAll("tr[data-backup]")).toHaveLength(1);
    await fireEvent.click(screen.getByRole("button", { name: "Restore abcdef01" }));
    expect(restored).toEqual([{ id: "abcdef0123", remote: undefined }]);
  });
});

describe("deleting old backups", () => {
  const posts = () => calls.filter((c) => c.method === "POST" && c.path.startsWith("backups/prune")).map((c) => c.path);

  it("is offered only when something is marked", async () => {
    server.snapshots = [server.snapshots[0]];
    await start();
    expect(screen.queryByRole("button", { name: "Delete Old Snapshots Now" })).toBeNull();
  });

  it("asks for each place on its own, and a no at one still asks for the other", async () => {
    atBoth();
    await start();
    await waitFor(() => expect(row("20261001-020000")).not.toBeNull());
    ask.mockResolvedValueOnce(false).mockResolvedValueOnce(true);
    await fireEvent.click(screen.getByRole("button", { name: "Delete Old Snapshots Now" }));
    await waitFor(() => expect(posts()).toEqual(["backups/prune?type=remote-snapshot"]));
    expect(ask.mock.calls.map((c) => c[0])).toEqual([
      "Delete the 1 old snapshot on this computer? They cannot be restored from this computer afterwards.",
      "Delete the 1 old snapshot at the remote place? They cannot be restored from there afterwards."
    ]);
  });

  it("stops after a failure, so that its message stays", async () => {
    atBoth();
    server.answers["POST backups/prune"] = () => json({ error: "disk gone" }, 500);
    await start();
    await waitFor(() => expect(row("20261001-020000")).not.toBeNull());
    await fireEvent.click(screen.getByRole("button", { name: "Delete Old Snapshots Now" }));
    await waitFor(() => expect(notify.setError).toHaveBeenLastCalledWith(expect.stringContaining("disk gone")));
    expect(posts()).toEqual(["backups/prune"]);
    expect(ask).toHaveBeenCalledTimes(1);
  });
});

describe("the folded settings", () => {
  const summary = (id) => document.querySelector(`#settings-${id} > summary`);

  it("say the present value in one line", async () => {
    await start();
    expect(summary("schedule")).toHaveTextContent("Snapshots daily at 2:00, archives off");
    expect(summary("places")).toHaveTextContent("Snapshots on this computer, archives on this computer");
    expect(summary("kept")).toHaveTextContent("Snapshots on this computer: 7 days, 4 a week, 6 months; cleaned up daily at 4:00");
    expect(summary("kept")).toHaveTextContent("archives on this computer: 7 days, 4 a week, 6 months; no clean-up scheduled");
    expect(summary("encryption")).toHaveTextContent("New snapshots are not encrypted");
  });

  it("say that a change is not saved", async () => {
    await start();
    await fireEvent.change(screen.getByLabelText("Snapshots taken here:"), { target: { value: "weekly" } });
    expect(summary("schedule")).toHaveTextContent("unsaved changes");
    expect(summary("kept")).not.toHaveTextContent("unsaved changes");
    await fireEvent.input(document.getElementById("retention-keep-days"), { target: { value: "9" } });
    expect(summary("kept")).toHaveTextContent("unsaved changes");
  });

  const clean = () => document.getElementById("prune-snapshot-local-select");
  const posted = (path) => calls.filter((c) => c.method === "POST" && c.path.startsWith(path));

  it("save a place's numbers and clean-up together, leaving the unsaved schedule alone", async () => {
    await start();
    await fireEvent.change(screen.getByLabelText("Snapshots taken here:"), { target: { value: "weekly" } });
    await fireEvent.change(clean(), { target: { value: "weekly" } });
    await fireEvent.input(document.getElementById("retention-keep-days"), { target: { value: "9" } });
    server.answers["POST backups/schedule"] = () => {
      server.schedule.prunes["snapshot-local"] = { enabled: true, cron: "0 4 * * 0" };
      return json({ status: "success" });
    };
    await fireEvent.click(document.getElementById("btn-save-retention"));
    await waitFor(() => expect(notify.setSuccess).toHaveBeenLastCalledWith("Saved how long backups are kept."));
    expect(posted("backups/retention")[0].body).toEqual({ keepDays: 9, keepWeekly: 4, keepMonthly: 6 });
    expect(posted("backups/schedule")[0].body).toMatchObject({ snapshotCron: "0 2 * * *", prunes: { "snapshot-local": { enabled: true, cron: "0 4 * * 0" } } });
    // the schedule's own change is still there, not saved
    expect(screen.getByLabelText("Snapshots taken here:")).toHaveValue("weekly");
    expect(summary("schedule")).toHaveTextContent("unsaved changes");
    expect(summary("kept")).not.toHaveTextContent("unsaved changes");
  });

  it("the schedule's Save leaves a clean-up that is not saved alone", async () => {
    await start();
    await fireEvent.change(clean(), { target: { value: "weekly" } });
    await fireEvent.change(screen.getByLabelText("Snapshots taken here:"), { target: { value: "weekly" } });
    await fireEvent.click(document.getElementById("btn-save-backup-schedule"));
    await waitFor(() => expect(posted("backups/schedule")).toHaveLength(1));
    expect(posted("backups/schedule")[0].body.prunes["snapshot-local"]).toEqual({ enabled: true, cron: "0 4 * * *" });
    const reads = () => calls.filter((c) => c.method === "GET" && c.path === "backups/schedule");
    await waitFor(() => expect(reads()).toHaveLength(2));
    await waitFor(() => expect(clean()).toHaveValue("weekly"));
    expect(notify.setSuccess).toHaveBeenCalledWith("Backup schedule updated successfully.");
  });

  it("turning the archives on says that their clean-up is saved with it, and off takes it back", async () => {
    await start();
    const period = (value) => fireEvent.change(screen.getByLabelText("Archives made here:"), { target: { value } });
    await period("weekly");
    expect(document.getElementById("coupled-clean-up")).toHaveTextContent("Saved with it: the clean-up of the archives on this computer");
    await period("monthly");
    expect(document.getElementById("coupled-clean-up")).toHaveTextContent("Saved with it: the clean-up of the archives on this computer");
    await period("disabled");
    expect(document.getElementById("coupled-clean-up")).toBeNull();
    expect(document.getElementById("prune-archive-local-select")).toHaveValue("disabled");
    expect(summary("schedule")).not.toHaveTextContent("unsaved changes");
  });

  it.each([
    ["POST backups/schedule", "The numbers were saved, but the clean-up time was not: crontab locked"],
    ["POST backups/retention?place=snapshot-local", "The clean-up time was saved, but the numbers were not: crontab locked"]
  ])("report the half that failed (%s) and keep it as not saved", async (failing, message) => {
    await start();
    await fireEvent.change(clean(), { target: { value: "weekly" } });
    await fireEvent.input(document.getElementById("retention-keep-days"), { target: { value: "9" } });
    server.answers[failing] = () => json({ error: "crontab locked" }, 500);
    await fireEvent.click(document.getElementById("btn-save-retention"));
    await waitFor(() => expect(notify.setError).toHaveBeenLastCalledWith(expect.stringContaining(message)));
    expect(summary("kept")).toHaveTextContent("unsaved changes");
  });

  it("give the key-loss warning the warning colour only when encryption is on or being switched on", async () => {
    let decline;
    ask.mockImplementation(() => new Promise((resolve) => (decline = resolve)));
    await start();
    const warning = () => document.getElementById("backup-key-loss-warning");
    expect(warning()).not.toHaveClass("warn-text");
    await fireEvent.click(screen.getByRole("button", { name: "Turn on" }));
    expect(warning()).toHaveClass("warn-text");
    decline(false);
    await waitFor(() => expect(warning()).not.toHaveClass("warn-text"));
  });
});
