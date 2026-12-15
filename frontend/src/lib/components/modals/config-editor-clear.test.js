import { render, screen } from "@testing-library/svelte";
import { describe, it, expect, vi } from "vitest";
import ConfigEditorModal from "./ConfigEditorModal.svelte";
import { createServicesConfigsController } from "../../state/services-configs.js";

const configs = [{ name: "config/spectra.yml", kind: "spectra", exists: true }];

function open(props) {
  render(ConfigEditorModal, {
    show: true,
    selectedInstance: "alpha",
    selectedConfigName: "config/spectra.yml",
    configs,
    structuredConfigData: { chemspectra: { url: "http://spectra/" }, mine: "x" },
    ...props
  });
}

describe("config editor Reset and Clear", () => {
  it("offers Reset for a key the image's file has and Clear for one it doesn't", () => {
    open({ structuredImageKeys: ["chemspectra.url"] });
    const row = (key) => screen.getByLabelText(key).closest(".structured-config-row");
    expect(row("chemspectra.url").textContent).toContain("Reset");
    expect(row("chemspectra.url").textContent).not.toContain("Clear");
    expect(row("mine").textContent).toContain("Clear");
    expect(row("mine").textContent).not.toContain("Reset");
    expect(screen.getByRole("button", { name: "Clear" }).title).toMatch(/removes the key/i);
  });

  it("keeps Reset on every key while the image's keys are unknown", () => {
    open({ structuredImageKeys: null });
    expect(screen.getAllByRole("button", { name: "Reset" })).toHaveLength(2);
    expect(screen.queryByRole("button", { name: "Clear" })).toBeNull();
  });
});

describe("opening the structured editor", () => {
  const answers = (imageKeys) => (url) => {
    const body = url.endsWith("/image-keys") ? imageKeys : { a: 1 };
    return Promise.resolve({ ok: body !== null, status: body === null ? 500 : 200, json: () => Promise.resolve(body) });
  };

  async function openEditor(imageKeys) {
    globalThis.fetch = vi.fn(answers(imageKeys));
    const bindings = {
      setSelectedConfigName: vi.fn(),
      setStructuredConfigData: vi.fn(),
      setStructuredImageKeys: vi.fn(),
      setShowConfigEditorModal: vi.fn()
    };
    const notify = { setLoading: vi.fn(), setError: vi.fn(), setSuccess: vi.fn() };
    const c = createServicesConfigsController({ backendUrl: "", notify, bindings });
    await c.openConfigEditor("alpha", "config/spectra.yml", "spectra");
    return { bindings, notify };
  }

  it("fetches the keys the image's file has along with the config", async () => {
    const { bindings } = await openEditor({ keys: ["a"] });
    expect(bindings.setStructuredImageKeys).toHaveBeenCalledWith(["a"]);
    expect(bindings.setShowConfigEditorModal).toHaveBeenCalledWith(true);
    expect(globalThis.fetch).toHaveBeenCalledWith("/api/instances/alpha/config/spectra/image-keys");
  });

  it("still opens, with Reset on every key, when the image's keys can't be read", async () => {
    const { bindings, notify } = await openEditor(null);
    expect(bindings.setStructuredImageKeys).toHaveBeenCalledWith(null);
    expect(bindings.setShowConfigEditorModal).toHaveBeenCalledWith(true);
    expect(notify.setError).not.toHaveBeenCalledWith(expect.stringContaining("Failed"));
  });
});
