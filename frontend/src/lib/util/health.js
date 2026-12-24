// What the instance's status says beside "Up" (GET .../health, the CLI's
// `instance check status`): its services, background jobs and disk. Same
// plain-controller shape as privileges.js.

import { createAreaFetcher } from "../state/load-state.svelte.js";
import { getJSON, instancePath } from "../state/api.js";

// describeHealth is the instance's health for its header, null until read.
export function describeHealth(health) {
  if (!health) return null;
  const facts = [];
  if (health.up) facts.push(`${health.running} of ${health.services} containers running`);
  const jobs = health.jobs;
  if (jobs) {
    const lost = (jobs.lost || []).length;
    facts.push(
      jobs.waiting || jobs.running || jobs.failingCount || lost
        ? `background jobs: ${jobs.running} running, ${jobs.waiting} waiting, ${jobs.failingCount} failing`
        : "no background jobs waiting or failing"
    );
  }
  return { facts, problems: (health.problems || []).map((p) => p.text) };
}

export function createHealthController({ bindings }) {
  const fetcher = createAreaFetcher(bindings);
  const fetchHealth = (instanceName) =>
    fetcher.fetchArea(
      "health",
      () => getJSON(instancePath(instanceName, "health")),
      (data) => bindings.setHealth(data)
    );
  return { fetchHealth, reset: fetcher.reset };
}
