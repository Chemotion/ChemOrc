import "@testing-library/jest-dom";
import { render, screen, fireEvent } from "@testing-library/svelte";
import { describe, it, expect, beforeEach, vi } from "vitest";
import { tick } from "svelte";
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

  const services = [
    { name: "eln", enabled: true, source: "here" },
    { name: "spectra", enabled: false, source: "elsewhere", optional: true },
    { name: "msconvert", enabled: false, source: "elsewhere", optional: true, goes_with: "spectra" },
    { name: "converter", enabled: false, source: "off", optional: true }
  ];
  const fact = () => screen.getByTitle("Open the Services page");

  it("counts the optional services the ELN uses, and leads to them", async () => {
    const onOpen = vi.fn();
    const view = render(InstanceView, { props: { services: [], fetches: { services: { loading: true, error: "" } }, onOpenServices: onOpen } });
    expect(fact()).toHaveTextContent("–");
    await view.rerender({ services });
    expect(fact()).toHaveTextContent("1 of 2");
    await fireEvent.click(fact());
    expect(onOpen).toHaveBeenCalled();
  });

  it("services that could not be read have no count but Try again", async () => {
    const onRetry = vi.fn();
    render(InstanceView, { props: { services, fetches: { services: { loading: false, error: "docker down" } }, onretry: onRetry } });
    expect(fact()).toHaveTextContent("–");
    await fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(onRetry).toHaveBeenCalledWith("services");
  });

  it("tells the page's owner what each operation asks for", async () => {
    selectedInstanceStatus.set("Exited");
    const asked = [];
    const names = ["onPerformAction", "onPingInstance", "onOpenUpgradeModal", "onOpenPatchModal", "onOpenDuplicateModal", "onOpenRollbackModal",
      "onResetVolumeConfirm", "onRemoveInstanceConfirm", "onSetPrivileges", "onSetNetworks", "onSetProxyRouting", "onConfirmDeleteConfig"];
    const callbacks = Object.fromEntries(names.map((name) => [name, (...args) => asked.push([name, ...args])]));
    render(InstanceView, {
      envFile: { name: ".env", kind: "env", exists: true },
      privileges: { level: "standard" },
      networks: { mode: "shared" },
      address: "https://eln.example.org",
      addressRouting: { routed: true, noProxy: false },
      proxyType: "nginx",
      ...callbacks
    });
    const click = (name, role = "button") => fireEvent.click(screen.getByRole(role, { name }));
    await click("Start");
    selectedInstanceStatus.set("Up");
    await tick();
    for (const name of ["Stop", "Restart", "Ping", "Upgrade", "Patch", "Duplicate", "Restore from Backup", "Restore", "Reset ELN's code", "Remove Instance"]) {
      await click(name);
    }
    await click("Minimal privileges", "checkbox");
    await click("Per-link networks", "checkbox");
    await click("Through the reverse proxy (nginx)", "checkbox");
    expect(asked).toEqual([
      ["onPerformAction", "start"],
      ["onPerformAction", "stop"],
      ["onPerformAction", "restart"],
      ["onPingInstance"],
      ["onOpenUpgradeModal"],
      ["onOpenPatchModal"],
      ["onOpenDuplicateModal"],
      ["onOpenRollbackModal"],
      ["onConfirmDeleteConfig", ".env"],
      ["onResetVolumeConfirm"],
      ["onRemoveInstanceConfirm"],
      ["onSetPrivileges", "minimal"],
      ["onSetNetworks", "per-link"],
      ["onSetProxyRouting", false]
    ]);
  });

  it("has the .env among the operations", async () => {
    const onEdit = vi.fn();
    const view = render(InstanceView, { props: { envFile: null, onOpenConfigEditor: onEdit } });
    const entry = () => screen.getByText("Settings File (.env)").closest("li");
    const button = (name) => [...entry().querySelectorAll("button.btn")].find((b) => b.textContent === name);
    expect(button("Edit")).toBeDisabled();
    await view.rerender({ envFile: { name: ".env", kind: "env", exists: false, purpose: "E-mail and such" } });
    expect(entry()).toHaveTextContent("E-mail and such");
    expect(entry()).toHaveTextContent("Image's file");
    expect(button("Restore")).toBeUndefined();
    await fireEvent.click(button("Edit"));
    expect(onEdit).toHaveBeenCalledWith({ name: ".env", kind: "env" });
    await view.rerender({ envFile: { name: ".env", kind: "env", exists: true } });
    expect(button("Restore")).toBeEnabled();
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
    const c = createPrivilegesController({ notify, bindings });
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
    const c = createPrivilegesController({ notify, bindings });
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
    const c = createServicesConfigsController({ notify, bindings });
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
    const c = createServicesConfigsController({ notify, bindings });
    globalThis.fetch = vi.fn((url) => (url.endsWith("/sections") ? json({ error: "no sections" }, 500) : json({ a: 1 })));
    await c.openConfigEditor("i", "config/converter.yml", "converter");
    expect(states.at(-1)).toEqual({ loading: false, error: "no sections" });
    expect(bindings.setStructuredConfigData).not.toHaveBeenCalled();
    expect(bindings.setStructuredSections).not.toHaveBeenCalled();
  });

  it("the editor shows Loading… and, after a failure, Try again", async () => {
    const onRetry = vi.fn();
    const view = render(ConfigEditorModal, {
      props: { show: true, selectedInstance: "i", selectedConfigName: "x.yml", configs: [], fetchState: { loading: true, error: "" }, onretry: onRetry }
    });
    expect(screen.getByRole("status")).toHaveTextContent("Loading…");
    expect(screen.queryByRole("button", { name: "Add key" })).toBeNull();
    await view.rerender({ fetchState: { loading: false, error: "gone" } });
    expect(screen.getByText(/The file could not be read\. gone/)).toBeInTheDocument();
    await fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(onRetry).toHaveBeenCalled();
  });
});
