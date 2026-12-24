import { test, expect } from "@playwright/test";
import { mockApi, defaultState } from "./mocks.js";
import { openService } from "./fixtures.js";

test("dashboard loads and the Plugins page starts/stops the proxy", async ({ page }) => {
  const state = defaultState();
  state.proxyConfigured = true;
  await mockApi(page, state);
  await page.goto("/");

  await expect(page.getByRole("group", { name: "testinst", exact: true })).toBeVisible();

  await page.getByRole("button", { name: "Plugins" }).click();
  await expect(page.getByText("Reverse Proxy Settings")).toBeVisible();
  await expect(page.getByRole("button", { name: "Start Proxy" })).toBeVisible();

  await page.getByRole("button", { name: "Start Proxy" }).click();
  await expect(page.getByRole("button", { name: "Stop Proxy" })).toBeVisible();

  await page.getByRole("button", { name: "Stop Proxy" }).click();
  await expect(page.getByRole("button", { name: "Start Proxy" })).toBeVisible();
});

test("Services/Configs (extracted logic module) toggles a service and edits the structured spectra config", async ({ page }) => {
  const state = defaultState();
  await mockApi(page, state);
  await page.goto("/");

  const spectra = await openService(page, "spectra");
  await expect(spectra.getByText("off", { exact: true })).toBeVisible();

  // The toggle is a custom switch (visually-hidden checkbox + styled slider);
  // click the slider the user actually sees, not the hidden input.
  await spectra.locator(".switch .slider").click();
  await page.getByRole("button", { name: "Restart ELN to Apply Changes" }).click();
  await expect(spectra.getByText("on this computer", { exact: true })).toBeVisible();
  await page.keyboard.press("Escape");

  // spectra.yml is a structured config: a key/value form saving one key at
  // a time (POST /config/spectra), not the raw editor's "Save Configuration"
  await spectra.getByRole("button", { name: "Edit Settings File" }).click();
  await expect(page.getByRole("heading", { name: "Edit Configuration: config/spectra.yml" })).toBeVisible();
  await expect(page.getByRole("button", { name: "Save Configuration" })).not.toBeVisible();

  const host = page.getByLabel("host", { exact: true });
  await expect(host).toHaveValue("spectra");
  await host.fill("spectra2");
  await page.locator(".structured-config-row", { has: host }).locator("button.btn-save").click();
  await expect.poll(() => state.spectraConfig.host).toBe("spectra2");
});

test("the Users page selects, unlocks, and deletes a user", async ({ page }) => {
  const state = defaultState();
  await mockApi(page, state);
  await page.goto("/");

  await page.getByRole("button", { name: "Users", exact: true }).click();
  await expect(page.getByRole("heading", { name: "Statistics" })).toBeVisible();
  await expect(page.getByRole("heading", { name: "Management" })).toBeVisible();
  // the user shows both in the list and in the table; select it in the list
  const user1 = page.getByRole("button", { name: /user1@example\.com/ });
  await expect(user1).toBeVisible();

  await user1.click();
  await expect(page.getByRole("heading", { name: "User Profile" })).toBeVisible();
  await expect(page.locator("#edit-firstname")).toHaveValue("Max");
  await expect(page.locator("#edit-lastname")).toHaveValue("Mustermann");

  await page.getByRole("button", { name: "Unlock" }).click();
  await expect(page.getByRole("heading", { name: "User Profile" })).toBeVisible();

  await page.getByRole("button", { name: "Delete" }).click();
  await expect(page.getByRole("heading", { name: "Confirm Delete" })).toBeVisible();
  await expect(page.locator("strong", { hasText: "user1@example.com" })).toBeVisible();

  await page.getByRole("button", { name: "Delete User" }).click();
  await expect(page.getByRole("heading", { name: "Confirm Delete" })).not.toBeVisible();
});

test("the Workspace File Explorer page opens, edits, and saves a file", async ({ page }) => {
  const state = defaultState();
  await mockApi(page, state);
  await page.goto("/");

  await page.getByRole("button", { name: "Workspace File Explorer" }).click();
  await expect(page.getByText("chem_orc.log")).toBeVisible();
  await page.getByText("chem_orc.log").click();

  await expect(page.getByRole("heading", { name: /View \(and Edit\) Workspace File/ })).toBeVisible();
  const textarea = page.getByPlaceholder("File content...");
  await expect(textarea).toHaveAttribute("readonly", "");

  await page.locator("#btn-edit-workspace-file").click();
  await expect(textarea).not.toHaveAttribute("readonly", "");
  await textarea.fill("edited content");

  await page.getByRole("button", { name: "Save Changes" }).click();
  await expect(page.getByRole("heading", { name: /View \(and Edit\) Workspace File/ })).not.toBeVisible();
});

test("a 401 shows the login gate (not the old offline overlay); valid token logs in; Logout returns to the gate", async ({ page }) => {
  const state = defaultState();
  state.instancesStatus = 401;
  await mockApi(page, state);
  await page.goto("/");

  await expect(page.getByRole("heading", { name: "Log In" })).toBeVisible();
  await expect(page.getByText("Connection Failed")).not.toBeVisible();
  await expect(page.getByText("API Connected")).not.toBeVisible();
  await expect(page.getByText("Offline")).not.toBeVisible();

  const input = page.getByPlaceholder("word-word-word-word");
  await input.fill("acid zoom crane jolt");
  await expect(input).toHaveValue("acid-zoom-crane-jolt");

  state.instancesStatus = 200;
  await page.getByRole("button", { name: "Log In" }).click();
  await expect(page.getByRole("heading", { name: "Log In" })).not.toBeVisible();
  await expect(page.getByRole("group", { name: "testinst", exact: true })).toBeVisible();

  await page.getByRole("button", { name: "Log Out" }).click();
  await expect(page.getByRole("heading", { name: "Log In" })).toBeVisible();
});

// the session ends on a refused call: here the next one of the page's status
// poll, which comes every 10 s
async function endSession(page, state) {
  state.instancesStatus = 401;
  const refuse = (route) => route.fulfill({ status: 401, contentType: "application/json", body: "{}" });
  await page.route("**/api/**", refuse);
  await expect(page.getByRole("heading", { name: "Log In" })).toBeVisible({ timeout: 15000 });
  await page.unroute("**/api/**", refuse);
}

async function logBackIn(page, state) {
  state.instancesStatus = 200;
  await page.getByPlaceholder("word-word-word-word").fill("acid-zoom-crane-jolt");
  await page.getByRole("button", { name: "Log In" }).click();
  await expect(page.getByRole("heading", { name: "Log In" })).not.toBeVisible();
}

test("logging out closes the workspace file and leaves none of its content in the page", async ({ page }) => {
  const state = defaultState();
  await mockApi(page, state);
  await page.goto("/");

  await page.getByRole("button", { name: "Workspace File Explorer" }).click();
  await page.getByText("chem_orc.log").click();
  await expect(page.getByPlaceholder("File content...")).toHaveValue("line one\nline two\n");

  await endSession(page, state);
  await expect(page.getByRole("heading", { name: /View \(and Edit\) Workspace File/ })).toHaveCount(0);
  await expect(page.getByPlaceholder("File content...")).toHaveCount(0);
  await expect(page.getByText("chem_orc.log")).toHaveCount(0);

  // signed in again, the dashboard reads afresh
  await logBackIn(page, state);
  await expect(page.getByText("chem_orc.log")).toBeVisible();
  await expect(page.getByPlaceholder("File content...")).toHaveCount(0);
});

test("logging out closes the configuration editor and leaves none of its content in the page", async ({ page }) => {
  const state = defaultState();
  await mockApi(page, state);
  await page.goto("/");

  const spectra = await openService(page, "spectra");
  await spectra.getByRole("button", { name: "Edit Settings File" }).click();
  await expect(page.getByRole("heading", { name: "Edit Configuration: config/spectra.yml" })).toBeVisible();
  await expect(page.getByLabel("host", { exact: true })).toHaveValue("spectra");

  await endSession(page, state);
  await expect(page.getByRole("heading", { name: "Edit Configuration: config/spectra.yml" })).toHaveCount(0);
  await expect(page.getByLabel("host", { exact: true })).toHaveCount(0);
});

test("logging out clears the users and the instance list, and the next login reads them again", async ({ page }) => {
  const state = defaultState();
  await mockApi(page, state);
  await page.goto("/");

  await page.getByRole("button", { name: "Users", exact: true }).click();
  await expect(page.getByRole("button", { name: /user1@example\.com/ })).toBeVisible();

  await endSession(page, state);
  await expect(page.getByText("user1@example.com")).toHaveCount(0);
  await expect(page.getByText("testinst")).toHaveCount(0);

  await logBackIn(page, state);
  await expect(page.getByRole("group", { name: "testinst", exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Users", exact: true }).click();
  await expect(page.getByRole("button", { name: /user1@example\.com/ })).toBeVisible();
});

test("Instance lifecycle (extracted logic module): restarting an instance streams NDJSON progress to the terminal overlay and completes", async ({ page }) => {
  const state = defaultState();
  await mockApi(page, state);
  await page.goto("/");

  await page.getByRole("button", { name: "Restart", exact: true }).click();

  await expect(page.getByRole("heading", { name: "Command Execution Log" })).toBeVisible();
  await expect(page.getByText("eln: restarted")).toBeVisible();
  await expect(page.getByText("Command completed successfully")).toBeVisible();
});

test("the Backups page loads the snapshot list and schedule", async ({ page }) => {
  const state = defaultState();
  await mockApi(page, state);
  await page.goto("/");

  await expect(page.getByRole("group", { name: "testinst", exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Backups", exact: true }).click();
  await expect(page.getByRole("heading", { name: "Backups of testinst", exact: true })).toBeVisible();
  await expect(page.getByText("2026-01-01 02:00:00")).toBeVisible();
  await expect(page.getByRole("button", { name: "Full Snapshot" })).toBeVisible();
});

test("an Operations entry explains itself in a tooltip on hover and on keyboard focus", async ({ page }) => {
  const state = defaultState();
  await mockApi(page, state);
  await page.goto("/");

  const info = page.getByRole("button", { name: "About Duplicate" });
  const tip = page.locator(`#${await info.getAttribute("aria-describedby")}`);
  await expect(tip).toBeHidden();
  // the address field above is read last: until then Tab would skip it
  await expect(page.getByRole("textbox", { name: "Access address" })).toBeEnabled();
  await info.focus();
  await page.keyboard.press("Shift+Tab");
  await page.keyboard.press("Tab");
  await expect(tip).toBeVisible();
  await expect(tip).toContainText("This instance stays as it is");
  await page.keyboard.press("Escape");
  await expect(tip).toBeHidden();
  await info.blur();
  await page.getByRole("button", { name: "About Ping" }).hover();
  await expect(page.locator(`#${await page.getByRole("button", { name: "About Ping" }).getAttribute("aria-describedby")}`)).toBeVisible();
});

test("the Logs page shows the service logs and chemOrc's own log", async ({ page }) => {
  const state = defaultState();
  await mockApi(page, state);
  await page.goto("/");

  await page.getByRole("button", { name: "Logs", exact: true }).click();
  await expect(page.getByRole("heading", { name: "Service logs of testinst" })).toBeVisible();
  await expect(page.getByText("INF chemOrc started")).toBeVisible();
});

test("the Advanced page warns first and holds the two cleanup steps", async ({ page }) => {
  const state = defaultState();
  await mockApi(page, state);
  await page.goto("/");

  await page.getByRole("button", { name: "Advanced" }).click();
  await expect(page.getByText("Operations on this page can permanently break your installation.")).toBeVisible();
  await expect(page.getByRole("heading", { name: "1. Stale Docker resources" })).toBeVisible();
  await expect(page.getByRole("heading", { name: "2. Retired instances" })).toBeVisible();
  await expect(page.getByRole("heading", { name: "Unused Chemotion images" })).toBeVisible();
});

test("Reset ELN's code modal: type-to-confirm gates the destructive button, Cancel closes without acting", async ({ page }) => {
  const state = defaultState();
  await mockApi(page, state);
  await page.goto("/");

  await page.getByRole("button", { name: "Reset ELN's code", exact: true }).click();
  await expect(page.getByRole("heading", { name: "Confirm Reset" })).toBeVisible();

  const confirmBtn = page.getByRole("button", { name: "Reset now" });
  await expect(confirmBtn).toBeDisabled();

  await page.locator("#reset-confirm-name").fill("wrong-name");
  await expect(confirmBtn).toBeDisabled();

  await page.locator("#reset-confirm-name").fill("testinst");
  await expect(confirmBtn).toBeEnabled();

  await page.getByRole("button", { name: "Cancel" }).click();
  await expect(page.getByRole("heading", { name: "Confirm Reset" })).not.toBeVisible();
});

test("a remote operation held by another session blocks the UI with a busy overlay, and clears once it finishes", async ({ page }) => {
  const state = defaultState();
  state.remoteOperationActive = true;
  state.remoteOperationName = "reset";
  await mockApi(page, state);
  await page.goto("/");

  await expect(page.getByRole("alert")).toBeVisible();
  await expect(page.getByText("Another session is running:")).toBeVisible();
  await expect(page.getByText("reset", { exact: true })).toBeVisible();

  state.remoteOperationActive = false;
  await expect(page.getByRole("alert")).not.toBeVisible({ timeout: 5000 });
});

test("a download that stands still says so, and can be cancelled while the page waits for it", async ({ page }) => {
  const state = defaultState();
  state.remoteOperationActive = true;
  state.remoteOperationName = "upgrade";
  state.operationDetails = { title: "Upgrading testinst", step: "Downloading the images", lines: ["abc Downloading 1MB"], pulling: true, notice: "No progress for 5 min. Check the network connection." };
  await mockApi(page, state);
  await page.goto("/");
  const waiting = page.getByRole("alert");
  await expect(waiting.getByText("No progress for 5 min.")).toBeVisible();
  const cancel = waiting.getByRole("button", { name: "Cancel pull" });
  await expect(cancel).toBeInViewport({ ratio: 1 });
  await cancel.click();
  await expect(waiting.getByRole("button", { name: "Cancelling…" })).toBeDisabled();
  expect(state.cancelledPulls).toBe(1);
  state.remoteOperationActive = false;
  await expect(waiting).not.toBeVisible({ timeout: 5000 });
});

test("a success toast (e.g. from Ping) auto-dismisses on its own", async ({ page }) => {
  const state = defaultState();
  await mockApi(page, state);
  await page.goto("/");

  await page.getByRole("button", { name: "Ping", exact: true }).click();
  await expect(page.getByText("Ping response: pong")).toBeVisible();
  await expect(page.getByText("Ping response: pong")).not.toBeVisible({ timeout: 6000 });
});

test("the theme toggle lives in the rail next to Log Out", async ({ page }) => {
  const state = defaultState();
  await mockApi(page, state);
  await page.goto("/");

  await expect(page.getByRole("group", { name: "testinst", exact: true })).toBeVisible();
  const logoutBtn = page.getByRole("button", { name: "Log Out" });
  await expect(logoutBtn).toBeVisible();

  const dark = page.getByRole("button", { name: "dark" });
  const light = page.getByRole("button", { name: "light" });
  await expect(dark).toBeVisible();
  await expect(light).toBeVisible();

  await light.click();
  await expect(page.locator("html")).toHaveAttribute("data-theme", "light");
  await dark.click();
  await expect(page.locator("html")).toHaveAttribute("data-theme", "dark");
});

// Dropdowns with long entries must shorten themselves, not push out of their panel.
for (const width of [800, 390]) {
  test(`the history panel's "Changes between" row stays inside the panel at ${width}px`, async ({ page }) => {
    const state = defaultState();
    state.historyEntries = [
      { id: "a1b2c3d", date: "2026-12-09 10:00", subject: "Upgrade the instance testinst from ELN 4.0.1 to ELN 4.0.2 with the compose file of this release" },
      { id: "e4f5a6b", date: "2026-12-08 09:00", subject: "Change the configuration of the service spectra: image, port and every other setting of it" }
    ];
    await mockApi(page, state);
    await page.setViewportSize({ width, height: 800 });
    await page.goto("/");
    await page.getByRole("button", { name: "Advanced" }).click();
    const panel = page.getByTestId("history-panel");
    await expect(panel.getByLabel("Older record")).toBeVisible();
    const fits = await panel.evaluate((el) => {
      const box = el.getBoundingClientRect();
      const selects = [...el.querySelectorAll("select")].map((s) => s.getBoundingClientRect().right <= box.right + 0.5);
      return { noScroll: el.scrollWidth <= el.clientWidth, selects };
    });
    expect(fits.noScroll).toBe(true);
    expect(fits.selects.every(Boolean)).toBe(true);
    // the full text stays available
    await panel.getByLabel("Older record").selectOption("a1b2c3d");
    await expect(panel.getByLabel("Older record")).toHaveAttribute("title", /^a1b2c3d Upgrade the instance .* of this release$/);
  });
}

test("the parcel panel's rows wrap and stay inside the panel at 390px", async ({ page }) => {
  const state = defaultState();
  await mockApi(page, state);
  await page.setViewportSize({ width: 390, height: 800 });
  await page.goto("/");
  await page.getByRole("button", { name: "Isolated Installations (Beta)" }).click();
  const panel = page.getByTestId("parcel-panel");
  await expect(panel).toBeVisible();
  expect(await panel.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true);
});

test("a reference in an error message opens chemOrc's log on it", async ({ page }) => {
  const state = defaultState();
  state.cronFailures = ["Snapshot failed at 2026-12-09 03:00 (reference 1a2b3c4d/5e6f7a): disk full. Details in chem_orc.log."];
  await mockApi(page, state);
  await page.goto("/");

  const link = page.getByRole("button", { name: "reference 1a2b3c4d/5e6f7a" });
  await expect(link).toBeVisible();
  await link.focus();
  await page.keyboard.press("Enter");

  await expect(page.getByRole("heading", { name: "Logs", exact: true })).toBeVisible();
  await expect(page.getByLabel("Error reference")).toHaveValue("1a2b3c4d/5e6f7a");
  await expect(page.getByText("snapshot failed run=1a2b3c4d")).toBeVisible();
  expect(state.logQueries.at(-1)).toContain("run=1a2b3c4d&op=5e6f7a");

  // an unknown reference says there is nothing for it
  await page.getByLabel("Error reference").fill("deadbeef");
  await page.getByLabel("Error reference").press("Enter");
  await expect(page.getByText("No lines for this reference in chemOrc's log. Older log files may have been removed.")).toBeVisible();
});

test("a failed read of the host details fits the sidebar and can be tried again", async ({ page }) => {
  await mockApi(page, defaultState());
  let fail = true;
  await page.route("**/api/system/info", async (route) => {
    if (fail) await route.fulfill({ status: 500, json: { error: "no answer" } });
    else await route.fallback();
  });
  await page.goto("/");

  const area = page.getByTestId("host-info-state");
  await expect(area.getByText("Host details could not be read.")).toBeVisible();
  const retry = area.getByRole("button", { name: "Try again" });
  const outer = await area.boundingBox();
  for (const part of [area.getByText("Host details could not be read."), retry]) {
    const box = await part.boundingBox();
    expect(box.x + box.width).toBeLessThanOrEqual(outer.x + outer.width + 1);
  }

  fail = false;
  await retry.click();
  await expect(area).toHaveCount(0);
});

test("the archives can be kept at a bucket: open, test, confirm taking over, saved", async ({ page }) => {
  const state = defaultState();
  await mockApi(page, state);
  await page.goto("/");

  await expect(page.getByRole("group", { name: "testinst", exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Backups", exact: true }).click();
  await page.locator("#settings-places > summary").click();
  const block = page.locator("#archive-location-section");
  await expect(block.getByText("No remote place: the archives are kept on this computer only.")).toBeVisible();
  await block.getByRole("button", { name: "Set a remote place" }).click();
  await block.getByLabel("Location").fill("s3:https://s3.example.org/my-bucket/testinst");
  await block.getByRole("button", { name: "About Access Key ID" }).hover();
  await expect(block.getByRole("tooltip").filter({ hasText: "Backblaze B2" }).first()).toBeVisible();
  await block.getByLabel(/^Access Key ID/).fill("the-key-id");
  await block.getByLabel(/^Secret Access Key/).fill("the-secret");

  await block.getByRole("button", { name: "Test connection" }).click();
  await expect(block.getByText("The location answers. It holds 3 archive(s)")).toBeVisible();

  await block.getByRole("button", { name: "Save", exact: true }).click();
  await expect(block.getByText("belong to other-12345")).toBeVisible();
  await block.getByRole("button", { name: "Use them as this instance's" }).click();

  await expect(block.getByText("s3:https://s3.example.org/my-bucket/testinst")).toBeVisible();
  await expect(block.getByText("Older archives are still in")).toBeVisible();
  await expect(block.getByLabel("Location")).toHaveCount(0);
  const saves = state.locationCalls.filter((c) => c.method === "POST" && !c.path.endsWith("/test"));
  expect(saves.map((c) => !!c.body.takeOver)).toEqual([false, true]);
  expect(saves[1].body.variables).toEqual({ AWS_ACCESS_KEY_ID: "the-key-id", AWS_SECRET_ACCESS_KEY: "the-secret" });
});
