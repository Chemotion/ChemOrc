import { describe, it, expect, beforeEach, afterEach } from "vitest";
import { createHashLinks } from "./hash-links.js";
import { createLogsPage } from "./logs-page.svelte.js";

describe("the links into the page", () => {
  let loggedOut;
  let done;
  let follow;

  beforeEach(() => {
    loggedOut = false;
    done = [];
    follow = createHashLinks({
      isLoggedOut: () => loggedOut,
      isInstance: (name) => name === "lab",
      openBackups: () => done.push("backups"),
      openLogs: (target) => done.push(target),
      setError: (m) => done.push(m)
    });
  });
  afterEach(() => window.history.replaceState({}, "", "/"));

  const visit = (address) => {
    window.history.replaceState({}, "", address);
    follow();
  };

  it("opens the page a hash names and takes only the hash off the address", () => {
    visit("/?x=1#backups");
    expect(window.location.search + window.location.hash).toBe("?x=1");
    visit("/#logs/lab/eln");
    visit("/#logs");
    expect(done).toEqual(["backups", { instance: "lab", service: "eln" }, { instance: "", service: "all" }]);
    expect(window.location.hash).toBe("");
  });

  it("says when the instance is not there, and leaves any other hash alone", () => {
    visit("/#logs/gone/eln");
    expect(done).toEqual(["The link names the instance gone, which is not there."]);
    visit("/#other");
    expect(window.location.hash).toBe("#other");
    expect(done).toHaveLength(1);
  });

  it("keeps a link for after the login", () => {
    loggedOut = true;
    visit("/#backups");
    expect(done).toEqual([]);
    loggedOut = false;
    follow();
    expect(done).toEqual(["backups"]);
  });
});

describe("what the Logs page shows", () => {
  const own = [{ name: "db" }];
  // as the page does it: opening any page leaves a linked instance
  const make = () => {
    const logs = createLogsPage({
      openPage: (then) => {
        logs.pageOpened();
        then?.();
      }
    });
    return logs;
  };

  it("shows a linked instance without its services, but for the one the link named", () => {
    const logs = make();
    logs.openLinked({ instance: "other", service: "eln" }, "lab");
    expect([logs.instance, logs.service]).toEqual(["other", "eln"]);
    expect(logs.servicesOf(own)).toEqual([{ name: "eln" }]);
    logs.openLinked({ instance: "other", service: "all" }, "lab");
    expect(logs.servicesOf(own)).toEqual([]);
  });

  it("keeps the linked instance when the page opens later, and changes nothing when it doesn't", () => {
    let open;
    const logs = createLogsPage({ openPage: (then) => (open = () => (logs.pageOpened(), then?.())) });
    logs.openLinked({ instance: "other", service: "eln" }, "lab");
    expect([logs.instance, logs.service]).toEqual(["", "all"]);
    open();
    expect([logs.instance, logs.service]).toEqual(["other", "eln"]);
    logs.openService("db");
    logs.openReference("r/1");
    expect([logs.service, logs.reference]).toEqual(["eln", ""]);
    open();
    expect(logs.reference).toBe("r/1");
  });

  it("goes back to the selected instance on a link to it, on another page and on a switch", () => {
    for (const back of [(l) => l.openLinked({ instance: "lab", service: "db" }, "lab"), (l) => l.openService("db"), (l) => l.followSelected()]) {
      const logs = make();
      logs.openLinked({ instance: "other", service: "eln" }, "lab");
      back(logs);
      expect(logs.instance).toBe("");
      expect(logs.servicesOf(own)).toBe(own);
    }
  });
});
