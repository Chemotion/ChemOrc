import { render, screen, fireEvent } from "@testing-library/svelte";
import { describe, it, expect, vi } from "vitest";
import ConfigEditorModal from "./ConfigEditorModal.svelte";

const configs = [{ name: "config/spectra.yml", kind: "spectra", exists: true }];

function open(data) {
  const saved = vi.fn();
  const view = render(ConfigEditorModal, {
    props: {
      show: true,
      selectedInstance: "alpha",
      selectedConfigName: "config/spectra.yml",
      configs,
      structuredConfigData: data
    },
    events: { saveStructuredKey: (e) => saved(e.detail) }
  });
  return { saved, view };
}

describe("config editor edits", () => {
  it("keeps the word Infinity as text: JSON has no such number", async () => {
    const { saved } = open({ pool: 5 });
    const input = screen.getByLabelText("pool");
    await fireEvent.input(input, { target: { value: "Infinity" } });
    await fireEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(saved).toHaveBeenCalledWith(expect.objectContaining({ key: "pool", value: "Infinity" }));
  });

  it("keeps what is typed in other rows when the data is refreshed after one row was saved", async () => {
    const { view } = open({ a: "1", b: "2" });
    await fireEvent.input(screen.getByLabelText("b"), { target: { value: "typed but not saved" } });
    await view.rerender({ structuredConfigData: { a: "changed", b: "2" } });
    expect(screen.getByLabelText("a").value).toBe("changed");
    expect(screen.getByLabelText("b").value).toBe("typed but not saved");
  });
});
