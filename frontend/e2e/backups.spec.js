import { test, expect, dialog, toasts, openSettings } from "./fixtures.js";
import { apiError, PRUNE_TABLES, reply, SCHEDULE_PERIODS } from "./mocks.js";

// The Backups page: manual snapshots, the schedules,
// the place of the archives, encryption, retention, the lists with their
// verify / prune controls, the restore from files and the restore wizard.

const block = (page) => page.getByTestId("backups-block");
const archivesTab = (page) => block(page).getByRole("tab", { name: /^Archives/ }).click();
const backupRow = (page, name) => block(page).locator(`tr[data-backup="${name}"]`);

const SNAPSHOTS = [
  { timestampStr: "20261201-020000", time: "2026-12-01T02:00:00Z", full: true, keep: true, reason: "within retention", elnVersion: "4.0.2", encrypted: false, keyPresent: false },
  { timestampStr: "20261101-020000", time: "2026-11-01T02:00:00Z", full: true, full: false, keep: false, reason: "older than retention", elnVersion: "4.0.1", encrypted: true, keyId: "key1", keyPresent: false }
];
const ARCHIVES = [
  { id: "abcdef0123456789", time: "2026-12-02T03:00:00Z", paths: ["/data"], hostname: "host1", username: "root", keep: true, reason: "newest" },
  { id: "0123456789abcdef", time: "2026-10-02T03:00:00Z", paths: ["/data"], hostname: "host1", username: "root", keep: false, reason: "older than retention" }
];

// the lists, by the ?type= of the request, as GET /backups answers
function lists(app) {
  app.on("GET /api/instances/testinst/backups", ({ query }) => {
    const type = query.get("type");
    if (type === "archive") return ARCHIVES;
    if (type === "restorable") return SNAPSHOTS.filter((s) => s.full);
    return SNAPSHOTS;
  });
}

test.describe("manual snapshots", () => {
  test("Full Snapshot and Database Only send their portion and the list is read again", async ({ app }) => {
    const { page } = app;
    lists(app);
    app.on("POST /api/instances/testinst/backup", ({ body }) => ({ status: "success", message: `${body.portion} done.` }));
    await app.open("Backups");
    const before = app.sent("GET", "/api/instances/testinst/backups").length;
    await block(page).getByRole("button", { name: "Full Snapshot" }).click();
    await expect(toasts(page).getByText("full done.")).toBeVisible();
    expect(app.sent("POST", "/api/instances/testinst/backup")[0].body).toEqual({ portion: "full" });
    await expect.poll(() => app.sent("GET", "/api/instances/testinst/backups").length).toBeGreaterThan(before);
    await block(page).getByRole("button", { name: "Database Only" }).click();
    await expect(toasts(page).getByText("db done.")).toBeVisible();
    expect(app.sent("POST", "/api/instances/testinst/backup")[1].body).toEqual({ portion: "db" });
  });

  test("a failed snapshot shows the error and the buttons stay usable", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/instances/testinst/backup", apiError(500, "no space left on device"));
    await app.open("Backups");
    await block(page).getByRole("button", { name: "Full Snapshot" }).click();
    await expect(toasts(page).getByText("no space left on device")).toBeVisible();
    await expect(block(page).getByRole("button", { name: "Full Snapshot" })).toBeEnabled();
    await block(page).getByRole("button", { name: "Database Only" }).click();
    await expect.poll(() => app.sent("POST", "/api/instances/testinst/backup").length).toBe(2);
  });
});

test.describe("restore from files", () => {
  const open = async (app) => {
    await app.open("Backups");
    await block(app.page).getByRole("button", { name: "From Backup Files…" }).click();
    const modal = dialog(app.page, "Restore Instance from Backup");
    // the address starts as the prefix and has to be completed
    await modal.getByLabel("Access Address").fill("http://localhost");
    await expect(modal.getByRole("button", { name: "Restore & Create" })).toBeEnabled();
    return modal;
  };

  test("sends the form with its files and shows the result", async ({ app }) => {
    app.on("POST /api/instances/from-backup", { status: "success", message: "Restore started." });
    const modal = await open(app);
    await expect(modal.getByLabel("New Instance Name")).toHaveValue("testinst");
    await modal.getByLabel("New Instance Name").fill("restored");
    await modal.getByLabel("Port (Optional)").fill("4002");
    await modal.getByLabel("Database Backup File (Absolute path)").fill("/b/db.sql.gz");
    await modal.getByLabel("Data Backup File (Absolute path)").fill("/b/data.tar.gz");
    await modal.getByLabel(/Instance Folder Archive/).fill("/b/folder.tar.gz");
    await modal.getByRole("button", { name: "Restore & Create" }).click();
    await expect(toasts(app.page).getByText("Restore started.")).toBeVisible();
    await expect(modal).toHaveCount(0);
    expect(app.sent("POST", "/api/instances/from-backup")[0].body).toEqual({
      givenName: "restored",
      accessAddress: "http://localhost",
      port: "4002",
      folderFile: "/b/folder.tar.gz",
      dbFile: "/b/db.sql.gz",
      dataFile: "/b/data.tar.gz"
    });
  });

  test("Cancel sends nothing; the required fields hold the form back", async ({ app }) => {
    const modal = await open(app);
    await modal.getByRole("button", { name: "Restore & Create" }).click();
    expect(app.writes()).toEqual([]);
    await expect(modal).toBeVisible();
    await modal.getByRole("button", { name: "Cancel" }).click();
    await expect(modal).toHaveCount(0);
    expect(app.writes()).toEqual([]);
  });

  test("an encrypted backup asks for the key file and sends it again", async ({ app }) => {
    let first = true;
    app.on("POST /api/instances/from-backup", () => {
      if (first) {
        first = false;
        return reply(422, { error: "the backup is encrypted", missingKeyId: "key1" });
      }
      return { status: "success", message: "Restore started." };
    });
    const modal = await open(app);
    await modal.getByLabel("Database Backup File (Absolute path)").fill("/b/db.sql.gz");
    await modal.getByLabel("Data Backup File (Absolute path)").fill("/b/data.tar.gz");
    const seen = app.answer(true, "/keys/key1.txt");
    await modal.getByRole("button", { name: "Restore & Create" }).click();
    await expect(toasts(app.page).getByText("Restore started.")).toBeVisible();
    expect(seen[0]).toContain("key1");
    const calls = app.sent("POST", "/api/instances/from-backup");
    expect(calls[0].body.keyFile).toBeUndefined();
    expect(calls[1].body.keyFile).toBe("/keys/key1.txt");
  });

  test("a refused restore shows the error and keeps the form", async ({ app }) => {
    app.on("POST /api/instances/from-backup", apiError(500, "the dump is not a database dump"));
    const modal = await open(app);
    await modal.getByLabel("Database Backup File (Absolute path)").fill("/b/x");
    await modal.getByLabel("Data Backup File (Absolute path)").fill("/b/y");
    await modal.getByRole("button", { name: "Restore & Create" }).click();
    await expect(toasts(app.page).getByText("the dump is not a database dump")).toBeVisible();
    await expect(modal.getByLabel("Database Backup File (Absolute path)")).toHaveValue("/b/x");
  });
});

test.describe("restore wizard (by replacement)", () => {
  const open = async (app) => {
    lists(app);
    await app.open();
    await app.page.getByTestId("operations").getByRole("button", { name: "Restore from Backup", exact: true }).click();
    return dialog(app.page, /Restore testinst/);
  };

  test("offers the full snapshots, then the choices, and shows what changed", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/instances/testinst/replace", {
      status: "success",
      message: "Restored testinst from snapshot 20261201-020000.",
      result: { stamp: "20261201-020000", oldName: "testinst", newName: "testinst", retiredName: "testinst-retired", retiredRemoved: false },
      porting: ["internal name: testinst-1 -> testinst-2"]
    });
    const modal = await open(app);
    await expect(modal.getByText("step 1 of 2")).toBeVisible();
    // only the full snapshot is offered, as GET ?type=restorable answers
    expect(app.sent("GET", "/api/instances/testinst/backups").some((c) => c.query === "?type=restorable")).toBe(true);
    await expect(modal.getByLabel("Full snapshot to restore").locator("option")).toHaveCount(1);
    await modal.getByRole("button", { name: "Next" }).click();
    await expect(modal.getByText("step 2 of 2")).toBeVisible();
    await modal.getByRole("button", { name: "Back" }).click();
    await modal.getByRole("button", { name: "Next" }).click();
    await modal.getByRole("button", { name: "Restore", exact: true }).click();
    await expect(modal.getByText("Restored testinst from snapshot 20261201-020000.")).toBeVisible();
    await expect(modal.getByText("internal name: testinst-1 -> testinst-2")).toBeVisible();
    expect(app.sent("POST", "/api/instances/testinst/replace")[0].body).toEqual({
      stamp: "20261201-020000",
      archiveId: "",
      takeName: true,
      newName: "",
      moveBackups: true,
      moveSchedules: true,
      removeRetired: false
    });
    await modal.getByRole("button", { name: "Close" }).last().click();
    await expect(modal).toHaveCount(0);
  });

  test("another name warns, needs the name, and the choices are sent", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/instances/testinst/replace", {
      status: "success",
      message: "ok",
      result: { stamp: "20261201-020000", oldName: "testinst", newName: "fresh", retiredName: "testinst", retiredRemoved: true },
      porting: []
    });
    const modal = await open(app);
    await modal.getByRole("button", { name: "Next" }).click();
    const restore = modal.getByRole("button", { name: "Restore", exact: true });
    await modal.getByLabel(/The new instance takes the name/).uncheck();
    await expect(modal.getByText(/may break/)).toBeVisible();
    await expect(restore).toBeDisabled();
    await modal.getByLabel("Name of the new instance").fill("fresh");
    await expect(restore).toBeEnabled();
    await modal.getByLabel(/Move the backups/).uncheck();
    await modal.getByLabel(/Move the backup schedules/).uncheck();
    await modal.getByLabel(/Remove the old instance/).check();
    await restore.click();
    await expect(modal.getByText("step")).toHaveCount(0);
    expect(app.sent("POST", "/api/instances/testinst/replace")[0].body).toEqual({
      stamp: "20261201-020000",
      archiveId: "",
      takeName: false,
      newName: "fresh",
      moveBackups: false,
      moveSchedules: false,
      removeRetired: true
    });
  });

  test("Cancel sends nothing", async ({ app }) => {
    const modal = await open(app);
    await modal.getByRole("button", { name: "Cancel" }).click();
    await expect(modal).toHaveCount(0);
    expect(app.writes()).toEqual([]);
  });

  test("without a full snapshot Next stays disabled and the page says so", async ({ app }) => {
    app.on("GET /api/instances/testinst/backups", []);
    await app.open();
    await app.page.getByTestId("operations").getByRole("button", { name: "Restore from Backup", exact: true }).click();
    const modal = dialog(app.page, /Restore testinst/);
    await expect(modal.getByText(/has no full snapshot/)).toBeVisible();
    await expect(modal.getByRole("button", { name: "Next" })).toBeDisabled();
  });

  test("a failed restore shows the error and says everything was put back", async ({ app }) => {
    app.on("POST /api/instances/testinst/replace", apiError(500, "the new instance did not start"));
    const modal = await open(app);
    await modal.getByRole("button", { name: "Next" }).click();
    await modal.getByRole("button", { name: "Restore", exact: true }).click();
    await expect(toasts(app.page).getByText("the new instance did not start")).toBeVisible();
    await expect(modal.getByText("step 2 of 2")).toBeVisible();
    await expect(modal.getByRole("button", { name: "Restore", exact: true })).toBeEnabled();
  });

  test("a snapshot list that cannot be read says so and Try again reads it", async ({ app }) => {
    let fail = true;
    app.on("GET /api/instances/testinst/backups", ({ query }) =>
      query.get("type") === "restorable" && fail ? apiError(500, "the backups folder is unreadable") : SNAPSHOTS
    );
    await app.open();
    await app.page.getByTestId("operations").getByRole("button", { name: "Restore from Backup", exact: true }).click();
    const modal = dialog(app.page, /Restore testinst/);
    await expect(modal.getByText("The snapshots could not be listed. the backups folder is unreadable")).toBeVisible();
    fail = false;
    await modal.getByRole("button", { name: "Try again" }).click();
    await expect(modal.getByLabel("Full snapshot to restore")).toBeVisible();
  });

  test("an archive is restored through the same wizard with its id", async ({ app }) => {
    const { page } = app;
    lists(app);
    app.on("POST /api/instances/testinst/replace", {
      status: "success",
      message: "ok",
      result: { stamp: "s", oldName: "testinst", newName: "testinst", retiredName: "testinst-r", retiredRemoved: false },
      porting: []
    });
    await app.open("Backups");
    await archivesTab(page);
    await backupRow(page, "abcdef01").getByRole("button", { name: "Restore abcdef01" }).click();
    const modal = dialog(page, /Restore testinst/);
    await expect(modal.getByText("abcdef0123456789")).toBeVisible();
    await modal.getByRole("button", { name: "Next" }).click();
    await modal.getByRole("button", { name: "Restore", exact: true }).click();
    await expect.poll(() => app.sent("POST", "/api/instances/testinst/replace").length).toBe(1);
    expect(app.sent("POST", "/api/instances/testinst/replace")[0].body).toMatchObject({ stamp: "", archiveId: "abcdef0123456789", takeName: true });
  });
});

test.describe("all instances", () => {
  test("Snapshot All and Archive All send the job and report who was done", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/system/backups/run", ({ body }) => ({ done: ["testinst"], failed: body.job === "archive" ? { other: "restic is missing" } : {} }));
    await app.open("Backups");
    await block(page).getByRole("button", { name: "Snapshot All Instances" }).click();
    await expect(toasts(page).getByText("The snapshot is done for: testinst.")).toBeVisible();
    await block(page).getByRole("button", { name: "Archive All Instances" }).click();
    await expect(toasts(page).getByText("The archive failed for: other (restic is missing)")).toBeVisible();
    expect(app.sent("POST", "/api/system/backups/run").map((c) => c.body)).toEqual([{ job: "snapshot" }, { job: "archive" }]);
  });

  test("a refused run shows the error", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/system/backups/run", apiError(400, "unknown job"));
    await app.open("Backups");
    await block(page).getByRole("button", { name: "Snapshot All Instances" }).click();
    await expect(toasts(page).getByText("unknown job")).toBeVisible();
    await expect(block(page).getByRole("button", { name: "Snapshot All Instances" })).toBeEnabled();
  });
});

test.describe("this instance's schedule", () => {
  test("the schedule and each place's clean-up are saved apart, each leaving the other's changes", async ({ app }) => {
    const { page, state } = app;
    state.schedule = { ...state.schedule, snapshotEnabled: false };
    await app.open("Backups");
    await openSettings(page, "schedule");
    await openSettings(page, "kept");
    await expect(page.locator("#backup-enabled-toggle")).toHaveCount(0);
    await expect(page.locator("#backup-period-select")).toHaveValue("disabled");
    await page.locator("#backup-period-select").selectOption("weekly");
    await page.getByLabel("Verify each scheduled snapshot").check();
    await expect(page.locator("#prune-snapshot-local-select")).toHaveValue("disabled");
    await page.locator("#prune-snapshot-local-select").selectOption("custom");
    await page.locator("#prune-snapshot-local-cron").fill("15 5 * * 1");
    expect(app.writes()).toEqual([]);
    await page.locator("#btn-save-retention").click();
    await expect(toasts(page).getByText("Saved how long backups are kept.")).toBeVisible();
    await expect(page.locator("#backup-period-select")).toHaveValue("weekly");
    await expect(page.getByText("The schedule has unsaved changes.")).toBeVisible();
    await page.locator("#btn-save-backup-schedule").click();
    await expect(toasts(page).getByText("Backup schedule updated successfully.")).toBeVisible();
    const sent = app.sent("POST", "/api/instances/testinst/backups/schedule").map((c) => c.body);
    const prunes = {
      "snapshot-local": { enabled: true, cron: "15 5 * * 1" },
      "snapshot-remote": { enabled: false, cron: "15 4 * * *" },
      "archive-local": { enabled: false, cron: "30 4 * * 0" },
      "archive-remote": { enabled: false, cron: "45 4 * * 0" }
    };
    expect(sent).toEqual([
      { supported: true, snapshotEnabled: false, snapshotCron: "0 2 * * *", snapshotVerify: false, archiveEnabled: false, archiveCron: "0 3 * * *", prunes },
      { supported: true, snapshotEnabled: true, snapshotCron: "0 2 * * 0", snapshotVerify: true, archiveEnabled: false, archiveCron: "0 3 * * *", prunes }
    ]);
    // the numbers did not change
    expect(app.sent("POST", "/api/instances/testinst/backups/retention")).toHaveLength(0);
  });

  test("a custom cron expression of the creation is sent as typed", async ({ app }) => {
    const { page } = app;
    await app.open("Backups");
    await openSettings(page, "schedule");
    await page.locator("#backup-period-select").selectOption("custom");
    await page.locator("#backup-cron-expr").fill("5 1 * * *");
    await page.locator("#btn-save-backup-schedule").click();
    await expect(toasts(page).getByText("Backup schedule updated successfully.")).toBeVisible();
    expect(app.sent("POST", "/api/instances/testinst/backups/schedule")[0].body).toMatchObject({ snapshotEnabled: true, snapshotCron: "5 1 * * *" });
  });

  test("the period of the archives changes the draft, and Save Schedule saves it with the clean-up of the archives here, weekly", async ({ app }) => {
    const { page } = app;
    await app.open("Backups");
    await openSettings(page, "schedule");
    await page.locator("#archive-period-select").selectOption("weekly");
    expect(app.sent("POST", "/api/instances/testinst/backups/schedule")).toHaveLength(0);
    await expect(page.locator("#prune-archive-local-select")).toHaveValue("weekly");
    await page.locator("#btn-save-backup-schedule").click();
    await expect(toasts(page).getByText("Backup schedule updated successfully.")).toBeVisible();
    expect(app.sent("POST", "/api/instances/testinst/backups/schedule")[0].body).toMatchObject({
      archiveEnabled: true,
      archiveCron: "0 3 * * 0",
      prunes: { "archive-local": { enabled: true, cron: "30 4 * * 0" }, "snapshot-local": { enabled: false } }
    });
    await expect(page.locator("#prune-archive-local-select")).toHaveValue("weekly");
  });

  test("a custom cron expression of the archives is sent as typed", async ({ app }) => {
    const { page } = app;
    await app.open("Backups");
    await openSettings(page, "schedule");
    await page.locator("#archive-period-select").selectOption("custom");
    await page.locator("#archive-cron-expr").fill("10 5 * * 6");
    await page.locator("#btn-save-backup-schedule").click();
    await expect(toasts(page).getByText("Backup schedule updated successfully.")).toBeVisible();
    expect(app.sent("POST", "/api/instances/testinst/backups/schedule")[0].body).toMatchObject({ archiveEnabled: true, archiveCron: "10 5 * * 6" });
  });

  test("the schedule has the snapshots and the archives side by side, on a narrow screen one below the other", async ({ app }) => {
    const { page } = app;
    await app.open("Backups");
    await openSettings(page, "schedule");
    const box = (id) => page.locator(id).boundingBox();
    await page.setViewportSize({ width: 1440, height: 900 });
    let [s, a] = [await box("#backup-period-select"), await box("#archive-period-select")];
    expect(a.x).toBeGreaterThan(s.x + s.width);
    expect(Math.abs(a.y - s.y)).toBeLessThan(2);
    await page.setViewportSize({ width: 600, height: 900 });
    [s, a] = [await box("#backup-period-select"), await box("#archive-period-select")];
    expect(a.y).toBeGreaterThan(s.y + s.height);
  });

  test("a refused schedule shows the error and the page stays usable", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/instances/testinst/backups/schedule", apiError(500, "crontab: permission denied"));
    await app.open("Backups");
    await openSettings(page, "schedule");
    await page.locator("#btn-save-backup-schedule").click();
    await expect(toasts(page).getByText("crontab: permission denied")).toBeVisible();
    await expect(page.locator("#btn-save-backup-schedule")).toBeEnabled();
  });

  test("without a scheduler the switches are off and the notice says why", async ({ app }) => {
    const { page, state } = app;
    state.schedule = { ...state.schedule, supported: false };
    await app.open("Backups");
    await expect(page.getByText("Backup scheduling is not available on this system")).toBeVisible();
    await openSettings(page, "schedule");
    await expect(page.locator("#backup-period-select")).toBeDisabled();
    await expect(page.locator("#btn-save-backup-schedule")).toBeDisabled();
  });
});

test.describe("the folder of the backups on this computer", () => {
  test("choosing another folder asks with the size before the move; Back to the Instance's Folder moves them back", async ({ app }) => {
    const { page } = app;
    await app.open("Backups");
    await openSettings(page, "places");
    const folder = page.locator("#snapshot-folder-section");
    await expect(folder.getByText("/work/instances/testinst-12345/backup")).toBeVisible();
    await folder.getByRole("button", { name: "Choose Another Folder" }).click();
    await folder.getByLabel("Folder").fill("/mnt/disk2/eln-snapshots");
    await folder.getByRole("button", { name: "Check the Folder" }).click();
    await expect(folder.getByText(/This moves 1\.5 KiB/)).toBeVisible();
    const declined = app.answer(false);
    await folder.getByRole("button", { name: "Save and Move" }).click();
    await expect.poll(() => declined.length).toBe(1);
    expect(declined[0]).toContain("This moves 1.5 KiB");
    await expect(folder.getByText("Nothing was changed.")).toBeVisible();
    app.answer(true);
    await folder.getByRole("button", { name: "Save and Move" }).click();
    await expect(toasts(page).getByText("The snapshots are kept in /mnt/disk2/eln-snapshots from now on.")).toBeVisible();
    await expect(folder.getByText("/mnt/disk2/eln-snapshots", { exact: true })).toBeVisible();
    app.answer(true);
    await folder.getByRole("button", { name: "Back to the Instance's Folder" }).click();
    await expect(folder.getByText("/work/instances/testinst-12345/backup", { exact: true })).toBeVisible();
    expect(app.sent("POST", "/api/instances/testinst/backups/folder").map((r) => r.body)).toEqual([
      { kind: "snapshot", path: "/mnt/disk2/eln-snapshots" },
      { kind: "snapshot", path: "/mnt/disk2/eln-snapshots" },
      { kind: "snapshot", path: "/mnt/disk2/eln-snapshots", move: true },
      { kind: "snapshot", path: "" },
      { kind: "snapshot", path: "", move: true }
    ]);
  });
});

test.describe("where the archives are", () => {
  test("Test connection shows a refusal, and Close leaves the form without a request to save", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/instances/testinst/backups/location/test", apiError(400, "the bucket does not exist"));
    await app.open("Backups");
    await openSettings(page, "places");
    const place = page.locator("#archive-location-section");
    await place.getByRole("button", { name: /^(Change|Set a remote place)$/ }).click();
    const test = place.getByRole("button", { name: "Test connection" });
    await expect(test).toBeDisabled();
    await place.getByLabel("Location").fill("s3:https://s3.example.org/none");
    await test.click();
    await expect(place.getByText("the bucket does not exist")).toBeVisible();
    await place.getByRole("button", { name: "Close", exact: true }).click();
    await expect(place.getByLabel("Location")).toHaveCount(0);
    expect(app.sent("POST", "/api/instances/testinst/backups/location")).toHaveLength(0);
  });

  test("Keep them in the instance's folder again asks first", async ({ app }) => {
    const { page, state } = app;
    state.archiveLocation = "s3:https://s3.example.org/b/x";
    state.archiveLocal = true;
    await app.open("Backups");
    await openSettings(page, "places");
    const place = page.locator("#archive-location-section");
    const dismissed = app.answer(false);
    await place.getByRole("button", { name: "Keep them in the instance's folder again" }).click();
    await expect.poll(() => dismissed.length).toBe(1);
    expect(dismissed[0]).toContain("stay there");
    expect(app.sent("DELETE", "/api/instances/testinst/backups/location")).toHaveLength(0);
    app.answer(true);
    await place.getByRole("button", { name: "Keep them in the instance's folder again" }).click();
    await expect(toasts(page).getByText("The archives are kept in the instance's folder again.")).toBeVisible();
    expect(app.sent("DELETE", "/api/instances/testinst/backups/location")).toHaveLength(1);
    await expect(place.getByText("No remote place: the archives are kept on this computer only.")).toBeVisible();
  });

  test("an SFTP server takes the typed key file with the test; Keep them in the folder works inside the form", async ({ app }) => {
    const { page, state } = app;
    state.archiveLocation = "s3:https://s3.example.org/b/x";
    await app.open("Backups");
    await openSettings(page, "places");
    const place = page.locator("#archive-location-section");
    await place.getByRole("button", { name: /^(Change|Set a remote place)$/ }).click();
    await place.getByLabel("Storage").selectOption("sftp");
    await place.getByLabel("Location").fill("sftp://backup@server.example.org//backups/eln");
    await place.getByLabel("The private SSH key", { exact: true }).fill("-----BEGIN KEY-----");
    await place.getByRole("button", { name: "Test connection" }).click();
    await expect(place.getByText(/The location answers/)).toBeVisible();
    const test = state.locationCalls.find((c) => c.path.endsWith("/test"));
    expect(test.body).toMatchObject({ location: "sftp://backup@server.example.org//backups/eln", keyFile: "-----BEGIN KEY-----" });

    // the button inside the open form asks first, with the server's words
    // about the only copies there, then returns the archives to the folder
    const asked = app.answer(true);
    await place.getByRole("button", { name: "Keep them in the instance's folder again" }).click();
    await expect.poll(() => app.sent("DELETE", "/api/instances/testinst/backups/location").length).toBe(2);
    expect(asked[0]).toContain("those are the only copies");
    await expect(toasts(page).getByText(/The archives are kept in the instance's folder again/)).toBeVisible();
  });

  test("a refused save shows the error and the form stays", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/instances/testinst/backups/location", apiError(400, "the location needs a password"));
    await app.open("Backups");
    await openSettings(page, "places");
    const place = page.locator("#archive-location-section");
    await place.getByRole("button", { name: /^(Change|Set a remote place)$/ }).click();
    await place.getByLabel("Location").fill("s3:https://s3.example.org/b/x");
    await place.getByRole("button", { name: "Save", exact: true }).click();
    await expect(place.getByText("the location needs a password")).toBeVisible();
    await expect(place.getByLabel("Location")).toHaveValue("s3:https://s3.example.org/b/x");
  });

  test("a place that cannot be read says so and Try again reads it", async ({ app }) => {
    const { page, state } = app;
    let fail = true;
    app.on("GET /api/instances/testinst/backups/location", () =>
      fail
        ? apiError(500, "chem_orc.yml is unreadable")
        : { location: "", folder: "/f", set: [], hasKeyFile: false, folderArchives: false, backends: [] }
    );
    await app.open("Backups");
    await openSettings(page, "places");
    const place = page.locator("#archive-location-section");
    await expect(place.getByText("The place of the archives could not be loaded.")).toBeVisible();
    fail = false;
    await place.getByRole("button", { name: "Try again" }).click();
    await expect(place.getByRole("button", { name: "Set a remote place" })).toBeVisible();
    void state;
  });
});

test.describe("encryption", () => {
  const status = (over = {}) => ({ enabled: false, algorithm: "age", recipient: "", keyId: "", keyStored: false, keyFile: "", format: "age", warning: "Lose the key and the snapshots are lost.", ...over });

  test("Turn on asks, shows the key-loss warning, and sends the confirmation", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/instances/testinst/backups/encryption", ({ body }) => status({ enabled: body.enabled, keyId: "k-123", keyStored: true, keyFile: "/keys/k-123" }));
    await app.open("Backups");
    await openSettings(page, "encryption");
    const section = page.locator("#backup-encryption-section");
    await expect(section.getByText("OFF", { exact: true })).toBeVisible();
    await expect(section.locator("#backup-key-loss-warning")).toHaveText("Lose the key and the encrypted backups are unreadable.");
    const no = app.answer(false);
    await section.getByRole("button", { name: "Turn on" }).click();
    await expect.poll(() => no.length).toBe(1);
    expect(no[0]).toContain("Encrypt the new snapshots?");
    expect(app.sent("POST", "/api/instances/testinst/backups/encryption")).toHaveLength(0);
    app.answer(true);
    await section.getByRole("button", { name: "Turn on" }).click();
    await expect(toasts(page).getByText("New snapshots are encrypted (key k-123).")).toBeVisible();
    expect(app.sent("POST", "/api/instances/testinst/backups/encryption")[0].body).toEqual({ enabled: true, newKey: false, iUnderstandKeyLoss: true });
    await expect(section.getByText("ON", { exact: true })).toBeVisible();
    await expect(section.getByText("k-123", { exact: true })).toBeVisible();
  });

  test("New key and Turn off send their own bodies, each after a confirmation", async ({ app }) => {
    const { page } = app;
    app.on("GET /api/instances/testinst/backups/encryption", status({ enabled: true, keyId: "k-1", keyStored: true, keyFile: "/keys/k-1" }));
    app.on("POST /api/instances/testinst/backups/encryption", ({ body }) => status({ enabled: body.enabled, keyId: "k-2" }));
    await app.open("Backups");
    await openSettings(page, "encryption");
    const section = page.locator("#backup-encryption-section");
    const asked = app.answer(true);
    await section.getByRole("button", { name: "New key" }).click();
    await expect(toasts(page).getByText("New snapshots are encrypted (key k-2).")).toBeVisible();
    expect(asked[0]).toContain("Make a new key");
    app.answer(true);
    await section.getByRole("button", { name: "Turn off" }).click();
    await expect(toasts(page).getByText("New snapshots are no longer encrypted.")).toBeVisible();
    expect(app.sent("POST", "/api/instances/testinst/backups/encryption").map((c) => c.body)).toEqual([
      { enabled: true, newKey: true, iUnderstandKeyLoss: true },
      { enabled: false, newKey: false, iUnderstandKeyLoss: false }
    ]);
  });

  test("Turn off declined sends nothing", async ({ app }) => {
    const { page } = app;
    app.on("GET /api/instances/testinst/backups/encryption", status({ enabled: true, keyId: "k-1", keyStored: true, keyFile: "/keys/k-1" }));
    await app.open("Backups");
    await openSettings(page, "encryption");
    const asked = app.answer(false);
    await page.locator("#backup-encryption-section").getByRole("button", { name: "Turn off" }).click();
    await expect.poll(() => asked.length).toBe(1);
    expect(app.writes()).toEqual([]);
  });

  test("a refused switch shows the error and the state stays", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/instances/testinst/backups/encryption", apiError(500, "age is not installed"));
    await app.open("Backups");
    await openSettings(page, "encryption");
    app.answer(true);
    await page.locator("#backup-encryption-section").getByRole("button", { name: "Turn on" }).click();
    await expect(toasts(page).getByText("age is not installed")).toBeVisible();
    await expect(page.locator("#backup-encryption-section").getByText("OFF", { exact: true })).toBeVisible();
  });

  test("a state that cannot be read says so and Try again reads it", async ({ app }) => {
    const { page } = app;
    let fail = true;
    app.on("GET /api/instances/testinst/backups/encryption", () => (fail ? apiError(500, "no keys folder") : status()));
    await app.open("Backups");
    await openSettings(page, "encryption");
    const section = page.locator("#backup-encryption-section");
    await expect(section.getByText("The encryption could not be loaded.")).toBeVisible();
    fail = false;
    await section.getByRole("button", { name: "Try again" }).click();
    await expect(section.getByRole("button", { name: "Turn on" })).toBeVisible();
  });
});

test.describe("retention", () => {
  test("Save sends the three numbers; Defaults restores the shown defaults", async ({ app }) => {
    const { page } = app;
    app.on("GET /api/instances/testinst/backups/retention", {
      retention: { keepDays: 10, keepWeekly: 2, keepMonthly: 3 },
      defaults: { keepDays: 7, keepWeekly: 4, keepMonthly: 6 },
      weeklyUntilDays: 35
    });
    app.on("POST /api/instances/testinst/backups/retention", { status: "success" });
    await app.open("Backups");
    await openSettings(page, "kept");
    const keepDays = page.locator("#retention-keep-days");
    await expect(keepDays).toHaveValue("10");
    await page.locator("#backup-retention-section").getByRole("button", { name: "Defaults" }).first().click();
    await expect(keepDays).toHaveValue("7");
    await expect(page.locator("#retention-keep-weekly")).toHaveValue("4");
    await expect(page.locator("#retention-keep-monthly")).toHaveValue("6");
    expect(app.sent("POST", "/api/instances/testinst/backups/retention")).toHaveLength(0);
    await keepDays.fill("14");
    await page.locator("#btn-save-retention").click();
    await expect(toasts(page).getByText("Saved how long backups are kept.")).toBeVisible();
    expect(app.sent("POST", "/api/instances/testinst/backups/retention")[0].body).toEqual({ keepDays: 14, keepWeekly: 4, keepMonthly: 6 });
  });

  test("a refused retention shows the error", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/instances/testinst/backups/retention", apiError(400, "keepDays must be between 0 and 3650"));
    await app.open("Backups");
    await openSettings(page, "kept");
    await page.locator("#btn-save-retention").click();
    await expect(toasts(page).getByText("keepDays must be between 0 and 3650")).toBeVisible();
    await expect(page.locator("#btn-save-retention")).toBeEnabled();
  });

  test("a retention that cannot be read says so and Try again reads it", async ({ app }) => {
    const { page } = app;
    let fail = true;
    app.on("GET /api/instances/testinst/backups/retention", () =>
      fail ? apiError(500, "no settings") : { retention: { keepDays: 7, keepWeekly: 4, keepMonthly: 6 }, defaults: { keepDays: 7, keepWeekly: 4, keepMonthly: 6 }, weeklyUntilDays: 35 }
    );
    await app.open("Backups");
    await openSettings(page, "kept");
    const section = page.locator("#backup-retention-section");
    await expect(section.getByText("The retention could not be loaded.")).toBeVisible();
    fail = false;
    await section.getByRole("button", { name: "Try again" }).click();
    await expect(page.locator("#retention-keep-days")).toHaveValue("7");
  });
});

test.describe("snapshot list", () => {
  test("shows what the next clean-up deletes, verifies a set, and deletes the old ones", async ({ app }) => {
    const { page } = app;
    lists(app);
    app.on("POST /api/instances/testinst/backups/verify", ({ body }) => ({ kind: "snapshot", target: body.target, time: "2026-12-10T10:00:00Z", ok: true, files: 5 }));
    app.on("POST /api/instances/testinst/backups/prune", { message: "Successfully deleted 1 old snapshot files.", deletedCount: 1 });
    await app.open("Backups");
    const row = (stamp) => backupRow(page, stamp);
    await expect(row("20261201-020000")).not.toContainText("deleted by the next clean-up");
    await expect(row("20261101-020000").getByText("deleted by the next clean-up")).toBeVisible();
    await expect(row("20261101-020000").getByText("on this computer: older than retention")).toBeVisible();
    await expect(row("20261101-020000").getByText("(key not here)")).toBeVisible();
    await row("20261201-020000").getByRole("button", { name: "Verify" }).click();
    await expect(toasts(page).getByText("Snapshot 20261201-020000 read back intact.")).toBeVisible();
    expect(app.sent("POST", "/api/instances/testinst/backups/verify")[0].body).toEqual({ target: "20261201-020000" });
    const declined = app.answer(false);
    await block(page).getByRole("button", { name: "Delete Old Snapshots Now" }).click();
    await expect.poll(() => declined.length).toBe(1);
    expect(declined[0]).toContain("Delete the 1 old snapshot on this computer");
    expect(app.sent("POST", "/api/instances/testinst/backups/prune")).toHaveLength(0);
    app.answer(true);
    await block(page).getByRole("button", { name: "Delete Old Snapshots Now" }).click();
    await expect(toasts(page).getByText("Successfully deleted 1 old snapshot files.")).toBeVisible();
    expect(app.sent("POST", "/api/instances/testinst/backups/prune")[0].query).toBe("");
  });

  test("a row's Restore opens the wizard with that snapshot chosen", async ({ app }) => {
    const { page } = app;
    const two = [SNAPSHOTS[0], { ...SNAPSHOTS[0], timestampStr: "20261115-020000", time: "2026-11-15T02:00:00Z" }];
    app.on("GET /api/instances/testinst/backups", ({ query }) => (query.get("type") === "archive" ? [] : two));
    app.on("POST /api/instances/testinst/replace", {
      status: "success",
      message: "ok",
      result: { stamp: "20261115-020000", oldName: "testinst", newName: "testinst", retiredName: "testinst-r", retiredRemoved: false },
      porting: []
    });
    await app.open("Backups");
    await backupRow(page, "20261115-020000").getByRole("button", { name: "Restore 20261115-020000" }).click();
    const modal = dialog(page, /Restore testinst/);
    await expect(modal.getByLabel("Full snapshot to restore")).toHaveValue("20261115-020000");
    await modal.getByRole("button", { name: "Next" }).click();
    await modal.getByRole("button", { name: "Restore", exact: true }).click();
    await expect.poll(() => app.sent("POST", "/api/instances/testinst/replace").length).toBe(1);
    expect(app.sent("POST", "/api/instances/testinst/replace")[0].body).toMatchObject({ stamp: "20261115-020000", archiveId: "" });
    expect(app.sent("POST", "/api/instances/testinst/replace")[0].body.remote).toBeUndefined();
  });

  test("a chosen snapshot that is gone is not replaced by another", async ({ app }) => {
    const { page } = app;
    app.on("GET /api/instances/testinst/backups", ({ query }) =>
      query.get("type") === "restorable" ? [SNAPSHOTS[0]] : query.get("type") === "archive" ? [] : [{ ...SNAPSHOTS[0], timestampStr: "20261115-020000" }]
    );
    await app.open("Backups");
    await backupRow(page, "20261115-020000").getByRole("button", { name: "Restore 20261115-020000" }).click();
    const modal = dialog(page, /Restore testinst/);
    await expect(modal.getByText("The snapshot you chose is no longer there: choose another")).toBeAttached();
    await expect(modal.getByRole("button", { name: "Next" })).toBeDisabled();
    await modal.getByLabel("Full snapshot to restore").selectOption("20261201-020000");
    await expect(modal.getByRole("button", { name: "Next" })).toBeEnabled();
  });

  test("a damaged set is reported as damaged", async ({ app }) => {
    const { page } = app;
    lists(app);
    app.on("POST /api/instances/testinst/backups/verify", { kind: "snapshot", target: "20261201-020000", time: "2026-12-10T10:00:00Z", ok: false, reason: "data.tar.gz is truncated" });
    await app.open("Backups");
    await backupRow(page, "20261201-020000").getByRole("button", { name: "Verify" }).click();
    await expect(toasts(page).getByText("Snapshot 20261201-020000 is DAMAGED: data.tar.gz is truncated")).toBeVisible();
  });

  test("a refused verify or delete shows the error", async ({ app }) => {
    const { page } = app;
    lists(app);
    app.on("POST /api/instances/testinst/backups/verify", apiError(500, "cannot read the set"));
    app.on("POST /api/instances/testinst/backups/prune", apiError(500, "prune failed"));
    await app.open("Backups");
    await backupRow(page, "20261201-020000").getByRole("button", { name: "Verify" }).click();
    await expect(toasts(page).getByText("cannot read the set")).toBeVisible();
    app.answer(true);
    await block(page).getByRole("button", { name: "Delete Old Snapshots Now" }).click();
    await expect(toasts(page).getByText("prune failed")).toBeVisible();
    await expect(block(page).getByRole("button", { name: "Delete Old Snapshots Now" })).toBeEnabled();
  });

  test("Refresh reads the list again; a failing list says so and Try again reads it", async ({ app }) => {
    const { page } = app;
    let fail = false;
    app.on("GET /api/instances/testinst/backups", () => (fail ? apiError(500, "backups folder missing") : SNAPSHOTS));
    await app.open("Backups");
    await expect(backupRow(page, "20261201-020000")).toBeVisible();
    const before = app.sent("GET", "/api/instances/testinst/backups").length;
    fail = true;
    await block(page).getByRole("button", { name: "Refresh" }).click();
    await expect(block(page).getByText("The snapshots could not be loaded.")).toBeVisible();
    // the snapshots and the archives are read again
    expect(app.sent("GET", "/api/instances/testinst/backups").length).toBe(before + 2);
    fail = false;
    await page.locator("#snapshots-section").getByRole("button", { name: "Try again" }).click();
    await expect(backupRow(page, "20261201-020000")).toBeVisible();
  });
});

test.describe("archive list", () => {
  test("creates, verifies and deletes old archives, each confirmed where it deletes", async ({ app }) => {
    const { page } = app;
    lists(app);
    app.on("POST /api/instances/testinst/backup", { status: "success", message: "Archive completed successfully." });
    app.on("POST /api/instances/testinst/backups/verify", { kind: "archive", time: "2026-12-10T10:00:00Z", ok: true });
    app.on("POST /api/instances/testinst/backups/prune", { message: "Deleted the old archives." });
    await app.open("Backups");
    await archivesTab(page);
    await expect(backupRow(page, "abcdef01")).not.toContainText("deleted by the next clean-up");
    await expect(backupRow(page, "01234567").getByText("deleted by the next clean-up")).toBeVisible();
    await block(page).getByRole("button", { name: "Archive", exact: true }).click();
    await expect(toasts(page).getByText("Archive completed successfully.")).toBeVisible();
    expect(app.sent("POST", "/api/instances/testinst/backup")[0].body).toEqual({ portion: "full", type: "archive" });
    await block(page).getByRole("button", { name: "Verify Archive" }).click();
    await expect(toasts(page).getByText("The archive read back intact.")).toBeVisible();
    expect(app.sent("POST", "/api/instances/testinst/backups/verify")[0].body).toEqual({ target: "" });
    // declining the confirmation sends nothing
    const declined = app.answer(false);
    await block(page).getByRole("button", { name: "Delete Old Archives Now" }).click();
    await expect.poll(() => declined.length).toBe(1);
    expect(declined[0]).toContain("Delete the 1 old archive on this computer");
    expect(app.sent("POST", "/api/instances/testinst/backups/prune")).toHaveLength(0);
    app.answer(true);
    await block(page).getByRole("button", { name: "Delete Old Archives Now" }).click();
    await expect(toasts(page).getByText("Deleted the old archives.")).toBeVisible();
    expect(app.sent("POST", "/api/instances/testinst/backups/prune")[0].query).toBe("?type=archive");
  });

  test("a failed archive and a failed archive list show their errors", async ({ app }) => {
    const { page } = app;
    let fail = false;
    app.on("GET /api/instances/testinst/backups", ({ query }) => (query.get("type") === "archive" ? (fail ? apiError(500, "restic: repository locked") : ARCHIVES) : SNAPSHOTS));
    app.on("POST /api/instances/testinst/backup", apiError(500, "restic is not installed"));
    await app.open("Backups");
    await archivesTab(page);
    await block(page).getByRole("button", { name: "Archive", exact: true }).click();
    await expect(toasts(page).getByText("restic is not installed")).toBeVisible();
    fail = true;
    await block(page).getByRole("button", { name: "Refresh" }).click();
    await expect(block(page).getByText("The archives could not be loaded.")).toBeVisible();
    fail = false;
    await page.locator("#archives-section").getByRole("button", { name: "Try again" }).click();
    await expect(backupRow(page, "abcdef01")).toBeVisible();
  });

  test("the snapshots and the archives have a tab each, which the keyboard reaches", async ({ app }) => {
    const { page } = app;
    lists(app);
    await app.open("Backups");
    await expect(block(page).getByRole("tab", { name: "Snapshots 2" })).toHaveAttribute("aria-selected", "true");
    await expect(backupRow(page, "abcdef01")).toHaveCount(0);
    await block(page).getByRole("tab", { name: "Snapshots 2" }).focus();
    await page.keyboard.press("ArrowRight");
    await expect(block(page).getByRole("tab", { name: "Archives 2" })).toBeFocused();
    await expect(page.locator("#archives-section")).toBeVisible();
    await expect(backupRow(page, "abcdef01")).toBeVisible();
    await expect(backupRow(page, "20261201-020000")).toHaveCount(0);
    // the tab stays while the page is open
    await block(page).getByRole("button", { name: "Refresh" }).click();
    await expect(block(page).getByRole("tab", { name: "Archives 2" })).toHaveAttribute("aria-selected", "true");
  });

  test("a last check of the archive that cannot be read says so and Try again reads it", async ({ app }) => {
    const { page } = app;
    lists(app);
    let fail = true;
    app.on("GET /api/instances/testinst/backups/verify", () =>
      fail ? apiError(500, "the record is unreadable") : { archive: { kind: "archive", time: "2026-12-10T10:00:00Z", ok: true } }
    );
    await app.open("Backups");
    await archivesTab(page);
    await expect(block(page).getByText("The last check could not be read: the record is unreadable")).toBeVisible();
    fail = false;
    const before = app.sent("GET", "/api/instances/testinst/backups/verify").length;
    await page.locator("#archive-verification").getByRole("button", { name: "Try again" }).click();
    await expect(page.locator("#archive-verification").getByText("intact")).toBeVisible();
    expect(app.sent("GET", "/api/instances/testinst/backups/verify").length).toBe(before + 1);
  });

  test("a failed verify of the archive shows the error", async ({ app }) => {
    const { page } = app;
    lists(app);
    app.on("POST /api/instances/testinst/backups/verify", apiError(500, "restic check failed"));
    await app.open("Backups");
    await archivesTab(page);
    await block(page).getByRole("button", { name: "Verify Archive" }).click();
    await expect(toasts(page).getByText("restic check failed")).toBeVisible();
    await expect(block(page).getByRole("button", { name: "Verify Archive" })).toBeEnabled();
  });
});

test.describe("remote places", () => {
  test("a remote place for the snapshots is set, kept in both places, and a set there is restored", async ({ app }) => {
    const { page, state } = app;
    state.locationOthers = [];
    app.on("POST /api/instances/testinst/replace", {
      status: "success",
      message: "ok",
      result: { stamp: "20261210-050000", oldName: "testinst", newName: "testinst", retiredName: "testinst-r", retiredRemoved: false },
      porting: []
    });
    await app.open("Backups");
    await openSettings(page, "places");
    const place = page.locator("#snapshot-location-section");
    await expect(place.getByText("No remote place: the snapshots are kept on this computer only.")).toBeVisible();
    await place.getByRole("button", { name: "Set a remote place" }).click();
    await place.getByLabel("Location").fill("s3:https://s3.example.org/my-bucket/testinst-snapshots");
    await place.getByLabel(/^Access Key ID/).fill("the-key-id");
    await place.getByLabel(/^Secret Access Key/).fill("the-secret");
    await place.getByLabel("Keep them on this computer too").check();
    await place.getByRole("button", { name: "Save", exact: true }).click();
    await expect(toasts(page).getByText(/The snapshots are kept on this computer and at/)).toBeVisible();
    const save = state.locationCalls.find((c) => c.method === "POST" && c.body.kind === "snapshot");
    expect(save.body).toMatchObject({ kind: "snapshot", local: true, location: "s3:https://s3.example.org/my-bucket/testinst-snapshots" });
    // the archives keep their own place
    await expect(page.locator("#archive-location-section").getByText("No remote place: the archives are kept on this computer only.")).toBeVisible();

    await expect(place.getByLabel("Kept")).toHaveValue("both");
    await expect(place.locator("#snapshot-run-note")).toContainText("Each snapshot run sends the set it takes there");
    await backupRow(page, "20261210-050000").getByRole("button", { name: "Restore 20261210-050000" }).click();
    const modal = dialog(page, /Restore testinst/);
    await expect(modal.getByText(/fetched to this computer first/)).toBeVisible();
    await modal.getByRole("button", { name: "Next" }).click();
    await modal.getByRole("button", { name: "Restore", exact: true }).click();
    await expect.poll(() => app.sent("POST", "/api/instances/testinst/replace").length).toBe(1);
    expect(app.sent("POST", "/api/instances/testinst/replace")[0].body).toMatchObject({ stamp: "20261210-050000", remote: true });
  });
});

test.describe("layout", () => {
  const box = (page, sel) => page.locator(sel).boundingBox();
  const show = async (app, width) => {
    const { page } = app;
    lists(app);
    await page.setViewportSize({ width, height: 800 });
    await app.open("Backups");
    await expect(backupRow(page, "20261201-020000")).toBeVisible();
    return {
      page: await block(page).boundingBox(),
      snapshots: await box(page, '[data-testid="status-snapshot"]'),
      archives: await box(page, '[data-testid="status-archive"]'),
      list: await box(page, "#snapshots-section")
    };
  };
  // how far the list is wider than the room it has
  const cutOff = (page) => page.locator("#snapshots-section table").evaluate((t) => t.parentElement.scrollWidth - t.parentElement.clientWidth);

  for (const width of [1024, 1440]) {
    test(`at ${width}px the status cards are side by side and no column of the list is cut off`, async ({ app }) => {
      const b = await show(app, width);
      expect(b.archives.x).toBeGreaterThan(b.snapshots.x + b.snapshots.width);
      expect(b.list.width).toBeGreaterThan(b.page.width - 50);
      expect(await cutOff(app.page)).toBe(0);
    });
  }

  test("on a narrow screen the status of the archives comes under the snapshots'", async ({ app }) => {
    const b = await show(app, 800);
    expect(b.archives.y).toBeGreaterThan(b.snapshots.y + b.snapshots.height - 1);
    expect(b.snapshots.width).toBeGreaterThan(b.page.width - 2);
  });
});

test("an instance below the managed ELN version is not asked for its places; after the upgrade they are read", async ({ app }) => {
  const { page } = app;
  const refused = apiError(412, "ELN 3: upgrade first", { status: "upgrade-required" });
  app.on("GET /api/instances/testinst", { status: "Exited", upgradeRequired: "ELN 3: upgrade first" });
  app.on("GET /api/instances/testinst/backups/location", refused);
  app.on("GET /api/instances/testinst/backups/encryption", refused);
  await page.clock.install();
  await app.open("Backups");
  await openSettings(page, "kept");
  await openSettings(page, "places");
  await expect(block(page).locator("#archive-retention-section").getByRole("heading", { name: "On this computer" })).toBeVisible();
  expect(app.sent("GET", "/api/instances/testinst/backups/location")).toHaveLength(0);
  expect(app.sent("GET", "/api/instances/testinst/backups/encryption")).toHaveLength(0);

  delete app.state.overrides["GET /api/instances/testinst/backups/location"];
  delete app.state.overrides["GET /api/instances/testinst/backups/encryption"];
  app.on("GET /api/instances/testinst", { status: "Exited" });
  await page.clock.runFor(10_000);
  await expect.poll(() => app.sent("GET", "/api/instances/testinst/backups/location").length).toBe(2);
  await expect.poll(() => app.sent("GET", "/api/instances/testinst/backups/encryption").length).toBe(1);
  await expect(block(page).locator("#archive-location-section").getByRole("button", { name: "Set a remote place" })).toBeVisible();
});

test("a changed schedule says it is not saved, also while folded, and is saved from there", async ({ app }) => {
  const { page } = app;
  await app.open("Backups");
  await openSettings(page, "schedule");
  const archivesPanel = block(page).locator("#settings-schedule");
  const archivePeriod = archivesPanel.locator("#archive-period-select");
  await expect(archivePeriod).toHaveValue("disabled");
  await expect(page.getByText("The schedule has unsaved changes.")).toHaveCount(0);
  await archivePeriod.selectOption("daily");
  await expect(archivesPanel.getByText("The schedule has unsaved changes.")).toBeVisible();
  await openSettings(page, "schedule");
  await expect(archivesPanel.getByText("unsaved changes", { exact: true })).toBeVisible();
  await openSettings(page, "schedule");
  expect(app.sent("POST", "/api/instances/testinst/backups/schedule")).toHaveLength(0);
  app.on("POST /api/instances/testinst/backups/schedule", ({ body }) => {
    app.on("GET /api/instances/testinst/backups/schedule", { ...body, periods: SCHEDULE_PERIODS, ...PRUNE_TABLES });
    return {};
  });
  await archivesPanel.getByRole("button", { name: "Save Schedule", exact: true }).click();
  await expect(toasts(page).getByText("Backup schedule updated successfully.")).toBeVisible();
  expect(app.sent("POST", "/api/instances/testinst/backups/schedule")[0].body).toMatchObject({ archiveEnabled: true });
  await expect(page.getByText("The schedule has unsaved changes.")).toHaveCount(0);
});

test("the kept logins are read again after a place is given up", async ({ app }) => {
  const { page } = app;
  app.state.archiveLocation = "s3:https://s3.example.org/my-bucket/testinst-archives";
  await app.open("Backups");
  await openSettings(page, "places");
  const kept = { key: "testinst-aside", stamp: "", places: [{ kind: "archive", location: app.state.archiveLocation }], backupKeys: 0, hasPassword: true, backupsKept: false };
    app.on("GET /api/system/credentials/kept", { kept: [kept], credentials: { exists: true, unsaved: false, version: "1", filename: "chem_orc.credentials", warning: "" } });
  app.answer(true);
  await page.locator("#archive-location-section").getByRole("button", { name: "Keep them in the instance's folder again" }).click();
  await expect.poll(() => app.sent("GET", "/api/system/credentials/kept").length).toBeGreaterThan(1);
  await page.getByRole("button", { name: "Instance", exact: true }).click();
  await expect(page.getByTestId("kept-logins-panel").getByText("testinst-aside")).toBeVisible();
});
