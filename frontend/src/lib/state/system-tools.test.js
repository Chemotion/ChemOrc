import { render, screen, fireEvent, waitFor } from "@testing-library/svelte";
import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import HistoryPanel from "../components/HistoryPanel.svelte";
import SupportBundlePanel from "../components/SupportBundlePanel.svelte";
import { createSystemToolsState, supportBundleUrl } from "./system-tools.svelte.js";
import { ask } from "./ask.svelte.js";

vi.mock("./ask.svelte.js", () => ({ ask: vi.fn(async () => true), askText: vi.fn(async () => "") }));


const reply = (data, status = 200) =>
  Promise.resolve({ ok: status < 300, status, json: () => Promise.resolve(data) });

describe("history and support bundle panels", () => {
  let history;
  let requests;
  let notify;
  let tools;

  beforeEach(() => {
    history = { enabled: false, repoExists: false, entries: [] };
    requests = [];
    notify = { setLoading: vi.fn(), setError: vi.fn(), setSuccess: vi.fn() };
    ask.mockReset().mockResolvedValue(true);
    globalThis.fetch = vi.fn((url, options = {}) => {
      const method = options.method || "GET";
      requests.push(`${method} ${url}`);
      if (url === "/api/system/history") return reply(history);
      if (url === "/api/system/history/enable") {
        history = {
          enabled: true,
          repoExists: true,
          entries: [{ id: "abc1234", date: "2026-12-09 10:00:00", subject: "History turned on" }]
        };
        return reply({ status: "success", message: "The history of chemOrc's files is on.", history });
      }
      if (url === "/api/system/history/show?id=abc1234") return reply({ id: "abc1234", text: "A\tchem_orc.yml" });
      if (url === "/api/system/history/diff?from=abc1234") return reply({ text: "+services: {}" });
      if (url === "/api/system/history/restore") {
        return reply({ status: "success", id: "abc1234", restored: ["chem_orc.yml"], kept: [], composeRestored: ["a-1"] });
      }
      if (url === "/api/system/history/prune") return reply({ status: "success", message: "Pruned.", history });
      if (url === "/api/system/history/disable") {
        history = { enabled: false, repoExists: !JSON.parse(options.body).delete, entries: [] };
        return reply({ status: "success", message: "Off.", history });
      }
      return reply({ error: "unexpected " + url }, 404);
    });
    tools = createSystemToolsState({ backendUrl: "", notify });
  });
  afterEach(() => vi.unstubAllGlobals());

  it("is off by default and turns on", async () => {
    render(HistoryPanel, { tools });
    expect(await screen.findByText(/The history is off/)).toBeTruthy();
    await fireEvent.click(screen.getByRole("button", { name: "Turn On" }));
    expect(await screen.findByText("History turned on")).toBeTruthy();
    expect(requests).toContain("POST /api/system/history/enable");
    expect(notify.setSuccess).toHaveBeenCalledWith("The history of chemOrc's files is on.");
  });

  it("says git is needed, and disables Turn On, when the server reports no usable git", async () => {
    const message = "git must be installed and available in PATH for this feature to work.";
    history = { enabled: false, repoExists: false, entries: [], gitProblem: message };
    render(HistoryPanel, { tools });
    expect((await screen.findByTestId("history-git-problem")).textContent).toBe(message);
    expect(screen.getByRole("button", { name: "Turn On" }).disabled).toBe(true);
  });

  it("shows a record and its changes, and restores after confirming, naming the restored compose file", async () => {
    history = { enabled: true, repoExists: true, entries: [{ id: "abc1234", date: "2026-12-09 10:00:00", subject: "start" }] };
    render(HistoryPanel, { tools });
    await screen.findByText("start");
    await fireEvent.click(screen.getByRole("button", { name: "Show" }));
    expect((await screen.findByTestId("history-detail")).textContent).toContain("A\tchem_orc.yml");
    await fireEvent.click(screen.getByRole("button", { name: "Changes" }));
    expect(await screen.findByText("+services: {}")).toBeTruthy();

    await fireEvent.click(screen.getByRole("button", { name: "Restore" }));
    await waitFor(() => expect(requests).toContain("POST /api/system/history/restore"));
    const sent = globalThis.fetch.mock.calls.find(([u]) => u === "/api/system/history/restore")[1];
    expect(JSON.parse(sent.body)).toEqual({ id: "abc1234" });
    expect(notify.setSuccess.mock.calls.at(-1)[0]).toMatch(/Restored 1 file\(s\) from abc1234.*a-1/);
  });

  it("does nothing when the confirmation is declined", async () => {
    history = { enabled: true, repoExists: true, entries: [{ id: "abc1234", date: "d", subject: "start" }] };
    ask.mockResolvedValue(false);
    render(HistoryPanel, { tools });
    await screen.findByText("start");
    await fireEvent.click(screen.getByRole("button", { name: "Restore" }));
    await fireEvent.click(screen.getByRole("button", { name: "Drop the Older Records" }));
    await fireEvent.click(screen.getByRole("button", { name: "Turn Off and Delete the History" }));
    expect(requests.filter((r) => r.startsWith("POST"))).toEqual([]);
  });

  it("turns off with or without deleting the repository", async () => {
    history = { enabled: true, repoExists: true, entries: [{ id: "abc1234", date: "d", subject: "start" }] };
    render(HistoryPanel, { tools });
    await screen.findByText("start");
    await fireEvent.click(screen.getByRole("button", { name: "Turn Off" }));
    await screen.findByText(/its old repository is kept/);
    const body = JSON.parse(globalThis.fetch.mock.calls.find(([u]) => u === "/api/system/history/disable")[1].body);
    expect(body).toEqual({ delete: false });
  });

  it("links the support bundle, with the personal data only when asked", async () => {
    render(SupportBundlePanel, { tools });
    const link = await screen.findByRole("link", { name: "Download the Support Bundle" });
    expect(link.getAttribute("href")).toBe("/api/system/support-bundle");
    await fireEvent.click(screen.getByLabelText("Include the ELN's own log files"));
    await waitFor(() => expect(link.getAttribute("href")).toBe("/api/system/support-bundle?with-pii=true"));
    expect(supportBundleUrl("http://h", true)).toBe("http://h/api/system/support-bundle?with-pii=true");
  });

  it("names every instance whose log files the support bundle would hold, and says what is always in it", async () => {
    const { rerender } = render(SupportBundlePanel, { tools, instanceNames: ["lab-a"] });
    const text = screen.getByTestId("support-bundle-pii");
    expect(text).toHaveTextContent(
      "Also include the last lines of the instance lab-a's own log files (from the ELN container). This is highly advisable. However, they hold your users' personal data (names, e-mail and IP addresses, what they did): share the bundle only as your data-protection rules allow."
    );
    expect(screen.getByText("lab-a").tagName).toBe("EM");
    expect(screen.getByText("highly advisable").tagName).toBe("STRONG");
    await rerender({ tools, instanceNames: ["lab-a", "lab-b", "lab-c"] });
    expect(text).toHaveTextContent("the last lines of the instances lab-a, lab-b and lab-c's own log files (from the ELN container)");
    await rerender({ tools, instanceNames: [] });
    expect(text).toHaveTextContent("the last lines of the ELN's own log files (from the ELN container)");
    expect(screen.getByRole("button", { name: "About what the support bundle includes" })).toHaveAccessibleDescription(
      /chemOrc's log and configuration.*Passwords, tokens and keys are replaced/
    );
  });
});
