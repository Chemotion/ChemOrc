import { test, expect } from "@playwright/test";
import { mockApi, defaultState } from "./mocks.js";

// The "Getting started" page of an installation with no instance yet: it
// opens by itself, its steps are answered one by one, the Network Dashboard
// waits for a reverse proxy, and the page is gone once an instance exists.
// The shared mocks answer everything else; these routes (registered later,
// so tried first) make the installation empty and keep the onboarding.
test("the Getting started page before the first instance", async ({ page }) => {
  await mockApi(page, defaultState());
  const server = { history: "pending", glances: "done", proxy: "pending", dozzle: "pending", goaccess: "blocked", telemetry: "pending" };
  const plugins = ["glances", "proxy", "dozzle", "goaccess"];
  const posts = [];
  let instances = [];
  let releaseDozzle;
  const dozzleGate = new Promise((r) => (releaseDozzle = r));
  const extra = {
    proxy: {
      choices: [
        { value: "nginx", label: "nginx", text: "Simple." },
        { value: "traefik", label: "Traefik", text: "Several instances." }
      ]
    },
    telemetry: { sharing: { telemetry: "What is reported.", telemetryOn: false, mailingList: "What is sent.", registered: false, privacyUrl: "https://example.org/privacy" } }
  };
  const answer = () => ({
    status: "success",
    message: "ok",
    onboarding: {
      show: instances.length === 0,
      offer: true,
      airgapped: false,
      welcome: "chemOrc installs and looks after the ELN.",
      firstInstance: "An instance is one ELN.",
      steps: Object.keys(server).map((name) => ({
        name,
        state: server[name],
        reason: server[name] === "blocked" ? "Needs a reverse proxy: choose one above." : "",
        title: `${name} title`,
        text: `${name} explained`,
        cost: `${name} costs`,
        undoCLI: "",
        undoDashboard: `${name} undo`,
        place: `${name} place`,
        action: `Start ${name}`,
        recommended: name !== "proxy",
        plugin: plugins.includes(name),
        ...extra[name]
      }))
    }
  });
  await page.route("**/api/**", async (route) => {
    const path = new URL(route.request().url()).pathname;
    const json = (body) => route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify(body) });
    if (path === "/api/instances" && route.request().method() === "GET" && instances.length === 0) return json([]);
    if (path === "/api/instances/selected/name" && instances.length === 0) return json({ selected: "" });
    if (path === "/api/system/onboarding") return json(answer());
    const m = path.match(/^\/api\/system\/onboarding\/(\w+)$/);
    if (m) {
      const { choice } = route.request().postDataJSON();
      posts.push(`${m[1]}=${choice}`);
      if (m[1] === "dozzle") await dozzleGate;
      server[m[1]] = choice === "do" ? "done" : "skipped";
      return json(answer());
    }
    return route.fallback();
  });

  await page.goto("/");
  const start = page.getByTestId("getting-started");
  const nav = page.getByRole("navigation", { name: "Main" });
  await expect(start).toBeVisible();
  await expect(nav.getByRole("button").first()).toHaveText("Getting started");
  await expect(start.getByRole("button", { name: "Create your first instance" })).toBeEnabled();

  const history = page.getByTestId("onboarding-step-history");
  await history.getByRole("button", { name: "Skip" }).click();
  await expect(history).toHaveAttribute("data-state", "skipped");

  const dozzle = page.getByTestId("onboarding-step-dozzle");
  await dozzle.getByRole("button", { name: "Start dozzle" }).click();
  await expect(dozzle.getByRole("status")).toContainText("Loading…");
  releaseDozzle();
  await expect(dozzle).toHaveAttribute("data-state", "done");

  const network = page.getByTestId("onboarding-step-goaccess");
  await expect(network.getByRole("button", { name: "Start goaccess" })).toBeDisabled();
  await page.getByTestId("onboarding-step-proxy").getByRole("button", { name: "Set up Traefik" }).click();
  await expect(page.getByText("Reverse Proxy Settings")).toBeVisible();
  await expect(page.locator("#proxy-type")).toHaveValue("traefik");
  server.proxy = "done";
  server.goaccess = "pending";
  await nav.getByRole("button", { name: "Getting started" }).click();
  await expect(network.getByRole("button", { name: "Start goaccess" })).toBeEnabled();

  await page.getByTestId("onboarding-step-telemetry").getByRole("button", { name: "No, thank you" }).click();
  expect(posts).toEqual(["history=skip", "dozzle=do", "telemetry=skip"]);

  // the Instance page has its own empty state; once there is an instance,
  // the page is gone
  await nav.getByRole("button", { name: /^Instance/ }).click();
  await expect(page.getByTestId("no-instance")).toBeVisible();
  await page.getByTestId("no-instance").getByRole("button", { name: "+ New Instance" }).click();
  await expect(page.getByRole("dialog", { name: "Configure New Instance" })).toBeVisible();
  await page.getByRole("dialog", { name: "Configure New Instance" }).getByRole("button", { name: "Cancel" }).click();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  instances = ["alpha"];
  await page.reload();
  await expect(nav.getByRole("button", { name: "Getting started" })).toHaveCount(0);
  await expect(nav.getByRole("button").first()).toContainText("Instance");
  await expect(start).toHaveCount(0);
});
