import "@testing-library/jest-dom";
import { render, screen, fireEvent, waitFor } from "@testing-library/svelte";
import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import HistoryPanel from "./HistoryPanel.svelte";
import { createSystemToolsState } from "../state/system-tools.svelte.js";

const json = (data, status = 200) => Promise.resolve(new Response(JSON.stringify(data), { status }));
const defer = () => {
  let resolve;
  const promise = new Promise((r) => (resolve = r));
  return { promise, resolve };
};
const on = { enabled: true, repoExists: true, entries: [{ id: "abc1234", date: "2026-12-01", subject: "first" }] };

describe("the history panel states", () => {
  const orig = globalThis.fetch;
  let tools;
  beforeEach(() => {
    tools = createSystemToolsState({ backendUrl: "", notify: { setLoading() {}, setError() {}, setSuccess() {} } });
  });
  afterEach(() => (globalThis.fetch = orig));

  it("shows Loading…, then the records", async () => {
    const d = defer();
    globalThis.fetch = vi.fn(() => d.promise);
    render(HistoryPanel, { tools });
    expect(screen.getByRole("status")).toHaveTextContent("Loading…");
    d.resolve(new Response(JSON.stringify(on), { status: 200 }));
    expect(await screen.findByText("abc1234", { selector: "td" })).toBeInTheDocument();
  });

  it("says the history is off when it is off", async () => {
    globalThis.fetch = vi.fn(() => json({ enabled: false, repoExists: false, entries: [] }));
    render(HistoryPanel, { tools });
    expect(await screen.findByText(/The history is off/)).toBeInTheDocument();
  });

  it("shows a failure with the error and Try again", async () => {
    let fail = true;
    globalThis.fetch = vi.fn(() => (fail ? json({ error: "git missing" }, 500) : json(on)));
    render(HistoryPanel, { tools });
    expect(await screen.findByText(/The history could not be read\. git missing/)).toBeInTheDocument();
    fail = false;
    await fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(await screen.findByText("abc1234", { selector: "td" })).toBeInTheDocument();
  });

  it("shows Loading… in the detail at once on Show, then the text; a failure can be retried", async () => {
    const d = defer();
    let mode = "slow";
    globalThis.fetch = vi.fn((url) => {
      if (url.includes("/show")) return mode === "slow" ? d.promise : mode === "fail" ? json({ error: "bad id" }, 500) : json({ text: "the record" });
      return json(on);
    });
    render(HistoryPanel, { tools });
    await fireEvent.click(await screen.findByRole("button", { name: "Show" }));
    const detail = await screen.findByTestId("history-detail");
    expect(detail).toHaveTextContent("Loading…");
    mode = "fail";
    d.resolve(new Response(JSON.stringify({ error: "bad id" }), { status: 500 }));
    expect(await screen.findByText(/It could not be loaded\. bad id/)).toBeInTheDocument();
    mode = "ok";
    await fireEvent.click(screen.getAllByRole("button", { name: "Try again" })[0]);
    expect(await screen.findByText("the record")).toBeInTheDocument();
  });

  it("Refresh reads the history again", async () => {
    globalThis.fetch = vi.fn(() => json(on));
    render(HistoryPanel, { tools });
    await screen.findByText("abc1234", { selector: "td" });
    const reads = () => globalThis.fetch.mock.calls.filter(([u]) => u.endsWith("/api/system/history")).length;
    expect(reads()).toBe(1);
    await fireEvent.click(screen.getByRole("button", { name: "Refresh" }));
    await waitFor(() => expect(reads()).toBe(2));
  });

  it("Turn Off, offered when git is missing, switches the history off without deleting it", async () => {
    const problem = { enabled: true, repoExists: false, entries: [], gitProblem: "git is not installed" };
    globalThis.fetch = vi.fn((url, options) =>
      options?.method === "POST" ? json({ history: { enabled: false, repoExists: false, entries: [] }, message: "The history is off." }) : json(problem)
    );
    render(HistoryPanel, { tools });
    expect(await screen.findByTestId("history-git-problem")).toHaveTextContent("git is not installed");
    await fireEvent.click(screen.getByRole("button", { name: "Turn Off" }));
    await waitFor(() => expect(screen.queryByTestId("history-git-problem")).toBeNull());
    const post = globalThis.fetch.mock.calls.find(([u, o]) => o?.method === "POST");
    expect(post[0]).toMatch(/\/api\/system\/history\/disable$/);
    expect(JSON.parse(post[1].body)).toEqual({ delete: false });
  });
});
