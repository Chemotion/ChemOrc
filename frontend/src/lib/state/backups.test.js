import { describe, it, expect, vi, afterEach } from "vitest";
import { createBackupsState } from "./backups.svelte.js";

vi.mock("./ask.svelte.js", () => ({ ask: vi.fn(async () => true), askText: vi.fn(async () => "") }));

const reply = (data, status = 200) => Promise.resolve({ ok: status < 300, status, json: () => Promise.resolve(data) });

function make(name, page = "backups") {
  const notify = { setLoading: vi.fn(), setError: vi.fn(), setSuccess: vi.fn() };
  const backups = createBackupsState({ notify, getSelectedInstance: () => name, getCurrentPage: () => page });
  return { backups, notify };
}

afterEach(() => vi.unstubAllGlobals());

describe("backups state without an instance", () => {
  it("asks the server for nothing", async () => {
    globalThis.fetch = vi.fn();
    const { backups } = make("");
    await backups.executeBackupInstance();
    await backups.executeBackupArchive();
    await backups.executePruneArchives();
    expect(globalThis.fetch).not.toHaveBeenCalled();
  });
});

describe("a schedule the server refused", () => {
  it("brings the switches back to what the server has", async () => {
    const stored = { supported: true, snapshotEnabled: false, archiveEnabled: false, periods: { snapshot: { daily: "0 2 * * *" }, archive: { daily: "0 3 * * *" }, prune: { daily: "0 4 * * *" } } };
    globalThis.fetch = vi.fn((url, options) => {
      if (options && options.method === "POST") return reply({ error: "no cron here" }, 500);
      return reply(stored);
    });
    const { backups, notify } = make("inst");
    await backups.fetchBackupSchedule();
    backups.backupCronEnabled = true;
    await backups.saveBackupSchedule();
    expect(notify.setError).toHaveBeenCalledWith(expect.stringContaining("no cron here"));
    expect(backups.backupCronEnabled).toBe(false);
  });
});

describe("a schedule saved while another instance is chosen", () => {
  it("does not take the drafts of the first one along", async () => {
    let name = "one";
    let saved = false;
    const stored = { supported: true, snapshotEnabled: false, archiveEnabled: false, prunes: { "snapshot-local": { enabled: false, cron: "0 4 * * *" } }, periods: { snapshot: { daily: "0 2 * * *" }, archive: { daily: "0 3 * * *" }, prune: { daily: "0 4 * * *" } } };
    globalThis.fetch = vi.fn(async (url, options) => {
      if (options && options.method === "POST") saved = true;
      else if (saved && name === "one") {
        // the other one is chosen, and its schedule read, while the saved
        // schedule of the first is read again
        name = "two";
        await backups.fetchBackupSchedule();
      }
      return reply(stored);
    });
    const notify = { setLoading: vi.fn(), setError: vi.fn(), setSuccess: vi.fn() };
    const backups = createBackupsState({ notify, getSelectedInstance: () => name, getCurrentPage: () => "backups" });
    await backups.fetchBackupSchedule();
    const place = "snapshot-local";
    backups.handlePruneChange(place, "daily"); // a draft of its own block, not saved here
    expect(backups.pruneOf(place).enabled).toBe(true);
    await backups.saveBackupSchedule();
    expect(backups.pruneOf(place).enabled).toBe(false);
  });
});

// the lists the state read, as the ?type= of each request ("" for another one)
function listReads(fetch) {
  return fetch.mock.calls.filter(([, options]) => !options).map(([url]) => /\/backups\?type=([\w-]+)$/.exec(url)?.[1]).filter(Boolean);
}
// a remote place for both kinds, kept here too
function bothPlaces() {
  globalThis.fetch = vi.fn((url) => {
    if (url.includes("/backups/location")) return reply({ location: "s3:https://s3.example.org/bucket/eln", local: true });
    if (url.includes("type=")) return reply([]);
    return reply({ done: [], failed: {}, message: "done", periods: {} });
  });
}

describe("a run for all instances", () => {
  it("reads again what is at the remote places", async () => {
    bothPlaces();
    const { backups } = make("inst");
    await backups.fetchPlaces();
    globalThis.fetch.mockClear();
    await backups.runAllInstances("snapshot");
    expect(listReads(globalThis.fetch).sort()).toEqual(["archive", "remote-archive", "remote-snapshot", "snapshot"]);
  });
});

describe("after a run or a prune of one kind", () => {
  it.each([
    ["executeBackupInstance", [], ["snapshot", "remote-snapshot"]],
    ["executePruneBackups", [], ["snapshot", "remote-snapshot"]],
    ["executeBackupArchive", [], ["archive", "remote-archive"]],
    ["executePruneArchives", [], ["archive", "remote-archive"]],
    ["pruneRemote", ["snapshot"], ["remote-snapshot", "snapshot"]],
    ["pruneRemote", ["archive"], ["remote-archive", "archive"]]
  ])("%s %j reads the lists of that kind only", async (action, args, read) => {
    bothPlaces();
    const { backups } = make("inst", "backups");
    await backups.fetchPlaces();
    globalThis.fetch.mockClear();
    await backups[action](...args);
    expect(listReads(globalThis.fetch)).toEqual(read);
  });
});

describe("the old archives of an instance that keeps them only at the remote place", () => {
  it.each([[false, "remote-archive"], [true, "archive"]])("kept here too: %s, are deleted where they are", async (local, type) => {
    globalThis.fetch = vi.fn((url) => {
      if (url.includes("/backups/location")) return reply({ location: "s3:https://s3.example.org/bucket/eln", local });
      if (url.includes("/prune")) return reply({ message: "done" });
      return reply([]);
    });
    const { backups } = make("inst");
    await backups.fetchPlaces();
    await backups.executePruneArchives();
    expect(globalThis.fetch.mock.calls.map(([url]) => url).filter((u) => u.includes("/prune"))).toEqual([expect.stringMatching(new RegExp(`type=${type}$`))]);
  });
});

describe("how long backups are kept, saved while another instance is chosen", () => {
  it("sends the schedule of the first one, not of the other", async () => {
    let name = "one";
    let answer; // ends the save of the numbers
    const posts = [];
    const stored = (hour) => ({ supported: true, snapshotEnabled: true, snapshotCron: `0 ${hour} * * *`, archiveEnabled: false, pruneJobs: { "snapshot-local": "prune" }, prunes: { "snapshot-local": { enabled: false, cron: "0 4 * * *" } }, periods: { snapshot: {}, archive: {}, prune: { daily: "0 4 * * *" } } });
    const numbers = { retention: { keepDays: 7 }, defaults: { keepDays: 7 } };
    globalThis.fetch = vi.fn((url, options) => {
      if (options?.method === "POST") {
        posts.push([url, JSON.parse(options.body)]);
        return url.includes("retention") ? new Promise((done) => (answer = () => done({ ok: true, status: 200, json: async () => ({}) }))) : reply({});
      }
      if (url.includes("retention")) return reply(numbers);
      if (url.includes("schedule")) return reply(stored(url.includes("/two/") ? 22 : 1));
      return reply([]);
    });
    const notify = { setLoading: vi.fn(), setError: vi.fn(), setSuccess: vi.fn() };
    const backups = createBackupsState({ notify, getSelectedInstance: () => name, getCurrentPage: () => "backups" });
    const place = "snapshot-local";
    await backups.fetchBackupSchedule();
    await backups.fetchBackupRetention(place);
    backups.draftOf(place).keepDays = 3;
    backups.handlePruneChange(place, "daily");
    const saving = backups.saveKept(place);
    await vi.waitFor(() => expect(answer).toBeTruthy());
    name = "two";
    await backups.fetchBackupSchedule();
    answer();
    await saving;
    const [url, body] = posts.at(-1);
    expect(url).toContain("/one/backups/schedule");
    expect(body.snapshotCron).toBe("0 1 * * *");
    expect(body.prunes[place]).toEqual({ enabled: true, cron: "0 4 * * *" });
  });
});

describe("the schedule of the instance shown before", () => {
  it("is gone once another one is chosen", async () => {
    const stored = { supported: false, snapshotEnabled: true, snapshotCron: "7 7 * * *", snapshotVerify: true, archiveEnabled: true, archiveCron: "8 8 * * *", pruneJobs: { "snapshot-local": "prune" }, prunes: { "snapshot-local": { enabled: true, cron: "9 9 * * *" } }, periods: {} };
    globalThis.fetch = vi.fn(() => reply(stored));
    const { backups } = make("one");
    await backups.fetchBackupSchedule();
    expect(backups.backupCronValue).toBe("7 7 * * *");
    backups.resetForInstanceSwitch();
    expect([backups.backupCronEnabled, backups.backupCronValue, backups.snapshotVerify, backups.archiveCronEnabled, backups.archiveCronValue]).toEqual([false, "", false, false, ""]);
    expect([backups.pruneOf("snapshot-local").enabled, backups.prunePeriodOf("snapshot-local"), backups.backupScheduleSupported]).toEqual([false, "disabled", true]);
  });
});
