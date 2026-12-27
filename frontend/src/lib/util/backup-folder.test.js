import "@testing-library/jest-dom";
import { render, fireEvent, within } from "@testing-library/svelte";
import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import BackupsView from "../views/BackupsView.svelte";
import { createBackupsState } from "../state/backups.svelte.js";
import { changeText, createLocalFolderController, folderNote, keptFolderLines, newFolderState } from "./backup-folder.js";
import RemoveInstanceModal from "../components/modals/RemoveInstanceModal.svelte";
import { selectedInstance } from "../state/app-state.js";
import { ask } from "../state/ask.svelte.js";

vi.mock("../state/ask.svelte.js", () => ({ ask: vi.fn(async () => true), askText: vi.fn(async () => "") }));

const own = { kind: "snapshot", folder: "/work/instances/inst-1/backup", default: "/work/instances/inst-1/backup", chosen: false, bytes: 2048, size: "2.0 KiB", network: "" };
const chosen = { ...own, folder: "/mnt/nas/eln", chosen: true, network: "NFS" };
const change = { kind: "snapshot", from: own.folder, to: "/mnt/nas/eln", entries: 2, bytes: 2048, size: "2.0 KiB", warnings: [], message: "This moves 2.0 KiB (2 files and folders) of the snapshots of inst from /work/instances/inst-1/backup to /mnt/nas/eln." };
const reply = (data, status = 200) => Promise.resolve(new Response(JSON.stringify(data), { status }));
const section = () => within(document.getElementById("snapshot-folder-section"));

describe("folder helpers", () => {
  it("say what the folder is and what a change does", () => {
    expect(folderNote(own)).toBe("the instance's own folder, 2.0 KiB");
    expect(folderNote(chosen)).toBe("chosen, 2.0 KiB, on NFS");
    expect(changeText({ ...change, warnings: ["Consider SFTP."] })).toBe(change.message + " Consider SFTP.");
  });
});

describe("the folder of the snapshots on the Backups page", () => {
  const orig = globalThis.fetch;
  let folder;
  let calls;
  let respond;
  let notify;

  function setup() {
    const backups = createBackupsState({ notify, getSelectedInstance: () => "inst", getCurrentPage: () => "backups" });
    render(BackupsView, { backups, onOpenRestoreBackupModal() {}, onExecuteRestoreArchive() {} });
    return backups;
  }

  beforeEach(() => {
    selectedInstance.set("inst");
    folder = own;
    calls = [];
    respond = () => undefined;
    notify = { setLoading() {}, setError: vi.fn(), setSuccess: vi.fn() };
    ask.mockClear();
    globalThis.fetch = vi.fn((url, options = {}) => {
      const method = options.method || "GET";
      const body = options.body ? JSON.parse(options.body) : undefined;
      const m = /\/backups\/folder(\/check)?(\?kind=(\w+))?$/.exec(url);
      if (!m) return reply([]);
      calls.push({ method, suffix: m[1] || "", body });
      return respond(method, m[1] || "", body) || reply(folder);
    });
  });
  afterEach(() => (globalThis.fetch = orig));

  it("shows the folder, checks another one and moves the snapshots after asking with the size", async () => {
    const backups = setup();
    await backups.folders.snapshot.fetchFolder();
    expect(await section().findByText(own.folder)).toBeInTheDocument();
    expect(section().queryByRole("button", { name: "Back to the Instance's Folder" })).toBeNull();

    await fireEvent.click(section().getByRole("button", { name: "Choose Another Folder" }));
    await fireEvent.input(section().getByLabelText("Folder"), { target: { value: " /mnt/nas/eln " } });
    respond = (method, suffix) => (suffix === "/check" ? reply(change) : undefined);
    await fireEvent.click(section().getByRole("button", { name: "Check the Folder" }));
    expect(await section().findByText(change.message)).toBeInTheDocument();
    expect(calls.at(-1)).toEqual({ method: "POST", suffix: "/check", body: { kind: "snapshot", path: "/mnt/nas/eln" } });

    respond = (method, suffix, body) => {
      if (method !== "POST" || suffix) return undefined;
      if (!body.move) return reply({ error: change.message, confirm: "move", change }, 409);
      folder = chosen;
      return reply({ folder: chosen, change });
    };
    await fireEvent.click(section().getByRole("button", { name: "Save and Move" }));
    expect(await section().findByText(chosen.folder)).toBeInTheDocument();
    expect(ask).toHaveBeenCalledTimes(1);
    expect(ask.mock.calls[0][0]).toContain("This moves 2.0 KiB");
    expect(calls.filter((c) => c.method === "POST" && !c.suffix).map((c) => c.body)).toEqual([
      { kind: "snapshot", path: "/mnt/nas/eln" },
      { kind: "snapshot", path: "/mnt/nas/eln", move: true }
    ]);
    expect(notify.setSuccess).toHaveBeenCalledWith("The snapshots are kept in /mnt/nas/eln from now on.");
    expect(section().getByRole("button", { name: "Back to the Instance's Folder" })).toBeInTheDocument();
  });

  it("changes nothing when the move is declined, and shows a refusal", async () => {
    ask.mockResolvedValueOnce(false);
    respond = (method, suffix, body) => (method === "POST" && !suffix ? reply({ error: change.message, confirm: "move", change }, 409) : undefined);
    const backups = setup();
    await backups.folders.snapshot.fetchFolder();
    await fireEvent.click(await section().findByRole("button", { name: "Choose Another Folder" }));
    await fireEvent.input(section().getByLabelText("Folder"), { target: { value: "/mnt/nas/eln" } });
    await fireEvent.click(section().getByRole("button", { name: "Save and Move" }));
    expect(await section().findByText("Nothing was changed.")).toBeInTheDocument();
    expect(calls.filter((c) => c.method === "POST" && c.body.move)).toEqual([]);

    respond = (method, suffix) => (method === "POST" && !suffix ? reply({ error: "/mnt/nas/eln is the folder of the archives of other" }, 400) : undefined);
    await fireEvent.click(section().getByRole("button", { name: "Save and Move" }));
    expect(await section().findByText(/is the folder of the archives of other/)).toBeInTheDocument();
  });
});

describe("the folder form's answers", () => {
  const orig = globalThis.fetch;
  let respond;
  let notify;
  let backups;

  beforeEach(async () => {
    selectedInstance.set("inst");
    respond = () => undefined;
    notify = { setLoading() {}, setError: vi.fn(), setSuccess: vi.fn() };
    ask.mockClear();
    globalThis.fetch = vi.fn((url, options = {}) => {
      if (!/\/backups\/folder(\/check)?(\?kind=(\w+))?$/.test(url)) return reply([]);
      return respond(options.method || "GET") || reply(chosen);
    });
    backups = createBackupsState({ notify, getSelectedInstance: () => "inst", getCurrentPage: () => "backups" });
    render(BackupsView, { backups, onOpenRestoreBackupModal() {}, onExecuteRestoreArchive() {} });
    await backups.folders.snapshot.fetchFolder();
  });
  afterEach(() => (globalThis.fetch = orig));

  it("shows the refusal of going back to the instance's folder, with the form closed", async () => {
    respond = (method) => (method === "POST" ? reply({ error: "the folder is busy" }, 500) : undefined);
    await fireEvent.click(await section().findByRole("button", { name: "Back to the Instance's Folder" }));
    expect(await section().findByText("the folder is busy")).toBeInTheDocument();
  });

  it("says a successful answer it cannot read, not a missing field", async () => {
    respond = (method) => (method === "POST" ? Promise.resolve(new Response("", { status: 200 })) : undefined);
    await fireEvent.click(await section().findByRole("button", { name: "Back to the Instance's Folder" }));
    expect(await section().findByText(/Request failed: The server's answer could not be read/)).toBeInTheDocument();
  });

  it("keeps the warnings of a move with nothing to move in the message", async () => {
    respond = (method) => (method === "POST" ? reply({ folder: chosen, change: { ...change, entries: 0, warnings: ["Consider SFTP."] } }) : undefined);
    await fireEvent.click(await section().findByRole("button", { name: "Back to the Instance's Folder" }));
    await vi.waitFor(() => expect(notify.setSuccess).toHaveBeenCalledWith("The snapshots are kept in /mnt/nas/eln from now on. Consider SFTP."));
  });
});

describe("the removal of an instance", () => {
  it("names the folders chosen for its backups as kept", () => {
    expect(keptFolderLines([own, { ...chosen, kind: "archive", folder: "/mnt/disk2/arch" }])).toEqual([
      "The archives in /mnt/disk2/arch stay there: a folder chosen for backups is never deleted.",
    ]);
    expect(keptFolderLines(null)).toEqual([]);
  });

  it("keeps the lines of two kept folders apart", async () => {
    vi.stubGlobal("fetch", vi.fn((url) => reply(url.includes("kind=snapshot") ? chosen : { ...own, kind: "archive", folder: "/mnt/disk2/arch", chosen: true })));
    try {
      const { findByText } = render(RemoveInstanceModal, {
        props: { selectedInstance: "inst", showRemoveInstanceConfirmModal: true, instanceActions: {}, destructiveConfirmText: "", destructiveDryRun: false, removeForce: false },
      });
      await findByText(/The archives in \/mnt\/disk2\/arch stay there/);
      expect(document.getElementById("remove-kept-backups").textContent).toMatch(/is never deleted\. The archives in/);
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it("shows them in its confirmation", async () => {
    const fetchMock = vi.fn((url) => reply(url.includes("kind=snapshot") ? chosen : { ...own, kind: "archive" }));
    vi.stubGlobal("fetch", fetchMock);
    try {
      const { findByText, getByText } = render(RemoveInstanceModal, {
        props: { selectedInstance: "inst", showRemoveInstanceConfirmModal: true, instanceActions: {}, destructiveConfirmText: "", destructiveDryRun: false, removeForce: false },
      });
      expect(getByText(/Its backups are kept/)).toBeInTheDocument();
      expect(await findByText(/The snapshots in \/mnt\/nas\/eln stay there/)).toBeInTheDocument();
      expect(fetchMock.mock.calls.map((c) => c[0])).toContainEqual(expect.stringContaining("/api/instances/inst/backups/folder?kind=archive"));
    } finally {
      vi.unstubAllGlobals();
    }
  });
});

it("tells no other instance that a request for the first one failed", async () => {
  let name = "one";
  const before = globalThis.fetch;
  globalThis.fetch = vi.fn(async () => {
    name = "two";
    throw new Error("connection lost");
  });
  const state = newFolderState("snapshot");
  const folder = createLocalFolderController({ notify: { setError() {}, setSuccess() {}, setLoading() {} }, getInstance: () => name, state });
  await folder.check();
  expect([state.result, state.working]).toEqual([null, false]);
  globalThis.fetch = before;
});

it("stays busy with the request of the instance chosen since", async () => {
  let name = "one";
  const before = globalThis.fetch;
  const ends = {};
  globalThis.fetch = vi.fn((url) => new Promise((done) => (ends[url.includes("/one/") ? "one" : "two"] = () => done(new Response("{}")))));
  const state = newFolderState("snapshot");
  const folder = createLocalFolderController({ notify: { setError() {}, setSuccess() {}, setLoading() {} }, getInstance: () => name, state });
  const first = folder.check();
  name = "two";
  folder.reset();
  const second = folder.check();
  ends.one();
  await first;
  expect(state.working).toBe(true);
  ends.two();
  await second;
  expect(state.working).toBe(false);
  globalThis.fetch = before;
});
