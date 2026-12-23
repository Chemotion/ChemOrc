import { describe, expect, it } from "vitest";
import { isGateExempt } from "./gate-exempt-paths.js";

describe("isGateExempt", () => {
  it("knows the exempt paths, absolute or not, with a query", () => {
    expect(isGateExempt("/api/system/address-check")).toBe(true);
    expect(isGateExempt("http://localhost:4000/api/system/address-check?x=1")).toBe(true);
    expect(isGateExempt("/api/system/onboarding/dozzle")).toBe(true);
    expect(isGateExempt("/api/shutdown")).toBe(true);
  });
  it("does not exempt the rest", () => {
    expect(isGateExempt("/api/instances/a/start")).toBe(false);
    expect(isGateExempt("/api/system/onboarding")).toBe(false);
    expect(isGateExempt("")).toBe(false);
  });
});
