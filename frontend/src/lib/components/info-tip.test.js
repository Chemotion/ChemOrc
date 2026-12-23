import "@testing-library/jest-dom";
import { render, screen, fireEvent } from "@testing-library/svelte";
import { describe, it, expect } from "vitest";
import InfoTip, { tipPosition } from "./InfoTip.svelte";

const view = { width: 1000, height: 700 };
const tip = { width: 360, height: 120 };
const button = (left, top) => ({ left, top, bottom: top + 17 });

describe("the place of a tooltip", () => {
  it("is under its button where there is room", () => {
    expect(tipPosition(button(200, 100), tip, view)).toEqual({ left: 194, top: 125 });
  });
  it("moves away from the right and the left edge", () => {
    expect(tipPosition(button(950, 100), tip, view).left).toBe(632);
    expect(tipPosition(button(2, 100), tip, view).left).toBe(8);
  });
  it("is above its button near the bottom", () => {
    expect(tipPosition(button(200, 650), tip, view).top).toBe(522);
  });
  it("stays inside a window too low for either", () => {
    expect(tipPosition(button(200, 60), tip, { width: 1000, height: 150 }).top).toBe(22);
  });
});

describe("InfoTip", () => {
  it("shows on hover, and Escape hides it until the pointer comes back", async () => {
    render(InfoTip, { text: "All of it", label: "this" });
    const btn = screen.getByRole("button", { name: "About this" });
    const text = screen.getByText("All of it");
    expect(btn).toHaveAccessibleDescription("All of it");
    expect(text).not.toHaveClass("open");
    await fireEvent.mouseEnter(btn.parentElement);
    expect(text).toHaveClass("open");
    await fireEvent.keyDown(btn, { key: "Escape" });
    expect(text).not.toHaveClass("open");
    await fireEvent.mouseLeave(btn.parentElement);
    await fireEvent.mouseEnter(btn.parentElement);
    expect(text).toHaveClass("open");
  });
});
