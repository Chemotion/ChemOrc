import { describe, it, expect } from "vitest";
import { withApiHeaders } from "./api-headers.js";

describe("withApiHeaders", () => {
  it("adds the GUI request header, and the Bearer header only with a token", () => {
    let h = withApiHeaders({ method: "POST" }, "").headers;
    expect(h.get("X-Requested-With")).toBe("chemOrc");
    expect(h.has("Authorization")).toBe(false);

    h = withApiHeaders(undefined, "acid-zoom-crane-jolt").headers;
    expect(h.get("Authorization")).toBe("Bearer acid-zoom-crane-jolt");
  });

  it("keeps the caller's headers in every form fetch accepts", () => {
    for (const headers of [
      { "Content-Type": "application/json", authorization: "Bearer own" },
      [["Content-Type", "application/json"], ["Authorization", "Bearer own"]],
      new Headers({ "Content-Type": "application/json", Authorization: "Bearer own" })
    ]) {
      const h = withApiHeaders({ headers }, "pairing-token").headers;
      expect(h.get("Content-Type")).toBe("application/json");
      expect(h.get("Authorization")).toBe("Bearer own");
      expect(h.get("X-Requested-With")).toBe("chemOrc");
    }
  });

  it("does not modify the caller's init", () => {
    const init = { method: "POST", headers: { A: "1" } };
    withApiHeaders(init, "t");
    expect(init.headers).toEqual({ A: "1" });
  });
});
