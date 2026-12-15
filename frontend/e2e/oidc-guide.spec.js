import { test, expect } from "./fixtures.js";

// The guided OpenID Connect sign-in on the Plugins page, at the three points
// of its life: nothing saved, saved but not restarted, all done.

async function openGuide(app) {
  await app.open("Plugins");
  await expect(app.page.getByRole("heading", { name: "Sign-in", exact: true })).toBeVisible();
  await app.page.getByRole("button", { name: "Set up OpenID Connect sign-in" }).click();
  await expect(app.page.getByRole("heading", { name: "Set up OpenID Connect sign-in" })).toBeVisible();
}

test.describe("nothing saved", () => {
  test("shows what to ask the provider for, and saves the sign-in with the secret in the body", async ({ app }) => {
    const { page } = app;
    await openGuide(app);
    const register = page.locator("details.step", { hasText: "Register the ELN with the provider" });
    await expect(register).toHaveAttribute("open", "");
    await expect(register.getByText("https://eln.example.org/users/auth/openid_connect/callback", { exact: true })).toBeVisible();
    await expect(register.getByRole("link", { name: "Open in e-mail program" })).toHaveAttribute("href", /^mailto:\?subject=Registration%20of%20an%20OpenID%20Connect/);

    const step = page.locator("details.step", { hasText: "Switch the sign-in on in the ELN" });
    await step.locator("summary").first().click();
    await expect(step.getByRole("button", { name: "Save" })).toBeDisabled();
    await step.getByLabel("Issuer").fill("https://login.example.org/realms/main");
    await step.getByLabel("Client ID").fill("eln");
    const secret = step.getByLabel("Client secret");
    await expect(secret).toHaveAttribute("type", "password");
    await secret.fill("s3cret-value");
    await step.getByLabel("Name on the button").fill("Example Login");
    await expect(step.getByText("Login with Example Login", { exact: true })).toBeVisible();
    const seen = app.answer(false);
    await step.getByRole("button", { name: "Save" }).click();
    await expect.poll(() => app.sent("POST", "/api/instances/testinst/sign-in/oidc").length).toBe(1);
    expect(app.sent("POST", "/api/instances/testinst/sign-in/oidc")[0].body).toEqual({
      label: "Example Login",
      issuer: "https://login.example.org/realms/main",
      clientId: "eln",
      secret: "s3cret-value"
    });
    // the restart is asked for, not done
    await expect.poll(() => seen.length).toBe(1);
    expect(app.sent("POST", "/api/instances/testinst/restart")).toHaveLength(0);
    await expect(secret).toHaveValue("");
    await expect(step.locator(".state-waiting")).toBeVisible();
    await expect(step.getByText("A secret is stored; leave empty to keep it.")).toBeVisible();
  });

  test("Copy text puts the message for the provider's people on the clipboard", async ({ app }) => {
    const { page } = app;
    const copied = await app.trackClipboard();
    await openGuide(app);
    const register = page.locator("details.step", { hasText: "Register the ELN with the provider" });
    const text = await register.getByLabel("Text of the message").inputValue();
    expect(text).toContain("we run a Chemotion ELN at https://eln.example.org");
    await register.getByRole("button", { name: "Copy text" }).click();
    await expect.poll(copied).toEqual([text]);
    await expect(page.getByText("Copied the message.")).toHaveCount(1);
  });

  test("Undo my changes puts the typed values back", async ({ app }) => {
    const { page } = app;
    await openGuide(app);
    const step = page.locator("details.step", { hasText: "Switch the sign-in on in the ELN" });
    await step.locator("summary").first().click();
    await step.getByLabel("Issuer").fill("https://login.example.org");
    await step.getByLabel("Client ID").fill("eln");
    await expect(step.getByText("Saving will change")).toBeVisible();
    await step.getByRole("button", { name: "Undo my changes" }).click();
    await expect(step.getByLabel("Issuer")).toHaveValue("");
    await expect(step.getByLabel("Client ID")).toHaveValue("");
    await expect(step.getByText(/Use the provider at/)).toHaveCount(0);
  });

  test("says why an http issuer is refused and keeps what was typed", async ({ app }) => {
    const { page } = app;
    await openGuide(app);
    const step = page.locator("details.step", { hasText: "Switch the sign-in on in the ELN" });
    await step.locator("summary").first().click();
    await step.getByLabel("Issuer").fill("http://login.example.org");
    await step.getByLabel("Client ID").fill("eln");
    await step.getByLabel("Client secret").fill("s3cret-value");
    await step.getByRole("button", { name: "Save" }).click();
    await expect(step.getByRole("alert").filter({ hasText: "has to be an https address" })).toBeVisible();
    await expect(step.getByLabel("Client secret")).toHaveValue("s3cret-value");
  });
});

test.describe("saved, not restarted", () => {
  test.beforeEach(({ app }) => {
    app.state.oidc = "waiting";
  });

  test("waits for the restart, and the secret is not asked for again", async ({ app }) => {
    const { page } = app;
    await openGuide(app);
    const step = page.locator("details.step", { hasText: "Switch the sign-in on in the ELN" });
    await expect(step).toHaveAttribute("open", "");
    await expect(step.locator(".state-waiting")).toBeVisible();
    await expect(step.getByLabel("Client secret")).toHaveValue("");
    await expect(step.getByRole("button", { name: "Restart testinst" })).toBeVisible();
    await expect(step.getByText("Nothing to change.")).toBeVisible();
  });

  test("Restart asks, then restarts the instance", async ({ app }) => {
    const { page } = app;
    await openGuide(app);
    const step = page.locator("details.step", { hasText: "Switch the sign-in on in the ELN" });
    const seen = app.answer(true);
    await step.getByRole("button", { name: "Restart testinst" }).click();
    await expect.poll(() => app.sent("POST", "/api/instances/testinst/restart").length).toBe(1);
    expect(seen[0]).toContain("Restart testinst now?");
  });
});

test.describe("all done", () => {
  test.beforeEach(({ app }) => {
    app.state.oidc = "done";
  });

  test("every step is done, the checks run, and the accounts are counted", async ({ app }) => {
    const { page } = app;
    await openGuide(app);
    await expect(page.locator("details.step").locator(".state-done")).toHaveCount(4);
    const test_ = page.locator("details.step", { hasText: "Try it" });
    await test_.locator("summary").first().click();
    await test_.getByRole("button", { name: "Run the checks" }).click();
    const results = test_.getByRole("list", { name: "Results of the checks" });
    await expect(results.locator(".state-done")).toBeVisible();
    await expect(results.locator(".state-problem")).toBeVisible();
    await expect(page.getByRole("status").filter({ hasText: "1 of 2 checks failed." })).toBeVisible();
    await expect(test_.getByText("2", { exact: true })).toBeVisible();
  });

  test("switching it off asks first", async ({ app }) => {
    const { page } = app;
    await openGuide(app);
    const step = page.locator("details.step", { hasText: "Switch the sign-in on in the ELN" });
    await step.locator("summary").first().click();
    const seen = app.answer(true);
    await step.getByRole("button", { name: "Switch the sign-in off" }).click();
    await expect.poll(() => app.sent("POST", "/api/instances/testinst/sign-in/oidc/disable").length).toBe(1);
    expect(seen.length).toBeGreaterThanOrEqual(1);
  });

  test("closing and opening it again shows the same state", async ({ app }) => {
    const { page } = app;
    await openGuide(app);
    await page.getByRole("button", { name: "Close" }).click();
    await expect(page.getByRole("heading", { name: "Set up OpenID Connect sign-in" })).toHaveCount(0);
    await page.getByRole("button", { name: "Set up OpenID Connect sign-in" }).click();
    await expect(page.locator("details.step").locator(".state-done")).toHaveCount(4);
  });
});
