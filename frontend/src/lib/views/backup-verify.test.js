import { render, screen, fireEvent, waitFor } from "@testing-library/svelte";
import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import BackupsView from "./BackupsView.svelte";
import { createBackupsState } from "../state/backups.svelte.js";
import { selectedInstance } from "../state/app-state.js";

const reply = (data, status = 200) =>
  Promise.resolve({ ok: status < 300, status, json: () => Promise.resolve(data) });

describe("backup verification in the Backups view", () => {
  let sets;
  let records;
  let verifyBodies;
  let verifyAnswer;

  beforeEach(() => {
    sets = [
      { timestampStr: "20261202-020000", elnVersion: "4.0.2", keep: true, reason: "newest", encrypted: false },
      {
        timestampStr: "20261201-020000",
        elnVersion: "4.0.2",
        keep: true,
        reason: "daily",
        encrypted: false,
        verified: { ok: false, time: "2026-12-02T03:00:00Z", reason: "a.data.tar.gz: unexpected EOF" }
      }
    ];
    records = {};
    verifyBodies = [];
    verifyAnswer = { kind: "snapshot", target: "20261202-020000", ok: true, time: "2026-12-03T03:00:00Z" };
    selectedInstance.set("inst");
    globalThis.fetch = vi.fn((url, options = {}) => {
      if (url.endsWith("/api/instances/inst/backups/verify")) {
        if (options.method === "POST") {
          verifyBodies.push(JSON.parse(options.body));
          return reply(verifyAnswer);
        }
        return reply(records);
      }
      if (url.includes("/api/instances/inst/backups?type=snapshot")) return reply(sets);
      if (url.includes("/api/instances/inst/backups?type=archive")) return reply([
        { id: "aaa111bbb222", time: "2026-12-01T10:00:00Z", hostname: "h", keep: true, reason: "Newest archive (always kept)" },
        { id: "ccc333ddd444", time: "2026-01-01T10:00:00Z", hostname: "h", keep: false, reason: "Exceeds weekly limit of 2 (Week 3)" }
      ]);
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
    return { backups, notify };
  }

  it("shows each set's last result and verifies a set on its button", async () => {
    const { backups, notify } = setup();
    await backups.fetchBackupsList();
    expect(await screen.findByText("damaged", { selector: ".badge" })).toBeInTheDocument();
    expect(screen.getByText(/unexpected EOF/)).toBeInTheDocument();
    expect(screen.getByText("not verified")).toBeInTheDocument();

    const buttons = screen.getAllByRole("button", { name: /^Verify 2026/ });
    expect(buttons).toHaveLength(2);
    await fireEvent.click(buttons[0]);
    await waitFor(() => expect(verifyBodies).toEqual([{ target: "20261202-020000" }]));
    await waitFor(() => expect(notify.setSuccess).toHaveBeenCalledWith("Snapshot 20261202-020000 read back intact."));
  });

  it("reports a damaged set as an error, and verifies the archive", async () => {
    const { backups, notify } = setup();
    verifyAnswer = { kind: "snapshot", target: "20261202-020000", ok: false, reason: "x.sql.gz: it is incomplete" };
    await backups.fetchBackupsList();
    await fireEvent.click((await screen.findAllByRole("button", { name: /^Verify 2026/ }))[0]);
    await waitFor(() =>
      expect(notify.setError).toHaveBeenLastCalledWith("Snapshot 20261202-020000 is DAMAGED: x.sql.gz: it is incomplete")
    );

    records = { archive: { ok: true, time: "2026-12-03T04:00:00Z" } };
    verifyAnswer = { kind: "archive", ok: true, time: "2026-12-03T04:00:00Z" };
    await backups.fetchBackupsList({ kind: "archive" });
    await fireEvent.click(screen.getByRole("tab", { name: /Archives/ }));
    expect(await screen.findByText(/^checked /)).toBeInTheDocument();
    await fireEvent.click(await screen.findByRole("button", { name: "Verify Archive" }));
    await waitFor(() => expect(verifyBodies.at(-1)).toEqual({ target: "" }));
    await waitFor(() => expect(notify.setSuccess).toHaveBeenCalledWith("The archive read back intact."));
  });

  it("marks the archive the next clean-up deletes, with the reason, and keeps the reason of one that stays", async () => {
    const { backups } = setup();
    await backups.fetchBackupsList({ kind: "archive" });
    await fireEvent.click(screen.getByRole("tab", { name: /Archives/ }));
    const row = (name) => document.querySelector(`tr[data-backup="${name}"]`);
    expect(row("ccc333dd")).toHaveTextContent("deleted by the next clean-up");
    expect(row("ccc333dd")).toHaveTextContent("on this computer: Exceeds weekly limit of 2 (Week 3)");
    expect(row("aaa111bb")).not.toHaveTextContent("deleted by the next clean-up");
    expect(row("aaa111bb").querySelector('[title="Newest archive (always kept)"]')).not.toBeNull();
  });
});
