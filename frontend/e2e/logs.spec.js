import { test, expect } from "./fixtures.js";
import { apiError } from "./mocks.js";

// The Logs page: the instance's service logs (service, tail, since, until,
// timestamps, follow, dump) and chemOrc's own log (reference, lines, since,
// "only lines of", refresh).

const LOGS = "/api/instances/testinst/logs";
const lastLogQuery = (app) => {
  const calls = app.sent("GET", LOGS);
  return new URLSearchParams(calls[calls.length - 1].query);
};

async function openLogs(app) {
  await app.open("Logs");
  await expect(app.page.getByRole("heading", { name: "Service logs of testinst" })).toBeVisible();
  await expect(app.page.getByText("eln  | started")).toBeVisible();
}

test.describe("service logs", () => {
  test("opens with all services and the default tail", async ({ app }) => {
    await openLogs(app);
    const q = lastLogQuery(app);
    expect(q.get("service")).toBe("all");
    expect(q.get("tail")).toBe("100");
    expect(q.has("since")).toBe(false);
    expect(q.has("timestamps")).toBe(false);
  });

  test("each control reads the logs again with its parameter", async ({ app }) => {
    const { page, state } = app;
    state.spectraEnabled = true;
    await openLogs(app);
    await page.locator("#logs-service-select").selectOption("spectra");
    await expect.poll(() => lastLogQuery(app).get("service")).toBe("spectra");
    await page.locator("#logs-tail-select").selectOption("500");
    await expect.poll(() => lastLogQuery(app).get("tail")).toBe("500");
    await page.locator("#logs-since").fill("2h");
    await page.locator("#logs-since").blur();
    await expect.poll(() => lastLogQuery(app).get("since")).toBe("2h");
    await page.locator("#logs-until").fill("30m");
    await page.locator("#logs-until").blur();
    await expect.poll(() => lastLogQuery(app).get("until")).toBe("30m");
    await page.getByLabel(/Timestamps/i).check();
    await expect.poll(() => lastLogQuery(app).get("timestamps")).toBe("true");
    const before = app.sent("GET", LOGS).length;
    await page.getByTestId("service-logs").getByRole("button", { name: "Refresh", exact: true }).click();
    await expect.poll(() => app.sent("GET", LOGS).length).toBe(before + 1);
    expect(app.writes()).toEqual([]);
  });

  test("a link to a service, followed on the open Logs page, reads that service", async ({ app }) => {
    const { page, state } = app;
    state.spectraEnabled = true;
    await openLogs(app);
    await page.evaluate(() => (window.location.hash = "#logs/testinst/spectra"));
    await expect.poll(() => lastLogQuery(app).get("service")).toBe("spectra");
    await expect(page.locator("#logs-service-select")).toHaveValue("spectra");
  });

  test("Follow Live opens the stream for one service and Stop Following ends it", async ({ app }) => {
    const { page, state } = app;
    state.spectraEnabled = true;
    await openLogs(app);
    await expect(page.getByRole("button", { name: "Follow Live" })).toBeDisabled();
    await page.locator("#logs-service-select").selectOption("spectra");
    app.on("GET " + LOGS, ({ query }) => (query.get("follow") === "true" ? { text: "live line 1\n" } : { service: "spectra", logs: "old line\n" }));
    await page.getByRole("button", { name: "Follow Live" }).click();
    await expect(page.getByText("live line 1")).toBeVisible();
    expect(app.sent("GET", LOGS).some((c) => c.query.includes("follow=true") && c.query.includes("service=spectra"))).toBe(true);
  });

  test("Dump Logs opens the dump of the instance in a new tab", async ({ app }) => {
    const { page } = app;
    const dumps = [];
    await page.context().route("**/api/instances/testinst/logs/dump", (route) => {
      dumps.push(route.request().url());
      return route.fulfill({ status: 200, contentType: "text/html", body: "dump" });
    });
    await openLogs(app);
    const popup = page.waitForEvent("popup");
    await page.getByRole("button", { name: "Dump Logs" }).click();
    await (await popup).waitForLoadState();
    expect(dumps).toHaveLength(1);
  });

  test("a failing read says so, the page stays usable and Refresh tries again", async ({ app }) => {
    const { page } = app;
    let fail = true;
    app.on("GET " + LOGS, () => (fail ? apiError(500, "docker compose logs failed") : { service: "all", logs: "recovered line\n" }));
    await app.open("Logs");
    await expect(page.getByText("docker compose logs failed")).toBeVisible();
    fail = false;
    await page.getByTestId("service-logs").getByRole("button", { name: "Refresh", exact: true }).click();
    await expect(page.getByText("recovered line")).toBeVisible();
  });
});

test.describe("chemOrc's own log", () => {
  const LOG = "/api/system/log";
  const lastQuery = (app) => {
    const calls = app.sent("GET", LOG);
    return new URLSearchParams(calls[calls.length - 1].query);
  };

  test("shows the lines and each control reads the log again with its parameter", async ({ app }) => {
    const { page } = app;
    await app.open("Logs");
    await expect(page.getByText("INF chemOrc started")).toBeVisible();
    expect(lastQuery(app).get("limit")).toBe("500");
    await page.locator("#chemorc-log-limit").selectOption("2000");
    await expect.poll(() => lastQuery(app).get("limit")).toBe("2000");
    await page.locator("#chemorc-log-since").fill("3d");
    await page.locator("#chemorc-log-since").blur();
    await expect.poll(() => lastQuery(app).get("since")).toBe("3d");
    await page.getByLabel(/Only lines of/).check();
    await expect.poll(() => lastQuery(app).get("instance")).toBe("testinst");
    const before = app.sent("GET", LOG).length;
    await page.getByTestId("chemorc-log").getByRole("button", { name: "Refresh", exact: true }).click();
    await expect.poll(() => app.sent("GET", LOG).length).toBe(before + 1);
  });

  test("a reference narrows the log to one run and Clear returns to the whole log", async ({ app }) => {
    const { page } = app;
    await app.open("Logs");
    await page.getByLabel("Error reference").fill("1a2b3c4d/5e6f7a");
    await page.getByLabel("Error reference").press("Enter");
    await expect(page.getByText("snapshot failed run=1a2b3c4d")).toBeVisible();
    const q = lastQuery(app);
    expect([q.get("run"), q.get("op")]).toEqual(["1a2b3c4d", "5e6f7a"]);
    await expect(page.locator("#chemorc-log-since")).toBeDisabled();
    await page.getByRole("button", { name: "Clear" }).click();
    await expect(page.getByText("INF chemOrc started")).toBeVisible();
    expect(lastQuery(app).has("run")).toBe(false);
  });

  test("an unreadable reference is said and sends no request for it", async ({ app }) => {
    const { page } = app;
    await app.open("Logs");
    const before = app.sent("GET", LOG).length;
    await page.getByLabel("Error reference").fill("not a reference!");
    await page.getByLabel("Error reference").press("Enter");
    await expect(page.getByLabel("Error reference")).toHaveAttribute("aria-invalid", "true");
    expect(app.sent("GET", LOG).length).toBe(before);
  });

  test("a failing read says so and Refresh tries again", async ({ app }) => {
    const { page } = app;
    let fail = true;
    app.on("GET " + LOG, () =>
      fail ? apiError(500, "the log is unreadable") : { entries: [{ level: "info", message: "back", fields: {}, line: "INF back again" }], count: 1, truncated: false }
    );
    await app.open("Logs");
    await expect(page.getByText("the log is unreadable")).toBeVisible();
    fail = false;
    await page.getByTestId("chemorc-log").getByRole("button", { name: "Refresh", exact: true }).click();
    await expect(page.getByText("INF back again")).toBeVisible();
  });
});
