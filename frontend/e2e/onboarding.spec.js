import { test, expect } from "@playwright/test";
import { mockApi, defaultState } from "./mocks.js";

// The "Getting started" page of an installation with no instance yet: it
// opens by itself with the first instance as its first step; once that is
// made (its images download in the background) the optional steps are
// answered one by one, a plugin is queued behind the instance, the Network
// Dashboard appears with a reverse proxy, and the last part follows the setup
// until "Open the instance" ends the page.
// The shared mocks answer everything else; these routes (registered later,
// so tried first) make the installation empty and keep the onboarding.
test("the Getting started page: the first instance, then the optional steps while it downloads", async ({ page }) => {
  await mockApi(page, defaultState());
  const server = { history: "pending", glances: "done", proxy: "pending", dozzle: "pending", telemetry: "pending" };
  const plugins = ["glances", "proxy", "dozzle", "goaccess"];
  const posts = [];
  let instances = [];
  let jobs = {};
  let setup = { state: "downloading", start: false };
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
    toolJobs: jobs,
    onboarding: {
      show: instances.length === 0,
      offer: true,
      airgapped: false,
      welcome: "chemOrc installs and looks after the ELN.",
      firstInstance: "An instance is one ELN.",
      steps: Object.keys(server).map((name) => ({
        name,
        state: server[name],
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
    const method = route.request().method();
    const json = (body) => route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify(body) });
    if (path === "/api/instances" && method === "GET" && instances.length === 0) return json([]);
    if (path === "/api/instances" && method === "GET") return json(instances);
    if (path === "/api/instances" && method === "POST") {
      posts.push(`instance=${JSON.stringify(route.request().postDataJSON())}`);
      instances = ["alpha"];
      return json({ message: "Instance created successfully", name: "alpha", state: "waiting" });
    }
    if (path === "/api/instances/selected/name") return json({ selected: instances[0] || "" });
    if (path === "/api/instances/alpha/setup") return json(setup);
    if (path === "/api/system/onboarding") return json(answer());
    const m = path.match(/^\/api\/system\/onboarding\/(\w+)$/);
    if (m) {
      const { choice, background } = route.request().postDataJSON();
      posts.push(`${m[1]}=${choice}${background ? "+background" : ""}`);
      if (background) jobs = { ...jobs, [m[1]]: { state: "waiting" } };
      else server[m[1]] = choice === "do" ? "done" : "skipped";
      return json(answer());
    }
    return route.fallback();
  });

  await page.goto("/");
  const start = page.getByTestId("getting-started");
  const nav = page.getByRole("navigation", { name: "Main" });
  await expect(start).toBeVisible();
  await expect(nav.getByRole("button", { name: "Getting started" })).toBeVisible();
  // before the instance: it is the only step
  await expect(page.getByTestId("onboarding-step-history")).toHaveCount(0);
  await start.getByRole("button", { name: "Create your first instance" }).click();
  const modal = page.getByRole("dialog", { name: "Configure New Instance" });
  await modal.getByLabel("Instance Name").fill("alpha");
  await modal.getByLabel("Web Access Address").fill("http://alpha.example.org");
  await modal.getByRole("button", { name: /Create/ }).click();

  // made: the page stays, with the optional steps after it and the setup below
  await expect(page.getByTestId("onboarding-step-instance")).toHaveAttribute("data-state", "done");
  await expect(page.getByTestId("onboarding-finish")).toContainText("Downloading the images of alpha");
  expect(posts[0]).toContain('"background":true');

  const history = page.getByTestId("onboarding-step-history");
  await history.getByRole("button", { name: "Skip" }).click();
  await expect(history).toHaveAttribute("data-state", "skipped");

  // a plugin is answered at once and queued behind the instance
  const dozzle = page.getByTestId("onboarding-step-dozzle");
  await dozzle.getByRole("button", { name: "Start dozzle" }).click();
  await expect(dozzle.getByRole("status")).toContainText("starts when the instance is set up");
  await expect(page.getByTestId("finish-job-dozzle")).toContainText("waits until the instance is set up");

  const network = page.getByTestId("onboarding-step-goaccess");
  await expect(network).toHaveCount(0);
  await page.getByTestId("onboarding-step-proxy").getByRole("button", { name: "Set up Traefik" }).click();
  await expect(page.getByText("Reverse Proxy Settings")).toBeVisible();
  await expect(page.locator("#proxy-type")).toHaveValue("traefik");
  server.proxy = "done";
  server.goaccess = "pending"; // the step appears with a proxy
  await nav.getByRole("button", { name: "Getting started" }).click();
  await expect(network.getByRole("button", { name: "Start goaccess" })).toBeEnabled();
  await network.getByRole("button", { name: "Skip" }).click();

  await page.getByTestId("onboarding-step-telemetry").getByRole("button", { name: "No, thank you" }).click();
  await expect.poll(() => posts.slice(1)).toEqual(["history=skip", "dozzle=do+background", "goaccess=skip", "telemetry=skip"]);

  // the instance is set up and the plugin up: the last part says so
  setup = { state: "none", start: false };
  server.dozzle = "done";
  jobs = {};
  await expect(page.getByTestId("finish-done")).toContainText("alpha is set up and stays off until you turn it on", { timeout: 10000 });
  await expect(page.getByTestId("finish-job-dozzle")).toHaveCount(0);

  await page.getByTestId("onboarding-finish").getByRole("button", { name: "Open the instance" }).click();
  await expect(nav.getByRole("button", { name: "Getting started" })).toHaveCount(0);
  await expect(nav.getByRole("button").first()).toContainText("Instance");
});
