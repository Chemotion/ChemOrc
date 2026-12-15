import "@testing-library/jest-dom";
import { render, screen, fireEvent, waitFor } from "@testing-library/svelte";
import { describe, it, expect, beforeEach, vi } from "vitest";
import RecoverSiteModal from "../components/modals/RecoverSiteModal.svelte";
import { createRecoverSite } from "./recover-site.svelte.js";

const BACKENDS = [
  { scheme: "s3", title: "S3 storage", example: "s3:https://s3.example.org/bucket/eln", variables: [{ name: "AWS_SECRET_ACCESS_KEY", label: "Secret key", secret: true, required: true }] }
];
const set = (stamp, day) => ({ stamp, label: `taken ${day}, ELN 4.0.2`, time: `2026-12-${day}T10:00:00Z` });
const SOURCES = [
  { givenName: "main", address: "http://localhost:4000", retired: false, recoverable: true, reason: "", describe: "main (main-1a2b3c4d): 2 full snapshot(s)", sets: [set("20261201-100000", "01"), set("20261130-100000", "30")], archiveLocation: "", missingKeys: [], hasSchedule: true, hasBackupsToCopy: true, existsHere: false },
  { givenName: "old", address: "", retired: true, recoverable: true, reason: "", describe: "old (old-1): an archive", sets: [], archiveLocation: "", missingKeys: [], hasSchedule: false, hasBackupsToCopy: true, existsHere: false },
  { givenName: "taken", address: "", retired: false, recoverable: false, reason: "this machine already has an instance taken", describe: "taken (taken-1)", sets: [], archiveLocation: "", missingKeys: [], hasSchedule: false, hasBackupsToCopy: false, existsHere: true }
];

describe("recovering a whole site", () => {
  let calls;
  let replies;
  const reply = (data, status = 200) => Promise.resolve({ ok: status < 300, status, json: () => Promise.resolve(data) });

  beforeEach(() => {
    calls = [];
    replies = {};
    globalThis.fetch = vi.fn((url, options) => {
      const path = new URL(url, "http://x").pathname;
      calls.push({ path, method: (options && options.method) || "GET", body: options && options.body ? JSON.parse(options.body) : null });
      const answer = replies[path];
      return answer ? answer() : reply({ error: "unexpected " + path }, 500);
    });
    replies["/api/system/recovery/storages"] = () => reply({ backends: BACKENDS });
    replies["/api/system/recovery/scan"] = () => reply({ sources: SOURCES, canAdoptInstallation: true });
  });

  function open() {
    const after = vi.fn();
    const recover = createRecoverSite({ backendUrl: "", afterRecovered: after });
    recover.open();
    return { recover, after };
  }

  it("ticks every recoverable instance but retired ones, and shows the others with their reason", async () => {
    const { recover } = open();
    recover.state.folder = " /srv/old ";
    expect(await recover.scan()).toBe(true);
    expect(calls.find((c) => c.path.endsWith("/scan")).body).toEqual({ folder: "/srv/old" });
    expect(recover.state.chosen).toEqual({ main: true, old: false, taken: false });
    expect(recover.state.stamps.main).toBe("20261201-100000");
    expect(recover.chosenSources().map((s) => s.givenName)).toEqual(["main"]);
    expect(recover.anySchedule()).toBe(true);
  });

  it("sends the place again with the run, with the choices that apply, and clears the credentials", async () => {
    const { recover, after } = open();
    await waitFor(() => expect(recover.state.where.place).not.toBeNull());
    recover.setMode("location");
    recover.state.where.location = "s3:https://s3.example.org/bucket/eln";
    recover.state.where.variables = { AWS_SECRET_ACCESS_KEY: "secret-value" };
    recover.state.where.password = "archive-password";
    await recover.scan();
    expect(calls.find((c) => c.path.endsWith("/scan")).body).toMatchObject({ location: "s3:https://s3.example.org/bucket/eln", password: "archive-password" });
    recover.state.stamps.main = "20261130-100000";
    recover.state.copyBackups = false;
    recover.state.adoptInstallation = true;
    replies["/api/system/recovery/run"] = () => reply({ outcomes: [{ name: "main", ok: true, from: "snapshot 20261130-100000", address: "http://localhost:4000", warnings: [] }], failed: 0 });
    expect(await recover.run()).toBe(true);
    const run = calls.find((c) => c.path.endsWith("/run")).body;
    expect(run).toMatchObject({
      instances: ["main"],
      stamps: { main: "20261130-100000" },
      recreateSchedules: true,
      copyBackups: false,
      adoptInstallation: true,
      password: "archive-password",
      variables: { AWS_SECRET_ACCESS_KEY: "secret-value" }
    });
    expect(recover.state.step).toBe("result");
    expect(recover.state.where.password).toBe("");
    expect(recover.state.where.variables).toEqual({});
    expect(after).toHaveBeenCalledWith(["main"]);
    recover.close();
    expect(recover.state.open).toBe(false);
    expect(JSON.stringify(recover.state)).not.toContain("archive-password");
  });

  it("asks for the key file of a missing key, and sends its path", async () => {
    const { recover } = open();
    recover.state.folder = "/srv/old";
    replies["/api/system/recovery/scan"] = () => reply({ sources: [{ ...SOURCES[0], missingKeys: ["17b6a3b20f75"] }], canAdoptInstallation: false });
    await recover.scan();
    expect(recover.missingKeys()).toEqual(["17b6a3b20f75"]);
    recover.state.keyPaths["17b6a3b20f75"] = " /keys/old.key ";
    replies["/api/system/recovery/run"] = () => reply({ error: "the backups are encrypted", missingKeyIds: ["17b6a3b20f75"] }, 422);
    expect(await recover.run()).toBe(false);
    expect(calls.find((c) => c.path.endsWith("/run")).body.keyPaths).toEqual(["/keys/old.key"]);
    expect(recover.state.error).toMatch(/encrypted/);
    expect(recover.state.step).toBe("sources");
  });

  it("says a wrong password in the form of the location", async () => {
    const { recover } = open();
    recover.setMode("location");
    recover.state.where.location = "s3:https://h/b";
    recover.state.where.password = "wrong";
    replies["/api/system/recovery/scan"] = () => reply({ error: "the password does not open the archives", needsPassword: true }, 400);
    expect(await recover.scan()).toBe(false);
    expect(recover.state.where.needsPassword).toBe(true);
    expect(recover.state.step).toBe("where");
  });

  it("shows the steps in the dialog: choices only where they apply, the result per instance", async () => {
    const { recover } = open();
    render(RecoverSiteModal, { recover });
    await fireEvent.input(await screen.findByLabelText(/Folder \(absolute path/), { target: { value: "/srv/old" } });
    await fireEvent.click(screen.getByRole("button", { name: "Look for Backups" }));
    await waitFor(() => expect(screen.getByTestId("recover-source-main")).toBeInTheDocument());
    // the one that can't be rebuilt says why and can't be ticked
    expect(screen.getByTestId("recover-source-taken")).toHaveTextContent("this machine already has an instance taken");
    expect(screen.getByTestId("recover-source-taken").querySelector("input[type=checkbox]")).toBeDisabled();
    expect(screen.getByLabelText("Snapshot to rebuild from")).toBeInTheDocument(); // only main has more than one
    expect(screen.getByLabelText(/Set up the backup schedules/)).toBeChecked();
    expect(screen.getByLabelText(/Copy the backups found/)).toBeChecked();
    expect(screen.getByLabelText(/Take over the identity/)).not.toBeChecked();
    replies["/api/system/recovery/run"] = () =>
      reply({
        outcomes: [
          { name: "main", ok: true, from: "snapshot 20261201-100000", address: "http://localhost:4000", warnings: ["its backup schedule was not set up: no crontab"], backupsCopied: true },
        ],
        failed: 0
      });
    await fireEvent.click(screen.getByRole("button", { name: "Rebuild 1 instance" }));
    await waitFor(() => expect(screen.getByTestId("recover-outcome-main")).toHaveTextContent("rebuilt from snapshot 20261201-100000, runs at http://localhost:4000"));
    expect(screen.getByTestId("recover-outcome-main")).toHaveTextContent("no crontab");
  });
});
