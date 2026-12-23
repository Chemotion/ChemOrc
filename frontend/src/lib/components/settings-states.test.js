import "@testing-library/jest-dom";
import { render, screen, fireEvent, within } from "@testing-library/svelte";
import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import CleanupPanel from "./CleanupPanel.svelte";
import TelemetryPanel from "./TelemetryPanel.svelte";
import PluginsView from "../views/PluginsView.svelte";
import { createSettingsState } from "../state/system-settings.svelte.js";

const json = (data, status = 200) => Promise.resolve(new Response(JSON.stringify(data), { status }));
const defer = () => {
  let resolve;
  const promise = new Promise((r) => (resolve = r));
  return { promise, resolve };
};

describe("settings areas: loading, empty, failed", () => {
  const orig = globalThis.fetch;
  let settings;
  beforeEach(() => {
    settings = createSettingsState({ backendUrl: "", notify: { setLoading() {}, setError() {}, setSuccess() {} } });
  });
  afterEach(() => (globalThis.fetch = orig));

  // answers per path, so that one half of the scan can fail alone
  const routes = (answers) =>
    vi.fn((url) => {
      const { data, status } = answers[url.replace("/api/system/cleanup/", "")] || { data: [] };
      return json(data, status);
    });
  const volume = { data: [{ Type: "volume", ID: "v1", Name: "v1", Instance: "i", LabelKey: "k" }] };
  const noImages = { data: { tracked: [], untracked: [] } };
  const oneImage = { data: { tracked: [{ id: "sha256:a", refs: ["ptrxyz/chemotion:eln-2.0"], size: 1, reason: "r" }], untracked: [] } };
  const down = (error) => ({ data: { error }, status: 500 });

  it("stale resources: Loading…, then a table, then clean", async () => {
    const d = defer();
    globalThis.fetch = vi.fn((url) => (url.endsWith("/stale") ? d.promise : json(noImages.data)));
    render(CleanupPanel, { settings });
    const step = screen.getByTestId("resource-cleanup");
    expect(within(step).getByRole("status")).toHaveTextContent("Loading…");
    expect(within(step).queryByText(/No stale containers/)).toBeNull();
    d.resolve(new Response(JSON.stringify(volume.data), { status: 200 }));
    expect(await within(step).findByText("v1")).toBeInTheDocument();
    globalThis.fetch = routes({});
    await settings.fetchStaleResources();
    expect(await within(step).findByText(/No stale containers, volumes or networks found/)).toBeInTheDocument();
  });

  it("stale resources: a failure is not 'clean', and Try again reads it", async () => {
    globalThis.fetch = routes({ stale: down("docker down"), images: noImages });
    render(CleanupPanel, { settings });
    const step = screen.getByTestId("resource-cleanup");
    expect(await within(step).findByText(/The scan failed\. docker down/)).toBeInTheDocument();
    expect(within(step).queryByText(/No stale containers/)).toBeNull();
    globalThis.fetch = routes({});
    await fireEvent.click(within(step).getByRole("button", { name: "Try again" }));
    expect(await within(step).findByText(/No stale containers, volumes or networks found/)).toBeInTheDocument();
  });

  it("retired instances: ask to scan first, then say there are none", async () => {
    globalThis.fetch = routes({ images: noImages });
    render(CleanupPanel, { settings });
    expect(screen.getByTestId("retired-cleanup")).toHaveTextContent("Scan to list the retired instances.");
    await settings.fetchRetiredInstances();
    expect(await screen.findByText("No retired instances.")).toBeInTheDocument();
  });

  it("images: a failure shows beside the stale resources, and Try again reads them", async () => {
    globalThis.fetch = routes({ stale: volume, images: down("no docker") });
    render(CleanupPanel, { settings });
    const images = screen.getByTestId("image-cleanup");
    expect(await within(images).findByText(/The scan failed\. no docker/)).toBeInTheDocument();
    expect(images).not.toHaveTextContent("No unused Chemotion images found.");
    expect(await within(screen.getByTestId("resource-cleanup")).findByText("v1")).toBeInTheDocument();

    globalThis.fetch = routes({ images: noImages });
    await fireEvent.click(within(images).getByRole("button", { name: "Try again" }));
    expect(await within(images).findByText("No unused Chemotion images found.")).toBeInTheDocument();
    expect(globalThis.fetch).toHaveBeenCalledTimes(1);
  });

  it("stale resources: a failure shows beside the images", async () => {
    globalThis.fetch = routes({ stale: down("volume ls failed"), images: oneImage });
    render(CleanupPanel, { settings });
    expect(await within(screen.getByTestId("resource-cleanup")).findByText(/The scan failed\. volume ls failed/)).toBeInTheDocument();
    expect(await within(screen.getByTestId("image-cleanup")).findByRole("checkbox", { name: "ptrxyz/chemotion:eln-2.0" })).toBeChecked();
  });

  it("telemetry: Loading…, then the state; a failure offers Try again", async () => {
    const d = defer();
    globalThis.fetch = vi.fn(() => d.promise);
    render(TelemetryPanel, { settings });
    const card = screen.getByTestId("telemetry-card");
    expect(within(card).getByRole("status")).toHaveTextContent("Loading…");
    d.resolve(new Response(JSON.stringify({ state: { enabled: false, endpointSet: true }, registerAvailable: false }), { status: 200 }));
    expect(await within(card).findByText("Off")).toBeInTheDocument();
    expect(within(card).queryByText("Loading…")).toBeNull();

    globalThis.fetch = vi.fn(() => json({ error: "nope" }, 500));
    const s2 = createSettingsState({ backendUrl: "", notify: { setLoading() {}, setError() {}, setSuccess() {} } });
    const { container } = render(TelemetryPanel, { settings: s2 });
    expect(await within(container).findByText(/The telemetry state could not be loaded\. nope/)).toBeInTheDocument();
    globalThis.fetch = vi.fn(() => json({ state: { enabled: true, endpointSet: true } }));
    await fireEvent.click(within(container).getByRole("button", { name: "Try again" }));
    expect(await within(container).findByText("On")).toBeInTheDocument();
  });

  it("proxy and web tool badges: Loading…, then the status; a failure says so with Try again", async () => {
    const d = defer();
    globalThis.fetch = vi.fn(() => d.promise);
    render(PluginsView, { settings, tools: null });
    settings.fetchTools();
    expect((await screen.findAllByText("Loading…")).length).toBeGreaterThan(0);
    d.resolve(new Response(JSON.stringify({ status: "Running" }), { status: 200 }));
    await vi.waitFor(() => expect(screen.queryAllByText("Loading…")).toHaveLength(0));
    expect(screen.getAllByText("Running").length).toBeGreaterThan(0);

    globalThis.fetch = vi.fn(() => json({ error: "bad" }, 500));
    await settings.fetchTools();
    expect((await screen.findAllByText(/The status could not be read\. bad/)).length).toBeGreaterThan(0);
    expect(screen.getAllByRole("button", { name: "Try again" }).length).toBeGreaterThan(0);
  });
});
