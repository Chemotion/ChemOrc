// Updating chemOrc from the dashboard: the button's state, the question that
// names both versions, the dry run, a refusal, and the wait for the new program.
import { render, screen, fireEvent, waitFor } from "@testing-library/svelte";
import "@testing-library/jest-dom";
import { describe, it, expect, beforeEach, vi } from "vitest";
import ChemOrcUpdate from "../components/ChemOrcUpdate.svelte";
import { createChemOrcUpdateState } from "./chemorc-update.svelte.js";
import { ask } from "./ask.svelte.js";

vi.mock("./ask.svelte.js", () => ({ ask: vi.fn(async () => true), askText: vi.fn(async () => "") }));

const reply = (data, status = 200) =>
  Promise.resolve({ ok: status < 300, status, json: () => Promise.resolve(data) });

const NEWER = { current: "3.1.2", latest: "v3.2.0", available: true, airgapped: false, checkFailed: false };

describe("update chemOrc", () => {
  let answers;
  let requests;
  let reload;
  let update;

  beforeEach(() => {
    requests = [];
    reload = vi.fn();
    ask.mockReset().mockResolvedValue(true);
    answers = { get: [NEWER], post: { status: "success", version: "v3.2.0", restarting: true } };
    globalThis.fetch = vi.fn((url, options = {}) => {
      const method = options.method || "GET";
      requests.push(`${method} ${url}`);
      if (url !== "/api/system/chemorc-update") return reply({}, 404);
      if (method === "POST") return typeof answers.post === "function" ? answers.post() : reply(answers.post);
      const next = answers.get.length > 1 ? answers.get.shift() : answers.get[0];
      return next instanceof Error ? Promise.reject(next) : reply(next);
    });
    update = createChemOrcUpdateState({ backendUrl: "", reload, pollMs: 1, giveUpMs: 200 });
  });

  it("shows no button when nothing newer is released", async () => {
    answers.get = [{ ...NEWER, latest: "3.1.2", available: false }];
    await update.load();
    render(ChemOrcUpdate, { update });
    expect(screen.queryByTestId("chemorc-update")).toBeNull();
  });

  it("shows the button, naming the version, when a newer one is released", async () => {
    await update.load();
    render(ChemOrcUpdate, { update });
    expect(screen.getByRole("button", { name: "Update chemOrc to v3.2.0" })).toBeInTheDocument();
  });

  it("says an air-gapped installation has no update", async () => {
    answers.get = [{ ...NEWER, available: false, airgapped: true }];
    await update.load();
    render(ChemOrcUpdate, { update });
    expect(screen.queryByTestId("chemorc-update")).toBeNull();
    expect(screen.getByTestId("chemorc-update-airgapped")).toHaveTextContent("Air-gapped");
  });

  it("asks with both versions, posts, waits for the new program, then reloads", async () => {
    await update.load();
    answers.get = [new Error("down"), { ...NEWER, current: "3.1.2" }, { ...NEWER, current: "3.2.0", available: false }];
    await update.update();
    expect(ask.mock.calls[0][0]).toContain("3.1.2");
    expect(ask.mock.calls[0][0]).toContain("v3.2.0");
    expect(requests.filter((r) => r.startsWith("POST"))).toEqual(["POST /api/system/chemorc-update"]);
    expect(reload).toHaveBeenCalledTimes(1);
  });

  it("does nothing when the question is declined", async () => {
    await update.load();
    ask.mockResolvedValue(false);
    await update.update();
    expect(requests.filter((r) => r.startsWith("POST"))).toEqual([]);
  });

  it("shows the server's refusal and does not wait", async () => {
    await update.load();
    answers.post = () => reply({ error: "could not write next to the program" }, 500);
    await update.update();
    expect(update.error).toContain("could not write next to the program");
    expect(update.updating).toBe("");
    expect(reload).not.toHaveBeenCalled();
  });

  it("shows what a dry run describes and does not wait", async () => {
    await update.load();
    answers.post = { status: "success", restarting: false, message: "[DRY-RUN] would replace chemOrc" };
    await update.update();
    expect(update.message).toContain("[DRY-RUN]");
    expect(update.updating).toBe("");
    expect(reload).not.toHaveBeenCalled();
  });

  it("says so when the dashboard does not come back", async () => {
    await update.load();
    answers.get = [new Error("down")];
    await update.update();
    await waitFor(() => expect(update.error).toContain("did not come back"));
    expect(update.updating).toBe("");
    expect(reload).not.toHaveBeenCalled();
  });

  it("clicking the button runs the update", async () => {
    await update.load();
    render(ChemOrcUpdate, { update });
    answers.get = [{ ...NEWER, current: "3.2.0", available: false }];
    await fireEvent.click(screen.getByRole("button", { name: "Update chemOrc to v3.2.0" }));
    await waitFor(() => expect(reload).toHaveBeenCalled());
  });

  it("stops waiting for the new program once the session is over", async () => {
    await update.load();
    answers.get = [new Error("down")];
    const running = update.update();
    await waitFor(() => expect(update.updating).not.toBe(""));
    update.reset();
    await running;
    expect(update.error).toBe("");
    expect(update.info).toBe(null);
  });
});
