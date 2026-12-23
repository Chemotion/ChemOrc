import "@testing-library/jest-dom";
import { render, screen, fireEvent, within } from "@testing-library/svelte";
import { describe, it, expect, vi } from "vitest";
import InstanceSwitcher from "./InstanceSwitcher.svelte";

const props = (instances, selectedInstance = instances[0] || "") => ({
  instances,
  selectedInstance,
  onSelect: vi.fn(),
  onNew: vi.fn()
});

describe("the button beside the side bar's title", () => {
  for (const instances of [[], ["prod"]]) {
    it(`with ${instances.length} instance(s) is a ➕ that makes a new one at once`, async () => {
      const p = props(instances);
      render(InstanceSwitcher, p);
      const button = screen.getByRole("button", { name: "New instance" });
      expect(button).toHaveTextContent("➕");
      expect(button).not.toHaveAttribute("aria-expanded");
      await fireEvent.click(button);
      expect(p.onNew).toHaveBeenCalledTimes(1);
      expect(screen.queryByRole("group", { name: "Instances" })).toBeNull();
    });
  }

  it("becomes a 🔃 with the second instance, and a ➕ again without it", async () => {
    const p = props(["prod"]);
    const { rerender } = render(InstanceSwitcher, p);
    expect(screen.getByRole("button", { name: "New instance" })).toBeInTheDocument();
    await rerender({ ...p, instances: ["prod", "lab"] });
    const button = screen.getByRole("button", { name: "Switch instance" });
    expect(button).toHaveTextContent("🔃");
    expect(button).toHaveAttribute("aria-expanded", "false");
    await rerender(p);
    expect(screen.queryByRole("button", { name: "Switch instance" })).toBeNull();
  });

  it("lists a single instance that is not selected, so that it can be chosen", async () => {
    const p = { ...props(["prod"]), selectedInstance: "" };
    const { rerender } = render(InstanceSwitcher, p);
    await fireEvent.click(screen.getByRole("button", { name: "Switch instance" }));
    await fireEvent.click(screen.getByRole("button", { name: "prod" }));
    expect(p.onSelect).toHaveBeenCalledWith("prod");
    await rerender({ ...p, selectedInstance: "prod" });
    expect(screen.getByRole("button", { name: "New instance" })).toHaveTextContent("➕");
  });

  it("lists the instances, the selected one marked, and switches to the one chosen", async () => {
    const p = props(["prod", "lab"]);
    render(InstanceSwitcher, p);
    const button = screen.getByRole("button", { name: "Switch instance" });
    await fireEvent.click(button);
    expect(button).toHaveAttribute("aria-expanded", "true");
    const list = screen.getByRole("group", { name: "Instances" });
    expect(within(list).getAllByRole("button").map((b) => b.textContent)).toEqual(["prod", "lab", "New instance"]);
    expect(within(list).getByRole("button", { name: "prod" })).toHaveAttribute("aria-current", "true");
    await fireEvent.click(within(list).getByRole("button", { name: "lab" }));
    expect(p.onSelect).toHaveBeenCalledWith("lab");
    expect(p.onNew).not.toHaveBeenCalled();
    expect(screen.queryByRole("group", { name: "Instances" })).toBeNull();
  });

  it("asks nothing for the instance already shown", async () => {
    const p = props(["prod", "lab"]);
    render(InstanceSwitcher, p);
    await fireEvent.click(screen.getByRole("button", { name: "Switch instance" }));
    await fireEvent.click(screen.getByRole("button", { name: "prod" }));
    expect(p.onSelect).not.toHaveBeenCalled();
  });

  it("makes a new instance from the list", async () => {
    const p = props(["prod", "lab"]);
    render(InstanceSwitcher, p);
    await fireEvent.click(screen.getByRole("button", { name: "Switch instance" }));
    await fireEvent.click(screen.getByRole("button", { name: "New instance" }));
    expect(p.onNew).toHaveBeenCalledTimes(1);
  });

  it("closes on Escape, on a press elsewhere and when the focus leaves", async () => {
    render(InstanceSwitcher, props(["prod", "lab"]));
    const button = screen.getByRole("button", { name: "Switch instance" });
    const list = () => screen.queryByRole("group", { name: "Instances" });
    await fireEvent.click(button);
    await fireEvent.keyDown(window, { key: "Escape" });
    expect(list()).toBeNull();
    expect(button).toHaveFocus();
    await fireEvent.click(button);
    await fireEvent.pointerDown(document.body);
    expect(list()).toBeNull();
    await fireEvent.click(button);
    await fireEvent.focusIn(document.body);
    expect(list()).toBeNull();
  });
});
