import { mount, unmount, tick } from "svelte";
import { screen, fireEvent } from "@testing-library/svelte";
import { describe, it, expect, beforeEach, vi } from "vitest";
import InstanceView from "./InstanceView.svelte";
import { selectedInstance, selectedInstanceStatus, selectedInstanceUpgradeRequired, loading } from "../state/app-state.js";

describe("address entry of the Instance page", () => {
  beforeEach(() => {
    selectedInstance.set("inst");
    selectedInstanceStatus.set("Up");
    selectedInstanceUpgradeRequired.set("");
    loading.set(false);
  });

  it("changes the address only when it was edited, and sends the trimmed value", async () => {
    const changed = vi.fn();
    const component = mount(InstanceView, {
      target: document.body,
      props: { mergedItems: [], address: "http://localhost:4000" },
      events: { setAddress: (e) => changed(e.detail) }
    });
    const field = screen.getByLabelText("Access address");
    const button = screen.getByRole("button", { name: "Change" });
    expect(field.value).toBe("http://localhost:4000");
    expect(button.disabled).toBe(true);
    await fireEvent.input(field, { target: { value: "  https://eln.example.org " } });
    expect(button.disabled).toBe(false);
    await fireEvent.click(button);
    expect(changed).toHaveBeenCalledWith({ address: "https://eln.example.org" });
    unmount(component);
  });

  it("is locked while the address is unknown or the instance needs an upgrade", async () => {
    const component = mount(InstanceView, { target: document.body, props: { mergedItems: [], address: "" } });
    expect(screen.getByLabelText("Access address").disabled).toBe(true);
    unmount(component);
    const locked = mount(InstanceView, {
      target: document.body,
      props: { mergedItems: [], address: "http://localhost:4000" }
    });
    selectedInstanceUpgradeRequired.set("ELN 3: upgrade first");
    await tick();
    expect(screen.getByLabelText("Access address").disabled).toBe(true);
    unmount(locked);
  });
});
