import { test, expect, dialog, toasts } from "./fixtures.js";
import { streamOk, streamFail, apiError, reply } from "./mocks.js";

// The Instance page: power, ping, upgrade, duplicate, address, privileges,
// networks, the services and configuration files, and the danger zone. Every
// control is clicked, the request it sends is checked (method, path, body)
// and what the page then shows.

const ops = (page) => page.getByTestId("operations");
const commandLog = (page) => dialog(page, "Command Execution Log");

test.describe("power", () => {
  test("Stop streams the command log, then Start is offered again", async ({ app }) => {
    const { page, state } = app;
    app.on("POST /api/instances/testinst/stop", () => {
      state.instanceStatus = "Exited";
      return streamOk("Instance stopped", ["Stopping containers..."]);
    });
    await app.open();
    await expect(ops(page).getByRole("button", { name: "Start", exact: true })).toBeDisabled();
    await ops(page).getByRole("button", { name: "Stop", exact: true }).click();
    await expect(commandLog(page).getByText("Stopping containers...")).toBeVisible();
    await expect(commandLog(page).getByText("Command completed successfully")).toBeVisible();
    expect(app.writes().map((c) => `${c.method} ${c.path}`)).toEqual(["POST /api/instances/testinst/stop"]);
    await commandLog(page).getByRole("button", { name: "Close", exact: true }).click();
    await expect(commandLog(page)).toHaveCount(0);
    await expect(ops(page).getByRole("button", { name: "Start", exact: true })).toBeEnabled();
    await expect(ops(page).getByRole("button", { name: "Stop", exact: true })).toBeDisabled();
  });

  test("Start streams its output and the instance shows UP", async ({ app }) => {
    const { page, state } = app;
    state.instanceStatus = "Exited";
    app.on("POST /api/instances/testinst/start", () => {
      state.instanceStatus = "Up";
      return streamOk("Instance started", ["eln: started"]);
    });
    await app.open();
    await ops(page).getByRole("button", { name: "Start", exact: true }).click();
    await expect(commandLog(page).getByText("eln: started")).toBeVisible();
    await expect(commandLog(page).getByText("Command completed successfully")).toBeVisible();
    await commandLog(page).getByRole("button", { name: "Close", exact: true }).click();
    await expect(page.getByTestId("instance-header").getByText("UP")).toBeVisible();
    expect(app.sent("POST", "/api/instances/testinst/start")).toHaveLength(1);
  });

  test("Restart sends one POST and reports success", async ({ app }) => {
    const { page } = app;
    await app.open();
    await ops(page).getByRole("button", { name: "Restart", exact: true }).click();
    await expect(commandLog(page).getByText("Command completed successfully")).toBeVisible();
    expect(app.writes().map((c) => `${c.method} ${c.path}`)).toEqual(["POST /api/instances/testinst/restart"]);
  });

  test("a failed start shows the server's error and the page stays usable", async ({ app }) => {
    const { page, state } = app;
    state.instanceStatus = "Exited";
    app.on("POST /api/instances/testinst/start", apiError(500, "docker is not answering"));
    await app.open();
    await ops(page).getByRole("button", { name: "Start", exact: true }).click();
    await expect(toasts(page).getByText("docker is not answering")).toBeVisible();
    await expect(commandLog(page)).toHaveCount(0);
    await expect(ops(page).getByRole("button", { name: "Start", exact: true })).toBeEnabled();
  });

  test("a stream that ends in failure says the command failed", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/instances/testinst/restart", streamFail("the containers did not come up", ["Starting containers..."]));
    await app.open();
    await ops(page).getByRole("button", { name: "Restart", exact: true }).click();
    await expect(commandLog(page).getByText("Command failed")).toBeVisible();
    await expect(toasts(page).getByText("the containers did not come up")).toBeVisible();
    await commandLog(page).getByRole("button", { name: "Close", exact: true }).click();
    await expect(ops(page).getByRole("button", { name: "Restart", exact: true })).toBeEnabled();
  });
});

test.describe("ping", () => {
  test("Ping sends a GET and shows the answer", async ({ app }) => {
    const { page } = app;
    await app.open();
    await ops(page).getByRole("button", { name: "Ping", exact: true }).click();
    await expect(toasts(page).getByText("Ping response: pong")).toBeVisible();
    expect(app.sent("GET", "/api/instances/testinst/ping")).toHaveLength(1);
  });

  test("a failed ping shows the error", async ({ app }) => {
    const { page } = app;
    app.on("GET /api/instances/testinst/ping", apiError(500, "the ELN does not answer"));
    await app.open();
    await ops(page).getByRole("button", { name: "Ping", exact: true }).click();
    await expect(toasts(page).getByText("Ping failed: the ELN does not answer")).toBeVisible();
    await expect(ops(page).getByRole("button", { name: "Ping", exact: true })).toBeEnabled();
  });
});

test.describe("upgrade", () => {
  test("the dialog sends the chosen action and closes", async ({ app }) => {
    const { page, state } = app;
    state.instanceStatus = "Exited";
    app.on("POST /api/instances/testinst/upgrade", { status: "success", message: "Upgrade preparation completed (prepare).", warning: "" });
    await app.open();
    await ops(page).getByRole("button", { name: "Upgrade", exact: true }).click();
    const modal = dialog(page, /Upgrade Instance/);
    await expect(modal.getByLabel("Compose file")).toHaveValue("embedded");
    await expect(modal.getByRole("button", { name: "Upgrade", exact: true })).toBeVisible();
    await modal.getByLabel("Action").selectOption("prepare");
    await expect(modal.getByRole("button", { name: "Prepare" })).toBeVisible();
    await expect(modal.getByLabel("Start the instance after upgrading")).toBeDisabled();
    await modal.getByRole("button", { name: "Prepare" }).click();
    await expect(toasts(page).getByText("Upgrade preparation completed (prepare).")).toBeVisible();
    await expect(modal).toHaveCount(0);
    const [call] = app.sent("POST", "/api/instances/testinst/upgrade");
    expect(call.body).toEqual({ use: "embedded", action: "prepare", startAfter: false, noBackup: false });
  });

  test("upgrade with start-after sends it, and a warning of the server is shown", async ({ app }) => {
    const { page, state } = app;
    state.instanceStatus = "Exited";
    app.on("POST /api/instances/testinst/upgrade", { status: "success", message: "Instance upgrade process completed.", warning: "ELN 4 needs more memory." });
    await app.open();
    await ops(page).getByRole("button", { name: "Upgrade", exact: true }).click();
    const modal = dialog(page, /Upgrade Instance/);
    await modal.getByLabel("Start the instance after upgrading").check();
    await modal.getByRole("button", { name: "Upgrade", exact: true }).click();
    await expect(toasts(page).getByText("Instance upgrade process completed. ELN 4 needs more memory.")).toBeVisible();
    expect(app.sent("POST", "/api/instances/testinst/upgrade")[0].body).toEqual({ use: "embedded", action: "all", startAfter: true, noBackup: false });
  });

  test("the snapshot is taken first unless the box is unticked, which says what that costs", async ({ app }) => {
    const { page, state } = app;
    state.instanceStatus = "Exited";
    app.on("POST /api/instances/testinst/upgrade", { status: "success", message: "Instance upgrade process completed.", warning: "" });
    await app.open();
    await ops(page).getByRole("button", { name: "Upgrade", exact: true }).click();
    const modal = dialog(page, /Upgrade Instance/);
    await expect(modal.getByLabel("Take a snapshot first")).toBeChecked();
    await modal.getByLabel("Take a snapshot first").uncheck();
    await expect(modal.getByText("there is no way back through chemOrc")).toBeVisible();
    await modal.getByLabel("Action").selectOption("prepare");
    await expect(modal.getByLabel("Take a snapshot first")).toHaveCount(0);
    await modal.getByLabel("Action").selectOption("all");
    await modal.getByRole("button", { name: "Upgrade", exact: true }).click();
    await expect(toasts(page).getByText("Instance upgrade process completed.")).toBeVisible();
    expect(app.sent("POST", "/api/instances/testinst/upgrade")[0].body).toEqual({ use: "embedded", action: "all", startAfter: false, noBackup: true });
  });

  test("the dialog is a dialog: named by its title, the focus goes in, stays in and comes back", async ({ app }) => {
    const { page, state } = app;
    state.instanceStatus = "Exited";
    await app.open();
    const opener = ops(page).getByRole("button", { name: "Upgrade", exact: true });
    await opener.click();
    const modal = page.getByRole("dialog", { name: /Upgrade Instance/ });
    await expect(modal).toBeVisible();
    await expect(modal).toHaveAttribute("aria-modal", "true");
    await expect.poll(() => modal.evaluate((el) => el.contains(document.activeElement))).toBe(true);
    for (let i = 0; i < 12; i++) {
      await page.keyboard.press("Tab");
      expect(await modal.evaluate((el) => el.contains(document.activeElement))).toBe(true);
    }
    await page.keyboard.press("Escape");
    await expect(modal).toHaveCount(0);
    await expect(opener).toBeFocused();
  });

  test("Cancel and the close button send nothing", async ({ app }) => {
    const { page } = app;
    await app.open();
    await ops(page).getByRole("button", { name: "Upgrade", exact: true }).click();
    const modal = dialog(page, /Upgrade Instance/);
    await modal.getByRole("button", { name: "Cancel" }).click();
    await expect(modal).toHaveCount(0);
    await ops(page).getByRole("button", { name: "Upgrade", exact: true }).click();
    await dialog(page, /Upgrade Instance/).getByRole("button", { name: "Close dialog" }).click();
    await expect(dialog(page, /Upgrade Instance/)).toHaveCount(0);
    expect(app.writes()).toEqual([]);
  });

  test("a refused upgrade shows the reason and keeps the dialog open", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/instances/testinst/upgrade", apiError(400, "Cannot upgrade an instance that is not properly shut down. Please turn it off before continuing."));
    await app.open();
    await ops(page).getByRole("button", { name: "Upgrade", exact: true }).click();
    const modal = dialog(page, /Upgrade Instance/);
    await modal.getByRole("button", { name: "Upgrade", exact: true }).click();
    await expect(toasts(page).getByText(/not properly shut down/)).toBeVisible();
    await expect(modal).toBeVisible();
    await expect(modal.getByRole("button", { name: "Upgrade", exact: true })).toBeEnabled();
  });

  test("the compose file list failing is said, and Try again reads it again", async ({ app }) => {
    const { page } = app;
    let fail = true;
    app.on("GET /api/system/compose-sources", () =>
      fail
        ? apiError(500, "no list")
        : { default: "embedded", sources: [{ kind: "built-in", value: "embedded", label: "Built in", selectable: true }] }
    );
    await app.open();
    await ops(page).getByRole("button", { name: "Upgrade", exact: true }).click();
    const modal = dialog(page, /Upgrade Instance/);
    await expect(modal.getByText("The other ELN versions could not be listed: no list")).toBeVisible();
    fail = false;
    await modal.getByRole("button", { name: "Try again" }).click();
    await expect(modal.getByText("could not be listed")).toHaveCount(0);
  });
});

test.describe("duplicate", () => {
  test("the dialog offers <name>-copy and sends the name", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/instances/testinst/duplicate", { status: "success", message: "Instance duplicated successfully." });
    await app.open();
    await ops(page).getByRole("button", { name: "Duplicate", exact: true }).click();
    const modal = dialog(page, /Duplicate Instance/);
    const name = modal.getByLabel("New Duplicate Instance Name");
    await expect(name).toHaveValue("testinst-copy");
    await name.fill("trial");
    await modal.getByRole("button", { name: "Duplicate" }).click();
    await expect(toasts(page).getByText("Instance duplicated successfully.")).toBeVisible();
    await expect(modal).toHaveCount(0);
    expect(app.sent("POST", "/api/instances/testinst/duplicate")[0].body).toEqual({ duplicateName: "trial" });
  });

  test("Cancel sends nothing", async ({ app }) => {
    const { page } = app;
    await app.open();
    await ops(page).getByRole("button", { name: "Duplicate", exact: true }).click();
    await dialog(page, /Duplicate Instance/).getByRole("button", { name: "Cancel" }).click();
    await expect(dialog(page, /Duplicate Instance/)).toHaveCount(0);
    expect(app.writes()).toEqual([]);
  });

  test("a refused name shows the error and keeps the dialog", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/instances/testinst/duplicate", apiError(400, "duplicateName is invalid: too long"));
    await app.open();
    await ops(page).getByRole("button", { name: "Duplicate", exact: true }).click();
    const modal = dialog(page, /Duplicate Instance/);
    await modal.getByRole("button", { name: "Duplicate" }).click();
    await expect(toasts(page).getByText("duplicateName is invalid: too long")).toBeVisible();
    await expect(modal).toBeVisible();
  });
});

test.describe("address", () => {
  test("Change is disabled until the address differs, then sends it and offers a restart", async ({ app }) => {
    const { page } = app;
    await app.open();
    const field = page.getByLabel("Access address");
    const change = ops(page).getByRole("button", { name: "Change", exact: true });
    await expect(field).toHaveValue("http://localhost:4000");
    await expect(change).toBeDisabled();
    await field.fill("https://eln.example.org");
    await expect(change).toBeEnabled();
    await change.click();
    expect(app.sent("POST", "/api/instances/testinst/address")[0].body).toEqual({ address: "https://eln.example.org" });
    const offer = dialog(page, "Restart Instance to Use the New Address");
    await expect(offer).toBeVisible();
    app.forget();
    await offer.getByRole("button", { name: "Not Now" }).click();
    await expect(offer).toHaveCount(0);
    expect(app.writes()).toEqual([]);
  });

  test("Restart Now of the offer restarts the instance", async ({ app }) => {
    const { page } = app;
    await app.open();
    await page.getByLabel("Access address").fill("https://eln.example.org");
    await ops(page).getByRole("button", { name: "Change", exact: true }).click();
    await dialog(page, "Restart Instance to Use the New Address").getByRole("button", { name: "Restart Now" }).click();
    await expect(commandLog(page).getByText("Command completed successfully")).toBeVisible();
    expect(app.sent("POST", "/api/instances/testinst/restart")).toHaveLength(1);
  });

  test("a stopped instance gets no restart offer", async ({ app }) => {
    const { page, state } = app;
    state.instanceStatus = "Exited";
    await app.open();
    await page.getByLabel("Access address").fill("https://eln.example.org");
    await ops(page).getByRole("button", { name: "Change", exact: true }).click();
    await expect(toasts(page).getByText("Address set to https://eln.example.org.")).toBeVisible();
    await expect(dialog(page, "Restart Instance to Use the New Address")).toHaveCount(0);
  });

  test("a refused address shows the error and reads the address again", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/instances/testinst/address", apiError(400, "invalid address: no scheme"));
    await app.open();
    await page.getByLabel("Access address").fill("eln.example.org");
    app.forget();
    await ops(page).getByRole("button", { name: "Change", exact: true }).click();
    await expect(toasts(page).getByText("invalid address: no scheme")).toBeVisible();
    await expect.poll(() => app.sent("GET", "/api/instances/testinst/address").length).toBe(1);
    // what was typed stays, to be corrected
    await expect(page.getByLabel("Access address")).toHaveValue("eln.example.org");
    await expect(ops(page).getByRole("button", { name: "Change", exact: true })).toBeEnabled();
  });

  test("a failed read of the address says so and Try again reads it", async ({ app }) => {
    const { page } = app;
    let fail = true;
    app.on("GET /api/instances/testinst/address", () => (fail ? apiError(500, "no compose file") : { address: "http://localhost:4000" }));
    await app.open();
    await expect(ops(page).getByText("Could not be read: no compose file")).toBeVisible();
    fail = false;
    await ops(page).getByRole("button", { name: "Try again" }).click();
    await expect(page.getByLabel("Access address")).toHaveValue("http://localhost:4000");
  });
});

test.describe("privileges and networks", () => {
  test("Minimal privileges sends the level and offers a restart", async ({ app }) => {
    const { page } = app;
    await app.open();
    const sw = page.getByRole("checkbox", { name: "Minimal privileges" });
    await expect(sw).not.toBeChecked();
    await expect(ops(page).getByText("Standard (the images' own)")).toBeVisible();
    await sw.locator("xpath=..").locator(".slider").click();
    expect(app.sent("POST", "/api/instances/testinst/privileges")[0].body).toEqual({ level: "minimal" });
    await expect(ops(page).getByText("Minimal", { exact: true })).toBeVisible();
    const offer = dialog(page, "Restart Instance to Apply the Privileges");
    await expect(offer).toBeVisible();
    await offer.getByRole("button", { name: "Not Now" }).click();
    await expect(offer).toHaveCount(0);
    expect(app.sent("POST", "/api/instances/testinst/restart")).toHaveLength(0);
  });

  test("switching the privileges back to standard sends standard", async ({ app }) => {
    const { page, state } = app;
    state.privileges = "minimal";
    await app.open();
    await expect(page.getByRole("checkbox", { name: "Minimal privileges" })).toBeChecked();
    await page.getByRole("checkbox", { name: "Minimal privileges" }).locator("xpath=..").locator(".slider").click();
    expect(app.sent("POST", "/api/instances/testinst/privileges")[0].body).toEqual({ level: "standard" });
  });

  test("Restart Now of the privileges offer restarts", async ({ app }) => {
    const { page } = app;
    await app.open();
    await page.getByRole("checkbox", { name: "Minimal privileges" }).locator("xpath=..").locator(".slider").click();
    await dialog(page, "Restart Instance to Apply the Privileges").getByRole("button", { name: "Restart Now" }).click();
    await expect(commandLog(page).getByText("Command completed successfully")).toBeVisible();
    expect(app.sent("POST", "/api/instances/testinst/restart")).toHaveLength(1);
  });

  test("a failed privilege switch shows the error and the switch shows what is true", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/instances/testinst/privileges", apiError(500, "compose.orc.yml is read-only"));
    await app.open();
    await page.getByRole("checkbox", { name: "Minimal privileges" }).locator("xpath=..").locator(".slider").click();
    await expect(toasts(page).getByText("compose.orc.yml is read-only")).toBeVisible();
    await expect(page.getByRole("checkbox", { name: "Minimal privileges" })).not.toBeChecked();
    expect(app.sent("GET", "/api/instances/testinst/privileges").length).toBeGreaterThan(1);
  });

  test("Per-link networks sends the mode and offers a restart", async ({ app }) => {
    const { page } = app;
    await app.open();
    await expect(page.getByRole("checkbox", { name: "Per-link networks" })).not.toBeChecked();
    await page.getByRole("checkbox", { name: "Per-link networks" }).locator("xpath=..").locator(".slider").click();
    expect(app.sent("POST", "/api/instances/testinst/networks")[0].body).toEqual({ mode: "per-link" });
    const offer = dialog(page, "Restart Instance to Apply the Networks");
    await expect(offer).toBeVisible();
    await offer.getByRole("button", { name: "Restart Now" }).click();
    await expect(commandLog(page).getByText("Command completed successfully")).toBeVisible();
    expect(app.sent("POST", "/api/instances/testinst/restart")).toHaveLength(1);
  });

  test("a failed network switch shows the error", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/instances/testinst/networks", apiError(500, "cannot write the compose file"));
    await app.open();
    await page.getByRole("checkbox", { name: "Per-link networks" }).locator("xpath=..").locator(".slider").click();
    await expect(toasts(page).getByText("cannot write the compose file")).toBeVisible();
    await expect(page.getByRole("checkbox", { name: "Per-link networks" })).not.toBeChecked();
  });

  test("a failed read of the networks has Try again", async ({ app }) => {
    const { page } = app;
    let fail = true;
    app.on("GET /api/instances/testinst/networks", () => (fail ? apiError(500, "no network state") : { mode: "shared" }));
    await app.open();
    await expect(ops(page).getByText("Could not be read: no network state")).toBeVisible();
    fail = false;
    await ops(page).getByRole("button", { name: "Try again" }).click();
    await expect(ops(page).getByText("Could not be read: no network state")).toHaveCount(0);
    expect(app.sent("GET", "/api/instances/testinst/networks")).toHaveLength(2);
  });

  test("Check again reads the health of the instance again", async ({ app }) => {
    const { page } = app;
    await app.open();
    const health = page.getByTestId("instance-health");
    await expect(health).toContainText("no problems found");
    const before = app.sent("GET", "/api/instances/testinst/health").length;
    app.state.health = { up: true, running: 8, services: 9, jobs: { waiting: 0, running: 0, failingCount: 0 }, problems: [{ service: "worker", text: "worker is restarting" }] };
    await health.getByRole("button", { name: "Check again" }).click();
    await expect(health.getByRole("alert")).toContainText("worker is restarting");
    expect(app.sent("GET", "/api/instances/testinst/health").length).toBe(before + 1);
  });

  test("a status that cannot be read says so and Try again reads it", async ({ app }) => {
    const { page } = app;
    let fail = true;
    app.on("GET /api/instances/testinst", () => (fail ? apiError(500, "docker is not answering") : { status: "Up" }));
    await app.open();
    const fact = page.getByRole("alert").filter({ hasText: "could not be read" });
    await expect(fact).toBeVisible();
    fail = false;
    await fact.getByRole("button", { name: "Try again" }).click();
    await expect(page.getByText("● UP")).toBeVisible();
  });

  test("a failed read of the privileges has Try again", async ({ app }) => {
    const { page } = app;
    let fail = true;
    app.on("GET /api/instances/testinst/privileges", () => (fail ? apiError(500, "no state") : { level: "standard", services: [], adminKeys: [], warnings: [] }));
    await app.open();
    await expect(ops(page).getByText("Could not be read: no state")).toBeVisible();
    fail = false;
    await ops(page).getByRole("button", { name: "Try again" }).click();
    await expect(ops(page).getByText("Standard (the images' own)")).toBeVisible();
  });
});

test.describe("services and configuration files", () => {
  test("a service's switch sends the toggle and the list is read again", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/instances/testinst/services/spectra/toggle", () => {
      app.state.spectraEnabled = true;
      return { message: "Service spectra successfully enabled.", enabled: true, warnings: ["Nothing converts spectra without it."] };
    });
    await app.open();
    const row = page.locator(".svc-row", { has: page.getByText("spectra", { exact: true }) });
    await expect(row.getByText("Disabled")).toBeVisible();
    await row.getByLabel("Service spectra").locator("xpath=..").locator(".slider").click();
    await expect(toasts(page).getByText("Service spectra successfully enabled. Nothing converts spectra without it.")).toBeVisible();
    await expect(row.getByText("Enabled")).toBeVisible();
  });

  test("a failed toggle shows the error and the switch is back", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/instances/testinst/services/spectra/toggle", apiError(500, "compose is locked"));
    await app.open();
    const row = page.locator(".svc-row", { has: page.getByText("spectra", { exact: true }) });
    await row.getByLabel("Service spectra").locator("xpath=..").locator(".slider").click();
    await expect(toasts(page).getByText("compose is locked")).toBeVisible();
    await expect(row.getByText("Disabled")).toBeVisible();
  });

  test("an enabled service's Logs button opens the Logs page on it", async ({ app }) => {
    const { page, state } = app;
    state.spectraEnabled = true;
    await app.open();
    const row = page.locator(".svc-row", { has: page.getByText("spectra", { exact: true }) });
    await row.getByRole("button", { name: "Logs" }).click();
    await expect(page.getByRole("heading", { name: "Service logs of testinst" })).toBeVisible();
    await expect(page.locator("#logs-service-select")).toHaveValue("spectra");
    expect(app.state.calls.some((c) => c.path === "/api/instances/testinst/logs" && c.query.includes("service=spectra"))).toBe(true);
  });

  test("the editor saves a key, resets one and adds one, and offers a restart for a running ELN", async ({ app }) => {
    const { page, state } = app;
    app.on("POST /api/instances/testinst/config/spectra", ({ body }) => {
      state.spectraConfig = { ...state.spectraConfig, [body.key]: body.value };
      return { changed: true, wasRunning: true };
    });
    app.on("DELETE /api/instances/testinst/config/spectra", ({ query }) => {
      const rest = { ...state.spectraConfig };
      delete rest[query.get("key")];
      state.spectraConfig = rest;
      return { changed: true, wasRunning: false };
    });
    await app.open();
    const row = page.locator(".svc-row", { has: page.getByText("spectra", { exact: true }) });
    await row.getByRole("button", { name: "Edit" }).click();
    const editor = dialog(page, "Edit Configuration: config/spectra.yml");
    // the number keeps its type
    const port = editor.getByLabel("port", { exact: true });
    await expect(port).toHaveValue("5000");
    await port.fill("5001");
    await editor.locator(".structured-config-row", { has: page.getByLabel("port", { exact: true }) }).getByRole("button", { name: "Save" }).click();
    await expect(toasts(page).getByText("Configuration key port successfully saved.")).toBeVisible();
    expect(app.sent("POST", "/api/instances/testinst/config/spectra")[0].body).toEqual({ key: "port", value: 5001 });
    // the running ELN: a restart is offered; Not Now sends nothing
    const offer = dialog(page, "Restart Instance to Apply Changes");
    await expect(offer).toBeVisible();
    app.forget();
    await offer.getByRole("button", { name: "Not Now" }).click();
    expect(app.writes()).toEqual([]);
    // Reset
    const host = editor.getByLabel("host", { exact: true });
    await editor.locator(".structured-config-row", { has: page.getByLabel("host", { exact: true }) }).getByRole("button", { name: "Reset" }).click();
    await expect(toasts(page).getByText("Configuration key host successfully removed.")).toBeVisible();
    const del = app.sent("DELETE", "/api/instances/testinst/config/spectra")[0];
    expect(del.query).toBe("?key=host");
    // Add key: the button needs a name
    const add = editor.getByRole("button", { name: /Add/ });
    await expect(add).toBeDisabled();
    await editor.getByLabel("New configuration key name").fill("timeout");
    await editor.getByLabel("New configuration key value").fill("30");
    await add.click();
    await expect.poll(() => app.sent("POST", "/api/instances/testinst/config/spectra").length).toBe(1);
    expect(app.sent("POST", "/api/instances/testinst/config/spectra")[0].body).toEqual({ key: "timeout", value: 30 });
  });

  test("Restart Now of the configuration offer restarts the instance and closes the editor", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/instances/testinst/config/spectra", { changed: true, wasRunning: true });
    await app.open();
    await page.locator(".svc-row", { has: page.getByText("spectra", { exact: true }) }).getByRole("button", { name: "Edit" }).click();
    const editor = dialog(page, "Edit Configuration: config/spectra.yml");
    const host = editor.getByLabel("host", { exact: true });
    await host.fill("elsewhere");
    await editor.locator(".structured-config-row", { has: page.getByLabel("host", { exact: true }) }).getByRole("button", { name: "Save" }).click();
    await dialog(page, "Restart Instance to Apply Changes").getByRole("button", { name: "Restart Now" }).click();
    await expect(commandLog(page).getByText("Command completed successfully")).toBeVisible();
    expect(app.sent("POST", "/api/instances/testinst/restart")).toHaveLength(1);
    await expect(editor).toHaveCount(0);
  });

  test("a refused key shows the error and the editor stays open", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/instances/testinst/config/spectra", apiError(400, "section must be shared or production"));
    await app.open();
    await page.locator(".svc-row", { has: page.getByText("spectra", { exact: true }) }).getByRole("button", { name: "Edit" }).click();
    const editor = dialog(page, "Edit Configuration: config/spectra.yml");
    const host = editor.getByLabel("host", { exact: true });
    await host.fill("x");
    await editor.locator(".structured-config-row", { has: page.getByLabel("host", { exact: true }) }).getByRole("button", { name: "Save" }).click();
    await expect(toasts(page).getByText("section must be shared or production")).toBeVisible();
    await expect(editor).toBeVisible();
    await expect(host).toHaveValue("x");
  });

  test("an editor that cannot read the file says so and Try again reads it", async ({ app }) => {
    const { page, state } = app;
    let fail = true;
    app.on("GET /api/instances/testinst/config/spectra", () => (fail ? apiError(500, "the volume is not mounted") : state.spectraConfig));
    await app.open();
    await page.locator(".svc-row", { has: page.getByText("spectra", { exact: true }) }).getByRole("button", { name: "Edit" }).click();
    const editor = dialog(page, "Edit Configuration: config/spectra.yml");
    await expect(editor.getByText("The file could not be read.")).toBeVisible();
    fail = false;
    await editor.getByRole("button", { name: "Try again" }).click();
    await expect(editor.getByLabel("host", { exact: true })).toHaveValue("spectra");
    await editor.getByRole("button", { name: "Close dialog" }).click();
    await expect(editor).toHaveCount(0);
  });

  test("Restore asks first: Cancel sends nothing, Restore deletes the instance's copy", async ({ app }) => {
    const { page } = app;
    app.on("DELETE /api/instances/testinst/configs/file", { changed: true, wasRunning: false });
    await app.open();
    const row = page.locator(".svc-row", { has: page.getByText("spectra", { exact: true }) });
    await row.getByRole("button", { name: "Restore" }).click();
    const confirm = dialog(page, "Restore the Image's File");
    await confirm.getByRole("button", { name: "Cancel" }).click();
    await expect(confirm).toHaveCount(0);
    expect(app.writes()).toEqual([]);
    await row.getByRole("button", { name: "Restore" }).click();
    await confirm.getByRole("button", { name: "Restore" }).click();
    await expect(toasts(page).getByText("config/spectra.yml is the image's own file again.")).toBeVisible();
    const [call] = app.sent("DELETE", "/api/instances/testinst/configs/file");
    expect(call.query).toBe("?filename=config%2Fspectra.yml");
  });

  test("a failed Restore shows the error", async ({ app }) => {
    const { page } = app;
    app.on("DELETE /api/instances/testinst/configs/file", apiError(500, "the image has no such file"));
    await app.open();
    await page.locator(".svc-row", { has: page.getByText("spectra", { exact: true }) }).getByRole("button", { name: "Restore" }).click();
    await dialog(page, "Restore the Image's File").getByRole("button", { name: "Restore" }).click();
    await expect(toasts(page).getByText("the image has no such file")).toBeVisible();
    await expect(page.locator(".svc-row", { has: page.getByText("spectra", { exact: true }) }).getByRole("button", { name: "Edit" })).toBeEnabled();
  });

  test("a failed read of the services says so and Try again reads them", async ({ app }) => {
    const { page } = app;
    let fail = true;
    app.on("GET /api/instances/testinst/services", () => (fail ? apiError(500, "compose.yml is broken") : [{ name: "eln", enabled: true }, { name: "spectra", enabled: false, optional: true, file: "config/spectra.yml" }]));
    await app.open();
    await expect(page.getByText("The services and configurations could not be listed.")).toBeVisible();
    fail = false;
    await page.getByRole("button", { name: "Try again" }).first().click();
    await expect(page.locator(".svc-row", { has: page.getByText("spectra", { exact: true }) })).toBeVisible();
  });
});

test.describe("services panel", () => {
  const serviceList = () => [
    { name: "eln", enabled: true, image: "chemotion/eln:4.0.2", movable: true, moves_with: ["worker"], optional: false, options: [{ image: "chemotion/eln:4.0.2", kind: "default", relation: "current" }, { image: "chemotion/eln:4.0.3", kind: "alternative", relation: "newer" }], runtime: { state: "running", health: "healthy" } },
    { name: "converter", enabled: true, image: "chemotion/converter:1.0", movable: true, optional: true, previous_image: "chemotion/converter:0.9", options: [{ image: "chemotion/converter:1.0", kind: "default", relation: "current" }, { image: "chemotion/converter:1.1", kind: "alternative", relation: "newer" }], runtime: { state: "running" } },
    { name: "db", enabled: true, image: "postgres:16", movable: false, optional: false, options: [], runtime: { state: "running", health: "healthy" } }
  ];
  test.beforeEach(({ app }) => {
    app.on("GET /api/instances/testinst/services", () => serviceList());
    app.on("GET /api/instances/testinst/parcel-request/targets", { targets: [{ version: "4.0.2", upgrade: false }, { version: "4.1.0", upgrade: true }] });
  });

  test("lists the services, changes a version, rolls back and closes", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/instances/testinst/services/converter/version", { services: ["converter"], from: "chemotion/converter:1.0", to: "chemotion/converter:1.1", applied: true, healthy: true, message: "converter now runs chemotion/converter:1.1.", warnings: [] });
    app.on("POST /api/instances/testinst/services/converter/rollback", { services: ["converter"], from: "chemotion/converter:1.1", to: "chemotion/converter:1.0", applied: true, healthy: true, message: "converter is back on chemotion/converter:0.9.", warnings: [] });
    await app.open();
    await ops(page).getByRole("button", { name: "Services", exact: true }).click();
    const panel = dialog(page, /Services of/);
    await expect(panel.getByText("chemotion/converter:1.0", { exact: true })).toBeVisible();
    await expect(panel.getByText("only with a full ELN upgrade", { exact: true })).toBeVisible();
    await expect(panel.getByLabel("Service eln on")).toBeDisabled();
    // nothing chosen: Change says so and sends nothing
    app.forget();
    const row = panel.locator("tr", { has: page.getByText("converter", { exact: true }) });
    await row.getByRole("button", { name: "Change" }).click();
    await expect(panel.getByText("Choose an image for converter.")).toBeVisible();
    expect(app.writes()).toEqual([]);
    await row.getByLabel("Version of converter").selectOption("chemotion/converter:1.1");
    await row.getByRole("button", { name: "Change" }).click();
    await expect(panel.getByText("converter now runs chemotion/converter:1.1.")).toBeVisible();
    expect(app.sent("POST", "/api/instances/testinst/services/converter/version")[0].body).toEqual({ target: "chemotion/converter:1.1", unsupported: false });
    await row.getByRole("button", { name: "Roll back" }).click();
    await expect(panel.getByText("converter is back on chemotion/converter:0.9.")).toBeVisible();
    expect(app.sent("POST", "/api/instances/testinst/services/converter/rollback")[0].body).toEqual({});
    await panel.getByRole("button", { name: "Close" }).first().click();
    await expect(panel).toHaveCount(0);
  });

  test("an unsupported pin sends the typed image with the flag", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/instances/testinst/services/converter/version", { services: ["converter"], from: "a", to: "b", applied: false, healthy: false, message: "pinned", warnings: [] });
    await app.open();
    await ops(page).getByRole("button", { name: "Services", exact: true }).click();
    const panel = dialog(page, /Services of/);
    const row = panel.locator("tr", { has: page.getByText("converter", { exact: true }) });
    await row.getByLabel("unsupported").check();
    await row.getByLabel("Image for converter").fill("example/converter:9");
    await row.getByRole("button", { name: "Change" }).click();
    await expect(panel.getByText("pinned", { exact: true })).toBeVisible();
    expect(app.sent("POST", "/api/instances/testinst/services/converter/version")[0].body).toEqual({ target: "example/converter:9", unsupported: true });
  });

  test("the switch of an optional service toggles it", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/instances/testinst/services/converter/toggle", { message: "Service converter successfully disabled.", enabled: false, warnings: [] });
    await app.open();
    await ops(page).getByRole("button", { name: "Services", exact: true }).click();
    const panel = dialog(page, /Services of/);
    await panel.getByLabel("Service converter on").locator("xpath=..").locator(".slider").click();
    expect(app.sent("POST", "/api/instances/testinst/services/converter/toggle")).toHaveLength(1);
  });

  test("a refused change shows the error and the panel stays usable", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/instances/testinst/services/converter/version", apiError(400, "image is not in the matrix"));
    await app.open();
    await ops(page).getByRole("button", { name: "Services", exact: true }).click();
    const panel = dialog(page, /Services of/);
    const row = panel.locator("tr", { has: page.getByText("converter", { exact: true }) });
    await row.getByLabel("Version of converter").selectOption("chemotion/converter:1.1");
    await row.getByRole("button", { name: "Change" }).click();
    await expect(panel.getByText("image is not in the matrix")).toBeVisible();
    await expect(row.getByRole("button", { name: "Change" })).toBeEnabled();
  });

  test("the parcel request link names the chosen ELN version; Refresh reads the list again", async ({ app }) => {
    const { page } = app;
    await app.open();
    await ops(page).getByRole("button", { name: "Services", exact: true }).click();
    const panel = dialog(page, /Services of/);
    await panel.getByLabel("ELN version of the parcel request").selectOption("4.1.0");
    await expect(panel.getByRole("link", { name: "Download parcel request" })).toHaveAttribute("href", "/api/instances/testinst/parcel-request?eln_version=4.1.0");
    const before = app.sent("GET", "/api/instances/testinst/services").length;
    await panel.getByRole("button", { name: "Refresh" }).click();
    await expect.poll(() => app.sent("GET", "/api/instances/testinst/services").length).toBe(before + 1);
  });

  test("a list that cannot be read says so and Try again reads it", async ({ app }) => {
    const { page } = app;
    let fail = false;
    app.on("GET /api/instances/testinst/services", () => (fail ? apiError(500, "no containers") : serviceList()));
    await app.open();
    fail = true;
    await ops(page).getByRole("button", { name: "Services", exact: true }).click();
    const panel = dialog(page, /Services of/);
    await expect(panel.getByText("The services could not be listed.")).toBeVisible();
    fail = false;
    await panel.getByRole("button", { name: "Try again" }).click();
    await expect(panel.getByText("chemotion/converter:1.0", { exact: true })).toBeVisible();
  });
});

test.describe("patches", () => {
  const patchList = (extra = {}) => ({
    supported: true,
    release: "v4.0.2",
    patches: [{ sha: "a".repeat(40), date: "2026-12-01", subject: "Fix the export", source: "/tmp/fix.patch", reverted: false }],
    running: true,
    airgapped: false,
    feed: {},
    localPatches: [],
    ...extra
  });
  const feed = () => ({
    instance: "testinst",
    eln: "4.0.2",
    source: "index",
    generated: "2026-12-09T10:00:00Z",
    lines: [
      { entry: { id: "P-7", version: 1, subject: "Close a hole", severity: "critical" }, depth: 0, status: "offered", upgrade: false, offered: true, applied: 0, chainSeverity: "critical" }
    ],
    localPatches: [],
    unknownSchema: 0
  });
  test.beforeEach(({ app }) => {
    app.on("GET /api/instances/testinst/patches", () => patchList());
    app.on("GET /api/instances/testinst/patches/available", () => feed());
  });

  test("add by host path, revert, restart", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/instances/testinst/patches/add", { message: "Patches added.", output: "applied 1 patch", running: true });
    app.on("POST /api/instances/testinst/patches/revert", { message: "Reverted.", output: "reverted", running: true });
    app.on("POST /api/instances/testinst/patches/restart", { message: "eln and worker restarted." });
    await app.open();
    await ops(page).getByRole("button", { name: "Patch", exact: true }).click();
    const modal = dialog(page, /Patches of/);
    await expect(modal.getByText("Fix the export")).toBeVisible();
    await modal.getByLabel("File or folder on the host").check();
    await modal.getByRole("button", { name: "Add", exact: true }).click();
    await expect(modal.getByText("Give a file or folder on the host.")).toBeVisible();
    await modal.getByLabel(/Path on the host/).fill("/srv/fixes");
    await modal.getByRole("button", { name: "Add", exact: true }).click();
    await expect(modal.getByText("applied 1 patch")).toBeVisible();
    expect(app.sent("POST", "/api/instances/testinst/patches/add")[0].body).toEqual({ path: "/srv/fixes" });
    await modal.getByRole("button", { name: "Restart eln and worker now" }).click();
    await expect(modal.getByText("eln and worker restarted.")).toBeVisible();
    await modal.getByRole("button", { name: "Revert" }).click();
    expect(app.sent("POST", "/api/instances/testinst/patches/revert")[0].body).toEqual({ sha: "a".repeat(40) });
    await modal.getByRole("button", { name: "Close" }).last().click();
    await expect(modal).toHaveCount(0);
  });

  test("a feed patch is applied after the admin agrees to what it needs", async ({ app }) => {
    const { page } = app;
    let step = 0;
    app.on("POST /api/instances/testinst/patches/feed", ({ body }) =>
      ++step === 1
        ? reply(409, { error: "agreement needed", confirm: [{ kind: "requires", message: "P-7 needs P-6 first." }], plan: ["P-6", "P-7"] })
        : { message: "Applied.", output: `applied ${body.id}`, running: false }
    );
    await app.open();
    await ops(page).getByRole("button", { name: "Patch", exact: true }).click();
    const modal = dialog(page, /Patches of/);
    await modal.getByRole("button", { name: "Apply P-7" }).click();
    const ask = modal.getByRole("alertdialog", { name: "Confirm the patch change" });
    await expect(ask.getByText("P-7 needs P-6 first.")).toBeVisible();
    await ask.getByRole("button", { name: "Cancel" }).click();
    await expect(ask).toHaveCount(0);
    expect(app.sent("POST", "/api/instances/testinst/patches/feed")).toHaveLength(1);
    step = 0;
    await modal.getByRole("button", { name: "Apply P-7" }).click();
    await ask.getByRole("button", { name: "Go on" }).click();
    await expect(modal.getByText("applied P-7")).toBeVisible();
    const sent = app.sent("POST", "/api/instances/testinst/patches/feed");
    expect(sent[1].body).toEqual({ id: "P-7", withRequires: false, privateConfirmed: false, localPatchesChecked: false });
    expect(sent[2].body).toEqual({ id: "P-7", withRequires: true, privateConfirmed: false, localPatchesChecked: false });
  });

  test("Remove all patches asks first", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/instances/testinst/patches/reset", { message: "Reset.", output: "all patches taken back", running: false });
    await app.open();
    await ops(page).getByRole("button", { name: "Patch", exact: true }).click();
    const modal = dialog(page, /Patches of/);
    await modal.getByRole("button", { name: /Remove all patches/ }).click();
    await expect(modal.getByText("Remove all patches? Migrations they ran stay in the database.")).toBeVisible();
    await modal.getByRole("button", { name: "Cancel" }).click();
    await expect(modal.getByText("Remove all patches? Migrations")).toHaveCount(0);
    expect(app.writes()).toEqual([]);
    await modal.getByRole("button", { name: /Remove all patches/ }).click();
    await modal.getByRole("button", { name: "Remove all", exact: true }).click();
    await expect(modal.getByText("all patches taken back")).toBeVisible();
    expect(app.sent("POST", "/api/instances/testinst/patches/reset")).toHaveLength(1);
  });

  test("a patch that does not apply shows the error", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/instances/testinst/patches/add", apiError(500, "the patch does not apply", { output: "hunk 2 failed" }));
    await app.open();
    await ops(page).getByRole("button", { name: "Patch", exact: true }).click();
    const modal = dialog(page, /Patches of/);
    await modal.getByLabel("File or folder on the host").check();
    await modal.getByLabel(/Path on the host/).fill("/srv/bad.patch");
    await modal.getByRole("button", { name: "Add", exact: true }).click();
    await expect(modal.getByText("the patch does not apply")).toBeVisible();
    await expect(modal.getByText("hunk 2 failed")).toBeVisible();
    await expect(modal.getByRole("button", { name: "Add", exact: true })).toBeEnabled();
  });

  test("a list that cannot be read says so", async ({ app }) => {
    const { page } = app;
    app.on("GET /api/instances/testinst/patches", apiError(500, "the volume is not there"));
    await app.open();
    await ops(page).getByRole("button", { name: "Patch", exact: true }).click();
    await expect(dialog(page, /Patches of/).getByText("The patches could not be listed.")).toBeVisible();
  });
});

test.describe("danger zone", () => {
  test("Reset ELN's code: the button is disabled until the name is typed; Cancel sends nothing", async ({ app }) => {
    const { page } = app;
    await app.open();
    await ops(page).getByRole("button", { name: "Reset ELN's code", exact: true }).click();
    const modal = dialog(page, "Confirm Reset");
    const go = modal.getByRole("button", { name: "Reset now" });
    await expect(go).toBeDisabled();
    await modal.getByLabel(/Type testinst to confirm/).fill("testin");
    await expect(go).toBeDisabled();
    await modal.getByRole("button", { name: "Cancel" }).click();
    await expect(modal).toHaveCount(0);
    expect(app.writes()).toEqual([]);
  });

  test("Reset ELN's code sends POST /reset once the name is typed", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/instances/testinst/reset", streamOk("The ELN's code was reset.", ["Removing the app volume..."]));
    await app.open();
    await ops(page).getByRole("button", { name: "Reset ELN's code", exact: true }).click();
    const modal = dialog(page, "Confirm Reset");
    await modal.getByLabel(/Type testinst to confirm/).fill("testinst");
    await modal.getByRole("button", { name: "Reset now" }).click();
    await expect(commandLog(page).getByText("Removing the app volume...")).toBeVisible();
    await expect(commandLog(page).getByText("Command completed successfully")).toBeVisible();
    const [call] = app.sent("POST", "/api/instances/testinst/reset");
    expect(call.query).toBe("");
  });

  test("the dry-run box needs no typing and sends dry-run=true", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/instances/testinst/reset", streamOk("[DRY-RUN] nothing was changed.", ["would remove the app volume"]));
    await app.open();
    await ops(page).getByRole("button", { name: "Reset ELN's code", exact: true }).click();
    const modal = dialog(page, "Confirm Reset");
    await modal.getByLabel(/Preview only/).check();
    await modal.getByRole("button", { name: "Preview Reset" }).click();
    await expect(commandLog(page).getByText("would remove the app volume")).toBeVisible();
    expect(app.sent("POST", "/api/instances/testinst/reset")[0].query).toBe("?dry-run=true");
  });

  test("a refused reset shows the error (the instance must be off)", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/instances/testinst/reset", apiError(400, "the instance must be off"));
    await app.open();
    await ops(page).getByRole("button", { name: "Reset ELN's code", exact: true }).click();
    const modal = dialog(page, "Confirm Reset");
    await modal.getByLabel(/Type testinst to confirm/).fill("testinst");
    await modal.getByRole("button", { name: "Reset now" }).click();
    await expect(toasts(page).getByText("the instance must be off")).toBeVisible();
    await expect(commandLog(page)).toHaveCount(0);
    await expect(ops(page).getByRole("button", { name: "Reset ELN's code", exact: true })).toBeEnabled();
  });

  test("Remove Instance: disabled until the name is typed; Cancel sends nothing", async ({ app }) => {
    const { page } = app;
    await app.open();
    await ops(page).getByRole("button", { name: "Remove Instance", exact: true }).click();
    const modal = dialog(page, "Confirm Delete");
    const go = modal.getByRole("button", { name: "Remove Permanently" });
    await expect(go).toBeDisabled();
    await modal.getByLabel(/Type testinst to confirm/).fill("testinst");
    await expect(go).toBeEnabled();
    await modal.getByRole("button", { name: "Cancel" }).click();
    await expect(modal).toHaveCount(0);
    expect(app.writes()).toEqual([]);
  });

  test("Remove Instance with force sends DELETE ?force=true", async ({ app }) => {
    const { page } = app;
    app.on("DELETE /api/instances/testinst", streamOk("Action completed successfully", ["Removing containers..."]));
    await app.open();
    await ops(page).getByRole("button", { name: "Remove Instance", exact: true }).click();
    const modal = dialog(page, "Confirm Delete");
    await modal.getByLabel(/Type testinst to confirm/).fill("testinst");
    await modal.getByLabel(/Force/).check();
    await modal.getByRole("button", { name: "Remove Permanently" }).click();
    // the page reads everything again once the removal is done
    await expect.poll(() => app.sent("GET", "/api/instances").length).toBeGreaterThan(1);
    expect(app.sent("DELETE", "/api/instances/testinst")[0].query).toBe("?force=true");
  });

  test("Remove Instance dry-run sends dry-run=true without typing", async ({ app }) => {
    const { page } = app;
    app.on("DELETE /api/instances/testinst", streamOk("[DRY-RUN] nothing removed", []));
    await app.open();
    await ops(page).getByRole("button", { name: "Remove Instance", exact: true }).click();
    const modal = dialog(page, "Confirm Delete");
    await modal.getByLabel(/Preview only/).check();
    await modal.getByRole("button", { name: "Preview Removal" }).click();
    await expect.poll(() => app.sent("DELETE", "/api/instances/testinst").length).toBe(1);
    expect(app.sent("DELETE", "/api/instances/testinst")[0].query).toBe("?dry-run=true");
  });

  test("a refused removal shows the server's reason", async ({ app }) => {
    const { page } = app;
    app.on("DELETE /api/instances/testinst", apiError(400, "Cannot delete the only instance."));
    await app.open();
    await ops(page).getByRole("button", { name: "Remove Instance", exact: true }).click();
    const modal = dialog(page, "Confirm Delete");
    await modal.getByLabel(/Type testinst to confirm/).fill("testinst");
    await modal.getByRole("button", { name: "Remove Permanently" }).click();
    await expect(toasts(page).getByText("Cannot delete the only instance.")).toBeVisible();
    await expect(ops(page).getByRole("button", { name: "Remove Instance", exact: true })).toBeEnabled();
  });
});

test.describe("new instance and the picker", () => {
  test("the + New dialog sends the form", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/instances", streamOk("Instance created successfully", ["Pulling images..."]));
    await app.open();
    await page.getByRole("button", { name: "+ New" }).click();
    const modal = dialog(page, "Configure New Instance");
    await modal.getByLabel("Instance Name").fill("second");
    await modal.getByLabel("Web Access Address").fill("http://second.example.org");
    await modal.getByLabel("Custom Port (Optional)").fill("4002");
    await modal.getByRole("button", { name: /Create/ }).click();
    await expect.poll(() => app.sent("POST", "/api/instances").length).toBe(1);
    expect(app.sent("POST", "/api/instances")[0].body).toEqual({ name: "second", address: "http://second.example.org", port: 4002, use: "embedded" });
    await expect(modal).toHaveCount(0);
  });

  test("a refused name shows the error and the form stays", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/instances", apiError(400, "instance second already exists"));
    await app.open();
    await page.getByRole("button", { name: "+ New" }).click();
    const modal = dialog(page, "Configure New Instance");
    await modal.getByLabel("Instance Name").fill("second");
    await modal.getByRole("button", { name: /Create/ }).click();
    await expect(toasts(page).getByText("instance second already exists")).toBeVisible();
    await expect(modal.getByLabel("Instance Name")).toHaveValue("second");
    await modal.getByRole("button", { name: "Close dialog" }).click();
    await expect(modal).toHaveCount(0);
  });

  test("a failed switch keeps the picker on the shown instance", async ({ app }) => {
    const { page } = app;
    app.on("GET /api/instances", ["testinst", "other"]);
    app.on("POST /api/instances/other/switch", apiError(500, "chem_orc.yml is read-only"));
    await app.open();
    await page.getByLabel("Selected instance").selectOption("other");
    await expect(toasts(page).getByText("Could not switch to other: chem_orc.yml is read-only")).toBeVisible();
    await expect(page.getByLabel("Selected instance")).toHaveValue("testinst");
    expect(app.sent("POST", "/api/instances/other/switch")).toHaveLength(1);
  });

  test("a switch to an instance that is gone reads the list again", async ({ app }) => {
    const { page } = app;
    let list = ["testinst", "gone"];
    app.on("GET /api/instances", () => list);
    app.on("POST /api/instances/gone/switch", () => {
      list = ["testinst"];
      return apiError(400, "gone is not an instance");
    });
    await app.open();
    await page.getByLabel("Selected instance").selectOption("gone");
    await expect(toasts(page).getByText("Could not switch to gone: gone is not an instance")).toBeVisible();
    await expect(page.getByLabel("Selected instance").locator("option", { hasText: "gone" })).toHaveCount(0);
  });
});
