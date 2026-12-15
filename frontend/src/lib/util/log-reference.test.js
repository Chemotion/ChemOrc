import { describe, it, expect } from "vitest";
import { parseReference, referenceText, logQuery, splitReferences } from "./log-reference.js";

describe("parseReference", () => {
  it("reads a run id and a whole run/op", () => {
    expect(parseReference("f503a02d")).toEqual({ run: "f503a02d", op: "" });
    expect(parseReference("1a2b3c4d/5e6f7a")).toEqual({ run: "1a2b3c4d", op: "5e6f7a" });
  });
  it("tolerates pasted surroundings, spaces and capitals", () => {
    for (const text of ["(reference 1a2b3c4d/5e6f7a)", "  1a2b3c4d / 5e6f7a ", "reference: 1A2B3C4D/5E6F7A.", "`1a2b3c4d/5e6f7a`"]) {
      expect(referenceText(parseReference(text))).toBe("1a2b3c4d/5e6f7a");
    }
  });
  it("refuses what is not a reference", () => {
    for (const text of ["", "   ", "hello", "1a2b3c4d/", "/5e6f7a", "1a2b3c4d/5e6f7a/12", "xyz12345", "abc", "my run 1a2b3c4d"]) {
      expect(parseReference(text)).toBeNull();
    }
  });
});

describe("logQuery", () => {
  it("sends run alone for a run id, run and op for a whole reference", () => {
    expect(logQuery({ limit: 500, reference: parseReference("f503a02d") }).toString()).toBe("limit=500&run=f503a02d");
    expect(logQuery({ limit: 500, reference: parseReference("1a2b3c4d/5e6f7a") }).toString()).toBe("limit=500&run=1a2b3c4d&op=5e6f7a");
  });
  it("leaves the other filters out while a reference is set", () => {
    const q = logQuery({ limit: 100, since: "3d", instance: "eln1", reference: parseReference("f503a02d") });
    expect(q.has("since")).toBe(false);
    expect(q.has("instance")).toBe(false);
  });
  it("sends since and instance without a reference", () => {
    expect(logQuery({ limit: 100, since: " 3d ", instance: "eln1" }).toString()).toBe("limit=100&since=3d&instance=eln1");
  });
});

describe("splitReferences", () => {
  it("splits a message around its references", () => {
    expect(splitReferences("Failed (reference 1a2b3c4d/5e6f7a). Retry.")).toEqual([
      { text: "Failed " },
      { ref: "1a2b3c4d/5e6f7a" },
      { text: ". Retry." }
    ]);
    expect(splitReferences("a (reference f503a02d) b (reference 1a2b3c4d/5e6f7a)")).toHaveLength(4);
  });
  it("leaves a message without a reference whole, and keeps markup as text", () => {
    expect(splitReferences("plain")).toEqual([{ text: "plain" }]);
    expect(splitReferences("<b>x</b> (reference nothex)")).toEqual([{ text: "<b>x</b> (reference nothex)" }]);
    expect(splitReferences("")).toEqual([]);
  });
});
