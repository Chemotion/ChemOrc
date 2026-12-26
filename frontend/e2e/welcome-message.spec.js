// The editor of the ELN's welcome message: the text beside its preview, saved
// without a restart; what was typed isn't lost to Escape.
import { test, expect, dialog } from "./fixtures.js";

test("the welcome message is written with a preview and saved", async ({ app }) => {
  const { page } = app;
  const file = "/api/instances/testinst/configs/file";
  app.on(`GET ${file}`, { filename: "welcome-message.md", content: "# Hello", source: "pulled-in copy" });
  app.on(`POST ${file}`, { message: "ok", changed: true, wasRunning: true, live: true });
  await app.open();
  await page.getByRole("button", { name: "Edit the welcome message" }).click();
  const editor = dialog(page, "Welcome Message of testinst");
  await expect(editor.getByText("New users also get it by e-mail.")).toBeVisible();
  await expect(editor.getByRole("heading", { name: "Hello" })).toBeVisible();

  const text = "# Welcome\n\nWrite to [us](mailto:eln@example.org):\n\n- **Accounts**\n- *Questions*\n";
  await editor.getByLabel("Text (Markdown)").fill(text);
  await expect(editor.getByRole("link", { name: "us" })).toBeVisible();
  if (process.env.SHOT) await page.screenshot({ path: process.env.SHOT });
  await page.keyboard.press("Escape");
  await expect(editor.getByLabel("Text (Markdown)")).toHaveValue(text);

  // a failure may come after the file was written: what the instance has is read again
  app.on(`POST ${file}`, { __answer: true, status: 500, json: { error: "saved, but not in the running ELN" } });
  const reads = app.sent("GET", "/api/instances/testinst/configs").length;
  await editor.getByRole("button", { name: "Save" }).click();
  await expect(editor.getByRole("alert")).toContainText("saved, but not in the running ELN");
  await expect.poll(() => app.sent("GET", "/api/instances/testinst/configs").length).toBeGreaterThan(reads);
  await expect(editor.getByLabel("Text (Markdown)")).toHaveValue(text);

  app.on(`POST ${file}`, { message: "ok", changed: true, wasRunning: true, live: true });
  await editor.getByRole("button", { name: "Save" }).click();
  await expect(editor).toBeHidden();
  await expect(page.getByText("The welcome message is saved.")).toBeVisible();
  expect(app.sent("POST", file)[1].body).toEqual({ content: text });
  await expect(page.getByText("restart it now", { exact: false })).toHaveCount(0);
});
