import "@testing-library/jest-dom";
import { render, screen, fireEvent } from "@testing-library/svelte";
import { get } from "svelte/store";
import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import WorkspaceExplorer from "./WorkspaceExplorer.svelte";
import WorkspaceFileModal from "./modals/WorkspaceFileModal.svelte";
import { createWorkspaceState } from "../state/workspace.svelte.js";
import { workspaceFiles, workspaceFilesLoading, workspaceFilesError, workspaceFilesLoaded } from "../state/app-state.js";

const json = (data, status = 200) => Promise.resolve(new Response(JSON.stringify(data), { status }));
const defer = () => {
  let resolve;
  const promise = new Promise((r) => (resolve = r));
  return { promise, resolve };
};
const notify = { setLoading() {}, setError() {}, setSuccess() {} };

describe("the workspace states", () => {
  const orig = globalThis.fetch;
  let ws;
  beforeEach(() => {
    workspaceFiles.set([]);
    workspaceFilesLoading.set(false);
    workspaceFilesError.set("");
    workspaceFilesLoaded.set(false);
    ws = createWorkspaceState({ notify });
  });
  afterEach(() => (globalThis.fetch = orig));


  it("file list: Loading…, then files, then 'No files found.'", async () => {
    const d = defer();
    globalThis.fetch = vi.fn(() => d.promise);
    const view = render(WorkspaceExplorer, { workspaceFiles: [], workspaceFilesLoading: false, BACKEND_URL: "" });
    const p = ws.fetchWorkspaceFiles();
    expect(await screen.findByRole("status")).toHaveTextContent("Loading…");
    d.resolve(new Response("[]", { status: 200 }));
    await p;
    await view.rerender({ workspaceFiles: get(workspaceFiles), workspaceFilesLoading: get(workspaceFilesLoading) });
    expect(await screen.findByText("No files found.")).toBeInTheDocument();
  });

  it("file list: a failure is shown with the error, not 'No files found.'", async () => {
    globalThis.fetch = vi.fn(() => json({ error: "disk gone" }, 500));
    render(WorkspaceExplorer, { workspaceFiles: [], workspaceFilesLoading: false, BACKEND_URL: "" });
    await ws.fetchWorkspaceFiles();
    expect(await screen.findByText(/The files could not be listed\. disk gone/)).toBeInTheDocument();
    expect(screen.queryByText("No files found.")).toBeNull();
    expect(screen.getByRole("button", { name: "Try again" })).toBeInTheDocument();
  });

  it("a file opens at once with Loading…, shows its content, and a failure can be retried", async () => {
    const d = defer();
    let mode = "slow";
    globalThis.fetch = vi.fn(() => (mode === "slow" ? d.promise : mode === "fail" ? json({ error: "denied" }, 500) : json({ content: "hello: 1" })));
    render(WorkspaceFileModal, { workspace: ws });
    const p = ws.openWorkspaceFile("chem_orc.txt");
    expect(await screen.findByRole("status")).toHaveTextContent("Loading…");
    expect(screen.getByRole("button", { name: "Edit" })).toBeDisabled();
    mode = "fail";
    d.resolve(new Response(JSON.stringify({ error: "denied" }), { status: 500 }));
    await p;
    expect(await screen.findByText(/The file could not be read\. denied/)).toBeInTheDocument();
    mode = "ok";
    await fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(await screen.findByDisplayValue("hello: 1")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Edit" })).toBeEnabled();
  });

  it("a secret file shows how to read it in a terminal, not its content, and can't be edited or downloaded", async () => {
    globalThis.fetch = vi.fn(() => json({ path: "instances/a/backup/main-4.0.2-20260701-020000.secrets.env", secret: true, content: "", instruction: "To see it, run: cat '/w/instances/a/backup/main-4.0.2-20260701-020000.secrets.env'" }));
    render(WorkspaceFileModal, { workspace: ws });
    await ws.openWorkspaceFile("instances/a/backup/main-4.0.2-20260701-020000.secrets.env");
    expect(await screen.findByTestId("secret-file-note")).toHaveTextContent("cat '/w/instances/a/backup/main-4.0.2-20260701-020000.secrets.env'");
    expect(screen.queryByPlaceholderText("File content...")).toBeNull();
    expect(screen.getByRole("button", { name: "Edit" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Download File" })).toBeDisabled();
  });

  it("a configuration file shows why it can't be edited here, and Edit is disabled", async () => {
    globalThis.fetch = vi.fn(() => json({ path: "chem_orc.yml", content: "a: 1", readOnly: "chem_orc.yml can't be edited here while the dashboard runs." }));
    render(WorkspaceFileModal, { workspace: ws });
    await ws.openWorkspaceFile("chem_orc.yml");
    expect(await screen.findByTestId("readonly-file-note")).toHaveTextContent("can't be edited here while the dashboard runs");
    expect(screen.getByRole("button", { name: "Edit" })).toBeDisabled();
  });

  it("a secret file is listed with a lock and no download button", async () => {
    const files = [
      { path: "instances", isDir: true, size: 0 },
      { path: "instances/a-1", isDir: true, size: 0, instance: "a" },
      { path: "instances/a-1/a-1-4.0.2-20260701-020000.secrets.env", isDir: false, size: 9, instance: "a", secret: true },
    ];
    render(WorkspaceExplorer, { workspaceFiles: files, workspaceFilesLoading: false, BACKEND_URL: "" });
    await fireEvent.click(screen.getByText("instances"));
    await fireEvent.click(await screen.findByText("a-1"));
    expect(await screen.findByTitle(/Holds a backup credential/)).toHaveTextContent("🔒");
    expect(screen.getByText("a-1-4.0.2-20260701-020000.secrets.env")).toBeInTheDocument();
    expect(screen.queryByTitle("Download file")).toBeNull();
  });

  it("reports an opened file and an upload, from its start to its answer", async () => {
    const files = [
      { path: "chem_orc.txt", isDir: false, size: 9 },
      { path: "instances", isDir: true, size: 0 },
      { path: "instances/a-1", isDir: true, size: 0, instance: "a" }
    ];
    workspaceFilesLoaded.set(true);
    globalThis.fetch = vi.fn(() => json({ message: "Uploaded." }));
    const calls = { onUploadStart: vi.fn(), onUploadSuccess: vi.fn(), onUploadError: vi.fn(), onOpenFile: vi.fn() };
    const { container } = render(WorkspaceExplorer, { workspaceFiles: files, ...calls });
    await fireEvent.click(screen.getByText("chem_orc.txt"));
    expect(calls.onOpenFile).toHaveBeenCalledWith("chem_orc.txt");
    await fireEvent.click(screen.getByText("instances"));
    await fireEvent.click(screen.getByTitle("Upload file to this folder"));
    const input = container.querySelector("input[type=file]");
    await fireEvent.change(input, { target: { files: [new File(["x"], "x.txt")] } });
    expect(calls.onUploadStart).toHaveBeenCalled();
    await vi.waitFor(() => expect(calls.onUploadSuccess).toHaveBeenCalledWith("Uploaded."));
    globalThis.fetch = vi.fn(() => json({ error: "disk full" }, 500));
    await fireEvent.change(input, { target: { files: [new File(["x"], "y.txt")] } });
    await vi.waitFor(() => expect(calls.onUploadError).toHaveBeenCalledWith("disk full"));
  });

  it("closing the file drops an answer still on its way", async () => {
    const d = defer();
    globalThis.fetch = vi.fn(() => d.promise);
    const p = ws.openWorkspaceFile("a.txt");
    ws.closeWorkspaceFileModal();
    d.resolve(new Response(JSON.stringify({ content: "late" }), { status: 200 }));
    await p;
    expect(ws.selectedWorkspaceFileContent).toBe("");
  });
});
