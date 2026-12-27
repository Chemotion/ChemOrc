import { describe, it, expect } from "vitest";
import { joinState } from "./join-state.js";

describe("joining the parts of a state", () => {
  it("keeps getters and setters live", () => {
    let a = 1;
    const joined = joinState(
      {
        get a() {
          return a;
        },
        set a(v) {
          a = v;
        }
      },
      { twice: () => a * 2 }
    );
    a = 2;
    expect(joined.a).toBe(2);
    joined.a = 5;
    expect(joined.twice()).toBe(10);
  });
});
