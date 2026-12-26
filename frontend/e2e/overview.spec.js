// The All Instances page: every instance with its state, services and backups.
import { test, expect } from "./fixtures.js";

const backups = { limit: "7 days", scheduled: true, snapshot: "2026-12-26T02:00:00Z", snapshotAge: "4 hours", archive: "2026-12-24T02:00:00Z", archiveAge: "2 days", stale: false };
const overdue = { limit: "7 days", scheduled: false, stale: true, warning: "the newest full snapshot is 22 days old", snapshot: "2026-12-04T02:00:00Z", snapshotAge: "22 days" };
const services = (converter) => [{ name: "spectra", source: "here" }, { name: "converter", source: converter }, { name: "ketchersvc", source: "off" }];
const instance = (name, more = {}) => ({ name, status: "Up", elnVersion: "4.0.2", address: `https://${name}.example.org`, services: services("here"), backupFreshness: backups, ...more });
const healthy = { up: true, running: 9, services: 9, jobs: { waiting: 0, running: 0, failingCount: 0 }, problems: [] };

function twentyOne(app) {
  const list = [instance("testinst", { services: services("elsewhere") }), instance("broken"), instance("overdue", { backupFreshness: overdue }), instance("off", { status: "Exited" }), instance("old", { status: "Exited", retired: true })];
  for (let i = list.length + 1; i <= 21; i++) list.push(instance(`institute-${i}`));
  app.on("GET /api/system/overview", () => list);
  for (const i of list) app.on(`GET /api/instances/${i.name}/health`, () => (i.name === "broken" ? { ...healthy, running: 8, problems: [{ service: "spectra", text: "spectra is not running." }] } : healthy));
}

test("shows every instance, and what is wrong", async ({ app }) => {
  const { page } = app;
  twentyOne(app);
  await app.open();
  await page.getByRole("navigation", { name: "Main" }).getByRole("button", { name: "All Instances" }).click();
  const table = page.getByRole("table", { name: "Instances" });
  await expect(table.locator("tbody")).toHaveCount(21);
  await expect(page.getByTestId("overview-sums")).toHaveText(/running\s*19 of 20\s*need attention\s*3\s*backups overdue\s*1\s*retired\s*1/);
  await expect(page.getByRole("list", { name: "Problems of broken" })).toHaveText("spectra is not running.");
  if (process.env.OVERVIEW_SHOTS) {
    for (const theme of ["light", "dark"]) {
      await page.getByRole("button", { name: theme }).click();
      await page.screenshot({ path: `${process.env.OVERVIEW_SHOTS}/overview-${theme}.png`, fullPage: true });
    }
  }
  await page.getByRole("checkbox", { name: "Only what needs attention" }).check();
  await expect(table.locator("tbody")).toHaveCount(3);
  expect(app.writes()).toEqual([]);
});

test("a click on a heading sorts, a second one turns it round", async ({ app }) => {
  const { page } = app;
  const active = { alpha: 3, beta: 20, gamma: 7 };
  app.on("GET /api/system/overview", () => [...Object.keys(active).map((n) => instance(n)), instance("off", { status: "Exited" })]);
  for (const [n, a] of Object.entries(active)) app.on(`GET /api/instances/${n}/health`, () => ({ ...healthy, users: { active: a, total: 30, months: 6 } }));
  await app.open();
  const nav = page.getByRole("navigation", { name: "Main" });
  await nav.getByRole("button", { name: "All Instances" }).click();
  const table = page.getByRole("table", { name: "Instances" });
  const names = table.locator(".instance-name");
  const heading = table.getByRole("columnheader", { name: "Active users" });
  await expect(names).toHaveText(["alpha", "beta", "gamma", "off"]);
  await expect(page.getByRole("cell", { name: "20 of 30" })).toHaveAttribute("title", "Signed in within the last 6 months, of all users");
  expect(await page.locator(".scroll").evaluate((e) => e.scrollWidth - e.clientWidth)).toBe(0); // every column is in sight
  await heading.getByRole("button").click();
  await expect(names).toHaveText(["beta", "gamma", "alpha", "off"]);
  await expect(heading).toHaveAttribute("aria-sort", "descending");
  await heading.getByRole("button").press("Enter");
  await expect(names).toHaveText(["alpha", "gamma", "beta", "off"]);
  await expect(heading).toHaveAttribute("aria-sort", "ascending");
  // still so after another page
  await nav.getByRole("button", { name: "Services" }).click();
  await nav.getByRole("button", { name: "All Instances" }).click();
  await expect(names).toHaveText(["alpha", "gamma", "beta", "off"]);
});

test("a click opens the instance's page", async ({ app }) => {
  const { page } = app;
  twentyOne(app);
  await app.open();
  const nav = page.getByRole("navigation", { name: "Main" });
  await nav.getByRole("button", { name: "All Instances" }).click();
  await page.getByRole("button", { name: "testinst", exact: true }).last().click();
  await expect(page.getByTestId("instance-header")).toBeVisible();
  await nav.getByRole("button", { name: "All Instances" }).click();
  await page.getByTitle("Open the Services page of testinst").click();
  await expect(page.getByTestId("service-spectra")).toBeVisible();
  expect(app.writes()).toEqual([]);
});

test("after logging out nothing stays in the page, and the next login reads it again", async ({ app }) => {
  const { page } = app;
  twentyOne(app);
  await app.open();
  await page.getByRole("navigation", { name: "Main" }).getByRole("button", { name: "All Instances" }).click();
  await expect(page.getByText("institute-6", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Log Out" }).click();
  await expect(page.getByRole("heading", { name: "Log In" })).toBeVisible();
  await expect(page.getByText("institute-6", { exact: true })).toHaveCount(0);
  const input = page.getByPlaceholder("word-word-word-word");
  await input.fill("acid zoom crane jolt");
  await input.press("Enter");
  await expect(page.getByText("institute-6", { exact: true })).toBeVisible();
});

test("an overdue snapshot does not mark the archive", async ({ app }) => {
  const { page } = app;
  app.on("GET /api/system/overview", () => [instance("testinst", { address: "ftp://x", services: [], servicesError: "no compose.yml", backupFreshness: { ...backups, stale: true, snapshotOverdue: true, archiveOverdue: false, warning: "late" } })]);
  await app.open();
  await page.getByRole("navigation", { name: "Main" }).getByRole("button", { name: "All Instances" }).click();
  await expect(page.getByTitle("Open the Backups page of testinst")).toHaveClass(/warn/);
  await expect(page.getByRole("cell", { name: "2 days old" })).not.toHaveClass(/warn/);
  await expect(page.getByTitle("Open the Services page of testinst")).toHaveText("–");
  await expect(page.getByRole("link", { name: "ftp://x" })).toHaveCount(0);
});
