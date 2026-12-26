import { test, expect, toasts, openNewInstance } from "./fixtures.js";
import { apiError } from "./mocks.js";

// What surrounds the pages: the login gate, Log Out, the rail (navigation and
// theme), the messages of the shell (scheduled-job failures, notices,
// warnings, toasts), Escape on a modal, the busy overlay of an operation that
// another session runs, and the failed read of the host details.

const HOST = {
  cliVersion: "3.1.2",
  cpuCores: 8,
  os: "linux",
  arch: "amd64",
  dockerVersion: "20.10.12",
  disk: { total: "100.0 GiB", free: "50.0 GiB" },
  memory: { total: "16.0 GiB", free: "8.0 GiB" }
};

test.describe("login gate", () => {
  test("a wrong token is refused with a message; the right one sends the dashed token and opens the dashboard", async ({ app }) => {
    const { page, state } = app;
    state.instancesStatus = 401;
    await page.goto("/");
    await expect(page.getByRole("heading", { name: "Log In" })).toBeVisible();
    const input = page.getByPlaceholder("word-word-word-word");
    await expect(page.getByRole("button", { name: "Log In" })).toBeDisabled();

    await input.fill("wrong words here now");
    await page.getByRole("button", { name: "Log In" }).click();
    await expect(page.getByText("Invalid or expired token.")).toBeVisible();
    expect(app.sent("POST", "/api/auth/exchange")[0].body).toEqual({ token: "wrong-words-here-now" });
    await expect(page.getByRole("heading", { name: "Log In" })).toBeVisible();

    state.instancesStatus = 200;
    await input.fill("acid zoom crane jolt");
    await input.press("Enter");
    await expect(page.getByRole("group", { name: "testinst", exact: true })).toBeVisible();
    const posts = app.sent("POST", "/api/auth/exchange");
    expect(posts[posts.length - 1].body).toEqual({ token: "acid-zoom-crane-jolt" });
  });

  test("Log Out posts the shutdown request and returns to the gate", async ({ app }) => {
    const { page } = app;
    await app.open();
    await page.getByRole("button", { name: "Log Out" }).click();
    await expect(page.getByRole("heading", { name: "Log In" })).toBeVisible();
    expect(app.sent("POST", "/api/shutdown")).toHaveLength(1);
  });
});

test.describe("rail", () => {
  test("every page button opens its page", async ({ app }) => {
    const { page } = app;
    await app.open();
    const nav = page.getByRole("navigation", { name: "Main" });
    await expect(nav.getByTitle("Currently selected instance")).toHaveText("testinst");
    const pages = {
      Users: page.getByRole("heading", { name: "Statistics" }),
      Logs: page.getByRole("heading", { name: "Logs", exact: true }),
      Plugins: page.getByText("Reverse Proxy Settings"),
      "Isolated Installations (Beta)": page.getByTestId("airgap-state"),
      Advanced: page.getByTestId("telemetry-card"),
      Help: page.getByTestId("support-bundle-panel"),
      "All Instances": page.getByTestId("overview-sums"),
      "Workspace File Explorer": page.getByText("chem_orc.log").first()
    };
    for (const [name, marker] of Object.entries(pages)) {
      await nav.getByRole("button", { name, exact: true }).click();
      await expect(marker).toBeVisible();
    }
    await nav.getByRole("button", { name: "Instance", exact: true }).click();
    await expect(page.getByTestId("instance-header")).toBeVisible();
    expect(app.writes()).toEqual([]);
  });

  test("the theme buttons set the theme and it survives a reload", async ({ app }) => {
    const { page } = app;
    await app.open();
    await page.getByRole("button", { name: "light" }).click();
    await expect(page.locator("html")).toHaveAttribute("data-theme", "light");
    await page.reload();
    await expect(page.locator("html")).toHaveAttribute("data-theme", "light");
    await page.getByRole("button", { name: "dark" }).click();
    await expect(page.locator("html")).toHaveAttribute("data-theme", "dark");
    expect(app.writes()).toEqual([]);
  });

  test("a failed read of the host details offers Try again", async ({ app }) => {
    const { page } = app;
    let fail = true;
    app.on("GET /api/system/info", () => (fail ? apiError(500, "no answer") : HOST));
    await app.open();
    const area = page.getByTestId("host-info-state");
    await expect(area.getByText("Host details could not be read.")).toBeVisible();
    fail = false;
    await area.getByRole("button", { name: "Try again" }).click();
    await expect(area).toHaveCount(0);
    await expect(page.getByText("linux (amd64)")).toBeVisible();
  });
});

test("the system details say what Docker runs as, without a warning", async ({ app }) => {
  const { page } = app;
  await app.open();
  const row = page.locator(".rail-diag-row", { hasText: "Docker Mode" });
  await expect(row.locator(".v")).toHaveText("root");
  await expect(row.getByRole("alert")).toHaveCount(0);
});

test.describe("messages of the shell", () => {
  test("failed scheduled jobs stay until dismissed, then are cleared on the server; the reference opens the log", async ({ app }) => {
    const { page } = app;
    app.on("GET /api/system/info", { ...HOST, cronFailures: ["Snapshot failed (reference 1a2b3c4d/5e6f7a): disk full."] });
    app.on("GET /api/system/logs", { lines: ["snapshot failed run=1a2b3c4d op=5e6f7a"], truncated: false });
    await app.open();
    await expect(page.getByText("Snapshot failed (")).toBeVisible();
    expect(app.sent("POST", "/api/system/cron-failures/clear")).toHaveLength(0);
    await page.getByRole("button", { name: "reference 1a2b3c4d/5e6f7a" }).click();
    await expect(page.getByLabel("Error reference")).toHaveValue("1a2b3c4d/5e6f7a");
    await page.getByTestId("notice-cron").getByRole("button", { name: "Dismiss" }).click();
    await expect(page.getByTestId("notice-cron")).toHaveCount(0);
    expect(app.sent("POST", "/api/system/cron-failures/clear")).toHaveLength(1);
  });

  test("a changed credentials file is a notice until a copy is downloaded or said to be kept", async ({ app }) => {
    const { page } = app;
    const credentials = { exists: true, unsaved: true, version: "1a2b3c4d5e6f", filename: "chem_orc.credentials", warning: "Keep a copy apart from the backups." };
    app.on("GET /api/system/info", { ...HOST, credentials });
    app.on("POST /api/system/credentials/acknowledge", { ...credentials, unsaved: false });
    await app.open();
    const notice = page.getByTestId("notice-credentials");
    await expect(notice.getByText("Keep a copy apart from the backups.")).toBeVisible();
    await expect(notice.getByRole("button", { name: "Dismiss" })).toHaveCount(0);
    app.on("GET /api/system/info", { ...HOST, credentials: { ...credentials, unsaved: false } });
    await notice.getByRole("button", { name: "I keep a copy already" }).click();
    await expect(page.getByTestId("notice-credentials")).toHaveCount(0);
    expect(app.sent("POST", "/api/system/credentials/acknowledge")[0].body).toEqual({ version: "1a2b3c4d5e6f" });
  });

  test("the credentials download is a request of the page; the notice goes only after the copy is saved and acknowledged", async ({ app }) => {
    const { page } = app;
    const credentials = { exists: true, unsaved: true, version: "1a2b3c4d5e6f", filename: "chem_orc.credentials", warning: "Keep a copy apart from the backups." };
    app.on("GET /api/system/info", { ...HOST, credentials });
    app.on("POST /api/system/credentials/download", apiError(404, "There is no credentials file."));
    await app.open();
    const notice = page.getByTestId("notice-credentials");
    await notice.getByRole("button", { name: "Download a copy" }).click();
    await expect(toasts(page).getByText("There is no credentials file.")).toBeVisible();
    await expect(notice).toBeVisible();
    expect(app.sent("POST", "/api/system/credentials/acknowledge")).toHaveLength(0);

    app.on("POST /api/system/credentials/download", { __answer: true, text: "secret=1\n" });
    app.on("POST /api/system/credentials/acknowledge", apiError(500, "disk full"));
    const saved = page.waitForEvent("download");
    await notice.getByRole("button", { name: "Download a copy" }).click();
    expect((await saved).suggestedFilename()).toBe("chem_orc.credentials");
    await expect(toasts(page).getByText("disk full")).toBeVisible();
    await expect(notice).toBeVisible();

    app.on("POST /api/system/credentials/acknowledge", { ...credentials, unsaved: false });
    await notice.getByRole("button", { name: "Download a copy" }).click();
    await expect(page.getByTestId("notice-credentials")).toHaveCount(0);
    expect(app.sent("POST", "/api/system/credentials/acknowledge")[1].body).toEqual({ version: "1a2b3c4d5e6f" });
  });

  test("the copy acknowledged is the version that was downloaded, though the file changes meanwhile", async ({ app }) => {
    const { page } = app;
    const credentials = { exists: true, unsaved: true, version: "1a2b3c4d5e6f", filename: "chem_orc.credentials", warning: "Keep a copy apart from the backups." };
    let release;
    const held = new Promise((resolve) => (release = resolve));
    app.on("GET /api/system/info", { ...HOST, credentials });
    app.on("POST /api/system/credentials/download", async () => {
      await held;
      return { __answer: true, text: "secret=1\n" };
    });
    app.on("POST /api/system/credentials/acknowledge", apiError(409, "the credentials file changed meanwhile"));
    await page.clock.install();
    await app.open();
    await page.getByTestId("notice-credentials").getByRole("button", { name: "Download a copy" }).click();
    await expect.poll(() => app.sent("POST", "/api/system/credentials/download").length).toBe(1);

    app.on("GET /api/system/info", { ...HOST, credentials: { ...credentials, version: "ffffffffffff", warning: "Changed." } });
    await page.clock.runFor(10_000);
    await expect(page.getByTestId("notice-credentials").getByText("Changed.")).toBeVisible();
    release();
    await expect.poll(() => app.sent("POST", "/api/system/credentials/acknowledge").length).toBe(1);
    expect(app.sent("POST", "/api/system/credentials/acknowledge")[0].body).toEqual({ version: "1a2b3c4d5e6f" });
  });

  test("a download that ends after logging out is not acknowledged", async ({ app }) => {
    const { page } = app;
    const credentials = { exists: true, unsaved: true, version: "1a2b3c4d5e6f", filename: "chem_orc.credentials", warning: "Keep a copy apart from the backups." };
    let release;
    const held = new Promise((resolve) => (release = resolve));
    app.on("GET /api/system/info", { ...HOST, credentials });
    app.on("POST /api/system/credentials/download", async () => {
      await held;
      return { __answer: true, text: "secret=1\n" };
    });
    app.on("POST /api/system/credentials/acknowledge", { ...credentials, unsaved: false });
    await app.open();
    await page.getByTestId("notice-credentials").getByRole("button", { name: "Download a copy" }).click();
    await expect.poll(() => app.sent("POST", "/api/system/credentials/download").length).toBe(1);
    await page.getByRole("button", { name: "Log Out" }).click();
    await expect(page.getByRole("heading", { name: "Log In" })).toBeVisible();
    const saved = page.waitForEvent("download");
    release();
    await saved;
    await page.waitForTimeout(500);
    expect(app.sent("POST", "/api/system/credentials/acknowledge")).toHaveLength(0);
  });

  test("the GitHub notice and services moved off a known-bad image stay until dismissed; only the second is cleared on the server", async ({ app }) => {
    const { page } = app;
    app.on("GET /api/system/info", { ...HOST, githubNotice: "GitHub was not reached for 9 days.", knownBadImages: ["spectra moved to image 2.1"] });
    await app.open();
    await expect(page.getByText("GitHub was not reached for 9 days.")).toBeVisible();
    await expect(page.getByText("spectra moved to image 2.1")).toBeVisible();
    expect(app.sent("POST", "/api/system/known-bad-images/clear")).toHaveLength(0);
    await page.getByTestId("notice-images").getByRole("button", { name: "Dismiss" }).click();
    await expect(page.getByTestId("notice-images")).toHaveCount(0);
    expect(app.sent("POST", "/api/system/known-bad-images/clear")).toHaveLength(1);
    await page.getByTestId("notice-github").getByRole("button", { name: "Dismiss" }).click();
    await expect(page.getByTestId("notice-github")).toHaveCount(0);
    expect(app.sent("POST", "/api/system/known-bad-images/clear")).toHaveLength(1);
  });

  test("an error stays beyond the time a success message stays, until it is dismissed", async ({ app }) => {
    const { page } = app;
    app.on("GET /api/instances/testinst/ping", apiError(500, "cannot ping"));
    await app.open();
    await page.getByRole("button", { name: "Ping", exact: true }).click();
    await expect(toasts(page).getByText("cannot ping")).toBeVisible();
    await page.waitForTimeout(6500);
    await expect(toasts(page).getByText("cannot ping")).toBeVisible();
    await toasts(page).getByRole("button").click();
    await expect(toasts(page).getByText("cannot ping")).toHaveCount(0);
  });

  test("critical patches and certificate warnings can each be dismissed", async ({ app }) => {
    const { page } = app;
    app.on("GET /api/system/info", {
      ...HOST,
      criticalPatches: [{ instance: "testinst", id: "p-9", subject: "Fixes a login bypass" }],
      certificateWarnings: [{ message: "The certificate of testinst expires in 3 days.", expired: false }]
    });
    await app.open();
    const critical = page.getByRole("alert").filter({ hasText: "CRITICAL patch p-9" });
    const cert = page.getByRole("alert").filter({ hasText: "expires in 3 days" });
    await expect(critical).toBeVisible();
    await expect(cert).toBeVisible();
    await critical.getByRole("button", { name: "Dismiss" }).click();
    await expect(critical).toHaveCount(0);
    await expect(cert).toBeVisible();
    await cert.getByRole("button", { name: "Dismiss" }).click();
    await expect(cert).toHaveCount(0);
  });

  test("a toast has a close button", async ({ app }) => {
    const { page } = app;
    await app.open();
    await page.getByRole("button", { name: "Ping", exact: true }).click();
    const toast = toasts(page).getByText("Ping response: pong");
    await expect(toast).toBeVisible();
    await toasts(page).getByRole("button").first().click();
    await expect(toast).toHaveCount(0);
  });

  test("an error toast has a close button too", async ({ app }) => {
    const { page } = app;
    app.on("GET /api/instances/testinst/ping", apiError(500, "the ELN does not answer"));
    await app.open();
    await page.getByRole("button", { name: "Ping", exact: true }).click();
    const toast = toasts(page).getByText("the ELN does not answer");
    await expect(toast).toBeVisible();
    await toasts(page).getByRole("button").first().click();
    await expect(toast).toHaveCount(0);
  });

  test("Escape closes the open modal", async ({ app }) => {
    const { page } = app;
    await app.open();
    await openNewInstance(page);
    const modal = page.locator(".modal-card");
    await expect(modal).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(modal).toHaveCount(0);
    expect(app.writes()).toEqual([]);
  });
});

test.describe("operation of another session", () => {
  test("the busy overlay names the operation and goes away when it ends", async ({ app }) => {
    const { page, state } = app;
    state.remoteOperationActive = true;
    state.remoteOperationName = "reset";
    await page.goto("/");
    const overlay = page.getByRole("alert");
    await expect(overlay.getByText("Another session is running:")).toBeVisible();
    await expect(overlay.getByText("reset", { exact: true })).toBeVisible();
    state.remoteOperationActive = false;
    await expect(overlay).toHaveCount(0);
  });

  test("the setup of an instance is shown by the page itself, not behind the overlay; another operation still is", async ({ app }) => {
    const { page, state } = app;
    state.remoteOperationActive = true;
    state.remoteOperationName = "setup testinst";
    state.operationDetails = { title: "Downloading the images of testinst" };
    await page.goto("/");
    await expect(page.getByRole("button", { name: "Log Out" })).toBeVisible();
    await expect(page.getByText("Another session is running:")).toHaveCount(0);
    state.remoteOperationName = "upgrade testinst";
    await expect(page.getByText("Another session is running:")).toBeVisible({ timeout: 10000 });
  });

  test("the admin account of a new instance is set up without the overlay, and its end is said", async ({ app }) => {
    const { page, state } = app;
    state.remoteOperationActive = true;
    state.remoteOperationName = "admin testinst";
    state.operationDetails = { title: "Setting up the admin account of testinst" };
    state.setup = { state: "none", start: false, admin: "pending" };
    await app.open();
    await expect.poll(() => app.sent("GET", "/api/operations/current").length).toBeGreaterThan(0);
    await expect(page.getByText("Another session is running:")).toHaveCount(0);
    state.setup = { state: "none", start: false, admin: "done" };
    state.remoteOperationActive = false;
    await expect(toasts(page).getByText(/admin account of testinst is set up/)).toBeVisible({ timeout: 10000 });
  });

  test("the end of an instance's setup reads its state again, not the whole page", async ({ app }) => {
    const { page, state } = app;
    state.remoteOperationActive = true;
    state.remoteOperationName = "setup testinst";
    state.setup = { state: "downloading", start: true };
    await app.open();
    const reads = () => app.sent("GET", "/api/instances").length;
    const before = reads();
    state.setup = { state: "none", start: true };
    state.remoteOperationActive = false;
    await expect(toasts(page).getByText("The images of testinst are downloaded.")).toBeVisible();
    // longer than the watch of the operation waits between two looks
    await page.waitForTimeout(4000);
    expect(reads()).toBe(before);
    await expect(toasts(page).getByText("The images of testinst are downloaded.")).toBeVisible();
  });

  test("a plugin set up in the background is followed by the onboarding's own read", async ({ app }) => {
    const { page, state } = app;
    state.remoteOperationActive = true;
    state.remoteOperationName = "onboarding dozzle";
    await app.open();
    await expect.poll(() => app.sent("GET", "/api/system/onboarding").length).toBeGreaterThan(0);
    await expect(page.getByText("Another session is running:")).toHaveCount(0);
    const instances = app.sent("GET", "/api/instances").length;
    state.remoteOperationActive = false;
    await page.waitForTimeout(4000);
    expect(app.sent("GET", "/api/instances")).toHaveLength(instances);
  });

  test("a download that stands still can be cancelled: one request, then the button says so", async ({ app }) => {
    const { page, state } = app;
    state.remoteOperationActive = true;
    state.remoteOperationName = "upgrade";
    state.operationDetails = { title: "Upgrading testinst", step: "Downloading the images", lines: ["abc Downloading 1MB"], pulling: true, notice: "No progress for 5 min. Check the network connection." };
    await page.goto("/");
    const overlay = page.getByRole("alert");
    await expect(overlay.getByText("Upgrading testinst")).toBeVisible();
    await overlay.getByRole("button", { name: "Cancel pull" }).click();
    await expect(overlay.getByRole("button", { name: "Cancelling…" })).toBeDisabled();
    expect(app.sent("POST", "/api/operations/current/cancel-pull")).toHaveLength(1);
    state.remoteOperationActive = false;
    await expect(overlay).toHaveCount(0);
  });

  test("a 409 on a change says another operation is running", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/instances/testinst/start", apiError(409, "busy", { status: "busy", operation: "backup", title: "Snapshot of testinst" }));
    app.state.instanceStatus = "Exited";
    await app.open();
    await page.getByRole("button", { name: "Start", exact: true }).click();
    await expect(page.getByText("Another operation is already running (Snapshot of testinst). Please wait for it to finish.")).toBeVisible();
  });
});

test.describe("getting started", () => {
  const step = (state) => ({
    name: "history", state, reason: "", title: "history title", text: "history explained", cost: "history costs", undoCLI: "", undoDashboard: "history undo",
    place: "history place", action: "Turn the history on", recommended: true, plugin: false
  });
  const answer = (state) => ({
    status: "success", message: "ok",
    onboarding: { show: true, offer: true, airgapped: false, welcome: "chemOrc installs the ELN.", firstInstance: "An instance is one ELN.", steps: [step(state)] }
  });

  test("a step that fails shows the error and stays pending; the next try sends the choice again and succeeds", async ({ app }) => {
    const { page } = app;
    let ok = false;
    let made = false; // the steps come once the first instance is made
    app.on("GET /api/instances", () => (made ? ["testinst"] : []));
    app.on("GET /api/instances/selected/name", () => ({ selected: made ? "testinst" : "" }));
    app.on("POST /api/instances", () => {
      made = true;
      return { message: "Instance created successfully", name: "testinst", state: "waiting" };
    });
    app.on("GET /api/system/onboarding", answer("pending"));
    app.on("POST /api/system/onboarding/history", () => (ok ? answer("done") : apiError(500, "git is not installed")));
    await page.goto("/");
    const start = page.getByTestId("getting-started");
    await expect(start).toBeVisible();
    await start.getByRole("button", { name: "Create your first instance" }).click();
    const modal = page.getByRole("dialog", { name: "Configure New Instance" });
    await modal.getByLabel("Instance Name").fill("testinst");
    await modal.getByLabel("Web Access Address").fill("http://testinst.example.org");
    await modal.getByRole("button", { name: /Create/ }).click();
    const row = page.getByTestId("onboarding-step-history");
    await row.getByRole("button", { name: "Turn the history on" }).click();
    await expect(page.getByText("git is not installed").first()).toBeVisible();
    await expect(row).toHaveAttribute("data-state", "pending");
    ok = true;
    await row.getByRole("button", { name: "Turn the history on" }).click();
    await expect(row).toHaveAttribute("data-state", "done");
    const posts = app.sent("POST", "/api/system/onboarding/history");
    expect(posts.map((c) => c.body)).toEqual([{ choice: "do" }, { choice: "do" }]);
  });
});

test.describe("updating chemOrc", () => {
  const NEWER = { current: "3.1.2", latest: "3.2.0", available: true, airgapped: false, checkFailed: false };

  test("no button while nothing newer is released", async ({ app }) => {
    await app.open();
    await expect(app.page.getByText("v3.1.2")).toBeVisible();
    await expect(app.page.getByTestId("chemorc-update")).toHaveCount(0);
  });

  test("an air-gapped installation says it has no update", async ({ app }) => {
    app.on("GET /api/system/chemorc-update", { ...NEWER, available: false, airgapped: true });
    await app.open();
    await expect(app.page.getByTestId("chemorc-update-airgapped")).toBeVisible();
    await expect(app.page.getByTestId("chemorc-update")).toHaveCount(0);
  });

  test("the button asks with both versions, updates, waits and reloads on the new program", async ({ app }) => {
    const { page } = app;
    let updated = false;
    app.on("GET /api/system/chemorc-update", () => (updated ? { ...NEWER, current: "3.2.0", available: false } : NEWER));
    app.on("POST /api/system/chemorc-update", () => {
      updated = true;
      return { status: "success", version: "3.2.0", restarting: true, message: "updated" };
    });
    await app.open();
    const seen = app.answer(true);
    await page.getByRole("button", { name: "Update chemOrc to 3.2.0" }).click();
    await expect.poll(() => app.sent("POST", "/api/system/chemorc-update").length).toBe(1);
    expect(seen[0]).toContain("3.1.2");
    expect(seen[0]).toContain("3.2.0");
    // the page reloaded on the new program: no button any more
    await expect(page.getByTestId("chemorc-update")).toHaveCount(0);
    await expect(page.getByTestId("chemorc-updating")).toHaveCount(0);
  });

  test("declining the question changes nothing", async ({ app }) => {
    const { page } = app;
    app.on("GET /api/system/chemorc-update", NEWER);
    await app.open();
    app.answer(false);
    await page.getByRole("button", { name: "Update chemOrc to 3.2.0" }).click();
    await expect(page.getByTestId("ask-dialog")).toHaveCount(0);
    expect(app.writes()).toEqual([]);
  });

  test("a refused update shows the reason and the button stays", async ({ app }) => {
    const { page } = app;
    app.on("GET /api/system/chemorc-update", NEWER);
    app.on("POST /api/system/chemorc-update", apiError(500, "could not write next to the program"));
    await app.open();
    app.answer(true);
    await page.getByRole("button", { name: "Update chemOrc to 3.2.0" }).click();
    await expect(page.getByText("could not write next to the program")).toBeVisible();
    await expect(page.getByTestId("chemorc-update")).toBeVisible();
  });
});

test("the Help page links to the documentation and the helpdesk", async ({ app }) => {
  await app.open("Help");
  const links = app.page.getByTestId("help-links");
  await expect(links.getByRole("link", { name: "Chemotion helpdesk" })).toHaveAttribute("href", "https://help.example.org");
  await expect(links.getByRole("link")).toHaveCount(4);
  await expect(links.getByRole("link").first()).toHaveAccessibleName(/Getting Started/);
});

for (const [label, width] of [["Help", 700], ["Isolated Installations (Beta)", 700], ["Isolated Installations (Beta)", 1280]]) {
  test(`every (i) tooltip of ${label} stays inside a window ${width} px wide`, async ({ app }) => {
    const { page } = app;
    await page.setViewportSize({ width, height: 600 });
    await app.open(label);
    const tips = page.locator(".infotip:visible");
    await expect(tips.first()).toBeVisible();
    for (const tip of await tips.all()) {
      await tip.getByRole("button").hover();
      const text = tip.getByRole("tooltip");
      await expect(text).toBeVisible();
      const box = await text.boundingBox();
      expect(box.x).toBeGreaterThanOrEqual(0);
      expect(box.y).toBeGreaterThanOrEqual(0);
      expect(box.x + box.width).toBeLessThanOrEqual(width);
      expect(box.y + box.height).toBeLessThanOrEqual(600);
    }
  });
}

// On a short screen the pages and the host details scroll between the brand and
// the last row: every page can be reached, most of the height is for them, and
// the log-out button never leaves the screen.
for (const height of [1000, 768, 600, 400, 260]) {
  test(`the rail fits a window ${height} px high`, async ({ app }) => {
    const { page } = app;
    await page.setViewportSize({ width: 1280, height });
    await app.open();
    const nav = page.getByRole("navigation", { name: "Main" });
    await expect(page.getByRole("button", { name: "Log Out" })).toBeInViewport({ ratio: 1 });
    const scrolls = await page.locator(".rail-scroll").evaluate((e) => e.scrollHeight > e.clientHeight);
    expect(scrolls).toBe(height < 768);
    const share = await page.locator(".rail-scroll").evaluate((e) => e.clientHeight / window.innerHeight);
    expect(share).toBeGreaterThan(0.5);
    expect(await page.locator(".rail").evaluate((e) => e.scrollHeight <= e.clientHeight)).toBe(true);
    if (process.env.RAIL_SHOTS) await page.screenshot({ path: `${process.env.RAIL_SHOTS}/rail-${height}.png` });
    await nav.getByRole("button", { name: "Advanced", exact: true }).click();
    await expect(page.getByTestId("telemetry-card")).toBeVisible();
    await expect(nav.getByRole("button", { name: "Advanced", exact: true })).toBeInViewport({ ratio: 1 });
    const disk = page.locator(".rail-diag-row", { hasText: "Disk" });
    await disk.scrollIntoViewIfNeeded();
    await expect(disk).toBeInViewport({ ratio: 1 });
  });
}
