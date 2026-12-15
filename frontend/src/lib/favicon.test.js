import text from "../../public/favicon.svg?raw";
import { describe, it, expect } from "vitest";

describe("favicon", () => {
  it("parses as SVG with the expected square viewBox and a drawn note", () => {
    const doc = new DOMParser().parseFromString(text, "image/svg+xml");
    expect(doc.querySelector("parsererror")).toBeNull();
    const svg = doc.documentElement;
    expect(svg.localName).toBe("svg");
    expect(svg.getAttribute("viewBox")).toBe("0 0 164 164");
    // the note is drawn from shapes, not an emoji glyph
    expect(doc.querySelector("text")).toBeNull();
    expect(doc.querySelectorAll("path").length).toBeGreaterThanOrEqual(2);
  });
});
