// The Upgrade entry names the highest ELN this chemOrc can upgrade to: a
// release counts as newer than its own pre-releases, and a source the server
// marks as not selectable (an older built-in ELN) is never offered.
import { describe, it, expect } from "vitest";
import { newerELNVersion } from "./upgrade-available.js";

const src = (version, extra = {}) => ({ version, selectable: true, kind: "pinned", ...extra });

describe("newerELNVersion", () => {
  it("orders a release above its pre-release", () => {
    expect(newerELNVersion({ sources: [src("4.0.3-rc.1"), src("4.0.3")] })).toBe("4.0.3");
    expect(newerELNVersion({ sources: [src("4.0.3"), src("4.0.3-rc.1")] })).toBe("4.0.3");
    expect(newerELNVersion({ sources: [src("4.0.3-rc.2"), src("4.0.3-rc.10")] })).toBe("4.0.3-rc.10");
    expect(newerELNVersion({ sources: [src("4.0.10"), src("4.0.9")] })).toBe("4.0.10");
  });
  it("keeps what follows a second hyphen of a pre-release", () => {
    expect(newerELNVersion({ sources: [src("4.0.3-rc-1"), src("4.0.3-rc-2")] })).toBe("4.0.3-rc-2");
    expect(newerELNVersion({ sources: [src("4.0.3-rc-2"), src("4.0.3-rc-1")] })).toBe("4.0.3-rc-2");
  });
  it("offers nothing the server doesn't let be chosen", () => {
    expect(newerELNVersion({ sources: [src("4.0.2", { kind: "built-in", selectable: false }), src("4.1.0", { current: true })] })).toBe("");
  });
});
