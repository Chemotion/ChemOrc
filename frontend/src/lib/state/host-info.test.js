import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { createHostInfo } from "./host-info.svelte.js";
import { createCredentialsNotice } from "./credentials-notice.svelte.js";

const json = (data, status = 200) => new Response(JSON.stringify(data), { status });

describe("the host's details and notices", () => {
  let answers;
  beforeEach(() => {
    answers = { "/api/system/info": () => json({ os: "linux", cronFailures: ["backup failed"], githubNotice: "not reached" }) };
    vi.stubGlobal("fetch", vi.fn(async (url) => (answers[url] || (() => json({})))()));
  });
  afterEach(() => vi.unstubAllGlobals());

  it("keeps the last answer when a later read fails, and says why until one succeeds", async () => {
    const onRead = vi.fn();
    const host = createHostInfo({ onRead });
    await host.fetchInfo();
    const good = answers["/api/system/info"];
    answers["/api/system/info"] = () => new Response("oops", { status: 500 });
    await host.fetchInfo();
    expect(host.info.os).toBe("linux");
    expect(host.error).toBe("The request failed (HTTP 500).");
    expect(onRead).toHaveBeenCalledTimes(1);
    answers["/api/system/info"] = good;
    await host.fetchInfo();
    expect(host.error).toBe("");
  });

  it("keeps a notice the server did not clear, and forgets what was dismissed after a reset", async () => {
    const host = createHostInfo({});
    await host.fetchInfo();
    answers["/api/system/cron-failures/clear"] = () => json({}, 500);
    await host.dismiss.cron();
    expect(host.info.cronFailures).toEqual(["backup failed"]);
    answers["/api/system/cron-failures/clear"] = () => json({});
    await host.dismiss.cron();
    expect(host.info.cronFailures).toEqual([]);
    host.dismiss.patches();
    host.reset();
    expect(host.dismissed.patches).toBe(false);
  });

  it("shows no part as the whole answer: a change without an answer is dropped", async () => {
    const host = createHostInfo({});
    host.patch({ credentials: {} });
    expect(host.info).toBeNull();
    await host.fetchInfo();
    host.patch({ credentials: { version: 2 } });
    expect(host.info).toMatchObject({ os: "linux", credentials: { version: 2 } });
    host.reset();
    host.patch({ credentials: {} });
    expect(host.info).toBeNull();
  });

  it("clears the failed jobs on the server, and dismisses the GitHub notice by its text", async () => {
    const host = createHostInfo({});
    await host.fetchInfo();
    await host.dismiss.cron();
    expect(fetch).toHaveBeenLastCalledWith("/api/system/cron-failures/clear", { method: "POST" });
    expect(host.info.cronFailures).toEqual([]);
    host.dismiss.github();
    expect(host.dismissed.github).toBe("not reached");
    expect(fetch).toHaveBeenCalledTimes(2);
  });
});

describe("the notice of the changed credentials file", () => {
  afterEach(() => vi.unstubAllGlobals());

  function make(answer) {
    const host = {
      info: { credentials: { version: 3, unsaved: true } },
      patch(part) {
        host.info = { ...host.info, ...part };
      }
    };
    const errors = [];
    vi.stubGlobal("fetch", vi.fn(answer));
    const notice = createCredentialsNotice({ host, notify: { setError: (m) => errors.push(m) }, isLoggedOut: () => false });
    return { host, errors, notice };
  }

  it("sends one request for two clicks, with the version of the notice", async () => {
    const { host, notice } = make(async () => json({ version: 3, unsaved: false }));
    await Promise.all([notice.keep(false), notice.keep(false)]);
    expect(fetch).toHaveBeenCalledTimes(1);
    expect(fetch.mock.calls[0][1].body).toBe('{"version":3}');
    expect(host.info.credentials.unsaved).toBe(false);
    expect(notice.busy).toBe(false);
  });

  it("shows the new version when the file changed again, and stays", async () => {
    const { host, errors, notice } = make(async () => json({ error: "the file changed", credentials: { version: 4, unsaved: true } }, 409));
    await notice.keep(false);
    expect(host.info.credentials).toEqual({ version: 4, unsaved: true });
    expect(errors).toEqual(["the file changed"]);
  });

  it("does not take a refused download for a kept copy", async () => {
    const { errors, notice } = make(async () => json({ error: "no" }, 500));
    await notice.keep(true);
    expect(fetch.mock.calls.map(([u]) => u)).toEqual(["/api/system/credentials/download"]);
    expect(errors).toEqual(["no"]);
    expect(notice.busy).toBe(false);
  });
});
