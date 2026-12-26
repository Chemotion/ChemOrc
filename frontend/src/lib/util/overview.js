// The All Instances page's rows and sums, from GET /api/system/overview and
// the health of each instance: the same wording as an instance's own header.
import { describeFreshness } from "./backup-freshness.js";
import { describeHealth } from "./health.js";
import { describePatchFeed } from "./patch-feed.js";

// overviewRow is one instance. problems: what is wrong with it, in words;
// a retired instance is off on purpose and has none.
export function overviewRow(instance, health) {
  const services = instance.services || [];
  const count = (source) => services.filter((s) => s.source === source).length;
  const up = instance.status === "Up";
  const freshness = describeFreshness(instance.backupFreshness);
  const described = up ? describeHealth(health?.data) : null;
  const users = up ? health?.data?.users : null;
  const problems = [];
  if (!instance.retired) {
    if (!up) problems.push(instance.status === "Exited" || instance.status === "Created" ? "The instance is off." : "The status could not be read.");
    if (instance.upgradeRequired) problems.push(instance.upgradeRequired);
    if (up && health?.error) problems.push(`The health could not be read: ${health.error}`);
    problems.push(...(described?.problems || []));
    if (instance.servicesError) problems.push(`The services could not be read: ${instance.servicesError}`);
    if (freshness?.stale) problems.push(freshness.warning);
    for (const o of describePatchFeed(instance.patchFeed)?.offers || []) if (o.critical) problems.push(`A critical patch is not applied: ${o.id} v${o.version}${o.subject ? `, ${o.subject}` : ""}.`);
  }
  return {
    name: instance.name,
    address: instance.address || "",
    linked: /^https?:\/\//i.test(instance.address || ""),
    elnVersion: instance.elnVersion || "",
    status: instance.status,
    up,
    retired: !!instance.retired,
    containers: up && health?.data?.up ? `${health.data.running} of ${health.data.services}` : "",
    jobs: jobsText(health?.data?.jobs),
    users: users ? `${users.active} of ${users.total}` : "",
    usersMonths: users?.months,
    healthPending: up && !instance.upgradeRequired && !health,
    servicesOn: services.length - count("off"),
    services: services.length,
    servicesUnread: !!instance.servicesError,
    elsewhere: count("elsewhere"),
    freshness,
    problems,
    // what each column sorts by; null is unknown
    sort: {
      name: instance.name,
      eln: instance.elnVersion || null,
      status: instance.retired ? 2 : up ? 1 : 0,
      containers: up && health?.data?.up ? health.data.running : null,
      users: users ? users.active : null,
      services: instance.servicesError ? null : services.length - count("off"),
      snapshot: backupAge(instance.backupFreshness, "snapshot"),
      archive: backupAge(instance.backupFreshness, "archive")
    }
  };
}

// backupAge is a number that grows with the age; no backup is older than any.
function backupAge(freshness, kind) {
  if (!freshness) return null;
  return freshness[kind] ? -Date.parse(freshness[kind]) : Infinity;
}

// COLUMNS of the table; down: the first click puts the largest first (the
// most users, the oldest backup).
export const COLUMNS = [
  { key: "name", label: "Instance" },
  { key: "eln", label: "ELN" },
  { key: "status", label: "Status" },
  { key: "containers", label: "Containers running", down: true },
  { key: "users", label: "Active users", down: true },
  { key: "services", label: "Optional services on", down: true },
  { key: "snapshot", label: "Newest full snapshot", down: true },
  { key: "archive", label: "Newest archive", down: true }
];

export const BY_NAME = { key: "name", down: false };

// nextSort is the order after a click on a column: the other way round when
// it is the column sorted by already.
export function nextSort(sort, key) {
  if (sort.key === key) return { key, down: !sort.down };
  return { key, down: !!COLUMNS.find((c) => c.key === key)?.down };
}

const inWords = new Intl.Collator("en", { numeric: true, sensitivity: "base" });
const compare = (a, b) => (typeof a === "string" ? inWords.compare(a, b) : a === b ? 0 : a < b ? -1 : 1);

// sortRows: what is unknown comes last either way, equal ones go by name.
export function sortRows(rows, { key, down }) {
  return [...rows].sort((x, y) => {
    const a = x.sort[key];
    const b = y.sort[key];
    if ((a === null) !== (b === null)) return a === null ? 1 : -1;
    return (a === null ? 0 : down ? compare(b, a) : compare(a, b)) || compare(x.name, y.name);
  });
}

// jobsText is the background jobs when there are any, "" otherwise.
function jobsText(jobs) {
  const parts = [["running", jobs?.running], ["waiting", jobs?.waiting], ["failing", jobs?.failingCount], ["lost", jobs?.lost?.length]];
  const some = parts.filter(([, n]) => n > 0).map(([word, n]) => `${n} ${word}`);
  return some.length > 0 ? `jobs: ${some.join(", ")}` : "";
}

// overviewSums counts the rows; retired instances only as such.
export function overviewSums(rows) {
  const live = rows.filter((r) => !r.retired);
  return {
    instances: live.length,
    retired: rows.length - live.length,
    up: live.filter((r) => r.up).length,
    attention: live.filter((r) => r.problems.length > 0).length,
    overdue: live.filter((r) => r.freshness?.stale).length
  };
}
