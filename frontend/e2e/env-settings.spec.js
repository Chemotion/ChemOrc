// The form of the ELN's .env settings in the configuration editor: groups,
// one Save for the changed values, the restart offer, and the test e-mail.
import { test, expect, dialog } from "./fixtures.js";
import { apiError } from "./mocks.js";

async function openEditor(app) {
  const { page } = app;
  await app.open();
  await page.locator(".svc-row", { has: page.getByText(".env", { exact: true }) }).getByRole("button", { name: "Edit" }).click();
  const editor = dialog(page, "Edit Configuration: .env");
  await expect(editor.getByText("Accounts and sign-up")).toBeVisible();
  return editor;
}

// the form's own Save (the list of other variables has Save buttons too)
const form = (editor) => editor.getByRole("form", { name: "Settings of the ELN" });

// the E-mail group is closed until it is opened
async function openMail(editor) {
  await editor.getByText("E-mail", { exact: true }).click();
}

test.describe("settings of the ELN's .env", () => {
  test("shows the form above the other variables", async ({ app }) => {
    const editor = await openEditor(app);
    await expect(editor.getByLabel("Mail server")).toBeHidden();
    await openMail(editor);
    await expect(editor.getByLabel("Mail server")).toHaveValue("smtp.example.org");
    await expect(editor.getByLabel("Password", { exact: true })).toHaveAttribute("placeholder", "Saved; leave empty to keep it");
    await expect(editor.getByRole("heading", { name: "Other variables" })).toBeVisible();
    await expect(editor.getByLabel("MY_OWN")).toHaveValue("x");
    await expect(editor.locator(".structured-config-row", { has: app.page.getByLabel("SMTP_ADDRESS", { exact: true }) })).toHaveCount(0);
    await expect(form(editor).getByRole("button", { name: "Save", exact: true })).toBeDisabled();
  });

  test("saves only the changed values", async ({ app }) => {
    const editor = await openEditor(app);
    await openMail(editor);
    await editor.getByLabel("Port").fill("587");
    await editor.getByLabel("People can create an account themselves").locator("xpath=..").locator(".slider").click();
    await form(editor).getByRole("button", { name: "Save", exact: true }).click();
    await expect(editor.getByText("Saved.")).toBeVisible();
    expect(app.sent("POST", "/api/instances/testinst/env-settings")[0].body).toEqual({
      values: { SMTP_PORT: "587", DEVISE_DISABLED_SIGN_UP: "true" }
    });
  });

  test("shows the server's refusal at the form and keeps what was typed", async ({ app }) => {
    app.on("POST /api/instances/testinst/env-settings", apiError(400, "Port (SMTP_PORT) can't be 465"));
    const editor = await openEditor(app);
    await openMail(editor);
    await editor.getByLabel("Port").fill("465");
    await form(editor).getByRole("button", { name: "Save", exact: true }).click();
    await expect(editor.getByText("Port (SMTP_PORT) can't be 465")).toBeVisible();
    await expect(editor.getByLabel("Port")).toHaveValue("465");
  });

  test("offers the restart after a change in a running ELN", async ({ app }) => {
    app.on("POST /api/instances/testinst/env-settings", { changed: true, wasRunning: true, settings: { groups: [], managed: [], warnings: [] } });
    const editor = await openEditor(app);
    await openMail(editor);
    await editor.getByLabel("Port").fill("587");
    await form(editor).getByRole("button", { name: "Save", exact: true }).click();
    await expect(dialog(app.page, "Restart Instance to Apply Changes")).toBeVisible();
  });

  test("sends a test e-mail with the values not saved yet", async ({ app }) => {
    const editor = await openEditor(app);
    await openMail(editor);
    await editor.getByLabel("Port").fill("587");
    await editor.getByLabel("Send it to").fill("me@example.org");
    await editor.getByRole("button", { name: "Send", exact: true }).click();
    await expect(editor.getByRole("status").filter({ hasText: "accepted the e-mail to me@example.org" })).toBeVisible();
    expect(app.sent("POST", "/api/instances/testinst/env-settings/test-mail")[0].body).toEqual({ to: "me@example.org", values: { SMTP_PORT: "587" } });
    expect(app.sent("POST", "/api/instances/testinst/env-settings")).toHaveLength(0);
  });

  test("the test e-mail waits while the instance is off", async ({ app }) => {
    app.state.instanceStatus = "Exited";
    const editor = await openEditor(app);
    await openMail(editor);
    await editor.getByLabel("Send it to").fill("me@example.org");
    await expect(editor.getByRole("button", { name: "Send", exact: true })).toBeDisabled();
    await expect(editor.getByText(/The instance is off/)).toBeVisible();
  });
});
