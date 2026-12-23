import "@testing-library/jest-dom";
import { render, screen } from "@testing-library/svelte";
import { describe, it, expect, vi } from "vitest";
import Rail from "./Rail.svelte";

const base = {
  currentPage: "instance",
  showGettingStarted: false,
  selectedInstance: "",
  settingsState: {
    dozzle: {},
    goaccess: {},
    glances: {},
    traefikDashboardUrl: "",
    proxyStatus: ""
  },
  systemInfoError: "",
  chemOrcUpdate: { info: null, error: "", message: "" },
  navigateTo: vi.fn(),
  fetchSystemInfo: vi.fn(),
  onLogout: vi.fn()
};

describe("the rail's host details", () => {
  it("a host answer without memory and disk does not break the rail", () => {
    expect(() => render(Rail, { ...base, systemInfo: { credentials: { unsaved: true } } })).not.toThrow();
    expect(screen.getByRole("navigation", { name: "Main" })).toBeInTheDocument();
  });
});

describe("the rail's groups", () => {
  it("say that there is no instance yet, with the pages still offered", () => {
    render(Rail, { ...base, systemInfo: null });
    const group = screen.getByRole("group", { name: "No instance yet" });
    expect(group).toHaveTextContent("Instance");
    expect(screen.getByRole("button", { name: "Users" })).toBeEnabled();
  });

  it("head the instance's pages with its name", () => {
    render(Rail, { ...base, selectedInstance: "prod", systemInfo: null, showGettingStarted: true });
    const group = screen.getByRole("group", { name: "prod" });
    expect(group).not.toHaveTextContent("Getting started");
    expect(screen.getByRole("separator")).toBeInTheDocument();
  });
});

describe("the rail's title", () => {
  it("shows the app's icon", () => {
    const { container } = render(Rail, { ...base, systemInfo: null });
    const brand = container.querySelector(".rail-brand");
    expect(brand.querySelector("img")).toHaveAttribute("src", "/favicon.svg");
    expect(brand).not.toHaveTextContent("Ch ");
    expect(brand.querySelector("img")).toHaveAttribute("alt", "");
  });
});
