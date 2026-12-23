import { describe, expect, it } from "vitest";
import { logsHash, logsTarget } from "./logs-link.js";

describe("the link to an instance's logs", () => {
  it("round-trips instance and service", () => {
    expect(logsHash("main", "eln")).toBe("#logs/main/eln");
    expect(logsTarget(logsHash("main", "eln"))).toEqual({ instance: "main", service: "eln" });
    expect(logsTarget(logsHash("my inst", "a/b"))).toEqual({ instance: "my inst", service: "a/b" });
  });
  it("means all services without one", () => {
    expect(logsHash("main", "")).toBe("#logs/main");
    expect(logsTarget("#logs/main")).toEqual({ instance: "main", service: "all" });
    expect(logsTarget("#logs/main/")).toEqual({ instance: "main", service: "all" });
  });
  it("takes the selected instance without one", () => {
    expect(logsTarget("#logs")).toEqual({ instance: "", service: "all" });
  });
  it("leaves other hashes alone", () => {
    expect(logsTarget("")).toBeNull();
    expect(logsTarget("#logsx")).toBeNull();
    expect(logsTarget("#other")).toBeNull();
    expect(logsTarget("#logs/%E0%A4%A/eln")).toBeNull();
  });
});
