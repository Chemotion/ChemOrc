import "@testing-library/jest-dom";
import { render, screen, fireEvent, waitFor } from "@testing-library/svelte";
import { describe, it, expect, beforeEach, vi } from "vitest";
import KeptLoginsPanel from "./KeptLoginsPanel.svelte";
import { createSystemToolsState } from "../state/system-tools.svelte.js";
import { ask } from "../state/ask.svelte.js";

vi.mock("../state/ask.svelte.js", () => ({ ask: vi.fn(async () => true), askText: vi.fn(async () => "") }));

const reply = (data, status = 200) => Promise.resolve({ ok: status < 300, status, json: () => Promise.resolve(data) });
const status = { exists: true, unsaved: true, version: "abc", filename: "chem_orc.credentials", warning: "" };
const entry = { key: "old-1.removed-20261215-101112", stamp: "2026-12-15 10:11:12", places: [{ kind: "archive", location: "s3:https://s3.example.org/bucket/old" }], backupKeys: 2, hasPassword: true, backupsKept: false };

describe("the kept logins panel", () => {
  let kept;
  let requests;
  let notify;
  let tools;
  beforeEach(() => {
    kept = [entry];
    requests = [];
    notify = { setLoading: vi.fn(), setError: vi.fn(), setSuccess: vi.fn(), setCredentials: vi.fn() };
    ask.mockReset().mockResolvedValue(true);
    globalThis.fetch = vi.fn((url, options = {}) => {
      requests.push({ method: options.method || "GET", url, body: options.body });
      if (url === "/api/system/credentials/kept") return reply({ kept, credentials: status });
      if (url === "/api/system/credentials/forget") {
        kept = [];
        return reply({ kept, credentials: status });
      }
      return reply({ error: "unexpected " + url }, 404);
    });
    tools = createSystemToolsState({ backendUrl: "", notify });
  });

  it("shows nothing when no instance left logins", async () => {
    kept = [];
    await tools.fetchKeptLogins();
    render(KeptLoginsPanel, { tools });
    expect(requests.length).toBe(1);
    expect(screen.queryByTestId("kept-logins-panel")).not.toBeInTheDocument();
  });

  it("lists what each entry holds, and forgetting asks first and tells the notice", async () => {
    await tools.fetchKeptLogins();
    render(KeptLoginsPanel, { tools });
    expect(await screen.findByText(entry.key)).toBeInTheDocument();
    expect(screen.getByText(/archive place s3:https:\/\/s3\.example\.org\/bucket\/old, archive password, 2 backup keys \(removed 2026-12-15 10:11:12\)/)).toBeInTheDocument();

    ask.mockResolvedValueOnce(false);
    await fireEvent.click(screen.getByRole("button", { name: "Forget" }));
    expect(requests.some((r) => r.method === "POST")).toBe(false);
    expect(ask.mock.calls[0][0]).toMatch(/no longer open its backups at the remote places/);

    await fireEvent.click(screen.getByRole("button", { name: "Forget" }));
    await waitFor(() => expect(screen.queryByTestId("kept-logins-panel")).not.toBeInTheDocument());
    expect(JSON.parse(requests.find((r) => r.method === "POST").body)).toEqual({ key: entry.key });
    expect(notify.setCredentials).toHaveBeenCalledWith(status);
  });

  it("does not offer Forget for backups kept in a folder here", async () => {
    kept = [{ ...entry, backupsKept: true }];
    await tools.fetchKeptLogins();
    render(KeptLoginsPanel, { tools });
    expect(await screen.findByRole("button", { name: "Forget" })).toBeDisabled();
  });
});
