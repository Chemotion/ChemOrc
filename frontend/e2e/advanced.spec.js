import { test, expect, toasts } from "./fixtures.js";
import { apiError, streamOk, streamFail } from "./mocks.js";

// The Advanced page (cleanup in three scans, the history of chemOrc's files)
// and the system tools that live on other pages: air-gap parcels (Plugins),
// the support bundle and the telemetry card (Instance).

async function openAdvanced(app) {
  await app.open("Advanced");
  await expect(app.page.getByTestId("cleanup-panel")).toBeVisible();
}

const stale = [
  { Type: "container", ID: "c1", Name: "old_container", Instance: "gone", LabelKey: "" },
  { Type: "volume", ID: "v1", Name: "old_volume", Instance: "gone", LabelKey: "" }
];

test.describe("cleanup: stale resources", () => {
  test("Scan lists the resources; Prune sends one request and scans again", async ({ app }) => {
    const { page } = app;
    let items = stale;
    app.on("GET /api/system/cleanup/stale", () => items);
    app.on("POST /api/system/cleanup/prune", () => {
      items = [];
      return { status: "success", message: "Pruned 2 resources" };
    });
    await openAdvanced(app);
    const step = page.getByTestId("cleanup-step").first();
    await expect(step.getByText("old_container")).toBeVisible();
    await expect(step.getByText("old_volume")).toBeVisible();
    app.forget();
    await page.getByRole("button", { name: "Scan Stale Resources" }).click();
    await expect.poll(() => app.sent("GET", "/api/system/cleanup/stale").length).toBe(1);
    expect(app.writes()).toEqual([]);
    // declining sends nothing; accepting names what goes and sends the ids shown
    const declined = app.answer(false);
    await page.getByRole("button", { name: "Prune All Stale Resources" }).click();
    await expect.poll(() => declined.length).toBe(1);
    expect(declined[0]).toContain("1 container, 1 volume (their data is deleted");
    expect(app.sent("POST", "/api/system/cleanup/prune")).toHaveLength(0);
    app.answer(true);
    await page.getByRole("button", { name: "Prune All Stale Resources" }).click();
    await expect(toasts(page).getByText("Pruned 2 resources")).toBeVisible();
    expect(app.sent("POST", "/api/system/cleanup/prune")).toHaveLength(1);
    expect(app.sent("POST", "/api/system/cleanup/prune")[0].body).toEqual({ ids: ["c1", "v1"] });
    await expect(step.getByText("No stale docker resources found")).toBeVisible();
  });

  test("a failed scan says so and Try again works; a failed prune shows the error", async ({ app }) => {
    const { page } = app;
    let fail = true;
    app.on("GET /api/system/cleanup/stale", () => (fail ? apiError(500, "docker does not answer") : stale));
    app.on("POST /api/system/cleanup/prune", apiError(500, "the volume is in use"));
    await openAdvanced(app);
    const step = page.getByTestId("cleanup-step").first();
    await expect(step.getByText("The scan failed.")).toBeVisible();
    fail = false;
    await step.getByRole("button", { name: "Try again" }).click();
    await expect(step.getByText("old_container")).toBeVisible();
    app.answer(true);
    await page.getByRole("button", { name: "Prune All Stale Resources" }).click();
    await expect(toasts(page).getByText("the volume is in use")).toBeVisible();
    await expect(page.getByRole("button", { name: "Scan Stale Resources" })).toBeEnabled();
  });
});

const retired = [{ givenName: "old-eln", internal: "old-eln-1", since: "2026-01-02", replacedBy: "new-eln", volumes: [], volumeBytes: 0, images: [], imageBytes: 0 }];

test.describe("cleanup: retired instances", () => {
  test("Remove asks first; cancelling sends nothing; confirming deletes with force and scans again", async ({ app }) => {
    const { page } = app;
    let rows = retired;
    app.on("GET /api/system/cleanup/retired", () => rows);
    app.on("DELETE /api/instances/old-eln", () => {
      rows = [];
      return streamOk("removed");
    });
    await openAdvanced(app);
    await page.getByRole("button", { name: "Scan Retired" }).click();
    const row = page.getByTestId("retired-cleanup");
    await expect(row.getByText("old-eln", { exact: true })).toBeVisible();
    await expect(row.getByText("replaced by")).toBeVisible();

    const no = app.answer(false);
    app.forget();
    await row.getByRole("button", { name: "Remove" }).click();
    await expect.poll(() => no.length).toBe(1);
    expect(no[0]).toContain("Remove the retired instance old-eln?");
    expect(app.writes()).toEqual([]);

    const yes = app.answer(true);
    await row.getByRole("button", { name: "Remove" }).click();
    await expect(toasts(page).getByText("Removed the retired instance old-eln.")).toBeVisible();
    expect(yes).toHaveLength(1);
    const del = app.sent("DELETE", "/api/instances/old-eln");
    expect(del).toHaveLength(1);
    expect(del[0].query).toContain("force=true");
    await expect(row.getByText("No retired instances.")).toBeVisible();
  });

  test("a failed removal shows the error and the row stays", async ({ app }) => {
    const { page } = app;
    app.on("GET /api/system/cleanup/retired", retired);
    app.on("DELETE /api/instances/old-eln", apiError(500, "volume busy"));
    await openAdvanced(app);
    await page.getByRole("button", { name: "Scan Retired" }).click();
    app.answer(true);
    await page.getByTestId("retired-cleanup").getByRole("button", { name: "Remove" }).click();
    await expect(toasts(page).getByText("volume busy")).toBeVisible();
    await expect(page.getByTestId("retired-cleanup").getByText("old-eln", { exact: true })).toBeVisible();
  });

  test("a failed scan offers Try again", async ({ app }) => {
    const { page } = app;
    app.on("GET /api/system/cleanup/retired", apiError(500, "cannot read the registry"));
    await openAdvanced(app);
    await page.getByRole("button", { name: "Scan Retired" }).click();
    await expect(page.getByTestId("retired-cleanup").getByText("The scan failed.")).toBeVisible();
    await expect(page.getByTestId("retired-cleanup").getByRole("button", { name: "Try again" })).toBeVisible();
  });
});

const imgs = {
  tracked: [{ id: "sha256:aaaaaaaaaaaaaaaa", refs: ["ptrxyz/chemotion:eln-2.0"], size: 1048576, created: "2026-01-01", tracked: true, general: false, reason: "no container uses it" }],
  untracked: [{ id: "sha256:bbbbbbbbbbbbbbbb", refs: ["ptrxyz/chemotion:eln-1.0"], size: 2097152, created: "2025-01-01", tracked: false, general: true, reason: "not known here" }],
  kept: [],
  history: false
};

test.describe("cleanup: unused images", () => {
  test("tracked images are preselected; selecting an unknown one warns; removal sends the ids after the confirmation", async ({ app }) => {
    const { page } = app;
    app.on("GET /api/system/cleanup/images", imgs);
    app.on("POST /api/system/cleanup/images/remove", () => ({ removed: [{ id: "sha256:aaaaaaaaaaaaaaaa" }, { id: "sha256:bbbbbbbbbbbbbbbb" }], freed: 3145728 }));
    await openAdvanced(app);
    await page.getByRole("button", { name: "Scan Images" }).click();
    const tracked = page.getByRole("checkbox", { name: "ptrxyz/chemotion:eln-2.0" });
    const other = page.getByRole("checkbox", { name: "ptrxyz/chemotion:eln-1.0" });
    await expect(tracked).toBeChecked();
    await expect(other).not.toBeChecked();
    await expect(page.getByTestId("image-warning")).toHaveCount(0);
    await expect(page.getByRole("button", { name: "Remove Selected Images (1)" })).toBeVisible();
    await other.check();
    await expect(page.getByTestId("image-warning")).toContainText("1 of these were not used by this installation");
    await expect(page.getByText("a general-purpose image")).toBeVisible();

    const no = app.answer(false);
    app.forget();
    await page.getByRole("button", { name: "Remove Selected Images (2)" }).click();
    await expect.poll(() => no.length).toBe(1);
    expect(no[0]).toContain("Remove 2 image(s)?");
    expect(app.writes()).toEqual([]);

    app.answer(true);
    await page.getByRole("button", { name: "Remove Selected Images (2)" }).click();
    await expect(toasts(page).getByText("Removed 2 image(s)")).toBeVisible();
    expect(app.sent("POST", "/api/system/cleanup/images/remove")[0].body).toEqual({ ids: ["sha256:aaaaaaaaaaaaaaaa", "sha256:bbbbbbbbbbbbbbbb"] });
  });

  test("unticking everything disables the button; images that could not be removed are counted", async ({ app }) => {
    const { page } = app;
    app.on("GET /api/system/cleanup/images", imgs);
    app.on("POST /api/system/cleanup/images/remove", { removed: [{ id: "sha256:aaaaaaaaaaaaaaaa", error: "in use" }], freed: 0 });
    await openAdvanced(app);
    await page.getByRole("button", { name: "Scan Images" }).click();
    await page.getByRole("checkbox", { name: "ptrxyz/chemotion:eln-2.0" }).uncheck();
    await expect(page.getByRole("button", { name: "Remove Selected Images (0)" })).toBeDisabled();
    await page.getByRole("checkbox", { name: "ptrxyz/chemotion:eln-2.0" }).check();
    app.answer(true);
    await page.getByRole("button", { name: "Remove Selected Images (1)" }).click();
    await expect(toasts(page).getByText("Removed 0 image(s); 1 not removed")).toBeVisible();
  });

  test("a failed removal shows the error; a failed scan offers Try again", async ({ app }) => {
    const { page } = app;
    app.on("GET /api/system/cleanup/images", imgs);
    app.on("POST /api/system/cleanup/images/remove", apiError(500, "docker refused"));
    await openAdvanced(app);
    await page.getByRole("button", { name: "Scan Images" }).click();
    app.answer(true);
    await page.getByRole("button", { name: "Remove Selected Images (1)" }).click();
    await expect(toasts(page).getByText("docker refused")).toBeVisible();
    app.on("GET /api/system/cleanup/images", apiError(500, "no docker"));
    await page.getByRole("button", { name: "Scan Images" }).click();
    await expect(page.getByText("The scan failed.").last()).toBeVisible();
  });
});

const entries = [
  { id: "rec2", date: "2026-02-02", subject: "after upgrade" },
  { id: "rec1", date: "2026-02-01", subject: "before upgrade" }
];

test.describe("history", () => {
  test("off: Turn On sends an empty body and the records appear", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/system/history/enable", { message: "History is on", history: { enabled: true, repoExists: true, entries } });
    await openAdvanced(app);
    const panel = page.getByTestId("history-panel");
    await expect(panel.getByText("The history is off")).toBeVisible();
    await panel.getByRole("button", { name: "Turn On" }).click();
    await expect(toasts(page).getByText("History is on")).toBeVisible();
    expect(app.sent("POST", "/api/system/history/enable")[0].body).toEqual({});
    await expect(panel.getByRole("cell", { name: "after upgrade" })).toBeVisible();
  });

  test("off with an old repository: Delete the Old History asks and sends delete:true; a git problem disables Turn On", async ({ app }) => {
    const { page } = app;
    app.on("GET /api/system/history", { enabled: false, repoExists: true, entries: [], gitProblem: "git is not installed" });
    app.on("POST /api/system/history/disable", { message: "History deleted", history: { enabled: false, repoExists: false, entries: [] } });
    await openAdvanced(app);
    const panel = page.getByTestId("history-panel");
    await expect(panel.getByTestId("history-git-problem")).toHaveText("git is not installed");
    await expect(panel.getByRole("button", { name: "Turn On" })).toBeDisabled();
    const no = app.answer(false);
    app.forget();
    await panel.getByRole("button", { name: "Delete the Old History" }).click();
    await expect.poll(() => no.length).toBe(1);
    expect(app.writes()).toEqual([]);
    app.answer(true);
    await panel.getByRole("button", { name: "Delete the Old History" }).click();
    await expect(toasts(page).getByText("History deleted")).toBeVisible();
    expect(app.sent("POST", "/api/system/history/disable")[0].body).toEqual({ delete: true });
  });

  test("on: Show, Changes and Compare read the record; Close hides it", async ({ app }) => {
    const { page } = app;
    app.state.historyEntries = entries;
    app.on("GET /api/system/history/show", ({ query }) => ({ text: `content of ${new URLSearchParams(query).get("id")}` }));
    app.on("GET /api/system/history/diff", ({ query }) => { const q = new URLSearchParams(query); return { text: `diff ${q.get("from")}..${q.get("to") || "now"}` }; });
    await openAdvanced(app);
    const panel = page.getByTestId("history-panel");
    const row = panel.getByRole("row", { name: /after upgrade/ });
    await row.getByRole("button", { name: "Show" }).click();
    await expect(panel.getByText("content of rec2")).toBeVisible();
    expect(app.sent("GET", "/api/system/history/show")[0].query).toContain("id=rec2");
    await row.getByRole("button", { name: "Changes" }).click();
    await expect(panel.getByText("diff rec2..now")).toBeVisible();
    await expect(panel.getByRole("button", { name: "Compare" })).toBeDisabled();
    await panel.getByRole("combobox", { name: "Older record" }).selectOption({ index: 1 });
    await panel.getByRole("combobox", { name: "Newer record" }).selectOption({ index: 2 });
    await panel.getByRole("button", { name: "Compare" }).click();
    await expect(panel.locator("pre")).toContainText("diff ");
    const diffs = app.sent("GET", "/api/system/history/diff");
    expect(diffs[diffs.length - 1].query).toContain("to=");
    await panel.getByRole("button", { name: "Close" }).click();
    await expect(panel.locator("pre")).toHaveCount(0);
  });

  test("a record that cannot be read shows the error with Try again", async ({ app }) => {
    const { page } = app;
    app.state.historyEntries = entries;
    app.on("GET /api/system/history/show", apiError(500, "git show failed"));
    await openAdvanced(app);
    const panel = page.getByTestId("history-panel");
    await panel.getByRole("row", { name: /after upgrade/ }).getByRole("button", { name: "Show" }).click();
    await expect(panel.getByText("git show failed")).toBeVisible();
    await expect(panel.getByRole("button", { name: "Try again" })).toBeVisible();
  });

  test("Restore asks first; cancelling sends nothing; confirming sends the id and reports the files", async ({ app }) => {
    const { page } = app;
    app.state.historyEntries = entries;
    app.on("POST /api/system/history/restore", { restored: ["a", "b"], kept: ["c"], composeRestored: ["testinst"] });
    await openAdvanced(app);
    const panel = page.getByTestId("history-panel");
    const row = panel.getByRole("row", { name: /before upgrade/ });
    const no = app.answer(false);
    app.forget();
    await row.getByRole("button", { name: "Restore" }).click();
    await expect.poll(() => no.length).toBe(1);
    expect(no[0]).toContain("rec1");
    expect(app.writes()).toEqual([]);
    app.answer(true);
    await row.getByRole("button", { name: "Restore" }).click();
    await expect(toasts(page).getByText("Restored 2 file(s) from rec1.")).toBeVisible();
    await expect(toasts(page).getByText("The compose file of testinst is back")).toBeVisible();
    expect(app.sent("POST", "/api/system/history/restore")[0].body).toEqual({ id: "rec1" });
  });

  test("a refused restore shows the error", async ({ app }) => {
    const { page } = app;
    app.state.historyEntries = entries;
    app.on("POST /api/system/history/restore", apiError(400, "the record is gone"));
    await openAdvanced(app);
    app.answer(true);
    await page.getByTestId("history-panel").getByRole("row", { name: /before upgrade/ }).getByRole("button", { name: "Restore" }).click();
    await expect(page.getByText("the record is gone").first()).toBeVisible();
  });

  test("Drop the Older Records, Turn Off and Turn Off and Delete send their bodies", async ({ app }) => {
    const { page } = app;
    app.state.historyEntries = entries;
    app.on("POST /api/system/history/prune", { message: "Pruned", history: { enabled: true, repoExists: true, entries: [entries[0]] } });
    app.on("POST /api/system/history/disable", ({ body }) => ({ message: body.delete ? "Deleted" : "Turned off", history: { enabled: false, repoExists: !body.delete, entries: [] } }));
    await openAdvanced(app);
    const panel = page.getByTestId("history-panel");

    const no = app.answer(false);
    app.forget();
    await panel.getByRole("button", { name: "Drop the Older Records" }).click();
    await expect.poll(() => no.length).toBe(1);
    expect(app.writes()).toEqual([]);
    app.answer(true);
    await panel.getByRole("button", { name: "Drop the Older Records" }).click();
    await expect(toasts(page).getByText("Pruned")).toBeVisible();
    expect(app.sent("POST", "/api/system/history/prune")).toHaveLength(1);

    await panel.getByRole("button", { name: "Turn Off and Delete the History" }).click({ trial: true });
    const no2 = app.answer(false);
    app.forget();
    await panel.getByRole("button", { name: "Turn Off and Delete the History" }).click();
    await expect.poll(() => no2.length).toBe(1);
    expect(app.writes()).toEqual([]);

    await panel.getByRole("button", { name: "Turn Off", exact: true }).click();
    await expect(toasts(page).getByText("Turned off")).toBeVisible();
    expect(app.sent("POST", "/api/system/history/disable")[0].body).toEqual({ delete: false });
  });

  test("a failed read of the history offers Try again", async ({ app }) => {
    const { page } = app;
    let fail = true;
    app.on("GET /api/system/history", () => (fail ? apiError(500, "git is broken") : { enabled: false, repoExists: false, entries: [] }));
    await openAdvanced(app);
    const panel = page.getByTestId("history-panel");
    await expect(panel.getByRole("button", { name: "Try again" })).toBeVisible();
    fail = false;
    await panel.getByRole("button", { name: "Try again" }).click();
    await expect(panel.getByText("The history is off")).toBeVisible();
  });
});

async function openParcels(app) {
  await app.open("Plugins");
  await expect(app.page.getByTestId("parcel-panel")).toBeVisible();
}

test.describe("parcels", () => {
  test("Load Images, Create Instance and Upgrade Instance are disabled without a file and send their bodies", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/system/parcel/load", streamOk("Images loaded", ["loading"]));
    app.on("POST /api/system/parcel/import", streamOk("Instance created"));
    app.on("POST /api/instances/testinst/parcel/upgrade", streamOk("Instance upgraded"));
    await openParcels(app);
    const panel = page.getByTestId("parcel-panel");
    for (const name of ["Load Images", "Create Instance", "Upgrade Instance"]) {
      await expect(panel.getByRole("button", { name })).toBeDisabled();
    }
    await panel.getByRole("textbox", { name: "Parcel file", exact: true }).fill("/data/a.parcel.tar.gz");
    await expect(panel.getByRole("button", { name: "Create Instance" })).toBeDisabled();
    await expect(panel.getByRole("button", { name: "Upgrade Instance" })).toBeDisabled();

    await panel.getByRole("button", { name: "Load Images" }).click();
    await expect(toasts(page).getByText("Images loaded")).toBeVisible();
    expect(app.sent("POST", "/api/system/parcel/load")[0].body).toEqual({ path: "/data/a.parcel.tar.gz" });

    await panel.getByRole("textbox", { name: "Name of the new instance" }).fill("air");
    await panel.getByRole("textbox", { name: "Address of the new instance" }).fill("air.example.org");
    await panel.getByRole("button", { name: "Create Instance" }).click();
    await expect(toasts(page).getByText("Instance created")).toBeVisible();
    expect(app.sent("POST", "/api/system/parcel/import")[0].body).toEqual({ path: "/data/a.parcel.tar.gz", name: "air", address: "air.example.org" });

    await panel.getByRole("combobox", { name: "Instance to upgrade" }).selectOption({ value: "testinst" });
    await panel.getByLabel("start it afterwards").check();
    await panel.getByRole("button", { name: "Upgrade Instance" }).click();
    await expect(toasts(page).getByText("Instance upgraded")).toBeVisible();
    expect(app.sent("POST", "/api/instances/testinst/parcel/upgrade")[0].body).toEqual({ path: "/data/a.parcel.tar.gz", startAfter: true });
  });

  test("a failed stream and a refused request both show their message", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/system/parcel/load", streamFail("the parcel is damaged", ["reading"]));
    app.on("POST /api/system/parcel/import", apiError(400, "name already used"));
    await openParcels(app);
    const panel = page.getByTestId("parcel-panel");
    await panel.getByRole("textbox", { name: "Parcel file", exact: true }).fill("/x.tar");
    await panel.getByRole("button", { name: "Load Images" }).click();
    await expect(toasts(page).getByText("the parcel is damaged")).toBeVisible();
    await panel.getByRole("textbox", { name: "Name of the new instance" }).fill("dup");
    await panel.getByRole("button", { name: "Create Instance" }).click();
    await expect(toasts(page).getByText("name already used")).toBeVisible();
    await expect(panel.getByRole("button", { name: "Load Images" })).toBeEnabled();
  });

  test("Build Parcel: a request file offers the output name; compose and image builds send their own bodies", async ({ app }) => {
    const { page } = app;
    app.on("GET /api/system/parcel/suggest", { name: "p.parcel.tar.gz", path: "/data/p.parcel.tar.gz" });
    app.on("POST /api/system/parcel/export", streamOk("Parcel written"));
    app.on("POST /api/system/parcel/image", streamOk("Image parcel written"));
    await openParcels(app);
    const panel = page.getByTestId("parcel-panel");
    const build = panel.getByRole("button", { name: "Build Parcel" });
    await expect(build).toBeDisabled();

    await panel.getByRole("textbox", { name: "Source of the parcel" }).fill("/data/request.json");
    await panel.getByRole("textbox", { name: "Source of the parcel" }).blur();
    await expect(panel.getByRole("textbox", { name: "Parcel file to write" })).toHaveValue("/data/p.parcel.tar.gz");
    expect(app.sent("GET", "/api/system/parcel/suggest")[0].query).toContain("request=");
    await build.click();
    await expect(toasts(page).getByText("Parcel written")).toBeVisible();
    expect(app.sent("POST", "/api/system/parcel/export")[0].body).toEqual({ request: "/data/request.json", out: "/data/p.parcel.tar.gz" });

    await panel.getByRole("combobox", { name: "What to build from" }).selectOption("compose");
    await panel.getByRole("textbox", { name: "Source of the parcel" }).fill("4.0.0");
    await panel.getByRole("textbox", { name: "Platform" }).fill("linux/arm64");
    await panel.getByRole("textbox", { name: "Parcel file to write" }).fill("/data/c.tar");
    await build.click();
    await expect.poll(() => app.sent("POST", "/api/system/parcel/export")).toHaveLength(2);
    expect(app.sent("POST", "/api/system/parcel/export")[1].body).toEqual({ use: "4.0.0", platform: "linux/arm64", out: "/data/c.tar" });

    await panel.getByRole("combobox", { name: "What to build from" }).selectOption("image");
    await panel.getByRole("textbox", { name: "Source of the parcel" }).fill("ptrxyz/chemotion:eln-2.0");
    await build.click();
    await expect(toasts(page).getByText("Image parcel written")).toBeVisible();
    expect(app.sent("POST", "/api/system/parcel/image")[0].body).toEqual({ image: "ptrxyz/chemotion:eln-2.0", platform: "linux/arm64", out: "/data/c.tar" });
  });

  test("a failed build shows the error and the form stays usable", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/system/parcel/image", apiError(500, "the image is not on this machine"));
    await openParcels(app);
    const panel = page.getByTestId("parcel-panel");
    await panel.getByRole("combobox", { name: "What to build from" }).selectOption("image");
    await panel.getByRole("textbox", { name: "Source of the parcel" }).fill("x/y:1");
    await panel.getByRole("textbox", { name: "Parcel file to write" }).fill("/o.tar");
    await panel.getByRole("button", { name: "Build Parcel" }).click();
    await expect(toasts(page).getByText("the image is not on this machine")).toBeVisible();
    await expect(panel.getByRole("button", { name: "Build Parcel" })).toBeEnabled();
  });
});

test.describe("support bundle", () => {
  test("the download link follows the log-files checkbox", async ({ app }) => {
    const { page } = app;
    await app.open();
    const panel = page.getByTestId("support-bundle-panel");
    const link = panel.getByRole("link", { name: "Download the Support Bundle" });
    await expect(link).toHaveAttribute("href", "/api/system/support-bundle");
    await panel.getByRole("checkbox", { name: "Include the ELN's own log files" }).check();
    await expect(link).toHaveAttribute("href", "/api/system/support-bundle?with-pii=true");
    await panel.getByRole("checkbox", { name: "Include the ELN's own log files" }).uncheck();
    await expect(link).toHaveAttribute("href", "/api/system/support-bundle");
  });
});

test.describe("telemetry", () => {
  const state = (over = {}) => ({
    state: { enabled: false, airgapped: false, endpointSet: true, installId: "", lastSent: "", failures: 0, askedVersion: "", scheduleSupported: true, scheduleInstalled: false, keyAlg: "", testInstall: false, ...over },
    preview: { body: '{"example":1}', note: "", example: true },
    privacyUrl: "https://example.org/privacy",
    registerAvailable: true
  });

  test("Enable sends one request and reads the state again; Disable reports the notice; Refresh reads again", async ({ app }) => {
    const { page } = app;
    let on = false;
    app.on("GET /api/system/telemetry", () => state({ enabled: on, installId: on ? "abc-123" : "", lastSent: on ? "2026-02-01" : "" }));
    app.on("POST /api/system/telemetry/enable", () => {
      on = true;
      return { status: "enabled" };
    });
    app.on("POST /api/system/telemetry/disable", () => {
      on = false;
      return { status: "disabled", noticeDelivered: true };
    });
    await app.open();
    const card = page.getByTestId("telemetry-card");
    await expect(card.getByRole("link", { name: "Privacy notice" })).toHaveAttribute("href", "https://example.org/privacy");
    await card.getByText("What would be sent now").click();
    await expect(card.getByTestId("telemetry-preview")).toHaveText('{"example":1}');
    await card.getByRole("button", { name: "Enable telemetry" }).click();
    await expect(toasts(page).getByText("Telemetry is on")).toBeVisible();
    await expect(card.getByText("Install id:")).toContainText("abc-123");
    expect(app.sent("POST", "/api/system/telemetry/enable")).toHaveLength(1);
    app.forget();
    await card.getByRole("button", { name: "Refresh preview" }).click();
    await expect.poll(() => app.sent("GET", "/api/system/telemetry").length).toBe(1);
    expect(app.writes()).toEqual([]);
    await card.getByRole("button", { name: "Disable telemetry" }).click();
    await expect(toasts(page).getByText("Telemetry is off; the withdrawal notice was delivered")).toBeVisible();
    await expect(card.getByRole("button", { name: "Enable telemetry" })).toBeVisible();
  });

  test("air-gapped: Enable is disabled and the reason is shown", async ({ app }) => {
    app.on("GET /api/system/telemetry", state({ airgapped: true }));
    await app.open();
    const card = app.page.getByTestId("telemetry-card");
    await expect(card.getByTestId("telemetry-airgapped")).toBeVisible();
    await expect(card.getByRole("button", { name: "Enable telemetry" })).toBeDisabled();
  });

  test("a refused Enable shows the error; a failed read offers Try again", async ({ app }) => {
    const { page } = app;
    let fail = true;
    app.on("GET /api/system/telemetry", () => (fail ? apiError(500, "state unreadable") : state()));
    app.on("POST /api/system/telemetry/enable", apiError(500, "cannot write the install id"));
    await app.open();
    const card = page.getByTestId("telemetry-card");
    await expect(card.getByText("The telemetry state could not be loaded.")).toBeVisible();
    fail = false;
    await card.getByRole("button", { name: "Try again" }).click();
    await expect(card.getByRole("button", { name: "Enable telemetry" })).toBeEnabled();
    await card.getByRole("button", { name: "Enable telemetry" }).click();
    await expect(toasts(page).getByText("cannot write the install id")).toBeVisible();
  });

  test("Register is disabled until an address is typed and sends only the address", async ({ app }) => {
    const { page } = app;
    app.on("GET /api/system/telemetry", state());
    app.on("POST /api/system/telemetry/register", { sent: true });
    await app.open();
    const form = page.getByTestId("register-form");
    await expect(form.getByRole("button", { name: "Register" })).toBeDisabled();
    await form.getByRole("textbox").fill("  me@example.org ");
    await form.getByRole("button", { name: "Register" }).click();
    await expect(toasts(page).getByText("Thank you. The address was sent")).toBeVisible();
    expect(app.sent("POST", "/api/system/telemetry/register")[0].body).toEqual({ email: "me@example.org" });
    await expect(form.getByRole("textbox")).toHaveValue("");
  });

  test("a dry run, an unsent address and a refused address are each said", async ({ app }) => {
    const { page } = app;
    app.on("GET /api/system/telemetry", state());
    let answer = { dryRun: true };
    app.on("POST /api/system/telemetry/register", () => answer);
    await app.open();
    const form = page.getByTestId("register-form");
    await form.getByRole("textbox").fill("a@example.org");
    await form.getByRole("button", { name: "Register" }).click();
    await expect(toasts(page).getByText("Dry run: the address would be sent")).toBeVisible();
    answer = { sent: false };
    await form.getByRole("button", { name: "Register" }).click();
    await expect(toasts(page).getByText("could not be sent; please try again later")).toBeVisible();
    app.on("POST /api/system/telemetry/register", apiError(400, "not a valid address"));
    await form.getByRole("button", { name: "Register" }).click();
    await expect(toasts(page).getByText("not a valid address")).toBeVisible();
  });
});
