import { test, expect, dialog } from "./fixtures.js";
import { test as plain, expect as plainExpect } from "@playwright/test";
import { mockApi, defaultState } from "./mocks.js";

// Rebuilding the instances of a whole site from backups: where they are, the
// instances found with the choices, and what became of each. Reached from the
// Backups page of an instance, and from the Getting started page.

const open = (page) => dialog(page, "Recover Instances from Backups");

async function toBackups(app) {
  await app.open("Backups");
  await app.page.getByRole("button", { name: "Recover a Whole Site…" }).click();
  await expect(open(app.page)).toBeVisible();
}

test("a folder is scanned, the choices are made, and the result says what became of each", async ({ app }) => {
  const { page } = app;
  app.state.recoveryFailed = ["bench"];
  await toBackups(app);
  const card = open(page);
  await card.getByLabel(/Folder \(absolute path/).fill("/srv/old-machine");
  await card.getByRole("button", { name: "Look for Backups" }).click();

  // every recoverable instance but the retired one is ticked; the one this machine has is shown with its reason
  await expect(card.getByTestId("recover-source-main").getByRole("checkbox")).toBeChecked();
  await expect(card.getByTestId("recover-source-bench").getByRole("checkbox")).toBeChecked();
  await expect(card.getByTestId("recover-source-old").getByRole("checkbox")).not.toBeChecked();
  await expect(card.getByTestId("recover-source-testinst").getByRole("checkbox")).toBeDisabled();
  await expect(card.getByTestId("recover-source-testinst")).toContainText("this machine already has an instance testinst");
  // a snapshot to choose only where there are several
  await expect(card.getByLabel("Snapshot to rebuild from")).toHaveCount(1);
  await card.getByLabel("Snapshot to rebuild from").selectOption("20261130-100000");
  await expect(card.getByLabel(/Take over the identity/)).not.toBeChecked();
  await card.locator("#recover-copy").locator("xpath=..").locator(".slider").click(); // the switch
  expect(app.sent("POST", "/api/system/recovery/scan")[0].body).toEqual({ folder: "/srv/old-machine" });

  await card.getByRole("button", { name: "Rebuild 2 instances" }).click();
  await expect(card.getByTestId("recover-outcome-main")).toContainText("rebuilt from snapshot 20261201-100000, runs at http://localhost:4000");
  await expect(card.getByTestId("recover-outcome-bench")).toContainText("could not be rebuilt: port 4000");
  await expect(card).toContainText("1 of 2 instances could not be rebuilt");
  expect(app.sent("POST", "/api/system/recovery/run")[0].body).toEqual({
    folder: "/srv/old-machine",
    instances: ["main", "bench"],
    stamps: { main: "20261130-100000" },
    recreateSchedules: true,
    copyBackups: false,
    keyPaths: [],
    adoptInstallation: false
  });
  await card.getByRole("button", { name: "Close", exact: true }).click();
  await expect(card).toHaveCount(0);
});

test("a bucket needs its settings and password, which are sent again with the run and not kept", async ({ app }) => {
  const { page } = app;
  app.state.recoveryCanAdopt = false;
  await toBackups(app);
  const card = open(page);
  await card.getByLabel("Where are the backups?").selectOption("location");
  await expect(card.getByRole("button", { name: "Look for Backups" })).toBeDisabled();
  await card.getByLabel("Location", { exact: true }).fill("s3:https://s3.example.org/bucket/eln");
  await card.getByLabel(/^Secret Access Key/).fill("storage-secret");
  await card.getByLabel("Password of the archives").fill("archive-pw");
  await card.getByRole("button", { name: "Look for Backups" }).click();
  await expect(card.getByTestId("recover-source-main")).toBeVisible();
  await expect(card.getByLabel(/Take over the identity/)).toHaveCount(0); // not offered
  await card.getByRole("button", { name: "Rebuild 2 instances" }).click();
  await expect(card.getByTestId("recover-outcome-main")).toBeVisible();
  const run = app.sent("POST", "/api/system/recovery/run")[0].body;
  expect(run).toMatchObject({ location: "s3:https://s3.example.org/bucket/eln", password: "archive-pw", variables: { AWS_SECRET_ACCESS_KEY: "storage-secret" } });
  // nothing typed stays: closed and opened again, the form is empty
  await card.getByRole("button", { name: "Close", exact: true }).click();
  await page.getByRole("button", { name: "Recover a Whole Site…" }).click();
  await open(page).getByLabel("Where are the backups?").selectOption("location");
  await expect(open(page).getByLabel("Password of the archives")).toHaveValue("");
});

test("a missing backup key is asked for by its key file", async ({ app }) => {
  const { page } = app;
  app.state.recoverySources = [{ ...app.state.recoverySources[0], missingKeys: ["17b6a3b20f75"] }];
  app.on("POST /api/system/recovery/run", ({ body }) =>
    body.keyPaths.length
      ? { __answer: true, json: { outcomes: [{ name: "main", ok: true, from: "snapshot x", address: "http://localhost:4000", warnings: [] }], failed: 0 } }
      : { __answer: true, status: 422, json: { error: "the backups are encrypted with keys that are not here: 17b6a3b20f75", missingKeyIds: ["17b6a3b20f75"] } }
  );
  await toBackups(app);
  const card = open(page);
  await card.getByLabel(/Folder \(absolute path/).fill("/srv/old-machine");
  await card.getByRole("button", { name: "Look for Backups" }).click();
  await card.getByRole("button", { name: "Rebuild 1 instance" }).click();
  await expect(card.locator("#recover-error")).toContainText("encrypted");
  await card.getByLabel("Key file for key 17b6a3b20f75").fill("/keys/old.key");
  await card.getByRole("button", { name: "Rebuild 1 instance" }).click();
  await expect(card.getByTestId("recover-outcome-main")).toBeVisible();
  expect(app.sent("POST", "/api/system/recovery/run")[1].body.keyPaths).toEqual(["/keys/old.key"]);
});

test("the choices of the instances: a source is unticked, the schedules and the identity switches are set, Back returns to the folder", async ({ app }) => {
  const { page } = app;
  await toBackups(app);
  const card = open(page);
  await card.getByLabel(/Folder \(absolute path/).fill("/srv/old-machine");
  await card.getByRole("button", { name: "Look for Backups" }).click();
  await expect(card.getByTestId("recover-source-main")).toBeVisible();

  // Back shows the first step again, with what was typed
  await card.getByRole("button", { name: "Back" }).click();
  await expect(card.getByLabel(/Folder \(absolute path/)).toHaveValue("/srv/old-machine");
  await card.getByRole("button", { name: "Look for Backups" }).click();

  await card.getByTestId("recover-source-bench").getByRole("checkbox").uncheck();
  await expect(card.getByRole("button", { name: "Rebuild 1 instance" })).toBeVisible();
  await card.locator("#recover-schedules").locator("xpath=..").locator(".slider").click();
  await card.locator("#recover-adopt").locator("xpath=..").locator(".slider").click();
  await expect(card.locator("#recover-schedules")).not.toBeChecked();
  await expect(card.locator("#recover-adopt")).toBeChecked();
  await card.getByRole("button", { name: "Rebuild 1 instance" }).click();
  await expect(card.getByTestId("recover-outcome-main")).toBeVisible();
  expect(app.sent("POST", "/api/system/recovery/run")[0].body).toMatchObject({
    instances: ["main"],
    recreateSchedules: false,
    adoptInstallation: true
  });
});

test("Cancel and the cross of the card close the dialog without scanning", async ({ app }) => {
  const { page } = app;
  await toBackups(app);
  await open(page).getByRole("button", { name: "Cancel" }).click();
  await expect(open(page)).toHaveCount(0);
  await page.getByRole("button", { name: "Recover a Whole Site…" }).click();
  await open(page).getByRole("button", { name: "Close dialog" }).click();
  await expect(open(page)).toHaveCount(0);
  expect(app.sent("POST", "/api/system/recovery/scan")).toHaveLength(0);
});

test("Escape closes the dialog", async ({ app }) => {
  await toBackups(app);
  await app.page.keyboard.press("Escape");
  await expect(open(app.page)).toHaveCount(0);
});

plain("the Getting started page offers the recovery", async ({ page }) => {
  const state = defaultState();
  await mockApi(page, state);
  await page.route("**/api/**", async (route) => {
    const path = new URL(route.request().url()).pathname;
    const method = route.request().method();
    const json = (body) => route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify(body) });
    if (path === "/api/instances" && method === "GET") return json([]);
    if (path === "/api/instances/selected/name") return json({ selected: "" });
    if (path === "/api/system/onboarding") {
      return json({ status: "success", message: "ok", onboarding: { show: true, offer: true, airgapped: false, welcome: "Welcome.", firstInstance: "An instance is one ELN.", steps: [] } });
    }
    return route.fallback();
  });
  state.recoverySources = [state.recoverySources[0]];
  await page.goto("/");
  const start = page.getByTestId("recover-site-start");
  await plainExpect(start).toContainText("Moving from another machine, or recovering?");
  await start.getByRole("button", { name: "Recover Instances" }).click();
  const card = dialog(page, "Recover Instances from Backups");
  await card.getByLabel(/Folder \(absolute path/).fill("/srv/old-machine");
  await card.getByRole("button", { name: "Look for Backups" }).click();
  await card.getByRole("button", { name: "Rebuild 1 instance" }).click();
  await plainExpect(card.getByTestId("recover-outcome-main")).toBeVisible();
  await card.getByRole("button", { name: "Close", exact: true }).click();
  await plainExpect(card).toHaveCount(0);
});
