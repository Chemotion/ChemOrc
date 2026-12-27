import { describe, it, expect } from "vitest";
import { beginRequest, runRequest } from "./run-request.js";

function recorder() {
  const calls = [];
  const notify = {
    setLoading: (on) => calls.push(["loading", on]),
    setError: (text) => calls.push(["error", text]),
    setSuccess: (text) => calls.push(["success", text])
  };
  return { calls, notify };
}

const OPENING = [["loading", true], ["error", ""], ["success", ""]];

describe("running an action's request", () => {
  it("begins as running, with the messages cleared", () => {
    const { calls, notify } = recorder();
    beginRequest(notify);
    expect(calls).toEqual(OPENING);
  });

  it("runs the work after the opening and gives its result", async () => {
    const { calls, notify } = recorder();
    const result = await runRequest(notify, async () => {
      notify.setSuccess("done");
      return "answer";
    });
    expect(result).toBe("answer");
    expect(calls).toEqual([...OPENING, ["success", "done"], ["loading", false]]);
  });

  it("shows what was thrown after the prefix, before the loading ends, and gives null", async () => {
    const { calls, notify } = recorder();
    const result = await runRequest(notify, () => Promise.reject(new Error("no answer")), "Request failed: ");
    expect(result).toBeNull();
    expect(calls).toEqual([...OPENING, ["error", "Request failed: no answer"], ["loading", false]]);
  });
});
