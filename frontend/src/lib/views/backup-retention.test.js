import { render, screen, fireEvent, waitFor, within } from "@testing-library/svelte";
import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import BackupsView from "./BackupsView.svelte";
import { createBackupsState } from "../state/backups.svelte.js";
import { selectedInstance } from "../state/app-state.js";

const reply = (data, status = 200) =>
  Promise.resolve({ ok: status < 300, status, json: () => Promise.resolve(data) });

const DEFAULTS = { keepDays: 7, keepWeekly: 2, keepMonthly: 12 };

describe("backup retention card", () => {
  let current;
  let posts;

  beforeEach(() => {
    current = { ...DEFAULTS };
    posts = [];
    selectedInstance.set("inst");
    globalThis.fetch = vi.fn((url, options = {}) => {
      if (url.includes("/api/instances/inst/backups/retention?place=snapshot-local")) {
        if (options.method === "POST") {
          const body = JSON.parse(options.body);
          posts.push(body);
          if (body.keepWeekly > 7) return reply({ error: "keep_weekly must be between 0 and 7, not 9" }, 400);
          current = body;
          return reply({ status: "success", retention: current });
        }
        return reply({ retention: current, defaults: DEFAULTS, weeklyUntilDays: 30 });
      }
      return reply([]);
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

  it("shows the instance's numbers and saves changed ones as numbers", async () => {
    const { backups, notify } = setup();
    await backups.fetchBackupRetention();
    const monthly = await screen.findByLabelText("Monthly snapshots (one per month)");
    expect(monthly.value).toBe("12");
    expect(screen.getByLabelText("Snapshots per week, up to 30 days").value).toBe("2");

    await fireEvent.input(monthly, { target: { value: "24" } });
    await fireEvent.click(document.getElementById("btn-save-retention"));
    await waitFor(() => expect(posts).toHaveLength(1));
    expect(posts[0]).toEqual({ ...DEFAULTS, keepMonthly: 24 });
    await waitFor(() => expect(notify.setSuccess).toHaveBeenCalledWith("Saved how long backups are kept."));
  });

  it("puts the defaults back into the form, and shows a refusal", async () => {
    current = { keepDays: 1, keepWeekly: 0, keepMonthly: 3 };
    const { backups, notify } = setup();
    await backups.fetchBackupRetention();
    await screen.findByLabelText("Monthly snapshots (one per month)");
    await fireEvent.click(within(document.getElementById("backup-retention-section")).getByRole("button", { name: "Defaults" }));
    expect(screen.getByLabelText("Monthly snapshots (one per month)").value).toBe("12");
    expect(posts).toHaveLength(0); // only Save sends

    await fireEvent.input(screen.getByLabelText("Snapshots per week, up to 30 days"), { target: { value: "9" } });
    await fireEvent.click(document.getElementById("btn-save-retention"));
    await waitFor(() => expect(notify.setError).toHaveBeenCalled());
    expect(String(notify.setError.mock.calls.at(-1)[0])).toContain("keep_weekly");
  });
});
