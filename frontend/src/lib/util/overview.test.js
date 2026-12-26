import { describe, it, expect } from "vitest";
import { BY_NAME, nextSort, overviewRow, overviewSums, sortRows } from "./overview.js";

const fresh = { limit: "7 days", scheduled: true, snapshot: "x", snapshotAge: "3 hours", stale: false };
const overdue = { limit: "7 days", scheduled: false, stale: true, warning: "no full snapshot yet" };
const up = { name: "lab", status: "Up", address: "https://lab.example.org", backupFreshness: fresh, services: [{ name: "spectra", source: "here" }, { name: "converter", source: "elsewhere" }, { name: "pdftext", source: "off" }] };
const healthy = { data: { up: true, running: 9, services: 9, problems: [] }, error: "" };

describe("a row of the overview", () => {
  it("has the counts of the services and no problem when all is well", () => {
    expect(overviewRow(up, healthy)).toMatchObject({ up: true, servicesOn: 2, services: 3, elsewhere: 1, containers: "9 of 9", jobs: "", healthPending: false, problems: [] });
    expect(overviewRow(up)).toMatchObject({ healthPending: true, problems: [] });
  });

  it("says everything that is wrong", () => {
    const row = overviewRow(
      { ...up, backupFreshness: overdue, upgradeRequired: "Upgrade it.", patchFeed: { offers: [{ id: "p1", version: 2, subject: "Fix", severity: "critical" }] } },
      { data: { up: true, running: 8, services: 9, problems: [{ service: "spectra", text: "spectra is not running" }] }, error: "" }
    );
    expect(row.problems).toEqual(["Upgrade it.", "spectra is not running", "Backups are overdue: no full snapshot yet.", "A critical patch is not applied: p1 v2, Fix."]);
    expect(overviewRow(up, { data: { up: true, running: 9, services: 9, jobs: { running: 1, waiting: 0, failingCount: 2 } }, error: "" }).jobs).toBe("jobs: 1 running, 2 failing");
    expect(overviewRow(up, { data: null, error: "no answer" }).problems).toEqual(["The health could not be read: no answer"]);
    expect(overviewRow({ ...up, status: "Exited" }).problems).toEqual(["The instance is off."]);
    expect(overviewRow({ ...up, status: "unknown" }).problems).toEqual(["The status could not be read."]);
  });

  it("says only once that an instance must be upgraded, and waits for no health", () => {
    expect(overviewRow({ ...up, upgradeRequired: "Upgrade it." })).toMatchObject({ healthPending: false, problems: ["Upgrade it."] });
  });

  it("links only a web address, and knows services that could not be read", () => {
    expect(overviewRow(up)).toMatchObject({ linked: true, servicesUnread: false });
    expect(overviewRow({ ...up, address: "javascript:alert(1)", services: [], servicesError: "gone" })).toMatchObject({ linked: false, servicesUnread: true });
  });

  it("counts the active users only of a running instance that said them", () => {
    const users = { active: 5, total: 12, months: 6 };
    const said = { data: { ...healthy.data, users }, error: "" };
    expect(overviewRow(up, said)).toMatchObject({ users: "5 of 12", usersMonths: 6 });
    expect(overviewRow(up, healthy).users).toBe("");
    expect(overviewRow({ ...up, status: "Exited" }, said).users).toBe("");
  });

  it("finds nothing wrong with a retired instance, and doesn't count it", () => {
    const retired = overviewRow({ ...up, name: "old", status: "Exited", retired: true, backupFreshness: overdue });
    expect(retired.problems).toEqual([]);
    const off = overviewRow({ ...up, name: "off", status: "Exited", backupFreshness: overdue });
    expect(overviewSums([overviewRow(up, healthy), off, retired])).toEqual({ instances: 2, retired: 1, up: 1, attention: 1, overdue: 1 });
  });
});

describe("the order of the rows", () => {
  const row = (name, more, active) => overviewRow({ ...up, name, ...more }, active === undefined ? undefined : { data: { ...healthy.data, users: { active, total: 50, months: 6 } }, error: "" });
  const names = (rows, key, down) => sortRows(rows, { key, down }).map((r) => r.name).join(" ");

  it("goes by number, equal ones by name, and has the unknown last either way", () => {
    const rows = [row("d", {}), row("c", {}, 9), row("b", {}, 10), row("a", {}, 9)];
    expect(names(rows, "users", true)).toBe("b a c d");
    expect(names(rows, "users", false)).toBe("a c b d");
    expect(rows[0].name).toBe("d"); // the list itself is left as it is
  });

  it("knows versions and numbered names", () => {
    const rows = [row("eln10", { elnVersion: "4.0.10" }), row("eln2", { elnVersion: "4.0.9" }), row("Eln1", { elnVersion: "" })];
    expect(names(rows, "eln", false)).toBe("eln2 eln10 Eln1");
    expect(names(rows, "name", false)).toBe("Eln1 eln2 eln10");
  });

  it("puts what is off first by status, and no backup before the oldest", () => {
    const at = (snapshot) => ({ backupFreshness: { ...fresh, snapshot } });
    const rows = [row("new", at("2026-12-26T02:00:00Z")), row("gone", { status: "Exited", retired: true, backupFreshness: null }), row("old", at("2026-12-04T02:00:00Z")), row("none", { ...at(undefined), status: "Exited" })];
    expect(names(rows, "status", false)).toBe("none new old gone");
    expect(names(rows, "snapshot", true)).toBe("none old new gone");
  });

  it("turns round at a second click", () => {
    const users = nextSort(BY_NAME, "users");
    expect(users).toEqual({ key: "users", down: true });
    expect(nextSort(users, "users")).toEqual({ key: "users", down: false });
    expect(nextSort(users, "name")).toEqual(BY_NAME);
    expect(nextSort(BY_NAME, "name").down).toBe(true);
  });
});
