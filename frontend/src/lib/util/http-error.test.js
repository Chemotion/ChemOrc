import { describe, it, expect, vi, afterEach } from "vitest";
import { errorText, readJSON, reportError, reportHttpError } from "./http-error.js";
import { createUsersState } from "../state/users.svelte.js";

const body409 = JSON.stringify({ status: "busy", error: "busy", operation: "upgrade" });

it("a cancelled download is told in plain words, without a reference", () => {
  expect(errorText({ cancelled: true, error: "Failed: the download was cancelled", ref: "a/1" }, "x")).toBe("Cancelled. The download was stopped.");
});

describe("reportError (body already parsed)", () => {
  it("is silent on 409, shows the server error or the fallback otherwise", () => {
    const seen = [];
    const set = (v) => seen.push(v);
    reportError({ status: 409 }, { status: "busy", error: "busy" }, set, "fallback");
    reportError({ status: 409 }, { error: "this patch is not supported" }, set, "fallback");
    reportError({ status: 409 }, { error: "lab is retired", retired: { replacedBy: "main" } }, set, "fallback");
    reportError({ status: 409 }, { error: "sure?", confirm: "move" }, set, "fallback");
    reportError({ status: 500 }, { error: "boom" }, set, "fallback");
    reportError({ status: 500 }, {}, set, "fallback", "Ping failed: ");
    expect(seen).toEqual(["this patch is not supported", "lab is retired", "sure?", "boom", "Ping failed: fallback"]);
  });
});

describe("the request's reference", () => {
  it("follows the error, so a user can quote it", async () => {
    expect(errorText({ error: "boom", ref: "1a2b3c4d/5e6f7a" }, "fallback")).toBe("boom (reference 1a2b3c4d/5e6f7a)");
    expect(errorText({ ref: "1a2b3c4d/5e6f7a" }, "fallback")).toBe("fallback (reference 1a2b3c4d/5e6f7a)");
    expect(errorText({ error: "boom" }, "fallback")).toBe("boom");
    expect(errorText(null, "fallback")).toBe("fallback");
    const seen = [];
    const set = (v) => seen.push(v);
    reportError({ status: 500 }, { error: "boom", ref: "r/1" }, set, "fallback", "Ping failed: ");
    await reportHttpError({ status: 500, text: async () => '{"ref":"r/2","error":"boom"}' }, set, "fallback");
    expect(seen).toEqual(["Ping failed: boom (reference r/1)", "boom (reference r/2)"]);
  });
});

describe("reportHttpError (body unread)", () => {
  it("is silent on 409 and reads JSON or plain text otherwise", async () => {
    const seen = [];
    const set = (v) => seen.push(v);
    await reportHttpError({ status: 409, text: async () => body409 }, set, "fallback");
    await reportHttpError({ status: 500, text: async () => '{"error":"boom"}' }, set, "fallback");
    await reportHttpError({ status: 502, text: async () => "bad gateway" }, set, "fallback");
    await reportHttpError({ status: 500, text: async () => "" }, set, "fallback");
    expect(seen).toEqual(["boom", "bad gateway", "fallback"]);
  });
});

describe("a module with a parsed-body handler", () => {
  const origFetch = globalThis.fetch;
  afterEach(() => {
    globalThis.fetch = origFetch;
  });

  it("leaves the 409 busy message to the API client", async () => {
    globalThis.fetch = vi.fn(() => Promise.resolve(new Response(body409, { status: 409 })));
    let error = "";
    const notify = { setLoading() {}, setError: (v) => (error = v), setSuccess() {} };
    const users = createUsersState({ notify });
    await users.deleteUser("inst");
    expect(error).toBe("");

    globalThis.fetch = vi.fn(() =>
      Promise.resolve(new Response(JSON.stringify({ error: "nope" }), { status: 500 })));
    await users.deleteUser("inst");
    expect(error).toBe("nope");
  });
});

describe("readJSON", () => {
  it("gives the parsed body", async () => {
    expect(await readJSON(new Response('{"a":1}'))).toEqual({ a: 1 });
  });
  it("turns a body that is not JSON into a readable error, not a parse exception", async () => {
    const res = new Response("<html>Bad gateway</html>", { status: 502 });
    await expect(readJSON(res)).rejects.toThrow(/could not be read \(HTTP 502\)/);
  });
});
