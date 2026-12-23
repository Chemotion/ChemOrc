import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { get } from "svelte/store";
import { createSelectedInstance } from "./selected-instance.svelte.js";
import { createInstanceAreas } from "./instance-areas.svelte.js";
import { selectedInstanceUpgradeRequired } from "./app-state.js";

const json = (data, status = 200) => new Response(JSON.stringify(data), { status });

describe("the selected instance", () => {
  let log; // the requests and what the page's parts were asked for, in order
  let answers; // path -> function making the answer
  let page;
  let errors;
  let dialogs;
  let areas;
  let selected;

  beforeEach(() => {
    log = [];
    answers = {};
    page = "instance";
    errors = [];
    dialogs = { open: {} };
    vi.spyOn(console, "error").mockImplementation(() => {});
    vi.stubGlobal("fetch", vi.fn(async (url, init) => {
      const path = url.replace("/api/instances/", "");
      log.push((init?.method ? init.method + " " : "") + path);
      if (answers[path]) return answers[path]();
      return json(/^[a-z]+$/.test(path) ? { status: "Up" } : /services|configs$/.test(path) ? [] : {});
    }));
    const part = (...names) => Object.fromEntries(names.map((n) => [n, vi.fn(async () => void log.push(n))]));
    const notify = { setLoading: () => {}, setSuccess: () => {}, setError: (m) => m && errors.push(m) };
    areas = createInstanceAreas({ backendUrl: "", notify, dialogs, getSelectedInstance: () => selected.name });
    selected = createSelectedInstance({
      backendUrl: "",
      notify,
      areas,
      users: { resetForInstanceSwitch: () => {}, ...part("fetchUsers") },
      backups: {
        resetForInstanceSwitch: () => {},
        ...part("fetchBackupsList", "fetchBackupSchedule", "fetchBackupEncryption", "fetchPlaces", "fetchBackupRetention", "fetchAllInstancesSchedule")
      },
      getCurrentPage: () => page,
      refreshInstances: async () => void log.push("refreshInstances"),
      onSwitched: () => log.push("switched")
    });
  });
  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
    selectedInstanceUpgradeRequired.set("");
  });

  const AREAS = ["lab/services", "lab/configs", "lab/privileges", "lab/networks", "lab/address"];

  it("asks the server to switch, then reads the new one area by area", async () => {
    expect(await selected.select("lab")).toBe(true);
    expect(selected.name).toBe("lab");
    expect(log).toEqual(["POST lab/switch", "switched", "lab", "lab/health", ...AREAS]);
  });

  it("does not ask for a switch the server has made already", async () => {
    await selected.select("lab", true);
    expect(log).not.toContain("POST lab/switch");
  });

  it("reads the users and the backups only for the page that shows them", async () => {
    page = "users";
    await selected.select("lab", true);
    expect(log.slice(3)).toEqual(["fetchUsers", ...AREAS]);
    page = "backups";
    log.length = 0;
    await selected.select("lab", true);
    expect(log.slice(3)).toEqual([
      ...AREAS,
      "fetchBackupsList",
      "fetchBackupSchedule",
      "fetchBackupEncryption",
      "fetchPlaces",
      "fetchBackupRetention",
      "fetchAllInstancesSchedule"
    ]);
  });

  it("stays on the shown one after a refused switch; a name that is gone has the list read again", async () => {
    await selected.select("lab", true);
    answers["other/switch"] = () => json({ error: "no such instance" }, 400);
    expect(await selected.select("other")).toBe(false);
    expect(selected.name).toBe("lab");
    expect(log.at(-1)).toBe("refreshInstances");
    expect(errors).toEqual(["Could not switch to other: no such instance"]);
    answers["other/switch"] = () => json({ status: "busy" }, 409);
    await selected.select("other");
    expect(errors).toHaveLength(1); // said by the page's fetch
  });

  it("drops the answers of a switch that a later one overtook", async () => {
    let release;
    answers["slow/services"] = () => new Promise((resolve) => (release = () => resolve(json([{ name: "of-slow" }]))));
    const first = selected.select("slow", true);
    await vi.waitFor(() => expect(release).toBeDefined());
    await selected.select("lab", true);
    release();
    await first;
    expect(selected.name).toBe("lab");
    expect(areas.services).toEqual([]);
    expect(log).not.toContain("slow/configs");
  });

  it("says why a status was never read, and keeps the last one when a later poll fails", async () => {
    answers.lab = () => json({ error: "broken" }, 500);
    await selected.select("lab", true);
    expect(areas.fetches.status).toEqual({ loading: false, error: "broken" });
    delete answers.lab;
    await selected.fetchStatus("lab");
    expect(selected.status).toBe("Up");
    answers.lab = () => json({}, 500);
    await selected.fetchStatus("lab");
    expect(selected.status).toBe("Up");
    expect(areas.fetches.status.error).toBe("");
  });

  it("reads the health when the status changes, not with every poll", async () => {
    await selected.select("lab", true);
    log.length = 0;
    await selected.fetchStatus("lab");
    expect(log).toEqual(["lab"]);
    answers.lab = () => json({ status: "Exited" });
    await selected.fetchStatus("lab");
    expect(log).toContain("lab/health");
  });

  it("keeps nothing of the instance that is left", async () => {
    answers.lab = () => json({ status: "Up", upgradeRequired: "ELN 3" });
    answers["lab/address"] = () => json({ address: "https://eln.example.org", routed: true });
    await selected.select("lab", true);
    expect(areas.address).toBe("https://eln.example.org");
    dialogs.open.configEditor = true;
    selected.leave();
    expect([selected.name, selected.status, areas.address, areas.routing.routed, areas.fetches]).toEqual(["", "Unknown", "", false, {}]);
    expect(get(selectedInstanceUpgradeRequired)).toBe("");
    expect(dialogs.open.configEditor).toBe(false);
  });

  it("stops what is still read or asked for when it is left", async () => {
    let release;
    answers["lab/services"] = () => new Promise((resolve) => (release = () => resolve(json([{ name: "late" }]))));
    const reading = selected.select("lab", true);
    await vi.waitFor(() => expect(release).toBeDefined());
    selected.leave();
    release();
    await reading;
    expect([selected.name, areas.services]).toEqual(["", []]);
    expect(log).not.toContain("lab/configs");

    answers["lab/switch"] = () => new Promise((resolve) => (release = () => resolve(json({}))));
    release = undefined;
    const switching = selected.select("lab");
    await vi.waitFor(() => expect(release).toBeDefined());
    selected.leave();
    release();
    expect(await switching).toBe(false);
    expect(selected.name).toBe("");
  });

  it("offers the restart of its kind after a change that needs one, and reads the area again after a failed one", async () => {
    await selected.select("lab", true);
    answers["lab/networks"] = () => json({ mode: "per-link", restartNeeded: true });
    await areas.setNetworks("per-link");
    expect(dialogs.open.networksRestart).toBe(true);
    log.length = 0;
    answers["lab/address"] = () => json({ error: "no" }, 500);
    await areas.setAddress("https://x.example.org");
    expect(log).toEqual(["POST lab/address", "lab/address"]);
    expect(dialogs.open.addressRestart).toBeUndefined();
  });
});
