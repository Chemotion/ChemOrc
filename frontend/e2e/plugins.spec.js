import { test, expect, toasts } from "./fixtures.js";
import { apiError } from "./mocks.js";

// The Plugins page: the reverse proxy form and the three web tools (Dozzle,
// Network Dashboard, System Dashboard), each with its port, settings, save,
// start and stop.

async function openPlugins(app) {
  await app.open("Plugins");
  await expect(app.page.getByText("Reverse Proxy Settings")).toBeVisible();
}

test.describe("reverse proxy", () => {
  test("Enter in the Let's Encrypt e-mail saves the configuration", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/system/proxy/configure", { status: "success", restarted: false, proxiedInstances: [], warnings: [] });
    await openPlugins(app);
    await page.locator("#proxy-type").selectOption("traefik");
    await page.locator("#proxy-http").fill("8080");
    await page.locator("#proxy-https").fill("8443");
    await page.locator("#proxy-ssl-type").selectOption("letsencrypt");
    await page.locator("#proxy-ssl-email").fill("admin@example.org");
    await page.locator("#proxy-ssl-email").press("Enter");
    await expect(toasts(page).getByText("Proxy configuration saved successfully")).toBeVisible();
    expect(app.sent("POST", "/api/system/proxy/configure")).toHaveLength(1);
  });

  test("Save Configuration sends the whole form; warnings and proxied instances are shown", async ({ app }) => {
    const { page } = app;
    app.on("POST /api/system/proxy/configure", { status: "success", restarted: false, proxiedInstances: ["testinst"], warnings: ["Port 80 is used by another program"] });
    await openPlugins(app);
    await page.locator("#proxy-type").selectOption("traefik");
    await page.locator("#proxy-http").fill("8080");
    await page.locator("#proxy-https").fill("8443");
    await page.locator("#proxy-ssl-type").selectOption("letsencrypt");
    await page.locator("#proxy-ssl-email").fill("admin@example.org");
    await page.getByRole("button", { name: "Save Configuration" }).first().click();
    await expect(toasts(page).getByText("Proxy configuration saved successfully")).toBeVisible();
    expect(app.sent("POST", "/api/system/proxy/configure")[0].body).toEqual({
      proxyType: "traefik",
      httpPort: 8080,
      httpsPort: 8443,
      dashboardPort: 0,
      ssl: true,
      sslType: "letsencrypt",
      sslEmail: "admin@example.org"
    });
    await expect(page.getByText("The public address (PUBLIC_URL) of testinst now is the proxy's;")).toBeVisible();
    await expect(page.getByText("Port 80 is used by another program.")).toBeVisible();
  });

  test("Traefik's dashboard port is asked for with Traefik only, and sent", async ({ app }) => {
    const { page } = app;
    app.on("GET /api/system/proxy/status", { status: "Not Configured", sslEmail: "", airgapped: false, type: "", dashboardDefaultPort: 24370 });
    app.on("POST /api/system/proxy/configure", { status: "success", restarted: false });
    await openPlugins(app);
    await page.locator("#proxy-type").selectOption("nginx");
    await expect(page.locator("#proxy-dashboard")).toHaveCount(0);
    await page.locator("#proxy-type").selectOption("traefik");
    await expect(page.locator("#proxy-dashboard")).toHaveAttribute("placeholder", "default 24370");
    await page.locator("#proxy-dashboard").fill("24380");
    await page.getByRole("button", { name: "Save Configuration" }).first().click();
    await expect(toasts(page).getByText("Proxy configuration saved successfully")).toBeVisible();
    expect(app.sent("POST", "/api/system/proxy/configure")[0].body).toMatchObject({ proxyType: "traefik", dashboardPort: 24380 });
  });

  test("no SSL sends ssl:false; the form has no Shibboleth field and sends none", async ({ app }) => {
    const { page } = app;
    app.on("GET /api/system/proxy/status", { status: "Not Configured", sslEmail: "", airgapped: false, type: "" });
    app.on("POST /api/system/proxy/configure", { status: "success", restarted: true });
    await openPlugins(app);
    await page.locator("#proxy-ssl-type").selectOption("none");
    await page.locator("#proxy-type").selectOption("apache");
    await expect(page.locator("#proxy-type")).toHaveAccessibleDescription("Choose Apache if you plan to use the Shibboleth sign-in.");
    await expect(page.locator("#proxy-shibboleth")).toHaveCount(0);
    await page.getByRole("button", { name: "Save Configuration" }).first().click();
    await expect(toasts(page).getByText("Proxy configuration saved, and the proxy restarted with it")).toBeVisible();
    const body = app.sent("POST", "/api/system/proxy/configure")[0].body;
    expect(body).toMatchObject({ proxyType: "apache", ssl: false, sslType: "none" });
    expect(Object.keys(body).filter((k) => k.startsWith("shibboleth"))).toEqual([]);
  });

  test("the type select offers only what the configured proxy may become", async ({ app }) => {
    const { page } = app;
    app.on("GET /api/system/proxy/status", { status: "Running", type: "traefik", configured: { proxyType: "traefik", httpPort: 80, httpsPort: 443, sslType: "none" }, shared: { network: "chemorc-shared", label: "chemorc.route", otherContainers: ["blog"] } });
    await openPlugins(app);
    await expect(page.locator("#proxy-type option")).toHaveCount(1);
    await expect(page.locator("#proxy-type")).toBeDisabled();
    await expect(page.getByText("To change to another type, remove the proxy first")).toBeVisible();
    const own = page.getByTestId("proxy-own-containers");
    await expect(own).toContainText("traefik.docker.network=chemorc-shared");
    await expect(own).toContainText("Used now by: blog");
  });

  test("Remove Proxy asks, removes and offers the restart", async ({ app }) => {
    const { page } = app;
    app.on("GET /api/system/proxy/status", { status: "Running", type: "nginx", configured: { proxyType: "nginx", httpPort: 80, httpsPort: 443, sslType: "none" } });
    app.on("POST /api/system/proxy/remove", { status: "success", restartInstances: ["testinst"] });
    await openPlugins(app);
    await page.getByRole("button", { name: "Remove Proxy" }).click();
    await page.getByTestId("ask-dialog").getByRole("button", { name: "Remove Proxy" }).click();
    await expect(toasts(page).getByText("The reverse proxy is gone")).toBeVisible();
    expect(app.sent("POST", "/api/system/proxy/remove")).toHaveLength(1);
    await expect(page.getByRole("button", { name: "Restart testinst" })).toBeVisible();
    // the button restarts it after the question, and goes
    const seen = app.answer(true);
    await page.getByRole("button", { name: "Restart testinst" }).click();
    await expect.poll(() => app.sent("POST", "/api/instances/testinst/restart").length).toBe(1);
    expect(seen[0]).toContain("Restart testinst?");
    await expect(page.getByRole("button", { name: "Restart testinst" })).toHaveCount(0);
  });

  test("Stop Proxy with other containers on Traefik needs the typed word, then forces", async ({ app }) => {
    const { page } = app;
    app.on("GET /api/system/proxy/status", { status: "Running", type: "traefik", configured: { proxyType: "traefik", httpPort: 80, httpsPort: 443, sslType: "none" }, shared: { network: "n", label: "l", otherContainers: ["blog"] } });
    app.on("POST /api/system/proxy/stop", ({ body }) =>
      body?.force ? { status: "success" } : { __answer: true, status: 409, json: { error: "others", confirm: "otherContainers", otherContainers: ["blog"] } }
    );
    await openPlugins(app);
    await page.getByRole("button", { name: "Stop Proxy" }).click();
    const dialog = page.getByTestId("proxy-other-containers");
    await expect(dialog).toContainText("blog");
    await expect(dialog.getByRole("button", { name: "Stop Proxy" })).toBeDisabled();
    await dialog.getByLabel(/Type traefik/).fill("traefik");
    await dialog.getByRole("button", { name: "Stop Proxy" }).click();
    await expect(toasts(page).getByText("Proxy stopped successfully")).toBeVisible();
    expect(app.sent("POST", "/api/system/proxy/stop")).toHaveLength(2);
  });

  test("Start Proxy and Stop Proxy send their POST and the button follows the status", async ({ app }) => {
    const { page, state } = app;
    await openPlugins(app);
    // until a configuration is saved, the proxy cannot be started
    await expect(page.getByRole("button", { name: "Start Proxy" })).toBeDisabled();
    await expect(page.getByText("Save the settings first.")).toBeVisible();
    await page.getByRole("button", { name: "Save Configuration" }).first().click();
    await expect(toasts(page).getByText("Proxy configuration saved successfully")).toBeVisible();
    await expect(page.getByRole("button", { name: "Start Proxy" })).toBeEnabled();
    await expect(page.getByText("Save the settings first.")).toHaveCount(0);
    await page.getByRole("button", { name: "Start Proxy" }).click();
    await expect(toasts(page).getByText("Proxy started successfully")).toBeVisible();
    await expect(page.getByRole("button", { name: "Stop Proxy" })).toBeVisible();
    await page.getByRole("button", { name: "Stop Proxy" }).click();
    await expect(toasts(page).getByText("Proxy stopped successfully")).toBeVisible();
    await expect(page.getByRole("button", { name: "Start Proxy" })).toBeVisible();
    expect(app.writes().map((c) => `${c.method} ${c.path}`)).toEqual(["POST /api/system/proxy/configure", "POST /api/system/proxy/start", "POST /api/system/proxy/stop"]);
    expect(state.proxyStatus).toBe("Stopped");
  });

  test("after a failed start that went back, the status is read again", async ({ app }) => {
    const { page, state } = app;
    state.proxyConfigured = true;
    app.on("POST /api/system/proxy/start", apiError(500, "chemOrc went back: the nginx proxy runs again", { wentBack: true }));
    await openPlugins(app);
    const before = app.sent("GET", "/api/system/proxy/status").length;
    await page.getByRole("button", { name: "Start Proxy" }).click();
    await expect(toasts(page).getByText("the nginx proxy runs again")).toBeVisible();
    await expect.poll(() => app.sent("GET", "/api/system/proxy/status").length).toBeGreaterThan(before);
  });

  test("a refused start and a refused configuration show the error", async ({ app }) => {
    const { page, state } = app;
    state.proxyConfigured = true;
    app.on("POST /api/system/proxy/start", apiError(500, "port 80 is in use"));
    app.on("POST /api/system/proxy/configure", apiError(400, "the HTTP and HTTPS port must differ"));
    await openPlugins(app);
    await page.getByRole("button", { name: "Start Proxy" }).click();
    await expect(toasts(page).getByText("port 80 is in use")).toBeVisible();
    await expect(page.getByRole("button", { name: "Start Proxy" })).toBeEnabled();
    await page.getByRole("button", { name: "Save Configuration" }).first().click();
    await expect(toasts(page).getByText("the HTTP and HTTPS port must differ")).toBeVisible();
  });
});

const TOOLS = [
  { id: "dozzle", title: "Dozzle", settings: { scopeChemOrc: true }, change: async (page) => page.locator("#dozzle-scope").uncheck(), expectBody: { port: 24500, scopeChemOrc: false } },
  { id: "goaccess", title: "Network Dashboard", settings: { anonymize: true }, change: async (page) => page.locator("#goaccess-anonymize").uncheck(), expectBody: { port: 24500, anonymize: false } },
  { id: "glances", title: "System Dashboard", settings: {}, change: async () => {}, expectBody: { port: 24500 } }
];

for (const tool of TOOLS) {
  test.describe(tool.title, () => {
    const card = (page) => page.getByTestId(`plugin-${tool.id}`);
    const base = `/api/system/${tool.id}`;
    let status;
    test.beforeEach(({ app }) => {
      status = "Stopped";
      app.on(`GET ${base}/status`, () => ({ status, defaultPort: 24367, port: 24367, path: `/${tool.id}/` }));
      app.on(`POST ${base}/start`, () => ((status = "Running"), { status: "success" }));
      app.on(`POST ${base}/stop`, () => ((status = "Stopped"), { status: "success" }));
      app.on(`POST ${base}/configure`, { status: "success" });
    });

    test("Save Configuration sends the port and the settings", async ({ app }) => {
      const { page } = app;
      await openPlugins(app);
      await card(page).getByLabel(`${tool.title} Port`).fill("24500");
      await tool.change(page);
      await card(page).getByRole("button", { name: "Save Configuration" }).click();
      await expect(toasts(page).getByText(`${tool.title} configuration saved successfully`)).toBeVisible();
      expect(app.sent("POST", `${base}/configure`)[0].body).toEqual(tool.expectBody);
    });

    test("Start and Stop send their POST and the button follows the status", async ({ app }) => {
      const { page } = app;
      await openPlugins(app);
      await card(page).getByRole("button", { name: `Start ${tool.title}` }).click();
      await expect(toasts(page).getByText(`${tool.title} started successfully`)).toBeVisible();
      await expect(card(page).getByRole("button", { name: `Stop ${tool.title}` })).toBeVisible();
      await card(page).getByRole("button", { name: `Stop ${tool.title}` }).click();
      await expect(toasts(page).getByText(`${tool.title} stopped successfully`)).toBeVisible();
      await expect(card(page).getByRole("button", { name: `Start ${tool.title}` })).toBeVisible();
      expect(app.writes().map((c) => `${c.method} ${c.path}`)).toEqual([`POST ${base}/start`, `POST ${base}/stop`]);
    });

    test("a refused start shows the error and the card stays usable", async ({ app }) => {
      const { page } = app;
      app.on(`POST ${base}/start`, apiError(500, `${tool.title} image is missing`));
      await openPlugins(app);
      await card(page).getByRole("button", { name: `Start ${tool.title}` }).click();
      await expect(toasts(page).getByText(`${tool.title} image is missing`)).toBeVisible();
      await expect(card(page).getByRole("button", { name: `Start ${tool.title}` })).toBeEnabled();
    });

    test("a status that cannot be read says so and Try again reads it", async ({ app }) => {
      const { page } = app;
      let fail = true;
      app.on(`GET ${base}/status`, () => (fail ? apiError(500, "docker does not answer") : { status: "Running", defaultPort: 24367, port: 24367, path: "/x/" }));
      await openPlugins(app);
      await expect(card(page).getByText("The status could not be read.")).toBeVisible();
      fail = false;
      await card(page).getByRole("button", { name: "Try again" }).click();
      await expect(card(page).getByRole("button", { name: `Stop ${tool.title}` })).toBeVisible();
    });
  });
}

test("the sign-in is part of the reverse proxy, and the tools are Dashboards", async ({ app }) => {
  const { page } = app;
  app.on("GET /api/system/proxy/status", { status: "Running", type: "traefik", dashboardPath: "/traefik/", configured: { proxyType: "traefik", httpPort: 80, httpsPort: 443, sslType: "none" } });
  await openPlugins(app);
  const proxy = page.getByRole("region", { name: /Reverse Proxy Settings/ });
  await expect(proxy.getByRole("heading", { name: "Sign-in", level: 4 })).toBeVisible();
  const dashboards = page.getByRole("region", { name: "Dashboards" });
  await expect(dashboards.getByRole("heading", { level: 4 })).toHaveText([/^System Dashboard \(Glances\)/, /^Log Viewer \(Dozzle\)/, /^Network Dashboard \(GoAccess\)/, "Traefik"]);
  await expect(dashboards.getByRole("link", { name: "Open Traefik Dashboard" })).toHaveAttribute("href", "/traefik/");
});

test.describe("alerts", () => {
  test("set up by e-mail, tested, and stopped after the question", async ({ app }) => {
    const { page } = app;
    let status = { mail: null, hasPassword: false, webhook: false, webhookHost: "", airgapped: false };
    app.on("GET /api/system/alerts", () => ({ status }));
    app.on("POST /api/system/alerts/mail", (request) => {
      const { password, ...mail } = request.body;
      status = { ...status, mail: { ...mail, to: [mail.to] }, hasPassword: password !== "" };
      return { status };
    });
    app.on("POST /api/system/alerts/test", { sent: ["mail"], problem: "", dryRun: false });
    app.on("POST /api/system/alerts/remove", () => ((status = { ...status, mail: null, hasPassword: false }), { status }));
    await openPlugins(app);
    await page.getByLabel("Send to").fill("admin@example.org");
    await page.getByLabel("Sender").fill("orc@example.org");
    await page.getByLabel("Mail server").fill("smtp.example.org");
    await page.getByRole("button", { name: "Save E-mail Settings" }).click();
    await expect(toasts(page).getByText("Alerts go out by e-mail")).toBeVisible();
    expect(app.sent("POST", "/api/system/alerts/mail")[0].body).toEqual({ to: "admin@example.org", from: "orc@example.org", host: "smtp.example.org", port: 587, security: "starttls", username: "", password: "", passwordFrom: "" });
    await page.getByRole("button", { name: "Send a Test Alert" }).click();
    await expect(toasts(page).getByText("Sent a test alert")).toBeVisible();
    await page.getByRole("button", { name: "Stop E-mail Alerts" }).click();
    await page.getByRole("button", { name: "Stop", exact: true }).click();
    await expect(toasts(page).getByText("No more alerts by e-mail")).toBeVisible();
    expect(app.sent("POST", "/api/system/alerts/remove")[0].body).toEqual({ way: "mail" });
  });
});
