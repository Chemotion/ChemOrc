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

  it("stale resources: Loading…, then a table, then clean", async () => {
    const d = defer();
    globalThis.fetch = vi.fn(() => d.promise);
    render(CleanupPanel, { settings });
    const step = screen.getAllByTestId("cleanup-step")[0];
    expect(within(step).getByRole("status")).toHaveTextContent("Loading…");
    expect(within(step).queryByText(/Your system is clean/)).toBeNull();
    d.resolve(new Response(JSON.stringify([{ Type: "volume", Name: "v1", Instance: "i", LabelKey: "k" }]), { status: 200 }));
    expect(await within(step).findByText("v1")).toBeInTheDocument();
    globalThis.fetch = vi.fn(() => json([]));
    await settings.fetchStaleResources();
    expect(await within(step).findByText(/Your system is clean/)).toBeInTheDocument();
  });

  it("stale resources: a failure is not 'clean', and Try again reads it", async () => {
    let fail = true;
    globalThis.fetch = vi.fn(() => (fail ? json({ error: "docker down" }, 500) : json([])));
    render(CleanupPanel, { settings });
    const step = screen.getAllByTestId("cleanup-step")[0];
    expect(await within(step).findByText(/The scan failed\. docker down/)).toBeInTheDocument();
    expect(within(step).queryByText(/Your system is clean/)).toBeNull();
    fail = false;
    await fireEvent.click(within(step).getByRole("button", { name: "Try again" }));
    expect(await within(step).findByText(/Your system is clean/)).toBeInTheDocument();
  });

  it("retired and images: ask to scan first, then loading, empty and failed", async () => {
    globalThis.fetch = vi.fn((url) => (url.includes("/stale") ? json([]) : json([])));
    render(CleanupPanel, { settings });
    expect(screen.getByTestId("retired-cleanup")).toHaveTextContent("Scan to list the retired instances.");
    expect(screen.getByTestId("image-cleanup")).toHaveTextContent("Scan to list the images.");
    await settings.fetchRetiredInstances();
    expect(await screen.findByText("No retired instances.")).toBeInTheDocument();

    globalThis.fetch = vi.fn(() => json({ error: "no docker" }, 500));
    await settings.fetchImageCandidates();
    expect(await within(screen.getByTestId("image-cleanup")).findByText(/The scan failed\. no docker/)).toBeInTheDocument();
    expect(screen.getByTestId("image-cleanup")).not.toHaveTextContent("No unused Chemotion images found.");

    globalThis.fetch = vi.fn(() => json({ tracked: [], untracked: [] }));
    await fireEvent.click(within(screen.getByTestId("image-cleanup")).getByRole("button", { name: "Try again" }));
    expect(await screen.findByText("No unused Chemotion images found.")).toBeInTheDocument();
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
