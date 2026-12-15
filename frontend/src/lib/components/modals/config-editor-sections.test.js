import { render, screen, fireEvent, within } from "@testing-library/svelte";
import { describe, it, expect, vi } from "vitest";
import ConfigEditorModal from "./ConfigEditorModal.svelte";
import { createServicesConfigsController } from "../../state/services-configs.js";

const configs = [{ name: "config/converter.yml", kind: "converter", exists: true }];

const shared = { url: "http://converter:4000/", timeout: 300, ext: [".aif", ".csv", ".jdx"] };
const production = { ext: [".aif", ".brml"] };

function open(props = {}) {
  const saved = [];
  const deleted = [];
  render(ConfigEditorModal, {
    props: {
      show: true,
      selectedInstance: "alpha",
      selectedConfigName: "config/converter.yml",
      configs,
      structuredConfigData: { ...shared, ...production },
      structuredSections: { shared, production },
      structuredImageKeys: ["ext", "url", "timeout"],
      structuredImageSections: { shared: ["ext", "url", "timeout"], production: ["ext"] },
      ...props
    },
    events: {
      saveStructuredKey: (e) => saved.push(e.detail),
      deleteStructuredKey: (e) => deleted.push(e.detail)
    }
  });
  return { saved, deleted };
}

describe("config editor with keys in both sections", () => {
  it("shows two groups with their hints", () => {
    open();
    expect(screen.getByRole("heading", { name: "Shared settings" })).toBeInTheDocument();
    expect(screen.getByText("Used unless production has its own value.")).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Production settings" })).toBeInTheDocument();
    expect(screen.getByText("These are the values the ELN uses.")).toBeInTheDocument();
    const groups = document.querySelectorAll(".structured-config-group");
    expect(groups).toHaveLength(2);
    expect(within(groups[0]).getByLabelText("url (shared)")).toBeInTheDocument();
    expect(within(groups[1]).queryByLabelText("url (production)")).toBeNull();
  });

  it("notes a shared key production has its own value for, only once", () => {
    open();
    const notes = screen.getAllByText("Not in effect: production has its own value.");
    expect(notes).toHaveLength(1);
    expect(notes[0].closest(".structured-config-item").textContent).toContain("ext");
  });

  it("gives the same key in both groups its own labels", () => {
    open();
    expect(screen.getByLabelText("ext (shared)")).not.toBe(screen.getByLabelText("ext (production)"));
    expect(screen.getByRole("button", { name: "Save ext (shared)" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Save ext (production)" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Reset ext (production)" })).toBeInTheDocument();
  });

  it("saves and resets a row in its own section", async () => {
    const { saved, deleted } = open();
    await fireEvent.input(screen.getByLabelText("timeout (shared)"), { target: { value: "600" } });
    await fireEvent.click(screen.getByRole("button", { name: "Save timeout (shared)" }));
    expect(saved.at(-1)).toMatchObject({ kind: "converter", key: "timeout", section: "shared", value: 600 });
    await fireEvent.click(screen.getByRole("button", { name: "Reset ext (production)" }));
    expect(deleted.at(-1)).toMatchObject({ key: "ext", section: "production" });
    await fireEvent.click(screen.getByRole("button", { name: "Reset ext (shared)" }));
    expect(deleted.at(-1)).toMatchObject({ key: "ext", section: "shared" });
  });

  it("offers Clear in a section whose image section lacks the key", () => {
    open({ structuredImageSections: { shared: ["url"], production: [] } });
    expect(screen.getByRole("button", { name: "Clear ext (production)" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Reset url (shared)" })).toBeInTheDocument();
  });

  it("adds a key in the section picked, production by default", async () => {
    const { saved } = open();
    const select = screen.getByLabelText("Section of the new key");
    expect(select.value).toBe("production");
    expect([...select.options].map((o) => o.textContent)).toEqual(["Production", "Shared"]);
    await fireEvent.input(screen.getByLabelText("New configuration key name"), { target: { value: "extra" } });
    await fireEvent.input(screen.getByLabelText("New configuration key value"), { target: { value: "7" } });
    await fireEvent.click(screen.getByRole("button", { name: "Add key" }));
    expect(saved.at(-1)).toMatchObject({ key: "extra", section: "production", value: 7 });
    await fireEvent.change(select, { target: { value: "shared" } });
    await fireEvent.input(screen.getByLabelText("New configuration key name"), { target: { value: "more" } });
    await fireEvent.click(screen.getByRole("button", { name: "Add key" }));
    expect(saved.at(-1)).toMatchObject({ key: "more", section: "shared", value: "" });
  });
});

describe("list values", () => {
  it("shows a list one entry per line and saves the lines as an array", async () => {
    const { saved } = open();
    const box = screen.getByLabelText("ext (production)");
    expect(box.tagName).toBe("TEXTAREA");
    expect(box.value).toBe(".aif\n.brml");
    await fireEvent.input(box, { target: { value: " .aif \n\n.cif\n  \n" } });
    await fireEvent.click(screen.getByRole("button", { name: "Save ext (production)" }));
    expect(saved.at(-1).value).toEqual([".aif", ".cif"]);
  });

  it("saves an emptied list as []", async () => {
    const { saved } = open();
    await fireEvent.input(screen.getByLabelText("ext (production)"), { target: { value: "" } });
    await fireEvent.click(screen.getByRole("button", { name: "Save ext (production)" }));
    expect(saved.at(-1).value).toEqual([]);
  });

  it("keeps a list of numbers numbers, and one of strings strings", async () => {
    const { saved } = open({
      structuredSections: { shared: { ports: [1, 2], names: ["1", "2"] }, production: { x: "y" } }
    });
    await fireEvent.input(screen.getByLabelText("ports (shared)"), { target: { value: "1\n2\n3" } });
    await fireEvent.click(screen.getByRole("button", { name: "Save ports (shared)" }));
    expect(saved.at(-1).value).toEqual([1, 2, 3]);
    await fireEvent.input(screen.getByLabelText("names (shared)"), { target: { value: "1\n2\n3" } });
    await fireEvent.click(screen.getByRole("button", { name: "Save names (shared)" }));
    expect(saved.at(-1).value).toEqual(["1", "2", "3"]);
  });

  it("keeps a list of mappings as JSON text", async () => {
    const list = [{ name: "a" }];
    const { saved } = open({
      structuredConfigData: { jobs: list },
      structuredSections: { shared: {}, production: { jobs: list } }
    });
    const field = screen.getByLabelText("jobs");
    expect(field.tagName).toBe("INPUT");
    expect(field.value).toBe('[{"name":"a"}]');
    await fireEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(saved.at(-1).value).toBe('[{"name":"a"}]');
  });
});

describe("a file with keys in one section only", () => {
  const props = {
    structuredConfigData: { url: "http://x/", ext: [".a"] },
    structuredSections: { shared: {}, production: { url: "http://x/", ext: [".a"] } },
    structuredImageKeys: ["url"]
  };

  it("is one list, as before: no groups, no section select, plain labels", async () => {
    const { saved, deleted } = open(props);
    expect(document.querySelectorAll("h3")).toHaveLength(0);
    expect(screen.queryByLabelText("Section of the new key")).toBeNull();
    expect(screen.queryByText(/Not in effect/)).toBeNull();
    await fireEvent.input(screen.getByLabelText("url"), { target: { value: "http://y/" } });
    await fireEvent.click(screen.getAllByRole("button", { name: "Save" })[0]);
    expect(saved.at(-1)).toEqual({ kind: "converter", key: "url", section: null, value: "http://y/" });
    await fireEvent.click(screen.getByRole("button", { name: "Clear" }));
    expect(deleted.at(-1)).toMatchObject({ key: "ext", section: null });
  });

  it("works for a file without sections (null), like .env", async () => {
    const { saved } = open({ structuredConfigData: { A: "1" }, structuredSections: null, structuredImageKeys: null });
    await fireEvent.input(screen.getByLabelText("New configuration key name"), { target: { value: "B" } });
    await fireEvent.click(screen.getByRole("button", { name: "Add key" }));
    expect(saved.at(-1)).toMatchObject({ key: "B", section: null });
  });
});

describe("sending the section", () => {
  const ok = (body) => Promise.resolve({ ok: true, status: 200, json: () => Promise.resolve(body) });

  function controller() {
    const bindings = { setStructuredConfigData: vi.fn(), setStructuredSections: vi.fn() };
    const notify = { setLoading: vi.fn(), setError: vi.fn(), setSuccess: vi.fn() };
    globalThis.fetch = vi.fn((url) => ok(url.includes("/sections") ? { shared: { a: 1 }, production: {} } : { a: 1 }));
    return { bindings, c: createServicesConfigsController({ backendUrl: "", notify, bindings }) };
  }

  it("puts the section in the body of a set and the query of a delete, and refreshes both views", async () => {
    const { bindings, c } = controller();
    await c.setStructuredConfigValue("alpha", "converter", "ext", [".a"], "production");
    const post = globalThis.fetch.mock.calls.find(([, o]) => o && o.method === "POST");
    expect(JSON.parse(post[1].body)).toEqual({ key: "ext", value: [".a"], section: "production" });
    expect(bindings.setStructuredSections).toHaveBeenCalledWith({ shared: { a: 1 }, production: {} });
    await c.deleteStructuredConfigKey("alpha", "converter", "ext", "shared");
    expect(globalThis.fetch).toHaveBeenCalledWith("/api/instances/alpha/config/converter?key=ext&section=shared", { method: "DELETE" });
  });

  it("sends no section when there is none", async () => {
    const { c } = controller();
    await c.setStructuredConfigValue("alpha", "converter", "ext", "x", null);
    const post = globalThis.fetch.mock.calls.find(([, o]) => o && o.method === "POST");
    expect(JSON.parse(post[1].body)).toEqual({ key: "ext", value: "x" });
    await c.deleteStructuredConfigKey("alpha", "converter", "ext");
    expect(globalThis.fetch).toHaveBeenCalledWith("/api/instances/alpha/config/converter?key=ext", { method: "DELETE" });
  });
});
