import { test, expect } from "./fixtures.js";

// The guided Shibboleth setup on the Plugins page, at the three points of its
// life: nothing set up, waiting for the IdP's people, all done.

async function openGuide(app) {
  await app.open("Plugins");
  await app.page.getByRole("button", { name: "Set up Shibboleth sign-in" }).click();
  await expect(app.page.getByRole("heading", { name: "Set up Shibboleth sign-in" })).toBeVisible();
}

test.describe("nothing set up", () => {
  test("the button is in the Sign-in section, with the OpenID Connect one", async ({ app }) => {
    await app.open("Plugins");
    const section = app.page.getByTestId("sign-in");
    await expect(section.getByRole("button", { name: "Set up Shibboleth sign-in" })).toBeVisible();
    await expect(section.getByRole("button", { name: "Set up OpenID Connect sign-in" })).toBeVisible();
  });

  test("numbers the steps from the list: apache, proxy, IdP, then the instance", async ({ app }) => {
    await openGuide(app);
    await expect(app.page.locator("details.step .number")).toHaveText(["1", "2", "3", "4", "5", "6"]);
  });

  test("opens the IdP step, checks the metadata before it can be used", async ({ app }) => {
    const { page } = app;
    await openGuide(app);
    const idp = page.locator("details.step", { hasText: "Name your IdP" });
    await expect(idp).toHaveAttribute("open", "");
    await expect(idp.getByText("To do")).toBeVisible();
    await expect(page.getByRole("button", { name: "Use this IdP" })).toHaveCount(0);
    await idp.getByLabel("Address of the metadata").fill("https://idp.example.org/md");
    await idp.getByRole("button", { name: "Check" }).click();
    await expect(idp.getByText("Example University")).toBeVisible();
    await expect(idp.getByText("It is valid until 2027-01-01 only.")).toBeVisible();
    await idp.getByLabel("Contact address on the error pages").fill("help@example.org");
    await idp.getByRole("button", { name: "Use this IdP" }).click();
    await expect.poll(() => app.sent("POST", "/api/system/sign-in/shibboleth/idp").length).toBe(1);
    expect(app.sent("POST", "/api/system/sign-in/shibboleth/idp")[0].body).toEqual({ source: "https://idp.example.org/md", contact: "help@example.org", keyBits: 3072 });
    await expect(idp.locator(".state-done")).toBeVisible();
    await expect(page.locator("details.step", { hasText: "Register the instance with the IdP" })).toHaveAttribute("open", "");
  });

  test("a federation's file is refused with the reason, and cannot be used", async ({ app }) => {
    const { page } = app;
    await openGuide(app);
    await page.getByLabel("A file").check();
    await page.getByLabel("File with the metadata").setInputFiles({ name: "federation.xml", mimeType: "text/xml", buffer: Buffer.from("<federation/>") });
    await page.getByRole("button", { name: "Check" }).click();
    await expect(page.getByRole("alert").filter({ hasText: "as a federation's file does" })).toBeVisible();
    await expect(page.getByRole("button", { name: "Use this IdP" })).toHaveCount(0);
  });
});

test.describe("waiting for the IdP", () => {
  test.beforeEach(({ app }) => {
    app.state.shibboleth = "waiting";
  });

  test("shows what to send, and notes the answer", async ({ app }) => {
    const { page } = app;
    await openGuide(app);
    const register = page.locator("details.step", { hasText: "Register the instance with the IdP" });
    await expect(register).toHaveAttribute("open", "");
    await expect(register.locator(".state-waiting")).toBeVisible();
    await expect(register.getByText("https://eln.example.org/shibboleth", { exact: true })).toBeVisible();
    await expect(register.getByRole("link", { name: "Download the metadata file" })).toHaveAttribute("href", "/api/instances/testinst/sign-in/shibboleth/metadata");
    await expect(register.getByRole("link", { name: "Open in e-mail program" })).toHaveAttribute("href", /^mailto:\?subject=Registration%20of%20a%20SAML%202/);
    await expect(register.getByRole("button", { name: "I have sent it" })).toHaveCount(0);
    await register.getByRole("button", { name: "They confirmed it" }).click();
    await expect.poll(() => app.sent("POST", "/api/instances/testinst/sign-in/shibboleth/registration").length).toBe(1);
    expect(app.sent("POST", "/api/instances/testinst/sign-in/shibboleth/registration")[0].body).toEqual({ state: "confirmed" });
    await expect(register.locator(".state-done")).toBeVisible();
  });

  test("the advanced applicationId is saved", async ({ app }) => {
    const { page } = app;
    await openGuide(app);
    const register = page.locator("details.step", { hasText: "Register the instance with the IdP" });
    await register.getByText("Advanced").click();
    await expect(register.getByText("only a name inside the proxy")).toBeVisible();
    await register.getByLabel("applicationId").fill("chem-eln");
    await register.getByRole("button", { name: "Save the applicationId" }).click();
    await expect.poll(() => app.sent("POST", "/api/instances/testinst/sign-in/shibboleth/app-id").length).toBe(1);
    expect(app.sent("POST", "/api/instances/testinst/sign-in/shibboleth/app-id")[0].body).toEqual({ appId: "chem-eln" });
  });

  test("the sign-in says what it changes, then asks for the restart", async ({ app }) => {
    const { page } = app;
    await openGuide(app);
    const step = page.locator("details.step", { hasText: "Switch the sign-in on in the ELN" });
    await step.locator("summary").first().click();
    await expect(step.getByText("openid_connect, stay as they are")).toBeVisible();
    await step.getByLabel("Show a Shibboleth button on the start page").check();
    await expect(step.getByText('Show the button "Login with Example University" on the start page.')).toBeVisible();
    const seen = app.answer(false);
    await step.getByRole("button", { name: "Save" }).click();
    await expect.poll(() => app.sent("POST", "/api/instances/testinst/sign-in/shibboleth").length).toBe(1);
    expect(app.sent("POST", "/api/instances/testinst/sign-in/shibboleth")[0].body).toMatchObject({ enable: true, label: "Example University", uid: "eppn" });
    await expect.poll(() => seen.length).toBe(1);
    expect(app.sent("POST", "/api/instances/testinst/restart")).toHaveLength(0);
  });
});

test.describe("all done", () => {
  test.beforeEach(({ app }) => {
    app.state.shibboleth = "done";
  });

  test("every step is done, the checks run, and the accounts are counted", async ({ app }) => {
    const { page } = app;
    await openGuide(app);
    await expect(page.locator("details.step").locator(".state-done")).toHaveCount(6);
    const test_ = page.locator("details.step", { hasText: "Try it" });
    await test_.locator("summary").first().click();
    await test_.getByRole("button", { name: "Run the checks" }).click();
    const results = test_.getByRole("list", { name: "Results of the checks" });
    await expect(results.locator(".state-done")).toBeVisible();
    await expect(results.locator(".state-problem")).toBeVisible();
    await expect(test_.getByText("private (incognito) window")).toBeVisible();
    await expect(test_.getByText("4", { exact: true })).toBeVisible();
    await expect(page.getByRole("status").filter({ hasText: "1 of 2 checks failed." })).toBeVisible();
  });

  test("closing and opening it again shows the same state", async ({ app }) => {
    const { page } = app;
    await openGuide(app);
    await page.getByRole("button", { name: "Close" }).click();
    await expect(page.getByRole("heading", { name: "Set up Shibboleth sign-in" })).toHaveCount(0);
    await page.getByRole("button", { name: "Set up Shibboleth sign-in" }).click();
    await expect(page.locator("details.step").locator(".state-done")).toHaveCount(6);
  });
});

test.describe("an Apache of the institution", () => {
  test("is chosen with the warning for another machine, then the files are put in place", async ({ app }) => {
    const { page } = app;
    await openGuide(app);
    const apache = page.locator("details.step", { hasText: "Choose the Apache the browsers reach" });
    await apache.locator("summary").first().click();
    await apache.getByLabel(/Your institution's Apache, without Shibboleth/).check();
    await expect(apache.getByText(/Only that Apache may reach the port/)).toHaveCount(0);
    await apache.getByLabel("It runs on another machine, or in a container").check();
    await expect(apache.getByText("Only that Apache may reach the port of the ELN. Limit it in your firewall: whoever else reaches the port can sign in as any user.")).toBeVisible();
    await apache.getByRole("button", { name: "Use this Apache" }).click();
    await expect.poll(() => app.sent("POST", "/api/system/sign-in/shibboleth/apache").length).toBe(1);
    expect(app.sent("POST", "/api/system/sign-in/shibboleth/apache")[0].body).toEqual({ apache: "own", elsewhere: true });
    await expect(apache.getByText("The port of testinst opens differently after a restart.")).toBeVisible();
    await expect(page.locator("details.step .number")).toHaveText(["1", "2", "3", "4", "5", "6"]);
    const install = page.locator("details.step", { hasText: "Put the files into your Apache" });
    await install.locator("summary").first().click();
    await expect(install.getByText("chemOrc changes nothing in your Apache. Put the files in place with these commands.")).toBeVisible();
    await expect(install.getByText("sudo apt install apache2 libapache2-mod-shib")).toBeVisible();
    await install.getByLabel("Red Hat, Rocky, Alma, Fedora").check();
    await expect(install.getByText("For Red Hat the include folder is /etc/httpd/chemorc, not /etc/apache2/chemorc.")).toBeVisible();
    const file = install.locator("details", { hasText: "shibboleth2.xml" });
    await file.locator("summary").click();
    await expect(file.getByText("<SPConfig/>")).toBeVisible();
    const download = page.waitForEvent("download");
    await file.getByRole("button", { name: "Download shibboleth2.xml" }).click();
    expect((await download).suggestedFilename()).toBe("shibboleth2.xml");
    const before = app.writes().length;
    await install.getByRole("button", { name: "Check again" }).click();
    expect(app.writes().length).toBe(before);
  });

  test("an Apache with Shibboleth already has two steps and free attribute names", async ({ app }) => {
    app.state.shibboleth = "waiting";
    app.state.shibbolethApache = "own-shibboleth";
    const { page } = app;
    await openGuide(app);
    await expect(page.locator("details.step .number")).toHaveText(["1", "2", "3", "4", "5"]);
    const step = page.locator("details.step", { hasText: "Switch the sign-in on in the ELN" });
    await step.locator("summary").first().click();
    await step.getByText("Advanced: which attributes the ELN uses").click();
    await expect(step.getByLabel("ID of the user")).toHaveJSProperty("tagName", "INPUT");
  });
});

test.describe("taking Shibboleth off", () => {
  test("asks first, then names the ELN that still shows the button", async ({ app }) => {
    app.state.shibboleth = "waiting";
    const { page } = app;
    await openGuide(app);
    await page.locator("details.step", { hasText: "Name your IdP" }).locator("summary").first().click();
    app.answer(true);
    await page.getByRole("button", { name: "Take Shibboleth off" }).click();
    await expect.poll(() => app.sent("POST", "/api/system/sign-in/shibboleth/off").length).toBe(1);
    await expect(page.getByText("The ELN of testinst still shows the button, which leads nowhere now. Switch it off in its step.")).toBeVisible();
  });
});

test.describe("controls of the steps", () => {
  const stepOf = (page, title) => page.locator("details.step", { hasText: title });

  test("Start the proxy starts it and the button goes", async ({ app }) => {
    const { page } = app;
    app.state.shibboleth = "waiting";
    app.state.shibbolethProxyTodo = true;
    await openGuide(app);
    const step = stepOf(page, "Prepare the reverse proxy");
    if ((await step.getAttribute("open")) === null) await step.locator("summary").first().click();
    await step.getByRole("button", { name: "Start the proxy" }).click();
    await expect.poll(() => app.sent("POST", "/api/system/proxy/start").length).toBe(1);
    await expect(step.getByRole("button", { name: "Start the proxy" })).toHaveCount(0);
  });

  test("the registration: the text is copied, it is noted as sent, then forgotten with Start over", async ({ app }) => {
    const { page } = app;
    const copied = await app.trackClipboard();
    app.state.shibboleth = "waiting";
    app.state.shibbolethReg = null;
    await openGuide(app);
    const register = stepOf(page, "Register the instance with the IdP");
    const text = await register.getByLabel("Text of the e-mail").inputValue();
    expect(text).toContain("Please register it as a SAML 2 service provider");
    await register.getByRole("button", { name: "Copy text" }).click();
    await expect.poll(copied).toEqual([text]);
    await expect(page.getByText("Copied the e-mail text.")).toHaveCount(1);

    await register.getByRole("button", { name: "I have sent it" }).click();
    await expect.poll(() => app.sent("POST", "/api/instances/testinst/sign-in/shibboleth/registration").length).toBe(1);
    expect(app.sent("POST", "/api/instances/testinst/sign-in/shibboleth/registration")[0].body).toEqual({ state: "sent" });
    await expect(register.getByRole("button", { name: "I have sent it" })).toHaveCount(0);

    app.answer(true);
    await register.getByRole("button", { name: "Start over" }).click();
    await expect.poll(() => app.sent("POST", "/api/instances/testinst/sign-in/shibboleth/registration").length).toBe(2);
    expect(app.sent("POST", "/api/instances/testinst/sign-in/shibboleth/registration")[1].body).toEqual({ state: "" });
    await expect(register.getByRole("button", { name: "I have sent it" })).toBeVisible();
  });

  test("Change the IdP opens the form again, and both Cancel buttons leave it", async ({ app }) => {
    const { page } = app;
    app.state.shibboleth = "waiting";
    await openGuide(app);
    const idp = stepOf(page, "Name your IdP");
    await idp.locator("summary").first().click();
    await expect(idp.getByText("Example University")).toHaveCount(0);
    await idp.getByRole("button", { name: "Change the IdP" }).click();
    // the address is the way in, the file the other, and back
    await expect(idp.getByLabel("Address of the metadata")).toHaveValue("https://idp.example.org/md");
    await idp.getByLabel("A file").check();
    await expect(idp.getByLabel("Address of the metadata")).toHaveCount(0);
    await idp.getByLabel("An address (https)").check();
    await expect(idp.getByLabel("Address of the metadata")).toBeVisible();
    // before a check: Cancel
    await idp.getByRole("button", { name: "Cancel" }).click();
    await expect(idp.getByRole("button", { name: "Change the IdP" })).toBeVisible();
    // after a check: the other Cancel
    await idp.getByRole("button", { name: "Change the IdP" }).click();
    await idp.getByRole("button", { name: "Check" }).click();
    await expect(idp.getByRole("button", { name: "Use this IdP" })).toBeVisible();
    await idp.getByRole("button", { name: "Cancel" }).click();
    await expect(idp.getByRole("button", { name: "Change the IdP" })).toBeVisible();
    expect(app.sent("POST", "/api/system/sign-in/shibboleth/idp")).toHaveLength(0);
  });

  test("an attribute is chosen, saved with the sign-in, and Undo my changes takes it back; Restart restarts", async ({ app }) => {
    const { page } = app;
    app.state.shibboleth = "waiting";
    app.state.shibbolethSignInWaiting = true;
    await openGuide(app);
    const step = stepOf(page, "Switch the sign-in on in the ELN");
    await step.locator("summary").first().click();
    await step.getByText("Advanced: which attributes the ELN uses").click();
    await step.getByLabel("E-mail address").selectOption("displayName");
    await expect(step.getByText("Saving will change")).toBeVisible();
    await step.getByRole("button", { name: "Undo my changes" }).click();
    await expect(step.getByLabel("E-mail address")).toHaveValue("mail");
    await expect(step.getByText("Nothing to change.")).toBeVisible();

    await step.getByLabel("E-mail address").selectOption("displayName");
    const declined = app.answer(false);
    await step.getByRole("button", { name: "Save" }).click();
    await expect.poll(() => app.sent("POST", "/api/instances/testinst/sign-in/shibboleth").length).toBe(1);
    expect(app.sent("POST", "/api/instances/testinst/sign-in/shibboleth")[0].body).toMatchObject({ email: "displayName" });
    // the restart question the save asks is answered and gone before the next one is asked
    await expect.poll(() => declined.length).toBe(1);

    const seen = app.answer(true);
    await step.getByRole("button", { name: "Restart testinst" }).click();
    await expect.poll(() => app.sent("POST", "/api/instances/testinst/restart").length).toBe(1);
    expect(seen[0]).toContain("Restart testinst now?");
  });

  test("an Apache of the institution: the virtual host is shown and copied, and the restart notice restarts", async ({ app }) => {
    const { page } = app;
    const copied = await app.trackClipboard();
    app.state.shibboleth = "waiting";
    await openGuide(app);
    const apache = stepOf(page, "Choose the Apache the browsers reach");
    await apache.locator("summary").first().click();
    await apache.getByLabel(/Your institution's Apache, without Shibboleth/).check();
    await apache.getByRole("button", { name: "Use this Apache" }).click();
    const seen = app.answer(true);
    await apache.getByRole("button", { name: "Restart testinst" }).click();
    await expect.poll(() => app.sent("POST", "/api/instances/testinst/restart").length).toBe(1);
    expect(seen[0]).toContain("Restart testinst?");

    const install = stepOf(page, "Put the files into your Apache");
    if ((await install.getAttribute("open")) === null) await install.locator("summary").first().click();
    await install.getByText("A whole virtual host, for an Apache without one").click();
    await expect(install.getByLabel("The virtual host of eln.example.org", { exact: true })).toContainText("<VirtualHost *:443>");
    await install.getByRole("button", { name: "Copy the virtual host of eln.example.org" }).click();
    await expect.poll(copied).toEqual(["<VirtualHost *:443>\n</VirtualHost>"]);
  });
});
