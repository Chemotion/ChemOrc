import { describe, it, expect, vi, afterEach } from "vitest";
import { saveFile, REVOKE_AFTER_MS } from "./download.js";

afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
});

describe("saveFile", () => {
  it("clicks a link to the blob and keeps its address a while", () => {
    vi.useFakeTimers();
    URL.createObjectURL = vi.fn(() => "blob:x");
    URL.revokeObjectURL = vi.fn();
    const clicked = [];
    vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function () {
      clicked.push([this.getAttribute("href"), this.download, this.isConnected]);
    });

    saveFile("eln.conf", new Blob(["x"]));

    expect(clicked).toEqual([["blob:x", "eln.conf", true]]);
    expect(document.querySelector("a")).toBeNull();
    expect(URL.revokeObjectURL).not.toHaveBeenCalled();
    vi.advanceTimersByTime(REVOKE_AFTER_MS);
    expect(URL.revokeObjectURL).toHaveBeenCalledWith("blob:x");
  });
});
