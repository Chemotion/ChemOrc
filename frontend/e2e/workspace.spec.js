import { test, expect, toasts } from "./fixtures.js";
import { apiError } from "./mocks.js";

// The Workspace File Explorer: the tree, the file dialog (view, edit,
// discard, save, download) and the instance folders' upload / download arrows.

const FILES = [
  { path: "chem_orc.log", isDir: false, size: 2048 },
  { path: "instances", isDir: true, size: 0 },
  // the folder's name has a suffix; "instance" is the name the routes take
  { path: "instances/testinst-1a2b", isDir: true, size: 0, instance: "testinst" },
  { path: "instances/testinst-1a2b/config", isDir: true, size: 0, instance: "testinst" },
  { path: "instances/testinst-1a2b/config/spectra.yml", isDir: false, size: 120, instance: "testinst" },
  // a removed instance's kept backups: no instance, no arrows
  { path: "instances/gone-9f8e.removed-261201", isDir: true, size: 0 }
];
const FILE = "/api/workspace/file";

async function openExplorer(app) {
  app.on("GET /api/workspace/files", FILES);
  app.on("GET " + FILE, ({ query }) => ({ path: query.get("path"), content: "line one\nline two\n" }));
  await app.open("Workspace File Explorer");
  await expect(app.page.getByText("chem_orc.log")).toBeVisible();
}

test("folders open and close; only the opened ones show their files", async ({ app }) => {
  const { page } = app;
  await openExplorer(app);
  await expect(page.getByText("spectra.yml")).toHaveCount(0);
  await page.getByText("instances", { exact: true }).click();
  await page.getByText("testinst-1a2b", { exact: true }).click();
  await page.getByText("config", { exact: true }).click();
  await expect(page.getByText("spectra.yml")).toBeVisible();
  await page.getByText("instances", { exact: true }).click();
  await expect(page.getByText("spectra.yml")).toHaveCount(0);
  expect(app.writes()).toEqual([]);
});

test("a file opens read-only; Edit, Discard Changes and Save Changes send what they should", async ({ app }) => {
  const { page } = app;
  app.on("POST " + FILE, { message: "File saved successfully" });
  await openExplorer(app);
  await page.getByText("chem_orc.log").click();
  const text = page.getByPlaceholder("File content...");
  await expect(text).toHaveValue("line one\nline two\n");
  await expect(text).toHaveAttribute("readonly", "");
  expect(app.sent("GET", FILE)[0].query).toBe("?path=chem_orc.log");
  // edit, then discard: the text is back and the dialog stays read-only
  await page.locator("#btn-edit-workspace-file").click();
  await text.fill("changed");
  await page.getByRole("button", { name: "Discard Changes" }).click();
  await expect(text).toHaveValue("line one\nline two\n");
  await expect(text).toHaveAttribute("readonly", "");
  expect(app.writes()).toEqual([]);
  // edit and save
  await page.locator("#btn-edit-workspace-file").click();
  await text.fill("new content\n");
  await page.getByRole("button", { name: "Save Changes" }).click();
  await expect(toasts(page).getByText('File "chem_orc.log" saved successfully!')).toBeVisible();
  const [save] = app.sent("POST", FILE);
  expect(save.query).toBe("?path=chem_orc.log");
  expect(save.body).toEqual({ content: "new content\n" });
  await expect(text).toHaveCount(0);
});

test("a refused save shows the error and the dialog keeps the edit", async ({ app }) => {
  const { page } = app;
  app.on("POST " + FILE, apiError(500, "the file is read-only"));
  await openExplorer(app);
  await page.getByText("chem_orc.log").click();
  await page.locator("#btn-edit-workspace-file").click();
  await page.getByPlaceholder("File content...").fill("x");
  await page.getByRole("button", { name: "Save Changes" }).click();
  await expect(toasts(page).getByText("the file is read-only")).toBeVisible();
  await expect(page.getByPlaceholder("File content...")).toHaveValue("x");
  await expect(page.getByRole("button", { name: "Save Changes" })).toBeEnabled();
});

test("Download File saves the shown text under the file's name; the × closes a viewed file", async ({ app }) => {
  const { page } = app;
  await openExplorer(app);
  await page.getByText("chem_orc.log").click();
  await expect(page.getByPlaceholder("File content...")).toHaveValue("line one\nline two\n");
  const download = page.waitForEvent("download");
  await page.getByRole("button", { name: "Download File" }).click();
  expect((await download).suggestedFilename()).toBe("chem_orc.log");
  await page.getByRole("button", { name: "Close dialog" }).click();
  await expect(page.getByPlaceholder("File content...")).toHaveCount(0);
});

test("a file that cannot be read says so and Edit stays off", async ({ app }) => {
  const { page } = app;
  await openExplorer(app);
  app.on("GET " + FILE, apiError(500, "the file vanished"));
  await page.getByText("chem_orc.log").click();
  await expect(page.getByText("the file vanished")).toBeVisible();
  await expect(page.locator("#btn-edit-workspace-file")).toBeDisabled();
  await expect(page.getByRole("button", { name: "Download File" })).toBeDisabled();
});

test("the upload arrow of an instance's folder sends the chosen file to that folder", async ({ app }) => {
  const { page } = app;
  app.on("POST /api/instances/testinst/copy/in", { message: "File uploaded successfully." });
  await openExplorer(app);
  await page.getByText("instances", { exact: true }).click();
  await page.getByText("testinst-1a2b", { exact: true }).click();
  await page.getByText("config", { exact: true }).click();
  const chooser = page.waitForEvent("filechooser");
  await page.locator(".explorer-item, .explorer-row, div", { has: page.getByText("config", { exact: true }) }).getByRole("button", { name: "Upload file to this folder" }).last().click();
  await (await chooser).setFiles({ name: "extra.yml", mimeType: "text/plain", buffer: Buffer.from("a: 1\n") });
  await expect(toasts(page).getByText("File uploaded successfully.")).toBeVisible();
  const [call] = app.sent("POST", "/api/instances/testinst/copy/in");
  expect(String(call.body)).toContain('name="destPath"');
  expect(String(call.body)).toContain("config");
  expect(String(call.body)).toContain("extra.yml");
});

test("a folder that belongs to no instance has no upload or download arrows", async ({ app }) => {
  const { page } = app;
  await openExplorer(app);
  await page.getByText("instances", { exact: true }).click();
  await expect(page.getByText("gone-9f8e.removed-261201", { exact: true })).toBeVisible();
  // the one instance folder has an arrow, the removed one's folder has none
  await expect(page.getByRole("button", { name: "Upload file to this folder" })).toHaveCount(1);
});

test("a refused upload shows the error", async ({ app }) => {
  const { page } = app;
  app.on("POST /api/instances/testinst/copy/in", apiError(500, "no space left on device"));
  await openExplorer(app);
  await page.getByText("instances", { exact: true }).click();
  await page.getByText("testinst-1a2b", { exact: true }).click();
  const chooser = page.waitForEvent("filechooser");
  await page.getByRole("button", { name: "Upload file to this folder" }).first().click();
  await (await chooser).setFiles({ name: "x.txt", mimeType: "text/plain", buffer: Buffer.from("x") });
  await expect(toasts(page).getByText("no space left on device")).toBeVisible();
});

test("the download arrow of an instance's file opens the copy-out URL", async ({ app }) => {
  const { page } = app;
  const hits = [];
  await page.context().route("**/api/instances/testinst/copy/out*", (route) => {
    hits.push(new URL(route.request().url()).search);
    return route.fulfill({ status: 200, contentType: "text/html", body: "x" });
  });
  await openExplorer(app);
  for (const name of ["instances", "testinst-1a2b", "config"]) await page.getByText(name, { exact: true }).click();
  const popup = page.waitForEvent("popup");
  await page.getByRole("button", { name: "Download file" }).click();
  await (await popup).waitForLoadState();
  expect(hits).toEqual(["?srcPath=config%2Fspectra.yml"]);
});

test("a file list that cannot be read says so and Try again reads it", async ({ app }) => {
  const { page } = app;
  let fail = true;
  app.on("GET /api/workspace/files", () => (fail ? apiError(500, "the work folder is unreadable") : FILES));
  await app.open("Workspace File Explorer");
  await expect(page.getByText("The files could not be listed.").or(page.getByText("the work folder is unreadable")).first()).toBeVisible();
  fail = false;
  await page.getByRole("button", { name: "Try again" }).click();
  await expect(page.getByText("chem_orc.log")).toBeVisible();
});
