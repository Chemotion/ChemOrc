import { render, screen, fireEvent, waitFor } from "@testing-library/svelte";
import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import { tick } from "svelte";
import ServicesPage from "./ServicesPage.svelte";
import AskDialog from "../components/AskDialog.svelte";
import { createServiceSwitches } from "../state/service-switches.svelte.js";
import { selectedInstance, selectedInstanceStatus, selectedInstanceUpgradeRequired } from "../state/app-state.js";

const json = (data) => Promise.resolve(new Response(JSON.stringify(data), { status: 200 }));

const notify = { setError: vi.fn(), setSuccess: vi.fn(), setLoading: vi.fn() };
const switchesOf = (restart = async () => true) => createServiceSwitches({ notify, getInstance: () => "first", restart });

beforeEach(() => {
  globalThis.fetch = vi.fn((url) => json(url.endsWith("/services") ? [] : { targets: [] }));
  selectedInstance.set("first");
  selectedInstanceUpgradeRequired.set("");
  selectedInstanceStatus.set("Up");
});
afterEach(() => {
  vi.unstubAllGlobals();
  selectedInstanceUpgradeRequired.set("");
});

describe("the Services page", () => {
  it("shows the services of the selected instance and follows another selection", async () => {
    render(ServicesPage, { switches: switchesOf() });
    expect(screen.getByRole("heading", { name: "Services of first", level: 2 })).toBeInTheDocument();
    expect(await screen.findByText("There are no services.")).toBeInTheDocument();
    selectedInstance.set("second");
    await tick();
    expect(screen.getByRole("heading", { name: "Services of second", level: 2 })).toBeInTheDocument();
    expect(globalThis.fetch).toHaveBeenCalledWith("/api/instances/second/services");
  });

  it("reads the services again with the Refresh beside its heading", async () => {
    render(ServicesPage, { switches: switchesOf() });
    await screen.findByText("There are no services.");
    const refresh = screen.getByRole("button", { name: "Refresh" });
    expect(refresh.closest(".page-head")).toContainElement(screen.getByRole("heading", { name: "Services of first" }));
    await waitFor(() => expect(refresh).toBeEnabled());
    globalThis.fetch.mockClear();
    await fireEvent.click(refresh);
    expect(refresh).toBeDisabled();
    await waitFor(() => expect(refresh).toBeEnabled());
    expect(globalThis.fetch.mock.calls.filter(([url]) => url.endsWith("/services"))).toHaveLength(1);
  });

  it("says that no instance is selected", () => {
    selectedInstance.set("");
    render(ServicesPage, { switches: switchesOf(), onNewInstance() {} });
    expect(screen.getByTestId("no-instance")).toHaveTextContent("to see and change its services");
    expect(globalThis.fetch).not.toHaveBeenCalled();
  });

  it("offers nothing to change on an instance that needs an upgrade", () => {
    selectedInstanceUpgradeRequired.set("ELN 3: upgrade first");
    render(ServicesPage, { switches: switchesOf() });
    expect(screen.getByRole("alert")).toHaveTextContent("ELN 3: upgrade first");
    expect(screen.queryByRole("button", { name: "Refresh" })).toBeNull();
    expect(globalThis.fetch).not.toHaveBeenCalled();
  });
});

describe("switching services of a running instance", () => {
  const service = (name, enabled, more = {}) => ({ name, enabled, source: enabled ? "here" : "off", optional: name !== "eln", image: name, default_image: name, options: [], runtime: { state: enabled ? "running" : "" }, ...more });
  let on; // what the server has
  let refuse; // the service whose switch fails
  let lost; // the answer to a change does not arrive
  // the services of each request that changed some
  const changes = () => globalThis.fetch.mock.calls.filter(([url]) => url.endsWith("/services/sources")).map(([, options]) => Object.keys(JSON.parse(options.body).services));
  const switchOf = (name) => screen.getByRole("checkbox", { name: `Service ${name} on` });
  const button = (name) => screen.queryByRole("button", { name });
  const APPLY = "Restart ELN to Apply Changes";

  beforeEach(() => {
    on = { spectra: true, converter: false };
    refuse = "";
    lost = false;
    vi.clearAllMocks();
    globalThis.fetch = vi.fn((url, options) => {
      if (url.endsWith("/services"))
        return json([service("eln", true), service("spectra", on.spectra), service("msconvert", on.spectra, { goes_with: "spectra" }), service("converter", on.converter)]);
      const { services } = JSON.parse(options.body); // all or none
      if (refuse in services) return Promise.resolve(new Response(JSON.stringify({ error: "compose is locked" }), { status: 500 }));
      for (const [name, use] of Object.entries(services)) on[name] = use.source === "here";
      return lost ? Promise.reject(new Error("connection lost")) : json({ services: {} });
    });
  });

  async function open(restart) {
    const switches = switchesOf(restart);
    render(AskDialog);
    render(ServicesPage, { switches });
    await screen.findByRole("checkbox", { name: "Service spectra on" });
    await waitFor(() => expect(button("Refresh")).toBeEnabled());
    return switches;
  }

  it("a click is only noted, and a second one takes it back", async () => {
    await open();
    await fireEvent.click(switchOf("converter"));
    expect(switchOf("converter")).toBePartiallyChecked();
    expect(switchOf("converter").closest(".switch")).toHaveClass("pending");
    expect(screen.getByText("on this computer after the restart")).toBeInTheDocument();
    const names = screen.getAllByRole("button").map((b) => b.textContent);
    expect(names.indexOf(APPLY)).toBe(names.indexOf("Discard Changes") - 1);
    expect(button("Refresh")).toBeNull();
    await fireEvent.click(switchOf("converter"));
    expect(switchOf("converter")).not.toBePartiallyChecked();
    expect(switchOf("converter")).not.toBeChecked();
    expect(button("Refresh")).toBeEnabled();
    expect(button(APPLY)).toBeNull();
    expect(changes()).toEqual([]);
  });

  it("a service that goes with another has no switch and follows it", async () => {
    await open();
    expect(screen.queryByRole("checkbox", { name: "Service msconvert on" })).toBeNull();
    expect(screen.queryByRole("checkbox", { name: "Service eln on" })).toBeNull();
    await fireEvent.click(switchOf("spectra"));
    expect(screen.getAllByText("off after the restart")).toHaveLength(2);
  });

  it("applies all of them, then restarts once", async () => {
    const restart = vi.fn(async () => {
      expect(on).toEqual({ spectra: false, converter: true });
      return true;
    });
    await open(restart);
    await fireEvent.click(switchOf("spectra"));
    await fireEvent.click(switchOf("converter"));
    await fireEvent.click(button(APPLY));
    await waitFor(() => expect(button("Refresh")).toBeEnabled());
    expect(changes()).toEqual([["spectra", "converter"]]);
    expect(restart).toHaveBeenCalledTimes(1);
    expect(switchOf("converter")).toBeChecked();
    expect(switchOf("spectra")).not.toBeChecked();
  });

  it("Discard Changes drops them and reads the services again", async () => {
    await open();
    await fireEvent.click(switchOf("converter"));
    globalThis.fetch.mockClear();
    await fireEvent.click(button("Discard Changes"));
    await waitFor(() => expect(button("Refresh")).toBeEnabled());
    expect(switchOf("converter")).not.toBePartiallyChecked();
    expect(globalThis.fetch.mock.calls.map(([url]) => url)).toEqual(["/api/instances/first/services"]);
  });

  it("a refused switch changes and restarts nothing", async () => {
    const restart = vi.fn(async () => true);
    await open(restart);
    await fireEvent.click(switchOf("spectra"));
    await fireEvent.click(switchOf("converter"));
    refuse = "converter";
    await fireEvent.click(button(APPLY));
    await waitFor(() => expect(notify.setError).toHaveBeenCalledWith("compose is locked"));
    expect(restart).not.toHaveBeenCalled();
    await waitFor(() => expect(button("Discard Changes")).toBeEnabled());
    expect(on).toEqual({ spectra: true, converter: false });
    await fireEvent.click(button("Discard Changes"));
    await waitFor(() => expect(button("Refresh")).toBeEnabled());
    expect(changes()).toHaveLength(1);
  });

  it("discarding takes back a change whose answer was lost", async () => {
    await open(vi.fn(async () => true));
    await fireEvent.click(switchOf("spectra"));
    lost = true;
    await fireEvent.click(button(APPLY));
    await waitFor(() => expect(notify.setError).toHaveBeenCalledWith("Request failed: connection lost"));
    await waitFor(() => expect(button("Discard Changes")).toBeEnabled());
    expect(on.spectra).toBe(false);
    lost = false;
    await fireEvent.click(button("Discard Changes"));
    await waitFor(() => expect(on.spectra).toBe(true));
  });

  it("discarding again takes back what a failed discard left", async () => {
    on.converter = true;
    await open(vi.fn(async () => false)); // the restart fails: both are written
    await fireEvent.click(switchOf("spectra"));
    await fireEvent.click(switchOf("converter"));
    await fireEvent.click(button(APPLY));
    await waitFor(() => expect(button("Discard Changes")).toBeEnabled());
    expect(on).toEqual({ spectra: false, converter: false });
    refuse = "converter";
    await fireEvent.click(button("Discard Changes"));
    await waitFor(() => expect(notify.setError).toHaveBeenCalledWith("compose is locked"));
    await waitFor(() => expect(button("Discard Changes")).toBeEnabled());
    refuse = "";
    await fireEvent.click(button("Discard Changes"));
    await waitFor(() => expect(on).toEqual({ spectra: true, converter: true }));
  });

  it("stays noted after a restart that failed, and is not sent twice", async () => {
    const restart = vi.fn().mockResolvedValueOnce(false).mockResolvedValueOnce(true);
    await open(restart);
    await fireEvent.click(switchOf("converter"));
    await fireEvent.click(button(APPLY));
    await waitFor(() => expect(button(APPLY)).toBeEnabled());
    expect(switchOf("converter")).toBePartiallyChecked();
    await fireEvent.click(button(APPLY));
    await waitFor(() => expect(button("Refresh")).toBeEnabled());
    expect(changes()).toEqual([["converter"]]);
    expect(restart).toHaveBeenCalledTimes(2);
  });

  it("leaving asks: go back, discard, or restart", async () => {
    const restart = vi.fn(async () => true);
    const switches = await open(restart);
    expect(await switches.mayLeave()).toBe(true);
    const answer = async (name) => {
      await fireEvent.click(switchOf("converter"));
      const may = switches.mayLeave();
      const dialog = await screen.findByRole("dialog", { name: "Services Were Changed" });
      expect([...dialog.querySelectorAll(".modal-footer button")].map((b) => b.textContent)).toEqual(["Go Back", "Discard Changes", APPLY]);
      await fireEvent.click([...dialog.querySelectorAll("button")].find((b) => b.textContent === name));
      return may;
    };
    expect(await answer("Go Back")).toBe(false);
    expect(switchOf("converter")).toBePartiallyChecked();
    await fireEvent.click(switchOf("converter")); // back to nothing noted
    expect(await answer("Discard Changes")).toBe(true);
    expect(changes()).toEqual([]);
    await waitFor(() => expect(button("Refresh")).toBeEnabled());
    expect(await answer(APPLY)).toBe(true);
    expect(changes()).toEqual([["converter"]]);
    expect(restart).toHaveBeenCalledTimes(1);
  });

  it("switches at once while the instance is off", async () => {
    selectedInstanceStatus.set("Exited");
    globalThis.fetch = vi.fn((url) => json(url.endsWith("/services") ? [service("converter", on.converter)] : { source: "here" }));
    await openOff();
    await fireEvent.click(switchOf("converter"));
    await waitFor(() => expect(globalThis.fetch.mock.calls.filter(([url]) => url.endsWith("/services/converter/source"))).toHaveLength(1));
    expect(button("Refresh")).toBeInTheDocument();
  });
  async function openOff() {
    render(ServicesPage, { switches: switchesOf() });
    await screen.findByRole("checkbox", { name: "Service converter on" });
  }
});
