import { render, screen, fireEvent, waitFor } from "@testing-library/svelte";
import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import BackupsView from "./BackupsView.svelte";
import { createBackupsState } from "../state/backups.svelte.js";
import { createInstanceActionsController } from "../state/instance-actions.js";
import { selectedInstance } from "../state/app-state.js";
import { ask, askText } from "../state/ask.svelte.js";

vi.mock("../state/ask.svelte.js", () => ({ ask: vi.fn(async () => true), askText: vi.fn(async () => "") }));


const reply = (data, status = 200) =>
  Promise.resolve({ ok: status < 300, status, json: () => Promise.resolve(data) });

const WARNING = "Encrypted backups can only be restored with their key.";

describe("snapshot encryption card", () => {
  let enabled;
  let posts;

  const status = () => ({
    enabled,
    algorithm: enabled ? "mlkem768x25519" : "",
    recipient: "",
    keyId: enabled ? "0123456789ab" : "",
    keyStored: enabled,
    keyPath: enabled ? "/work/backup-keys/inst.0123456789ab.age-key" : "",
    format: "age",
    warning: WARNING
  });

  beforeEach(() => {
    enabled = false;
    posts = [];
    selectedInstance.set("inst");
    globalThis.fetch = vi.fn((url, options = {}) => {
      if (url.endsWith("/api/instances/inst/backups/encryption")) {
        if (options.method === "POST") {
          const body = JSON.parse(options.body);
          posts.push(body);
          enabled = body.enabled;
        }
        return reply(status());
      }
      return reply({});
    });
  });
  afterEach(() => vi.unstubAllGlobals());

  function setup() {
    const notify = { setLoading: vi.fn(), setError: vi.fn(), setSuccess: vi.fn() };
    const backups = createBackupsState({
      backendUrl: "",
      notify,
      getSelectedInstance: () => "inst",
      getCurrentPage: () => "backups"
    });
    render(BackupsView, { backups, onOpenRestoreBackupModal: () => {}, onExecuteRestoreArchive: () => {} });
    return backups;
  }

  it("shows the warning, and turns on only after the warning is confirmed", async () => {
    const backups = setup();
    await backups.fetchBackupEncryption();
    await waitFor(() => expect(screen.getByText(WARNING)).toBeTruthy());

    ask.mockReset().mockResolvedValue(false);
    await fireEvent.click(screen.getByRole("button", { name: "Turn on" }));
    expect(posts).toEqual([]);

    ask.mockReset().mockResolvedValue(true);
    await fireEvent.click(screen.getByRole("button", { name: "Turn on" }));
    await waitFor(() => expect(posts).toEqual([{ enabled: true, newKey: false, iUnderstandKeyLoss: true }]));
    expect(ask.mock.calls[0][0]).toContain(WARNING);
    await waitFor(() => expect(screen.getByText("0123456789ab")).toBeTruthy());
    expect(screen.getByRole("button", { name: "Turn off" })).toBeTruthy();
  });
});

describe("restore of an encrypted set without its key", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("asks for the key file and posts again with keyFile", async () => {
    const bodies = [];
    vi.stubGlobal("fetch", async (url, options) => {
      const body = JSON.parse(options.body);
      bodies.push(body);
      if (!body.keyFile) {
        return { ok: false, status: 422, json: async () => ({ error: "no key", missingKeyId: "0123456789ab" }) };
      }
      return { ok: true, status: 200, json: async () => ({ message: "restored" }) };
    });
    askText.mockResolvedValue("/keys/inst.age-key");
    const s = { error: "", success: "" };
    const c = createInstanceActionsController({
      backendUrl: "",
      notify: { setError: (v) => (s.error = v), setSuccess: (v) => (s.success = v), setLoading: () => {} },
      bindings: {
        getSelectedInstance: () => "inst",
        getRestoreInstanceForm: () => ({ dbFile: "/b/db.sql.gz.age" }),
        setShowRestoreBackupModal: () => {}
      },
      callbacks: { initDashboard: async () => {} }
    });
    await c.executeRestoreInstance();
    expect(askText.mock.calls[0][0]).toContain("0123456789ab");
    expect(bodies).toEqual([{ dbFile: "/b/db.sql.gz.age" }, { dbFile: "/b/db.sql.gz.age", keyFile: "/keys/inst.age-key" }]);
    expect(s.success).toBe("restored");
  });
});
