import { test, expect, dialog, toasts } from "./fixtures.js";
import { apiError, reply, SCHEDULE_PERIODS } from "./mocks.js";

// The Backups block of the Instance page: manual snapshots, the schedules,
// the place of the archives, encryption, retention, the lists with their
// verify / prune controls, the restore from files and the restore wizard.

const block = (page) => page.getByTestId("backups-block");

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
    await app.open();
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
    await app.open();
    await block(page).getByRole("button", { name: "Full Snapshot" }).click();
    await expect(toasts(page).getByText("no space left on device")).toBeVisible();
    await expect(block(page).getByRole("button", { name: "Full Snapshot" })).toBeEnabled();
    await block(page).getByRole("button", { name: "Database Only" }).click();
    await expect.poll(() => app.sent("POST", "/api/instances/testinst/backup").length).toBe(2);
  });
});

test.describe("restore from files", () => {
  const open = async (app) => {
    await app.open();
    await block(app.page).getByRole("button", { name: "Restore Backup" }).click();
    return dialog(app.page, "Restore Instance from Backup");
  };

  test("sends the form with its files and shows the result", async ({ app }) => {
    app.on("POST /api/instances/testinst/restore", { status: "success", message: "Restore started." });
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
    expect(app.sent("POST", "/api/instances/testinst/restore")[0].body).toEqual({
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
    app.on("POST /api/instances/testinst/restore", () => {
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
    const calls = app.sent("POST", "/api/instances/testinst/restore");
    expect(calls[0].body.keyFile).toBeUndefined();
    expect(calls[1].body.keyFile).toBe("/keys/key1.txt");
  });

  test("a refused restore shows the error and keeps the form", async ({ app }) => {
    app.on("POST /api/instances/testinst/restore", apiError(500, "the dump is not a database dump"));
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
    await app.open();
    await block(page).getByRole("button", { name: "Incremental Archives" }).click();
    const row = block(page).locator("tr", { has: page.getByText("abcdef01") });
    await row.getByRole("button", { name: "Restore" }).click();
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
    await app.open();
    await block(page).getByRole("button", { name: "Snapshot All Instances" }).click();
    await expect(toasts(page).getByText("The snapshot is done for: testinst.")).toBeVisible();
    await block(page).getByRole("button", { name: "Archive All Instances" }).click();
    await expect(toasts(page).getByText("The archive failed for: other (restic is missing)")).toBeVisible();
    expect(app.sent("POST", "/api/system/backups/run").map((c) => c.body)).toEqual([{ job: "snapshot" }, { job: "archive" }]);
  });

  test("the prunes of all instances ask first, then send their job", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/system/backups/run", { done: ["testinst"], failed: {} });
    await app.open();
    const declined = app.answer(false);
    await block(page).getByRole("button", { name: "Prune Snapshots of All Instances" }).click();
    await expect.poll(() => declined.length).toBe(1);
    expect(declined[0]).toContain("snapshots past the retention");
    expect(app.sent("POST", "/api/system/backups/run")).toHaveLength(0);
    app.answer(true);
    await block(page).getByRole("button", { name: "Prune Snapshots of All Instances" }).click();
    await expect(toasts(page).getByText("The snapshot prune is done for: testinst.")).toBeVisible();
    app.answer(true);
    await block(page).getByRole("button", { name: "Prune Archives of All Instances" }).click();
    await expect.poll(() => app.sent("POST", "/api/system/backups/run").length).toBe(2);
    expect(app.sent("POST", "/api/system/backups/run").map((c) => c.body)).toEqual([{ job: "prune-snapshot" }, { job: "prune-archive" }]);
  });

  test("a refused run shows the error", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/system/backups/run", apiError(400, "unknown job"));
    await app.open();
    await block(page).getByRole("button", { name: "Snapshot All Instances" }).click();
    await expect(toasts(page).getByText("unknown job")).toBeVisible();
    await expect(block(page).getByRole("button", { name: "Snapshot All Instances" })).toBeEnabled();
  });

  test("the schedule switches send the whole schedule", async ({ app }) => {
    const { page, state } = app;
    state.allSchedule = { supported: true, snapshotEnabled: false, snapshotCron: "", snapshotVerify: false, pruneEnabled: false, pruneCron: "", archiveEnabled: false, archiveCron: "" };
    app.on("GET /api/system/backups/schedule", () => ({ ...state.allSchedule, periods: SCHEDULE_PERIODS }));
    app.on("POST /api/system/backups/schedule", ({ body }) => {
      state.allSchedule = { ...state.allSchedule, ...body };
      return { status: "success" };
    });
    await app.open();
    const sw = (id) => page.locator(`#${id}`).locator("xpath=..").locator(".slider");
    await expect(page.locator("#all-snapshot-verify")).toHaveCount(0);
    await sw("all-snapshot-toggle").click();
    await expect(toasts(page).getByText("The schedule for all instances was updated.")).toBeVisible();
    let [first] = app.sent("POST", "/api/system/backups/schedule");
    expect(first.body).toMatchObject({ snapshotEnabled: true, snapshotCron: "0 2 * * *", archiveEnabled: false });
    await expect(page.locator("#all-snapshot-verify")).toBeAttached();
    await sw("all-snapshot-verify").click();
    await expect.poll(() => app.sent("POST", "/api/system/backups/schedule").length).toBe(2);
    expect(app.sent("POST", "/api/system/backups/schedule")[1].body).toMatchObject({ snapshotEnabled: true, snapshotVerify: true });
    await sw("all-archive-toggle").click();
    await expect.poll(() => app.sent("POST", "/api/system/backups/schedule").length).toBe(3);
    expect(app.sent("POST", "/api/system/backups/schedule")[2].body).toMatchObject({ archiveEnabled: true, archiveCron: "0 3 * * *", pruneEnabled: true, pruneCron: "0 4 * * *" });
  });

  test("a failed schedule change shows the error and the switch is back", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/system/backups/schedule", apiError(500, "crontab is not writable"));
    await app.open();
    await page.locator("#all-snapshot-toggle").locator("xpath=..").locator(".slider").click();
    await expect(toasts(page).getByText("crontab is not writable")).toBeVisible();
    await expect(page.locator("#all-snapshot-toggle")).not.toBeChecked();
  });

  test("a schedule that cannot be read says so and Try again reads it", async ({ app }) => {
    const { page } = app;
    let fail = true;
    app.on("GET /api/system/backups/schedule", () =>
      fail ? apiError(500, "no crontab") : { supported: true, snapshotEnabled: false, snapshotCron: "", pruneEnabled: false, pruneCron: "", archiveEnabled: false, archiveCron: "", periods: SCHEDULE_PERIODS }
    );
    await app.open();
    await expect(page.getByText("The schedule of all instances could not be loaded.")).toBeVisible();
    fail = false;
    await page.locator("#all-instances-section").getByRole("button", { name: "Try again" }).click();
    await expect(page.locator("#all-snapshot-toggle")).toBeVisible();
  });
});

test.describe("this instance's schedule", () => {
  test("creation, pruning and the daily archives are saved as one schedule", async ({ app }) => {
    const { page, state } = app;
    state.schedule = { ...state.schedule, snapshotEnabled: false, pruneEnabled: false };
    await app.open();
    const create = page.locator("#backup-enabled-toggle");
    await expect(create).not.toBeChecked();
    await create.locator("xpath=..").locator(".slider").click();
    await expect(page.locator("#backup-period-select")).toHaveValue("daily");
    await page.locator("#backup-period-select").selectOption("weekly");
    await page.getByLabel("Verify each scheduled snapshot").check();
    await page.locator("#prune-enabled-toggle").locator("xpath=..").locator(".slider").click();
    await page.locator("#prune-period-select").selectOption("custom");
    await page.locator("#prune-cron-expr").fill("15 5 * * 1");
    expect(app.writes()).toEqual([]);
    await page.locator("#btn-save-backup-schedule").click();
    await expect(toasts(page).getByText("Backup schedule updated successfully.")).toBeVisible();
    const [call] = app.sent("POST", "/api/instances/testinst/backups/schedule");
    expect(call.body).toEqual({
      supported: true,
      snapshotEnabled: true,
      snapshotCron: "0 2 * * 0",
      snapshotVerify: true,
      pruneEnabled: true,
      pruneCron: "15 5 * * 1",
      archiveEnabled: false,
      archiveCron: "0 3 * * *"
    });
  });

  test("a custom cron expression of the creation is sent as typed", async ({ app }) => {
    const { page } = app;
    await app.open();
    await page.locator("#backup-period-select").selectOption("custom");
    await page.locator("#backup-cron-expr").fill("5 1 * * *");
    await page.locator("#btn-save-backup-schedule").click();
    await expect(toasts(page).getByText("Backup schedule updated successfully.")).toBeVisible();
    expect(app.sent("POST", "/api/instances/testinst/backups/schedule")[0].body).toMatchObject({ snapshotEnabled: true, snapshotCron: "5 1 * * *" });
  });

  test("the daily archives switch saves at once and turns pruning on", async ({ app }) => {
    const { page } = app;
    await app.open();
    await page.locator("#archive-enabled-toggle").locator("xpath=..").locator(".slider").click();
    await expect(toasts(page).getByText("Backup schedule updated successfully.")).toBeVisible();
    expect(app.sent("POST", "/api/instances/testinst/backups/schedule")[0].body).toMatchObject({
      archiveEnabled: true,
      archiveCron: "0 3 * * *",
      pruneEnabled: true,
      pruneCron: "0 4 * * *"
    });
  });

  test("a refused schedule shows the error and the page stays usable", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/instances/testinst/backups/schedule", apiError(500, "crontab: permission denied"));
    await app.open();
    await page.locator("#btn-save-backup-schedule").click();
    await expect(toasts(page).getByText("crontab: permission denied")).toBeVisible();
    await expect(page.locator("#btn-save-backup-schedule")).toBeEnabled();
  });

  test("without a scheduler the switches are off and the notice says why", async ({ app }) => {
    const { page, state } = app;
    state.schedule = { ...state.schedule, supported: false };
    await app.open();
    await expect(page.getByText("Backup scheduling is not available on this system")).toBeVisible();
    await expect(page.locator("#backup-enabled-toggle")).toBeDisabled();
    await expect(page.locator("#btn-save-backup-schedule")).toBeDisabled();
  });
});

test.describe("where the archives are", () => {
  test("Test connection shows a refusal, and Close leaves the form without a request to save", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/instances/testinst/backups/location/test", apiError(400, "the bucket does not exist"));
    await app.open();
    const place = page.locator("#archive-location-section");
    await place.getByRole("button", { name: "Change" }).click();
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
    await app.open();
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
    await expect(place.getByText("In the instance's folder")).toBeVisible();
  });

  test("an SFTP server takes the typed key file with the test; Keep them in the folder works inside the form", async ({ app }) => {
    const { page, state } = app;
    state.archiveLocation = "s3:https://s3.example.org/b/x";
    await app.open();
    const place = page.locator("#archive-location-section");
    await place.getByRole("button", { name: "Change" }).click();
    await place.getByLabel("Storage").selectOption("sftp");
    await place.getByLabel("Location").fill("sftp://backup@server.example.org//backups/eln");
    await place.getByLabel("The private SSH key", { exact: true }).fill("-----BEGIN KEY-----");
    await place.getByRole("button", { name: "Test connection" }).click();
    await expect(place.getByText(/The location answers/)).toBeVisible();
    const test = state.locationCalls.find((c) => c.path.endsWith("/test"));
    expect(test.body).toMatchObject({ location: "sftp://backup@server.example.org//backups/eln", keyFile: "-----BEGIN KEY-----" });

    // the button inside the open form asks first, then returns the archives to the folder
    app.answer(true);
    await place.getByRole("button", { name: "Keep them in the instance's folder again" }).click();
    await expect.poll(() => app.sent("DELETE", "/api/instances/testinst/backups/location").length).toBe(1);
  });

  test("a refused save shows the error and the form stays", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/instances/testinst/backups/location", apiError(400, "the location needs a password"));
    await app.open();
    const place = page.locator("#archive-location-section");
    await place.getByRole("button", { name: "Change" }).click();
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
    await app.open();
    const place = page.locator("#archive-location-section");
    await expect(place.getByText("The place of the archives could not be loaded.")).toBeVisible();
    fail = false;
    await place.getByRole("button", { name: "Try again" }).click();
    await expect(place.getByRole("button", { name: "Change" })).toBeVisible();
    void state;
  });
});

test.describe("encryption", () => {
  const status = (over = {}) => ({ enabled: false, algorithm: "age", recipient: "", keyId: "", keyStored: false, keyPath: "", format: "age", warning: "Lose the key and the snapshots are lost.", ...over });

  test("Turn on asks, shows the key-loss warning, and sends the confirmation", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/instances/testinst/backups/encryption", ({ body }) => status({ enabled: body.enabled, keyId: "k-123", keyStored: true, keyPath: "/keys/k-123" }));
    await app.open();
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
    app.on("GET /api/instances/testinst/backups/encryption", status({ enabled: true, keyId: "k-1", keyStored: true, keyPath: "/keys/k-1" }));
    app.on("POST /api/instances/testinst/backups/encryption", ({ body }) => status({ enabled: body.enabled, keyId: "k-2" }));
    await app.open();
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
    app.on("GET /api/instances/testinst/backups/encryption", status({ enabled: true, keyId: "k-1", keyStored: true, keyPath: "/keys/k-1" }));
    await app.open();
    const asked = app.answer(false);
    await page.locator("#backup-encryption-section").getByRole("button", { name: "Turn off" }).click();
    await expect.poll(() => asked.length).toBe(1);
    expect(app.writes()).toEqual([]);
  });

  test("a refused switch shows the error and the state stays", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/instances/testinst/backups/encryption", apiError(500, "age is not installed"));
    await app.open();
    app.answer(true);
    await page.locator("#backup-encryption-section").getByRole("button", { name: "Turn on" }).click();
    await expect(toasts(page).getByText("age is not installed")).toBeVisible();
    await expect(page.locator("#backup-encryption-section").getByText("OFF", { exact: true })).toBeVisible();
  });

  test("a state that cannot be read says so and Try again reads it", async ({ app }) => {
    const { page } = app;
    let fail = true;
    app.on("GET /api/instances/testinst/backups/encryption", () => (fail ? apiError(500, "no keys folder") : status()));
    await app.open();
    const section = page.locator("#backup-encryption-section");
    await expect(section.getByText("The encryption could not be loaded.")).toBeVisible();
    fail = false;
    await section.getByRole("button", { name: "Try again" }).click();
    await expect(section.getByRole("button", { name: "Turn on" })).toBeVisible();
  });
});

test.describe("retention", () => {
  test("Save Retention sends the three numbers; Defaults restores the shown defaults", async ({ app }) => {
    const { page } = app;
    app.on("GET /api/instances/testinst/backups/retention", {
      retention: { keepDays: 10, keepWeekly: 2, keepMonthly: 3 },
      defaults: { keepDays: 7, keepWeekly: 4, keepMonthly: 6 },
      weeklyUntilDays: 35
    });
    app.on("POST /api/instances/testinst/backups/retention", { status: "success" });
    await app.open();
    const keepDays = page.locator("#retention-keep-days");
    await expect(keepDays).toHaveValue("10");
    await page.getByRole("button", { name: "Defaults" }).click();
    await expect(keepDays).toHaveValue("7");
    await expect(page.locator("#retention-keep-weekly")).toHaveValue("4");
    await expect(page.locator("#retention-keep-monthly")).toHaveValue("6");
    expect(app.sent("POST", "/api/instances/testinst/backups/retention")).toHaveLength(0);
    await keepDays.fill("14");
    await page.locator("#btn-save-retention").click();
    await expect(toasts(page).getByText("Backup retention updated.")).toBeVisible();
    expect(app.sent("POST", "/api/instances/testinst/backups/retention")[0].body).toEqual({ keepDays: 14, keepWeekly: 4, keepMonthly: 6 });
  });

  test("a refused retention shows the error", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/instances/testinst/backups/retention", apiError(400, "keepDays must be between 0 and 3650"));
    await app.open();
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
    await app.open();
    const section = page.locator("#backup-retention-section");
    await expect(section.getByText("The retention could not be loaded.")).toBeVisible();
    fail = false;
    await section.getByRole("button", { name: "Try again" }).click();
    await expect(page.locator("#retention-keep-days")).toHaveValue("7");
  });
});

test.describe("snapshot list", () => {
  test("shows keep and prune marks, verifies a set, and cleans up the pruned ones", async ({ app }) => {
    const { page } = app;
    lists(app);
    app.on("POST /api/instances/testinst/backups/verify", ({ body }) => ({ kind: "snapshot", target: body.target, time: "2026-12-10T10:00:00Z", ok: true, files: 5 }));
    app.on("POST /api/instances/testinst/backups/prune", { message: "Successfully deleted 1 old snapshot files.", deletedCount: 1 });
    await app.open();
    const row = (stamp) => block(page).locator("tr", { has: page.getByText(stamp) });
    await expect(row("20261201-020000").getByText("KEEP")).toBeVisible();
    await expect(row("20261101-020000").getByText("PRUNE")).toBeVisible();
    await expect(row("20261101-020000").getByText("(key not here)")).toBeVisible();
    await row("20261201-020000").getByRole("button", { name: "Verify" }).click();
    await expect(toasts(page).getByText("Snapshot 20261201-020000 read back intact.")).toBeVisible();
    expect(app.sent("POST", "/api/instances/testinst/backups/verify")[0].body).toEqual({ target: "20261201-020000" });
    const declined = app.answer(false);
    await block(page).getByRole("button", { name: "Clean Up Snapshots" }).click();
    await expect.poll(() => declined.length).toBe(1);
    expect(declined[0]).toContain("Delete the 1 snapshot marked PRUNE");
    expect(app.sent("POST", "/api/instances/testinst/backups/prune")).toHaveLength(0);
    app.answer(true);
    await block(page).getByRole("button", { name: "Clean Up Snapshots" }).click();
    await expect(toasts(page).getByText("Successfully deleted 1 old snapshot files.")).toBeVisible();
    expect(app.sent("POST", "/api/instances/testinst/backups/prune")[0].query).toBe("");
  });

  test("a damaged set is reported as damaged", async ({ app }) => {
    const { page } = app;
    lists(app);
    app.on("POST /api/instances/testinst/backups/verify", { kind: "snapshot", target: "20261201-020000", time: "2026-12-10T10:00:00Z", ok: false, reason: "data.tar.gz is truncated" });
    await app.open();
    await block(page).locator("tr", { has: page.getByText("20261201-020000") }).getByRole("button", { name: "Verify" }).click();
    await expect(toasts(page).getByText("Snapshot 20261201-020000 is DAMAGED: data.tar.gz is truncated")).toBeVisible();
  });

  test("a refused verify or prune shows the error", async ({ app }) => {
    const { page } = app;
    lists(app);
    app.on("POST /api/instances/testinst/backups/verify", apiError(500, "cannot read the set"));
    app.on("POST /api/instances/testinst/backups/prune", apiError(500, "prune failed"));
    await app.open();
    await block(page).locator("tr", { has: page.getByText("20261201-020000") }).getByRole("button", { name: "Verify" }).click();
    await expect(toasts(page).getByText("cannot read the set")).toBeVisible();
    app.answer(true);
    await block(page).getByRole("button", { name: "Clean Up Snapshots" }).click();
    await expect(toasts(page).getByText("prune failed")).toBeVisible();
    await expect(block(page).getByRole("button", { name: "Clean Up Snapshots" })).toBeEnabled();
  });

  test("Refresh List reads the list again; a failing list says so and Try again reads it", async ({ app }) => {
    const { page } = app;
    let fail = false;
    app.on("GET /api/instances/testinst/backups", () => (fail ? apiError(500, "backups folder missing") : SNAPSHOTS));
    await app.open();
    const before = app.sent("GET", "/api/instances/testinst/backups").length;
    fail = true;
    await block(page).getByRole("button", { name: "Refresh List" }).click();
    await expect(block(page).getByText("The snapshots could not be loaded.")).toBeVisible();
    expect(app.sent("GET", "/api/instances/testinst/backups").length).toBe(before + 1);
    fail = false;
    await block(page).getByRole("button", { name: "Try again" }).last().click();
    await expect(block(page).getByText("20261201-020000")).toBeVisible();
  });
});

test.describe("archive list", () => {
  test("creates, verifies and prunes archives, each confirmed where it deletes", async ({ app }) => {
    const { page } = app;
    lists(app);
    app.on("POST /api/instances/testinst/backup", { status: "success", message: "Archive completed successfully." });
    app.on("POST /api/instances/testinst/backups/verify", { kind: "archive", time: "2026-12-10T10:00:00Z", ok: true });
    app.on("POST /api/instances/testinst/backups/prune", { message: "Successfully pruned old restic archive snapshots." });
    await app.open();
    await block(page).getByRole("button", { name: "Incremental Archives" }).click();
    await expect(block(page).locator("tr", { has: page.getByText("abcdef01") }).getByText("KEEP")).toBeVisible();
    await expect(block(page).locator("tr", { has: page.getByText("01234567") }).getByText("PRUNE")).toBeVisible();
    await block(page).getByRole("button", { name: "Create Incremental Archive Now" }).click();
    await expect(toasts(page).getByText("Archive completed successfully.")).toBeVisible();
    expect(app.sent("POST", "/api/instances/testinst/backup")[0].body).toEqual({ portion: "full", type: "archive" });
    await block(page).getByRole("button", { name: "Verify Archive" }).click();
    await expect(toasts(page).getByText("The archive read back intact.")).toBeVisible();
    expect(app.sent("POST", "/api/instances/testinst/backups/verify")[0].body).toEqual({ target: "" });
    // declining the confirmation sends nothing
    const declined = app.answer(false);
    await block(page).getByRole("button", { name: "Prune Old Archives" }).click();
    await expect.poll(() => declined.length).toBe(1);
    expect(declined[0]).toContain("Delete the archives past the retention");
    expect(app.sent("POST", "/api/instances/testinst/backups/prune")).toHaveLength(0);
    app.answer(true);
    await block(page).getByRole("button", { name: "Prune Old Archives" }).click();
    await expect(toasts(page).getByText("Successfully pruned old restic archive snapshots.")).toBeVisible();
    expect(app.sent("POST", "/api/instances/testinst/backups/prune")[0].query).toBe("?type=archive");
  });

  test("a failed archive and a failed archive list show their errors", async ({ app }) => {
    const { page } = app;
    let fail = false;
    app.on("GET /api/instances/testinst/backups", ({ query }) => (query.get("type") === "archive" ? (fail ? apiError(500, "restic: repository locked") : ARCHIVES) : SNAPSHOTS));
    app.on("POST /api/instances/testinst/backup", apiError(500, "restic is not installed"));
    await app.open();
    await block(page).getByRole("button", { name: "Incremental Archives" }).click();
    await block(page).getByRole("button", { name: "Create Incremental Archive Now" }).click();
    await expect(toasts(page).getByText("restic is not installed")).toBeVisible();
    fail = true;
    await block(page).getByRole("button", { name: "Refresh List" }).click();
    await expect(block(page).getByText("The archives could not be loaded.")).toBeVisible();
    fail = false;
    await block(page).getByRole("button", { name: "Try again" }).last().click();
    await expect(block(page).getByText("No incremental archives found.").or(block(page).getByText("abcdef01"))).toBeVisible();
  });

  test("Snapshots returns to the list of snapshots", async ({ app }) => {
    const { page } = app;
    lists(app);
    await app.open();
    await block(page).getByRole("button", { name: "Incremental Archives" }).click();
    await expect(block(page).getByText("abcdef01")).toBeVisible();
    await expect(block(page).getByText("20261201-020000")).toHaveCount(0);
    await block(page).getByRole("button", { name: "Snapshots", exact: true }).click();
    await expect(block(page).getByText("20261201-020000")).toBeVisible();
    await expect(block(page).getByText("abcdef01")).toHaveCount(0);
  });

  test("a last check of the archive that cannot be read says so and Try again reads it", async ({ app }) => {
    const { page } = app;
    lists(app);
    let fail = true;
    app.on("GET /api/instances/testinst/backups/verify", () =>
      fail ? apiError(500, "the record is unreadable") : { archive: { kind: "archive", time: "2026-12-10T10:00:00Z", ok: true } }
    );
    await app.open();
    await block(page).getByRole("button", { name: "Incremental Archives" }).click();
    await expect(block(page).getByText("The last check could not be read: the record is unreadable")).toBeVisible();
    fail = false;
    const before = app.sent("GET", "/api/instances/testinst/backups/verify").length;
    await block(page).getByRole("button", { name: "Try again" }).last().click();
    await expect(block(page).getByText("intact")).toBeVisible();
    expect(app.sent("GET", "/api/instances/testinst/backups/verify").length).toBe(before + 1);
  });

  test("a failed verify of the archive shows the error", async ({ app }) => {
    const { page } = app;
    lists(app);
    app.on("POST /api/instances/testinst/backups/verify", apiError(500, "restic check failed"));
    await app.open();
    await block(page).getByRole("button", { name: "Incremental Archives" }).click();
    await block(page).getByRole("button", { name: "Verify Archive" }).click();
    await expect(toasts(page).getByText("restic check failed")).toBeVisible();
    await expect(block(page).getByRole("button", { name: "Verify Archive" })).toBeEnabled();
  });
});
