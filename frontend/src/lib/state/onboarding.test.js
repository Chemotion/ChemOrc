import { mount, unmount, tick } from "svelte";
import { screen, fireEvent, within, waitFor } from "@testing-library/svelte";
import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import GettingStartedView from "../views/GettingStartedView.svelte";
import { createOnboardingState } from "./onboarding.svelte.js";
import { loading } from "./app-state.js";

const plugins = ["glances", "proxy", "dozzle", "goaccess"];
const order = ["history", "glances", "proxy", "dozzle", "telemetry"];
const actions = { history: "Turn on", glances: "Start the System Dashboard", dozzle: "Start Dozzle", goaccess: "Start the Network Dashboard" };

const stepOf = (name, state) => ({
  name,
  state,
  title: `${name} title`,
  text: `${name} text`,
  cost: `${name} cost`,
  undoCLI: `${name} undo cli`,
  undoDashboard: `${name} undo dashboard`,
  place: `${name} place`,
  action: actions[name],
  recommended: name !== "proxy",
  plugin: plugins.includes(name),
  ...(name === "proxy"
    ? {
        choices: [
          { value: "nginx", label: "nginx", text: "Simple and light." },
          { value: "traefik", label: "Traefik", text: "For several instances." }
        ]
      }
    : {}),
  ...(name === "telemetry"
    ? { sharing: { telemetry: "report text", telemetryOn: false, mailingList: "list text", registered: false, privacyUrl: "https://example.org/privacy" } }
    : {})
});

const reply = (data, status = 200) => Promise.resolve({ ok: status < 400, status, json: () => Promise.resolve(data) });

describe("the Getting started page", () => {
  let server; // the backend's states, by step
  let jobs; // the plugins' background jobs, by step
  let posts;
  let onboarding;
  let onAnswered;
  let component;

  const answerOf = () => ({
    status: "success",
    toolJobs: jobs,
    onboarding: { show: true, offer: true, airgapped: false, welcome: "welcome text", firstInstance: "instance text", steps: Object.keys(server).map((n) => stepOf(n, server[n])) }
  });

  beforeEach(() => {
    server = Object.fromEntries(order.map((n) => [n, "pending"]));
    jobs = {};
    posts = [];
    loading.set(false);
    globalThis.fetch = vi.fn((url, options) => {
      const m = url.match(/^\/api\/system\/onboarding\/(\w+)$/);
      if (m && options?.method === "POST") {
        const body = JSON.parse(options.body);
        posts.push([m[1], body]);
        if (body.background) jobs[m[1]] = { state: "waiting" };
        else server[m[1]] = body.choice === "do" ? "done" : "skipped";
        return reply({ ...answerOf(), message: "ok" });
      }
      return reply(answerOf());
    });
    onAnswered = vi.fn();
    onboarding = createOnboardingState({ notify: { setLoading: vi.fn(), setError: vi.fn(), setSuccess: vi.fn() }, onAnswered });
  });
  afterEach(() => {
    if (component) unmount(component);
    component = null;
    onboarding.reset(); // or its timer goes on asking in the next tests
    vi.unstubAllGlobals();
  });

  async function show(props = {}) {
    await onboarding.fetchOnboarding();
    component = mount(GettingStartedView, { target: document.body, props: { onboarding, settings: {}, instanceName: "first", onNewInstance: vi.fn(), onSetUpProxy: vi.fn(), ...props } });
    await tick();
  }
  const stepEl = (name) => screen.getByTestId(`onboarding-step-${name}`);

  it("shows the welcome and every step with its explanation, in the server's order", async () => {
    await show();
    expect(screen.getByText("welcome text")).toBeInTheDocument();
    expect([...document.querySelectorAll("li[data-testid^=onboarding-step-]")].map((li) => li.dataset.testid)).toEqual(order.map((n) => `onboarding-step-${n}`));
    for (const text of ["history title", "history text", "history cost", "history undo dashboard"]) {
      expect(within(stepEl("history")).getByText(text, { exact: false })).toBeInTheDocument();
    }
    expect(screen.getByTestId("onboarding-progress").textContent).toBe("0 of 5 answered");
  });

  it("marks the plugins, and only them", async () => {
    await show();
    for (const name of order) {
      expect(stepEl(name).classList.contains("plugin"), name).toBe(plugins.includes(name));
      expect(within(stepEl(name)).queryAllByText(/^Plugin/).length, name).toBe(plugins.includes(name) ? 1 : 0);
    }
  });

  it("leaves out and doesn't count what the server leaves out", async () => {
    delete server.history;
    delete server.telemetry;
    await show();
    expect(screen.queryByTestId("onboarding-step-history")).not.toBeInTheDocument();
    expect(screen.getByTestId("onboarding-progress").textContent).toBe("0 of 3 answered");
  });

  it("skips a step and stores it on the server", async () => {
    await show();
    const skip = within(stepEl("history")).getByRole("button", { name: "Skip" });
    expect(skip.classList).toContain("btn-neutral");
    await fireEvent.click(skip);
    await waitFor(() => expect(stepEl("history").dataset.state).toBe("skipped"));
    expect(posts).toEqual([["history", { choice: "skip" }]]);
    expect(screen.getByTestId("onboarding-progress").textContent).toBe("1 of 5 answered");
    expect(stepEl("history").textContent).toContain("Still possible any time: history place.");
    expect(stepEl("history").textContent).not.toContain("history undo");
  });

  it("answers yes to a plugin: it is set up in the background, queued, and opened once it is up", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      await show({ settings: { dozzle: { title: "Dozzle", url: "/dozzle/", running: true } } });
      const start = within(stepEl("dozzle")).getByRole("button", { name: "Start Dozzle" });
      expect(start.classList).toContain("btn-start");
      await fireEvent.click(start);
      await waitFor(() => expect(posts).toEqual([["dozzle", { choice: "do", background: true }]]));
      // answered at once; the job waits for the instance
      await waitFor(() => expect(within(stepEl("dozzle")).getByRole("status").textContent).toContain("starts when the instance is set up"));
      expect(within(stepEl("dozzle")).queryByRole("button", { name: "Start Dozzle" })).toBeNull();
      expect(screen.getByTestId("finish-job-dozzle").textContent).toContain("waits until the instance is set up");

      jobs.dozzle = { state: "downloading" };
      await vi.advanceTimersByTimeAsync(2100);
      await waitFor(() => expect(within(stepEl("dozzle")).getByRole("status").textContent).toContain("Downloading and starting"));

      server.dozzle = "done";
      jobs = {};
      await vi.advanceTimersByTimeAsync(2100);
      const open = await waitFor(() => within(stepEl("dozzle")).getByRole("link", { name: /Open Dozzle/ }));
      expect(open.getAttribute("href")).toBe("/dozzle/");
      expect(open.classList).toContain("btn");
      expect(onAnswered).toHaveBeenCalled();
      expect(screen.queryByTestId("finish-job-dozzle")).toBeNull();
    } finally {
      vi.useRealTimers();
    }
  });

  it("a plugin job that failed says why and can be run again", async () => {
    await show();
    jobs = { dozzle: { state: "failed", error: "the image could not be pulled" } };
    await onboarding.fetchOnboarding();
    const step = within(await waitFor(() => stepEl("dozzle")));
    await waitFor(() => expect(step.getByRole("alert").textContent).toContain("the image could not be pulled"));
    await fireEvent.click(step.getByRole("button", { name: "Try again" }));
    await waitFor(() => expect(posts).toEqual([["dozzle", { choice: "do", background: true }]]));
    onboarding.finish(); // stops the asking
  });

  it("offers the Network Dashboard only once there is a reverse proxy", async () => {
    await show();
    expect(screen.queryByTestId("onboarding-step-goaccess")).toBeNull();
    server.proxy = "done";
    server.goaccess = "pending";
    await onboarding.fetchOnboarding();
    await waitFor(() => expect(within(stepEl("goaccess")).getByRole("button", { name: "Start the Network Dashboard" })).toBeEnabled());
  });

  it("opens the Plugins form for the proxy type chosen", async () => {
    const onSetUpProxy = vi.fn();
    await show({ onSetUpProxy });
    await fireEvent.click(within(stepEl("proxy")).getByRole("button", { name: "Set up Traefik" }));
    expect(onSetUpProxy).toHaveBeenCalledWith("traefik");
    expect(posts).toEqual([]); // done once configured, on the server
  });

  it("shares only what is agreed to", async () => {
    await show();
    const telemetry = within(stepEl("telemetry"));
    const agree = telemetry.getByRole("button", { name: "Agree and send" });
    const report = telemetry.getByRole("checkbox");
    expect(report).not.toBeChecked();
    expect(agree).toBeDisabled();
    await fireEvent.input(telemetry.getByLabelText(/E-mail address/), { target: { value: "me@example.org" } });
    expect(agree).toBeEnabled();
    await fireEvent.click(agree);
    await waitFor(() => expect(posts).toEqual([["telemetry", { choice: "do", telemetry: false, email: "me@example.org" }]]));
  });

  it("the monthly report alone is enough to agree, and the e-mail address stays empty", async () => {
    await show();
    const telemetry = within(stepEl("telemetry"));
    await fireEvent.click(telemetry.getByRole("checkbox"));
    expect(telemetry.getByRole("checkbox")).toBeChecked();
    await fireEvent.click(telemetry.getByRole("button", { name: "Agree and send" }));
    await waitFor(() => expect(posts).toEqual([["telemetry", { choice: "do", telemetry: true, email: "" }]]));
  });

  it("Later puts the proxy step off, without setting anything up", async () => {
    const onSetUpProxy = vi.fn();
    await show({ onSetUpProxy });
    await fireEvent.click(within(stepEl("proxy")).getByRole("button", { name: "Later" }));
    await waitFor(() => expect(posts).toEqual([["proxy", { choice: "skip" }]]));
    expect(onSetUpProxy).not.toHaveBeenCalled();
  });

  it("starts with the first instance only: the steps come once it is made", async () => {
    const onNewInstance = vi.fn();
    await show({ instanceName: "", onNewInstance });
    expect(screen.getByText(/instance text/)).toBeInTheDocument();
    expect(screen.queryByTestId("onboarding-step-history")).toBeNull();
    expect(screen.queryByTestId("onboarding-finish")).toBeNull();
    expect(screen.queryByTestId("onboarding-progress")).toBeNull();
    await fireEvent.click(screen.getByRole("button", { name: "Create your first instance" }));
    expect(onNewInstance).toHaveBeenCalled();
  });

  it("with the instance made, it is step 1 and the others follow it", async () => {
    await show();
    const first = screen.getByTestId("onboarding-step-instance");
    expect(first.dataset.state).toBe("done");
    expect(first.textContent).toContain("first");
    expect(screen.queryByRole("button", { name: "Create your first instance" })).toBeNull();
    const numbers = [...document.querySelectorAll(".step-number")].map((n) => n.textContent);
    expect(numbers).toEqual(["1", "2", "3", "4", "5", "6"]);
  });

  it("the last part follows the instance's setup until it runs, with the error and Retry when it fails", async () => {
    const retry = vi.fn();
    const onFinish = vi.fn();
    const setup = (over) => ({ active: false, state: "none", name: "first", start: true, error: "", retryError: "", progress: { total: 0, done: 0, step: "Pulling images", title: "", elapsed: 0, lines: [] }, retry, ...over });
    const phase = async (over) => {
      if (component) unmount(component);
      await show({ setup: setup(over), onFinish });
      return within(screen.getByTestId("onboarding-finish"));
    };
    await phase({ active: true, state: "downloading" });
    expect(screen.getByTestId("onboarding-finish").textContent).toContain("Setting up your instance");
    expect(screen.getByTestId("onboarding-finish").textContent).toContain("Downloading the images of first");
    let finish = await phase({ state: "failed", error: "no space left" });
    expect(finish.getByRole("alert").textContent).toContain("no space left");
    await fireEvent.click(finish.getByRole("button", { name: "Retry" }));
    expect(retry).toHaveBeenCalled();
    await phase({});
    expect(screen.getByTestId("finish-done").textContent).toBe("first is set up and running.");
    finish = await phase({ start: false });
    expect(screen.getByTestId("finish-done").textContent).toContain("stays off");
    await fireEvent.click(finish.getByRole("button", { name: "Open the instance" }));
    expect(onFinish).toHaveBeenCalled();
  });

  it("stays visible after the instance exists, until it is finished", async () => {
    await show();
    server = {};
    expect(onboarding.visible).toBe(true);
    onboarding.begin();
    globalThis.fetch = vi.fn(() => reply({ status: "success", onboarding: { show: false, steps: [] }, toolJobs: {} }));
    await onboarding.fetchOnboarding();
    expect(onboarding.visible).toBe(true);
    onboarding.finish();
    expect(onboarding.visible).toBe(false);
  });

  it("asks no more after a reset, and a read that was on its way changes nothing", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      jobs = { dozzle: { state: "waiting" } };
      await onboarding.fetchOnboarding();
      const reads = () => globalThis.fetch.mock.calls.length;
      onboarding.reset();
      const after = reads();
      await vi.advanceTimersByTimeAsync(10000);
      expect(reads()).toBe(after);
      expect(onboarding.onboarding).toBe(null);
      expect(onboarding.toolJobs).toEqual({});
    } finally {
      vi.useRealTimers();
    }
  });

  it("an answer is not overwritten by a read that was on its way before it", async () => {
    let late;
    const stale = answerOf();
    globalThis.fetch.mockImplementationOnce(() => new Promise((resolve) => (late = () => resolve({ ok: true, status: 200, json: () => Promise.resolve(stale) }))));
    const reading = onboarding.fetchOnboarding();
    await onboarding.skipStep("history");
    late();
    await reading;
    expect(onboarding.onboarding.steps.find((s) => s.name === "history").state).toBe("skipped");
  });

  it("goes on following a plugin when an answer fails", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      jobs = { dozzle: { state: "waiting" } };
      await onboarding.fetchOnboarding();
      const usual = globalThis.fetch;
      let late;
      globalThis.fetch = vi.fn((url, options) => (options?.method === "POST" ? reply({ error: "busy" }, 500) : new Promise((resolve) => (late = () => resolve(usual(url))))));
      await vi.advanceTimersByTimeAsync(2100); // a poll is on its way
      expect(await onboarding.skipStep("history")).toBe(false);
      late();
      globalThis.fetch = usual;
      const before = usual.mock.calls.length;
      await vi.advanceTimersByTimeAsync(2100);
      expect(usual.mock.calls.length).toBeGreaterThan(before);
    } finally {
      vi.useRealTimers();
    }
  });

  it("stops asking after a failed read once the session is over", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      jobs = { dozzle: { state: "waiting" } };
      await onboarding.fetchOnboarding();
      globalThis.fetch = vi.fn(() => reply({ error: "login" }, 401));
      await vi.advanceTimersByTimeAsync(2100);
      onboarding.reset();
      const after = globalThis.fetch.mock.calls.length;
      await vi.advanceTimersByTimeAsync(10000);
      expect(globalThis.fetch.mock.calls.length).toBe(after);
    } finally {
      vi.useRealTimers();
    }
  });

  it("goes on asking after the page is left while a plugin is still being set up, and stops when it is up", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      jobs = { dozzle: { state: "waiting" } };
      await onboarding.fetchOnboarding();
      onboarding.finish();
      const reads = () => globalThis.fetch.mock.calls.length;
      const before = reads();
      await vi.advanceTimersByTimeAsync(2100);
      expect(reads()).toBeGreaterThan(before);
      jobs = {};
      await vi.advanceTimersByTimeAsync(2100);
      expect(onAnswered).toHaveBeenCalled();
      const after = reads();
      await vi.advanceTimersByTimeAsync(10000);
      expect(reads()).toBe(after);
    } finally {
      vi.useRealTimers();
    }
  });
});
