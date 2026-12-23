import { describe, it, expect } from "vitest";
import { render, screen, cleanup } from "@testing-library/svelte";
import { afterEach } from "vitest";
import { describeHealth } from "./health.js";
import InstanceView from "../views/InstanceView.svelte";
import { selectedInstance } from "../state/app-state.js";

afterEach(cleanup);

const good = { up: true, running: 9, services: 9, jobs: { waiting: 0, running: 0, failingCount: 0 }, problems: [] };
const bad = {
  up: true,
  running: 8,
  services: 9,
  jobs: { waiting: 2, running: 0, failingCount: 1 },
  problems: [{ service: "worker", text: "worker is not running (exited)" }, { text: "Only 3.0 GiB of disk space left" }]
};

describe("the health of the instance", () => {
  it("is nothing until it was read, and only the disk while the instance is off", () => {
    expect(describeHealth(null)).toBeNull();
    expect(describeHealth({ up: false, running: 0, services: 9, problems: [] })).toEqual({ facts: [], problems: [] });
  });

  it("counts the services and the jobs", () => {
    expect(describeHealth(good).facts).toEqual(["9 of 9 containers running", "no background jobs waiting or failing"]);
    expect(describeHealth(bad).facts).toEqual(["8 of 9 containers running", "background jobs: 0 running, 2 waiting, 1 failing"]);
  });

  it("the header shows every problem, says so when there is none, and offers to look again", async () => {
    selectedInstance.set("testinst");
    const view = render(InstanceView, { health: bad, fetches: {} });
    expect(screen.getByText("worker is not running (exited)")).toBeInTheDocument();
    expect(screen.getByText("Only 3.0 GiB of disk space left")).toBeInTheDocument();
    expect(screen.queryByText("no problems found")).toBeNull();
    await view.rerender({ health: good });
    expect(screen.getByText("no problems found")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Check again" })).toBeEnabled();
    await view.rerender({ fetches: { health: { loading: false, error: "no docker" } } });
    expect(screen.getByText(/Could not be read: no docker/)).toBeInTheDocument();
  });
});
