import "@testing-library/jest-dom";
import { render, screen, fireEvent, waitFor, within } from "@testing-library/svelte";
import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import BackupsView from "./BackupsView.svelte";
import { createBackupsState } from "../state/backups.svelte.js";
import { selectedInstance } from "../state/app-state.js";

const json = (data, status = 200) => Promise.resolve(new Response(JSON.stringify(data), { status }));
// the Snapshots section of the page
const snapshots = () => within(document.getElementById("snapshots-section"));
const defer = () => {
  let resolve;
  const promise = new Promise((r) => (resolve = r));
  return { promise, resolve };
};

describe("the Backups page states", () => {
  const orig = globalThis.fetch;
  let instance;
  function setup() {
    const notify = { setLoading() {}, setError() {}, setSuccess() {} };
    const backups = createBackupsState({ backendUrl: "", notify, getSelectedInstance: () => instance, getCurrentPage: () => "backups" });
    render(BackupsView, { backups, onOpenRestoreBackupModal() {}, onExecuteRestoreArchive() {} });
    return backups;
  }
  beforeEach(() => {
    instance = "inst";
    selectedInstance.set("inst");
  });
  afterEach(() => (globalThis.fetch = orig));

  it("shows Loading… for the snapshots, then the list", async () => {
    const d = defer();
    globalThis.fetch = vi.fn(() => d.promise);
    const backups = setup();
    const p = backups.fetchBackupsList();
    expect(await snapshots().findByRole("status")).toHaveTextContent("Loading…");
    expect(screen.queryByText(/No snapshots of/)).toBeNull();
    d.resolve(new Response(JSON.stringify([{ timestampStr: "20261202-020000", keep: true, reason: "newest" }]), { status: 200 }));
    await p;
    expect(await screen.findByText("20261202-020000")).toBeInTheDocument();
  });

  it("keeps the snapshots on screen while the list is refreshed", async () => {
    globalThis.fetch = vi.fn(() => json([{ timestampStr: "20261202-020000", keep: true, reason: "newest" }]));
    const backups = setup();
    await backups.fetchBackupsList();
    const d = defer();
    globalThis.fetch = vi.fn(() => d.promise);
    const p = backups.fetchBackupsList();
    expect(screen.getByText("20261202-020000")).toBeInTheDocument();
    expect(snapshots().queryByText("Loading…")).toBeNull();
    d.resolve(new Response("[]", { status: 200 }));
    await p;
  });

  it("says so when there are no snapshots", async () => {
    globalThis.fetch = vi.fn(() => json([]));
    const backups = setup();
    await backups.fetchBackupsList();
    // whether a remote place holds some is not known yet
    expect(document.getElementById("snapshots-section")).not.toHaveTextContent("No snapshots of inst yet.");
    await backups.fetchPlaces();
    await waitFor(() => expect(document.getElementById("snapshots-section")).toHaveTextContent("No snapshots of inst yet."));
  });

  it("shows a failed list with Try again, not the empty sentence", async () => {
    let fail = true;
    globalThis.fetch = vi.fn(() => (fail ? json({ error: "docker down" }, 500) : json([{ timestampStr: "20261202-020000", keep: true, reason: "x" }])));
    const backups = setup();
    await backups.fetchBackupsList();
    expect(await screen.findByText(/The snapshots could not be loaded\. docker down/)).toBeInTheDocument();
    expect(screen.queryByText(/No snapshots of/)).toBeNull();
    fail = false;
    await fireEvent.click(snapshots().getByRole("button", { name: "Try again" }));
    expect(await screen.findByText("20261202-020000")).toBeInTheDocument();
  });

  it("does not offer the schedule before it is read, and shows a failure of it", async () => {
    let fail = true;
    globalThis.fetch = vi.fn((url) => {
      if (url.endsWith("/backups/schedule") && !url.includes("/system/")) {
        return fail ? json({ error: "no crontab" }, 500) : json({ supported: true, periods: {} });
      }
      return json([]);
    });
    const backups = setup();
    expect(screen.queryByLabelText("Snapshots taken here:")).toBeNull();
    await backups.fetchBackupSchedule();
    expect(await screen.findByText(/The schedule could not be loaded\. no crontab/)).toBeInTheDocument();
    expect(document.querySelector("#settings-schedule > summary")).toHaveTextContent("Could not be loaded");
    fail = false;
    await fireEvent.click(within(document.getElementById("settings-schedule")).getByRole("button", { name: "Try again" }));
    expect(await screen.findByLabelText("Snapshots taken here:")).toBeInTheDocument();
  });

  it("shows the encryption and retention failures apart, each with Try again", async () => {
    globalThis.fetch = vi.fn((url) => json({ error: "bad" }, 500));
    const backups = setup();
    await backups.fetchBackupEncryption();
    await backups.fetchBackupRetention();
    expect(await screen.findByText(/The encryption could not be loaded/)).toBeInTheDocument();
    expect(await screen.findByText(/The retention could not be loaded/)).toBeInTheDocument();
    expect(screen.queryByText("Not available.")).toBeNull();
  });

  it("drops the answer of the former instance and clears its lists", async () => {
    const d = defer();
    globalThis.fetch = vi.fn(() => d.promise);
    const backups = setup();
    const p = backups.fetchBackupsList();
    backups.resetForInstanceSwitch();
    d.resolve(new Response(JSON.stringify([{ timestampStr: "OLD", keep: true, reason: "x" }]), { status: 200 }));
    await p;
    expect(backups.backupsList).toEqual([]);
    expect(backups.snapshotsLoaded).toBe(false);
  });
});
