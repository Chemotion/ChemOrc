import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { createAdminFollowUp } from "./admin-follow-up.js";

describe("following the admin account of a new instance", () => {
  let answer; // what GET .../setup answers: [status, body]
  let messages;
  let f;

  beforeEach(() => {
    vi.useFakeTimers();
    answer = [200, { admin: "pending" }];
    messages = [];
    vi.stubGlobal("fetch", vi.fn(async () => new Response(JSON.stringify(answer[1]), { status: answer[0] })));
    f = createAdminFollowUp({
      backendUrl: "",
      notify: { setError: (m) => messages.push(["error", m]), setSuccess: (m) => messages.push(["success", m]) }
    });
  });
  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  it("asks nothing for an instance made without one", async () => {
    await f.afterStart("lab");
    expect(fetch).not.toHaveBeenCalled();
  });

  it("follows it once, however often the instance is started, and says its end once", async () => {
    f.noteAsked("lab");
    f.afterStart("lab");
    f.afterStart("lab");
    await vi.advanceTimersByTimeAsync(2000);
    expect(fetch).toHaveBeenCalledTimes(2);
    answer = [200, { admin: "done" }];
    await vi.advanceTimersByTimeAsync(2000);
    expect(messages).toEqual([["success", expect.stringMatching(/admin account of lab is set up/)]]);
    await f.afterStart("lab"); // settled: nothing more to follow
    expect(fetch).toHaveBeenCalledTimes(3);
  });

  it("goes with the end of the download: waiting for the start, or lost with a restart of the server", () => {
    f.noteAsked("lab");
    f.setupEnded("lab", { state: "pending", error: "" }, "Downloaded.");
    expect(messages).toEqual([["success", "Downloaded. Its admin account is set up after the first Start."]]);
    messages.length = 0;
    f.setupEnded("lab", { state: "", error: "" }, "Downloaded.");
    expect(messages).toEqual([["success", "Downloaded."], ["error", expect.stringMatching(/admin account of lab was not set up/)]]);
    messages.length = 0;
    f.setupEnded("lab", { state: "", error: "" }, "Downloaded.");
    expect(messages).toEqual([["success", "Downloaded."]]);
  });

  it.each([401, 429, 500])("takes a refused answer (HTTP %s) for no answer, not for a lost account", async (status) => {
    f.noteAsked("lab");
    answer = [status, { error: "refused" }];
    f.afterStart("lab");
    await vi.advanceTimersByTimeAsync(6000);
    expect(messages).toEqual([]);
    answer = [200, { admin: "done" }];
    await vi.advanceTimersByTimeAsync(2000);
    expect(messages).toEqual([["success", expect.stringMatching(/admin account of lab is set up/)]]);
  });

  it("stops without a word when the instance is gone", async () => {
    f.noteAsked("lab");
    answer = [400, { error: "no such instance" }];
    await f.afterStart("lab");
    expect(messages).toEqual([]);
    await f.afterStart("lab");
    expect(fetch).toHaveBeenCalledTimes(1);
  });

  it("stops without a word at log-out, and the next session knows nothing of it", async () => {
    f.noteAsked("lab");
    f.afterStart("lab");
    await vi.advanceTimersByTimeAsync(2000);
    f.reset();
    answer = [200, { admin: "done" }];
    await vi.advanceTimersByTimeAsync(60000);
    expect(fetch).toHaveBeenCalledTimes(2);
    expect(messages).toEqual([]);
    f.setupEnded("lab", { state: "", error: "" }, "Downloaded.");
    expect(messages).toEqual([["success", "Downloaded."]]);
  });

  it("drops an answer that comes after the log-out, and follows again in the next session", async () => {
    let late;
    fetch.mockImplementationOnce(() => new Promise((resolve) => (late = () => resolve(new Response('{"admin":"failed","adminError":"x"}')))));
    f.noteAsked("lab");
    f.afterStart("lab");
    f.reset();
    f.noteAsked("lab");
    f.afterStart("lab");
    late();
    await vi.advanceTimersByTimeAsync(0);
    expect(messages).toEqual([]);
    answer = [200, { admin: "done" }];
    await vi.advanceTimersByTimeAsync(2000);
    expect(messages).toHaveLength(1);
  });

  it("follows it for about ten minutes, less often after the first, then says it still waits", async () => {
    f.noteAsked("lab");
    f.afterStart("lab");
    await vi.advanceTimersByTimeAsync(59 * 1000);
    expect(fetch).toHaveBeenCalledTimes(30);
    await vi.advanceTimersByTimeAsync(8 * 60 * 1000);
    expect(messages).toEqual([]);
    expect(fetch.mock.calls.length).toBeLessThan(80);
    await vi.advanceTimersByTimeAsync(2 * 60 * 1000);
    expect(messages).toEqual([["error", expect.stringMatching(/admin account of lab is still waiting to be set up.*Users page.*default/)]]);
    expect(vi.getTimerCount()).toBe(0);
    // it is not settled: the next start follows it again
    answer = [200, { admin: "done" }];
    await f.afterStart("lab");
    expect(messages[1]).toEqual(["success", expect.stringMatching(/admin account of lab is set up/)]);
  });
});
