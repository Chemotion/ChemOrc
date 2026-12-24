import { mount, unmount, tick } from "svelte";
import { render, screen, fireEvent, waitFor } from "@testing-library/svelte";
import { describe, it, expect, beforeEach, vi } from "vitest";
import InstanceView from "./InstanceView.svelte";
import { selectedInstance, selectedInstanceStatus, selectedInstanceUpgradeRequired, loading } from "../state/app-state.js";

describe("address entry of the Instance page", () => {
  beforeEach(() => {
    globalThis.fetch = vi.fn(() => Promise.resolve({ ok: true, status: 200, json: () => Promise.resolve({ ok: true, reason: "" }) }));
    selectedInstance.set("inst");
    selectedInstanceStatus.set("Up");
    selectedInstanceUpgradeRequired.set("");
    loading.set(false);
  });

  it("changes the address only when it was edited, and sends the trimmed value", async () => {
    const changed = vi.fn();
    const component = mount(InstanceView, {
      target: document.body,
      props: { address: "http://localhost:4000", onSetAddress: changed }
    });
    const field = screen.getByLabelText("Access address");
    const button = screen.getByRole("button", { name: "Change" });
    expect(field.value).toBe("http://localhost:4000");
    expect(button.disabled).toBe(true);
    await fireEvent.input(field, { target: { value: "  https://eln.example.org " } });
    // the address is checked after a pause in the typing
    expect(button.disabled).toBe(true);
    await waitFor(() => expect(button.disabled).toBe(false));
    await fireEvent.click(button);
    expect(changed).toHaveBeenCalledWith("https://eln.example.org");
    unmount(component);
  });

  it("is locked while the address is unknown or the instance needs an upgrade", async () => {
    const component = mount(InstanceView, { target: document.body, props: { address: "" } });
    expect(screen.getByLabelText("Access address").disabled).toBe(true);
    unmount(component);
    const locked = mount(InstanceView, {
      target: document.body,
      props: { address: "http://localhost:4000" }
    });
    selectedInstanceUpgradeRequired.set("ELN 3: upgrade first");
    await tick();
    expect(screen.getByLabelText("Access address").disabled).toBe(true);
    unmount(locked);
  });
});

describe("the address field of the Instance page", () => {
  beforeEach(() => {
    globalThis.fetch = vi.fn(() => Promise.resolve({ ok: true, status: 200, json: () => Promise.resolve({ ok: true, reason: "" }) }));
    selectedInstance.set("inst");
    selectedInstanceStatus.set("Up");
    selectedInstanceUpgradeRequired.set("");
    loading.set(false);
  });

  it("keeps what is typed until the instance's address changes", async () => {
    const view = render(InstanceView, { address: "http://localhost:4000" });
    const field = screen.getByLabelText("Access address");
    await fireEvent.input(field, { target: { value: "https://eln.example.org" } });
    await view.rerender({ address: "http://localhost:4000", proxyType: "nginx" });
    expect(field.value).toBe("https://eln.example.org");
    await view.rerender({ address: "http://localhost:4100" });
    expect(field.value).toBe("http://localhost:4100");
  });
});
