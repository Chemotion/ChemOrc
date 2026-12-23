import { test, expect, dialog, toasts, openNewInstance, openService } from "./fixtures.js";
import { streamOk, streamFail, apiError, reply } from "./mocks.js";

// The Instance page: power, ping, upgrade, duplicate, address, privileges,
// networks, the services and configuration files, and the danger zone. Every
// control is clicked, the request it sends is checked (method, path, body)
// and what the page then shows.

const ops = (page) => page.getByTestId("operations");
const danger = (page) => page.getByTestId("ops-danger");
const advanced = (page) => page.getByTestId("instance-advanced");
const commandLog = (page) => dialog(page, "Command Execution Log");

test.describe("power", () => {
  test("the header says what each count counts", async ({ app }) => {
    const { page } = app;
    await app.open();
    await expect(page.getByText("optional services on", { exact: true })).toBeVisible();
    await expect(page.getByTitle("Open the Services page")).toHaveText("0 of 1 ›");
    await expect(page.getByText("services online")).toHaveCount(0);
  });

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
    await expect(page.getByRole("heading", { name: "Managing testinst" })).toBeVisible();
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

  test("with a proxy set up, the switch keeps the instance out of it and offers a restart", async ({ app }) => {
    const { page, state } = app;
    state.proxyConfigured = true;
    await app.open();
    const through = ops(page).getByRole("checkbox", { name: "Through the reverse proxy (nginx)" });
    await expect(through).toBeChecked();
    // the box changes once the server has: uncheck() wants it at once
    await through.click();
    await expect.poll(() => app.sent("POST", "/api/instances/testinst/proxy-routing").length).toBe(1);
    expect(app.sent("POST", "/api/instances/testinst/proxy-routing")[0].body).toEqual({ routed: false });
    await expect(dialog(page, "Restart Instance to Use the New Address")).toBeVisible();
    await expect(through).not.toBeChecked();
  });

  test("without a proxy there is no proxy switch", async ({ app }) => {
    const { page } = app;
    await app.open();
    await expect(page.getByLabel("Access address")).toHaveValue("http://localhost:4000");
    await expect(ops(page).getByRole("checkbox", { name: /reverse proxy/ })).toHaveCount(0);
  });

  test("an invalid address shows the reason and Change stays off", async ({ app }) => {
    const { page } = app;
    await app.open();
    await page.getByLabel("Access address").fill("https://eln example.org");
    await expect(ops(page).getByText("The address must not contain spaces.")).toBeVisible();
    await expect(ops(page).getByRole("button", { name: "Change", exact: true })).toBeDisabled();
    await page.getByLabel("Access address").fill("https://eln.example.org");
    await expect(ops(page).getByRole("button", { name: "Change", exact: true })).toBeEnabled();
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
  test("they sit in the Advanced section, above the Danger zone", async ({ app }) => {
    const { page } = app;
    app.on("GET /api/system/credentials/kept", {
      kept: [{ key: "old-1.removed-20261215-101112", stamp: "2026-12-15 10:11:12", places: [], backupKeys: 0, hasPassword: true, backupsKept: false }],
      credentials: { exists: false }
    });
    await app.open();
    await expect(page.getByTestId("kept-logins-panel")).toBeVisible();
    await expect(advanced(page).getByRole("heading", { name: "Advanced", exact: true })).toBeVisible();
    await expect(advanced(page).getByText("Minimal privileges")).toBeVisible();
    await expect(ops(page).getByText("Minimal privileges")).toHaveCount(0);
    await expect(ops(page).getByText("Remove instance")).toHaveCount(0);
    const boxes = await page.evaluate(() => {
      const y = (id) => document.querySelector(`[data-testid="${id}"]`).getBoundingClientRect().top;
      return { advanced: y("instance-advanced"), danger: y("ops-danger"), installation: y("installation") };
    });
    expect(boxes.advanced).toBeLessThan(boxes.danger);
    expect(boxes.installation).toBeLessThan(boxes.advanced);
  });

  test("Minimal privileges sends the level and offers a restart", async ({ app }) => {
    const { page } = app;
    await app.open();
    const adv = advanced(page);
    const sw = page.getByRole("checkbox", { name: "Minimal privileges" });
    await expect(sw).not.toBeChecked();
    await expect(adv.getByText("Standard (the images' own)")).toBeVisible();
    await sw.locator("xpath=..").locator(".slider").click();
    expect(app.sent("POST", "/api/instances/testinst/privileges")[0].body).toEqual({ level: "minimal" });
    await expect(adv.getByText("Minimal", { exact: true })).toBeVisible();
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
    const adv = advanced(page);
    await expect(page.getByRole("checkbox", { name: "Minimal privileges" })).toBeChecked();
    await page.getByRole("checkbox", { name: "Minimal privileges" }).locator("xpath=..").locator(".slider").click();
    expect(app.sent("POST", "/api/instances/testinst/privileges")[0].body).toEqual({ level: "standard" });
  });

  test("Restart Now of the privileges offer restarts", async ({ app }) => {
    const { page } = app;
    await app.open();
    const adv = advanced(page);
    await page.getByRole("checkbox", { name: "Minimal privileges" }).locator("xpath=..").locator(".slider").click();
    await dialog(page, "Restart Instance to Apply the Privileges").getByRole("button", { name: "Restart Now" }).click();
    await expect(commandLog(page).getByText("Command completed successfully")).toBeVisible();
    expect(app.sent("POST", "/api/instances/testinst/restart")).toHaveLength(1);
  });

  test("a failed privilege switch shows the error and the switch shows what is true", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/instances/testinst/privileges", apiError(500, "compose.orc.yml is read-only"));
    await app.open();
    const adv = advanced(page);
    await page.getByRole("checkbox", { name: "Minimal privileges" }).locator("xpath=..").locator(".slider").click();
    await expect(toasts(page).getByText("compose.orc.yml is read-only")).toBeVisible();
    await expect(page.getByRole("checkbox", { name: "Minimal privileges" })).not.toBeChecked();
    expect(app.sent("GET", "/api/instances/testinst/privileges").length).toBeGreaterThan(1);
  });

  test("Per-link networks sends the mode and offers a restart", async ({ app }) => {
    const { page } = app;
    await app.open();
    const adv = advanced(page);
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
    const adv = advanced(page);
    await page.getByRole("checkbox", { name: "Per-link networks" }).locator("xpath=..").locator(".slider").click();
    await expect(toasts(page).getByText("cannot write the compose file")).toBeVisible();
    await expect(page.getByRole("checkbox", { name: "Per-link networks" })).not.toBeChecked();
  });

  test("a failed read of the networks has Try again", async ({ app }) => {
    const { page } = app;
    let fail = true;
    app.on("GET /api/instances/testinst/networks", () => (fail ? apiError(500, "no network state") : { mode: "shared" }));
    await app.open();
    const adv = advanced(page);
    await expect(adv.getByText("Could not be read: no network state")).toBeVisible();
    fail = false;
    await adv.getByRole("button", { name: "Try again" }).click();
    await expect(adv.getByText("Could not be read: no network state")).toHaveCount(0);
    await expect.poll(() => app.sent("GET", "/api/instances/testinst/networks")).toHaveLength(2);
  });

  test("Check again reads the health of the instance again", async ({ app }) => {
    const { page } = app;
    await app.open();
    const adv = advanced(page);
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
    const adv = advanced(page);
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
    const adv = advanced(page);
    await expect(adv.getByText("Could not be read: no state")).toBeVisible();
    fail = false;
    await adv.getByRole("button", { name: "Try again" }).click();
    await expect(adv.getByText("Standard (the images' own)")).toBeVisible();
  });
});

test.describe("services and configuration files", () => {
  test("an enabled service's Logs button opens the Logs page on it", async ({ app }) => {
    const { page, state } = app;
    state.spectraEnabled = true;
    await app.open();
    const row = await openService(page, "spectra");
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
    const row = await openService(page, "spectra");
    await row.getByRole("button", { name: "Edit Settings File" }).click();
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
    await (await openService(page, "spectra")).getByRole("button", { name: "Edit Settings File" }).click();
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
    await (await openService(page, "spectra")).getByRole("button", { name: "Edit Settings File" }).click();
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
    await (await openService(page, "spectra")).getByRole("button", { name: "Edit Settings File" }).click();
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
    const row = await openService(page, "spectra");
    await row.getByRole("button", { name: "Restore Settings File" }).click();
    const confirm = dialog(page, "Restore the Image's File");
    await confirm.getByRole("button", { name: "Cancel" }).click();
    await expect(confirm).toHaveCount(0);
    expect(app.writes()).toEqual([]);
    await row.getByRole("button", { name: "Restore Settings File" }).click();
    await confirm.getByRole("button", { name: "Restore" }).click();
    await expect(toasts(page).getByText("config/spectra.yml is the image's own file again.")).toBeVisible();
    const [call] = app.sent("DELETE", "/api/instances/testinst/configs/file");
    expect(call.query).toBe("?filename=config%2Fspectra.yml");
  });

  test("a failed Restore shows the error", async ({ app }) => {
    const { page } = app;
    app.on("DELETE /api/instances/testinst/configs/file", apiError(500, "the image has no such file"));
    await app.open();
    const row = await openService(page, "spectra");
    await row.getByRole("button", { name: "Restore Settings File" }).click();
    await dialog(page, "Restore the Image's File").getByRole("button", { name: "Restore" }).click();
    await expect(toasts(page).getByText("the image has no such file")).toBeVisible();
    await expect(row.getByRole("button", { name: "Edit Settings File" })).toBeEnabled();
  });

  test("services that cannot be read have no count; Try again reads them, and the count leads to them", async ({ app }) => {
    const { page } = app;
    let fail = true;
    app.on("GET /api/instances/testinst/services", () => (fail ? apiError(500, "compose.yml is broken") : [{ name: "eln", enabled: true, source: "here" }, { name: "spectra", enabled: true, source: "here", optional: true }]));
    await app.open();
    const count = page.getByTitle("Open the Services page");
    await expect(count).toHaveText("– ›");
    fail = false;
    await page.getByRole("button", { name: "Try again" }).first().click();
    await expect(count).toHaveText("1 of 1 ›");
    await count.click();
    await expect(page.getByTestId("services-page")).toBeVisible();
  });
});

test.describe("services page", () => {
  const serviceList = () => [
    { name: "eln", enabled: true, source: "here", image: "chemotion/eln:4.0.2", movable: true, moves_with: ["worker"], optional: false, options: [{ image: "chemotion/eln:4.0.2", kind: "default", relation: "current" }, { image: "chemotion/eln:4.0.3", kind: "alternative", relation: "newer" }], runtime: { state: "running", health: "healthy" } },
    { name: "converter", enabled: true, source: "here", image: "chemotion/converter:1.0", movable: true, optional: true, previous_image: "chemotion/converter:0.9", options: [{ image: "chemotion/converter:1.0", kind: "default", relation: "current" }, { image: "chemotion/converter:1.1", kind: "alternative", relation: "newer" }], runtime: { state: "running" } },
    { name: "db", enabled: true, source: "here", image: "postgres:16", movable: false, optional: false, options: [], runtime: { state: "running", health: "healthy" } }
  ];
  test.beforeEach(({ app }) => {
    app.on("GET /api/instances/testinst/services", () => serviceList());
  });

  test("lists the services, changes a version and rolls back", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/instances/testinst/services/converter/version", { services: ["converter"], from: "chemotion/converter:1.0", to: "chemotion/converter:1.1", applied: true, healthy: true, message: "converter now runs chemotion/converter:1.1.", warnings: [] });
    app.on("POST /api/instances/testinst/services/converter/rollback", { services: ["converter"], from: "chemotion/converter:1.1", to: "chemotion/converter:1.0", applied: true, healthy: true, message: "converter is back on chemotion/converter:0.9.", warnings: [] });
    await app.open();
    const row = await openService(page, "converter");
    const panel = page.getByTestId("services-page");
    await expect(panel.getByLabel("Image of converter")).toHaveValue("chemotion/converter:1.0");
    await panel.getByRole("button", { name: "Details of db" }).click();
    await expect(panel.getByText("changes only with a full ELN upgrade", { exact: true })).toBeVisible();
    await expect(panel.getByLabel("Service eln on")).toHaveCount(0);
    // nothing chosen: nothing to press
    await expect(row.getByRole("button", { name: /^Change/ })).toHaveCount(0);
    await row.getByLabel("Image of converter").selectOption("chemotion/converter:1.1");
    await row.getByRole("button", { name: "Change" }).click();
    await expect(panel.getByText("converter now runs chemotion/converter:1.1.")).toBeVisible();
    expect(app.sent("POST", "/api/instances/testinst/services/converter/version")[0].body).toEqual({ target: "chemotion/converter:1.1", unsupported: false });
    await row.getByRole("button", { name: "Roll back" }).click();
    await expect(panel.getByText("converter is back on chemotion/converter:0.9.")).toBeVisible();
    expect(app.sent("POST", "/api/instances/testinst/services/converter/rollback")[0].body).toEqual({});
  });

  test("an unsupported pin sends the typed image with the flag", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/instances/testinst/services/converter/version", { services: ["converter"], from: "a", to: "b", applied: false, healthy: false, message: "pinned", warnings: [] });
    await app.open();
    const row = await openService(page, "converter");
    const panel = page.getByTestId("services-page");
    await panel.getByRole("button", { name: "Enable unsupported images" }).click();
    await row.getByLabel("Image of converter").fill("example/converter:9");
    await row.getByRole("button", { name: "Change" }).click();
    await expect(panel.getByText("pinned", { exact: true })).toBeVisible();
    expect(app.sent("POST", "/api/instances/testinst/services/converter/version")[0].body).toEqual({ target: "example/converter:9", unsupported: true });
  });

  test("switches of a running instance are noted, and leaving the page asks about them", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/instances/testinst/services/converter/source", { source: "off" });
    await app.open();
    await page.getByRole("button", { name: "Services", exact: true }).click();
    const panel = page.getByTestId("services-page");
    const slider = panel.getByLabel("Service converter on").locator("xpath=..").locator(".slider");
    const toggles = () => app.sent("POST", "/api/instances/testinst/services/converter/source");
    await slider.click();
    await expect(panel.getByText("off after the restart")).toBeVisible();
    await expect(panel.getByRole("button", { name: "Refresh" })).toHaveCount(0);

    // Go Back stays on the page, with the change still noted
    await page.getByRole("button", { name: "Users", exact: true }).click();
    const question = dialog(page, "Services Were Changed");
    await question.getByRole("button", { name: "Go Back" }).click();
    await expect(panel.getByText("off after the restart")).toBeVisible();

    // Discard Changes leaves without sending anything
    await page.getByRole("button", { name: "Users", exact: true }).click();
    await question.getByRole("button", { name: "Discard Changes" }).click();
    await expect(panel).toHaveCount(0);
    expect(toggles()).toHaveLength(0);

    // Restart ELN to Apply Changes sends the switch, then the restart
    await page.getByRole("button", { name: "Services", exact: true }).click();
    await slider.click();
    await panel.getByRole("button", { name: "Restart ELN to Apply Changes" }).click();
    await expect.poll(() => app.sent("POST", "/api/instances/testinst/restart").length).toBe(1);
    expect(toggles()).toHaveLength(1);
  });

  test("a refused change shows the error and the panel stays usable", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/instances/testinst/services/converter/version", apiError(400, "image is not in the matrix"));
    await app.open();
    const row = await openService(page, "converter");
    const panel = page.getByTestId("services-page");
    await row.getByLabel("Image of converter").selectOption("chemotion/converter:1.1");
    await row.getByRole("button", { name: "Change" }).click();
    await expect(panel.getByText("image is not in the matrix")).toBeVisible();
    await expect(row.getByRole("button", { name: "Change" })).toBeEnabled();
  });

  test("Refresh reads the list again", async ({ app }) => {
    const { page } = app;
    await app.open();
    await page.getByRole("button", { name: "Services", exact: true }).click();
    const panel = page.getByTestId("services-page");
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
    await page.getByRole("button", { name: "Services", exact: true }).click();
    const panel = page.getByTestId("services-page");
    await expect(panel.getByText("The services could not be listed.")).toBeVisible();
    fail = false;
    await panel.getByRole("button", { name: "Try again" }).click();
    await expect(panel.getByTestId("service-converter")).toBeVisible();
  });

  test("another server is asked, noted, and used after the restart", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/instances/testinst/services/converter/check", ({ body }) => ({ address: `${body.address}/`, state: "fails", text: "it refuses the connection" }));
    app.on("POST /api/instances/testinst/services/converter/source", { source: "elsewhere" });
    await app.open();
    const row = await openService(page, "converter");
    await row.getByLabel("Another server").check();
    await row.getByLabel("Address of converter").fill("https://converter.example.org");
    await row.getByRole("button", { name: "Use This Server" }).click();
    await expect(row.getByText("https://converter.example.org/: it refuses the connection")).toBeVisible();
    await dialog(page, "Not Checked").getByRole("button", { name: "Use It" }).click();
    await expect(row.getByText("on converter.example.org after the restart")).toBeVisible();
    await page.getByRole("button", { name: "Restart ELN to Apply Changes" }).click();
    await expect.poll(() => app.sent("POST", "/api/instances/testinst/restart").length).toBe(1);
    expect(app.sent("POST", "/api/instances/testinst/services/converter/source")[0].body).toEqual({ source: "elsewhere", address: "https://converter.example.org/" });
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
    await danger(page).getByRole("button", { name: "Reset ELN's code", exact: true }).click();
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
    await danger(page).getByRole("button", { name: "Reset ELN's code", exact: true }).click();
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
    await danger(page).getByRole("button", { name: "Reset ELN's code", exact: true }).click();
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
    await danger(page).getByRole("button", { name: "Reset ELN's code", exact: true }).click();
    const modal = dialog(page, "Confirm Reset");
    await modal.getByLabel(/Type testinst to confirm/).fill("testinst");
    await modal.getByRole("button", { name: "Reset now" }).click();
    await expect(toasts(page).getByText("the instance must be off")).toBeVisible();
    await expect(commandLog(page)).toHaveCount(0);
    await expect(danger(page).getByRole("button", { name: "Reset ELN's code", exact: true })).toBeEnabled();
  });

  test("Remove Instance: disabled until the name is typed; Cancel sends nothing", async ({ app }) => {
    const { page } = app;
    await app.open();
    await danger(page).getByRole("button", { name: "Remove Instance", exact: true }).click();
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
    await danger(page).getByRole("button", { name: "Remove Instance", exact: true }).click();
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
    await danger(page).getByRole("button", { name: "Remove Instance", exact: true }).click();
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
    await danger(page).getByRole("button", { name: "Remove Instance", exact: true }).click();
    const modal = dialog(page, "Confirm Delete");
    await modal.getByLabel(/Type testinst to confirm/).fill("testinst");
    await modal.getByRole("button", { name: "Remove Permanently" }).click();
    await expect(toasts(page).getByText("Cannot delete the only instance.")).toBeVisible();
    await expect(danger(page).getByRole("button", { name: "Remove Instance", exact: true })).toBeEnabled();
  });
});

test.describe("new instance and the switcher", () => {
  test("the address starts as https://, is checked as it is typed and Create waits for a valid one", async ({ app }) => {
    const { page } = app;
    await app.open();
    const modal = await openNewInstance(page);
    const address = modal.getByLabel("Web Access Address");
    const create = modal.getByRole("button", { name: /Create/ });
    await expect(address).toHaveValue("https://");
    await modal.getByLabel("Instance Name").fill("second");
    await expect(create).toBeDisabled();
    await address.fill("https://bad host");
    await expect(modal.getByRole("alert").filter({ hasText: "The address must not contain spaces." })).toBeVisible();
    await expect(create).toBeDisabled();
    await address.fill("https://second.example.org");
    await expect(modal.getByText("The address must not contain spaces.")).toHaveCount(0);
    await expect(create).toBeEnabled();
    // the prefix can be deleted
    await address.fill("");
    await expect(address).toHaveValue("");
    expect(app.sent("POST", "/api/system/address-check").map((c) => c.body.address)).toEqual(["https://bad host", "https://second.example.org"]);
  });

  test("the New instance dialog sends the form, with the extra options", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/instances", () => reply(200, { message: "Instance created successfully", name: "second", state: "waiting" }));
    await app.open();
    const modal = await openNewInstance(page);
    await modal.getByLabel("Instance Name").fill("second");
    await modal.getByLabel("Web Access Address").fill("http://second.example.org");
    await modal.getByText("Extra options").click();
    await modal.getByLabel("Port").fill("4002");
    await modal.getByRole("checkbox", { name: /pdftext/ }).uncheck();
    await modal.getByRole("button", { name: /Create/ }).click();
    await expect.poll(() => app.sent("POST", "/api/instances").length).toBe(1);
    expect(app.sent("POST", "/api/instances")[0].body).toEqual({ name: "second", address: "http://second.example.org", port: 4002, use: "embedded", skipServices: ["pdftext"], background: true });
    await expect(modal).toHaveCount(0);
  });

  test("the New instance dialog with web access off sends no address, showing this machine's address", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/instances", () => reply(200, { message: "Instance created successfully", name: "local", state: "waiting" }));
    await app.open();
    const modal = await openNewInstance(page);
    await modal.getByLabel("Instance Name").fill("local");
    await modal.getByRole("checkbox", { name: "Web access" }).uncheck({ force: true });
    await expect(modal.getByLabel("Local Access Address")).toHaveValue("http://localhost");
    await expect(modal.getByLabel("Local Access Address")).toBeDisabled();
    await modal.getByRole("button", { name: /Create/ }).click();
    await expect.poll(() => app.sent("POST", "/api/instances").length).toBe(1);
    expect(app.sent("POST", "/api/instances")[0].body).toMatchObject({ name: "local", address: "" });
  });

  // creates "testinst" with an admin account; its images are being downloaded
  async function createWithAdmin(app) {
    const { page, state } = app;
    state.instanceStatus = "Exited";
    app.on("POST /api/instances", () => {
      state.setup = { state: "downloading", start: false, admin: "pending" };
      return reply(200, { message: "Instance created successfully", name: "testinst", state: "waiting" });
    });
    await app.open();
    const modal = await openNewInstance(page);
    await modal.getByLabel("Instance Name").fill("testinst");
    await modal.getByLabel("Web Access Address").fill("https://second.example.org");
    await modal.getByText("Admin account (optional)").click();
    // the fields stay inside the dialog
    const right = async (l) => { const b = await l.boundingBox(); return b.x + b.width; };
    expect(await right(modal.getByLabel("Admin password"))).toBeLessThanOrEqual(await right(modal.getByLabel("Instance Name")) + 1);
    for (const [label, value] of [["Admin e-mail address", "boss@example.org"], ["Admin first name", "Ada"], ["Admin last name", "Boss"], ["Admin password", "s3cret"]]) {
      await modal.getByLabel(label).fill(value);
    }
    await modal.getByRole("button", { name: /Create/ }).click();
    await expect(page.getByTestId("setup-notice")).toBeVisible();
    return modal;
  }

  test("the New instance dialog has no start; the admin account is sent, waits for Start and is said once set up", async ({ app }) => {
    const { page, state } = app;
    await app.open();
    let modal = await openNewInstance(page);
    await expect(modal.getByRole("checkbox", { name: /Start when ready/ })).toHaveCount(0);
    await modal.getByText("Admin account (optional)").click();
    await modal.getByLabel("Admin e-mail address").fill("eln-admin@example.org");
    await expect(modal.getByRole("status")).toContainText("other than the default");
    await modal.getByRole("button", { name: "Close dialog" }).click();

    modal = await createWithAdmin(app);
    const sent = app.sent("POST", "/api/instances")[0].body;
    expect(sent.admin).toEqual({ email: "boss@example.org", firstname: "Ada", lastname: "Boss", password: "s3cret" });
    expect("start" in sent).toBe(false);
    state.setup = { state: "none", start: false, admin: "pending" };
    await expect(toasts(page).getByText(/ready to be started with Start\. Its admin account is set up after the first Start/)).toBeVisible({ timeout: 10000 });
    expect(app.sent("POST", "/api/instances/testinst/start")).toHaveLength(0);

    app.on("POST /api/instances/testinst/start", () => {
      state.instanceStatus = "Up";
      state.setup = { state: "none", start: false, admin: "done" };
      return streamOk("Instance started", []);
    });
    await ops(page).getByRole("button", { name: "Start", exact: true }).click();
    await expect(toasts(page).getByText(/admin account of testinst is set up/)).toBeVisible({ timeout: 10000 });
  });

  test("an admin account that failed after the start points to the Users page, also after a reload of the page", async ({ app }) => {
    const { page, state } = app;
    await createWithAdmin(app);
    state.setup = { state: "none", start: false, admin: "pending" };
    await expect(toasts(page).getByText(/ready to be started/)).toBeVisible({ timeout: 10000 });
    // the page forgets what was given; the server still holds it
    await Promise.all([page.waitForResponse((res) => res.url().endsWith("/api/instances/testinst/setup")), page.reload()]);
    app.on("POST /api/instances/testinst/start", () => {
      state.instanceStatus = "Up";
      state.setup = { state: "none", start: false, admin: "failed", adminError: "Email has already been taken" };
      return streamOk("Instance started", []);
    });
    await ops(page).getByRole("button", { name: "Start", exact: true }).click();
    await expect(toasts(page).getByText(/already been taken.*Users page/)).toBeVisible({ timeout: 10000 });
  });

  test("admin details lost with a restart of the dashboard are said, not taken for a secured account", async ({ app }) => {
    const { page, state } = app;
    await createWithAdmin(app);
    state.setup = { state: "none", start: false }; // the server knows of no account any more
    await expect(toasts(page).getByText(/dashboard was restarted.*memory only.*Users page/)).toBeVisible({ timeout: 10000 });
  });

  test("with a proxy set up, the New instance dialog asks whether a public address goes through it", async ({ app }) => {
    const { page, state } = app;
    state.proxyConfigured = true;
    app.on("POST /api/instances", () => reply(200, { message: "Instance created successfully", name: "second", state: "waiting" }));
    await app.open();
    const modal = await openNewInstance(page);
    const step = modal.getByTestId("new-inst-proxy");
    await modal.getByLabel("Instance Name").fill("second");
    await modal.getByLabel("Web Access Address").fill("http://localhost");
    await expect(step).toContainText("reached at its own port");
    await modal.getByLabel("Web Access Address").fill("https://second.example.org");
    const through = step.getByRole("checkbox", { name: "Reach it through the reverse proxy (nginx)" });
    await expect(through).toBeChecked();
    await through.uncheck();
    await modal.getByRole("button", { name: /Create/ }).click();
    await expect.poll(() => app.sent("POST", "/api/instances").length).toBe(1);
    expect(app.sent("POST", "/api/instances")[0].body).toMatchObject({ name: "second", address: "https://second.example.org", proxy: false });
  });

  test("without a proxy the New instance dialog says nothing of one", async ({ app }) => {
    const { page } = app;
    await app.open();
    const modal = await openNewInstance(page);
    await expect(modal.getByText("Instance Name")).toBeVisible();
    await expect(modal.getByTestId("new-inst-proxy")).toHaveCount(0);
  });

  test("a failed download of a new instance shows its error with Retry", async ({ app }) => {
    const { page } = app;
    app.state.setup = { state: "failed", error: "no space left on device", start: true };
    app.on("POST /api/instances/testinst/setup", () => {
      app.state.setup = { state: "downloading", start: true };
      return reply(202, { state: "waiting" });
    });
    await app.open();
    const failed = page.getByTestId("setup-failed");
    await expect(failed).toContainText("no space left on device");
    await failed.getByRole("button", { name: "Retry" }).click();
    await expect(page.getByTestId("setup-notice")).toContainText("Downloading the images of testinst");
    expect(app.sent("POST", "/api/instances/testinst/setup")).toHaveLength(1);
  });

  test("a refused name shows the error and the form stays", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/instances", apiError(400, "instance second already exists"));
    await app.open();
    const modal = await openNewInstance(page);
    await modal.getByLabel("Instance Name").fill("second");
    await modal.getByLabel("Web Access Address").fill("https://second.example.org");
    await modal.getByRole("button", { name: /Create/ }).click();
    await expect(toasts(page).getByText("instance second already exists")).toBeVisible();
    await expect(modal.getByLabel("Instance Name")).toHaveValue("second");
    await modal.getByRole("button", { name: "Close dialog" }).click();
    await expect(modal).toHaveCount(0);
  });

  test("a failed switch stays on the shown instance", async ({ app }) => {
    const { page } = app;
    app.on("GET /api/instances", ["testinst", "other"]);
    app.on("POST /api/instances/other/switch", apiError(500, "chem_orc.yml is read-only"));
    await app.open();
    await app.switchTo("other");
    await expect(toasts(page).getByText("Could not switch to other: chem_orc.yml is read-only")).toBeVisible();
    await expect(page.getByRole("group", { name: "testinst", exact: true })).toBeVisible();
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
    await app.switchTo("gone");
    await expect(toasts(page).getByText("Could not switch to gone: gone is not an instance")).toBeVisible();
    // one instance is left: nothing to switch to
    await expect(page.getByRole("button", { name: "New instance", exact: true })).toBeVisible();
    await expect(page.getByRole("button", { name: "Switch instance", exact: true })).toHaveCount(0);
  });
});
