import { test, expect, toasts } from "./fixtures.js";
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
    await expect(page.getByRole("button", { name: "Instance (testinst)" })).toBeVisible();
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
    const pages = {
      Users: page.getByRole("heading", { name: "Statistics" }),
      Logs: page.getByRole("heading", { name: "Logs", exact: true }),
      Plugins: page.getByText("Reverse Proxy Settings"),
      Advanced: page.getByTestId("advanced-warning"),
      "Workspace File Explorer": page.getByText("chem_orc.log").first()
    };
    for (const [name, marker] of Object.entries(pages)) {
      await nav.getByRole("button", { name, exact: true }).click();
      await expect(marker).toBeVisible();
    }
    await nav.getByRole("button", { name: "Instance (testinst)" }).click();
    await expect(page.getByTestId("telemetry-card")).toBeVisible();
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
    await page.getByRole("button", { name: "+ New" }).click();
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
    app.on("GET /api/instances", []);
    app.on("GET /api/instances/selected/name", { selected: "" });
    app.on("GET /api/system/onboarding", answer("pending"));
    app.on("POST /api/system/onboarding/history", () => (ok ? answer("done") : apiError(500, "git is not installed")));
    await page.goto("/");
    const start = page.getByTestId("getting-started");
    await expect(start).toBeVisible();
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
