import { render, screen } from "@testing-library/svelte";
import { describe, it, expect } from "vitest";
import LoginGate from "./LoginGate.svelte";

const session = { exchangeToken: async () => false, exchangeStatus: () => 0 };

describe("LoginGate", () => {
  it("says why the address's own code was not taken", () => {
    render(LoginGate, { session, connectionState: "logged-out", notice: "Too many failed attempts from this address." });
    expect(screen.getByText("Too many failed attempts from this address.")).toBeInTheDocument();
  });

  it("shows nothing while logged in", () => {
    render(LoginGate, { session, connectionState: "connected", notice: "x" });
    expect(screen.queryByText("x")).toBeNull();
  });
});
