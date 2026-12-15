import "@testing-library/jest-dom";
import { render, screen, fireEvent } from "@testing-library/svelte";
import { describe, it, expect, beforeEach, vi } from "vitest";
import InstanceView from "./InstanceView.svelte";
import ConfigEditorModal from "../components/modals/ConfigEditorModal.svelte";
import { createServicesConfigsController } from "../state/services-configs.js";
import { createPrivilegesController } from "../state/privileges.js";
import { selectedInstance, selectedInstanceStatus } from "../state/app-state.js";

const json = (data, status = 200) => Promise.resolve(new Response(JSON.stringify(data), { status }));
const notify = { setLoading() {}, setError() {}, setSuccess() {} };

describe("the Instance page states", () => {
  beforeEach(() => {
    selectedInstance.set("inst");
    selectedInstanceStatus.set("Up");
  });

  it("services block: Loading…, empty sentence, failed with Try again", async () => {
    const onRetry = vi.fn();
    const view = render(InstanceView, {
      props: { mergedItems: [], fetches: { services: { loading: true, error: "" } } },
      events: { retry: (e) => onRetry(e.detail) }
    });
    expect(screen.getAllByRole("status")[0]).toHaveTextContent("Loading…");
    expect(screen.queryByText(/No services or configurations/)).toBeNull();
    await view.rerender({ fetches: { services: { loading: false, error: "" } } });
    expect(screen.getByText(/No services or configurations configured or retrieved/)).toBeInTheDocument();
    await view.rerender({ fetches: { services: { loading: false, error: "docker down" } } });
    expect(screen.getByText(/The services and configurations could not be listed\. docker down/)).toBeInTheDocument();
    expect(screen.queryByText(/No services or configurations/)).toBeNull();
    await fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(onRetry).toHaveBeenCalledWith({ area: "services" });
  });

  it("keeps the services listed while they are refreshed", () => {
    render(InstanceView, {
      mergedItems: [{ displayName: "spectra", serviceName: "spectra", enabled: true }],
      fetches: { services: { loading: true, error: "" } }
    });
    expect(screen.getByText("spectra")).toBeInTheDocument();
  });

  it("the privileges setting says Loading… then fails with Try again", async () => {
    const view = render(InstanceView, { privileges: null, fetches: { privileges: { loading: true, error: "" } } });
    expect(screen.getAllByText("Loading…").length).toBeGreaterThan(0);
    await view.rerender({ fetches: { privileges: { loading: false, error: "no api" } } });
    expect(screen.getByText(/Could not be read: no api/)).toBeInTheDocument();
  });
});

describe("controllers report their fetch state and drop stale answers", () => {
  it("privileges: loading, data, then a failure keeps the earlier value untouched", async () => {
    const states = [];
    const bindings = { setPrivileges: vi.fn(), setFetchState: (a, s) => states.push([a, s]) };
    const c = createPrivilegesController({ backendUrl: "", notify, bindings });
    globalThis.fetch = vi.fn(() => json({ level: "minimal" }));
    await c.fetchPrivileges("i");
    expect(states[0]).toEqual(["privileges", { loading: true, error: "" }]);
    expect(bindings.setPrivileges).toHaveBeenCalledWith({ level: "minimal" });
    globalThis.fetch = vi.fn(() => json({ error: "bad" }, 500));
    await c.fetchPrivileges("i");
    expect(states.at(-1)).toEqual(["privileges", { loading: false, error: "bad" }]);
    expect(bindings.setPrivileges).toHaveBeenCalledTimes(1);
  });

  it("a reset drops the answer of the former instance", async () => {
    let resolve;
    globalThis.fetch = vi.fn(() => new Promise((r) => (resolve = r)));
    const bindings = { setPrivileges: vi.fn(), setFetchState: vi.fn() };
    const c = createPrivilegesController({ backendUrl: "", notify, bindings });
    const p = c.fetchPrivileges("old");
    c.reset();
    resolve(new Response(JSON.stringify({ level: "minimal" }), { status: 200 }));
    await p;
    expect(bindings.setPrivileges).not.toHaveBeenCalled();
  });

  it("the config editor opens at once in loading, then gets its content, or the failure", async () => {
    const states = [];
    let resolve;
    const bindings = {
      setSelectedConfigName() {},
      setStructuredConfigData: vi.fn(),
      setStructuredImageKeys: vi.fn(),
      setStructuredSections: vi.fn(),
      setShowConfigEditorModal: vi.fn(),
      setConfigFetch: (v) => states.push(v)
    };
    const c = createServicesConfigsController({ backendUrl: "", notify, bindings });
    globalThis.fetch = vi.fn(() => new Promise((r) => (resolve = r)));
    const p = c.openConfigEditor("i", "config/converter.yml", "converter");
    expect(bindings.setShowConfigEditorModal).toHaveBeenCalledWith(true);
    expect(states[0]).toEqual({ loading: true, error: "" });
    resolve(new Response(JSON.stringify({ error: "denied" }), { status: 500 }));
    await p;
    expect(states.at(-1)).toEqual({ loading: false, error: "denied" });
    expect(bindings.setStructuredConfigData).not.toHaveBeenCalled();
    globalThis.fetch = vi.fn((url) => json(url.endsWith("/sections") ? { shared: { a: 1 }, production: {} } : { a: 1 }));
    await c.openConfigEditor("i", "config/converter.yml", "converter");
    expect(bindings.setStructuredConfigData).toHaveBeenCalledWith({ a: 1 });
    expect(bindings.setStructuredSections).toHaveBeenCalledWith({ shared: { a: 1 }, production: {} });
    expect(states.at(-1)).toEqual({ loading: false, error: "" });
  });

  it("a failed sections fetch is a failed open, never an empty form", async () => {
    const states = [];
    const bindings = {
      setSelectedConfigName() {},
      setStructuredConfigData: vi.fn(),
      setStructuredImageKeys: vi.fn(),
      setStructuredSections: vi.fn(),
      setShowConfigEditorModal: vi.fn(),
      setConfigFetch: (v) => states.push(v)
    };
    const c = createServicesConfigsController({ backendUrl: "", notify, bindings });
    globalThis.fetch = vi.fn((url) => (url.endsWith("/sections") ? json({ error: "no sections" }, 500) : json({ a: 1 })));
    await c.openConfigEditor("i", "config/converter.yml", "converter");
    expect(states.at(-1)).toEqual({ loading: false, error: "no sections" });
    expect(bindings.setStructuredConfigData).not.toHaveBeenCalled();
    expect(bindings.setStructuredSections).not.toHaveBeenCalled();
  });

  it("the editor shows Loading… and, after a failure, Try again", async () => {
    const onRetry = vi.fn();
    const view = render(ConfigEditorModal, {
      props: { show: true, selectedInstance: "i", selectedConfigName: "x.yml", configs: [], fetchState: { loading: true, error: "" } },
      events: { retry: onRetry }
    });
    expect(screen.getByRole("status")).toHaveTextContent("Loading…");
    expect(screen.queryByRole("button", { name: "Add key" })).toBeNull();
    await view.rerender({ fetchState: { loading: false, error: "gone" } });
    expect(screen.getByText(/The file could not be read\. gone/)).toBeInTheDocument();
    await fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(onRetry).toHaveBeenCalled();
  });
});
