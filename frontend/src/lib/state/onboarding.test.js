import { mount, unmount, tick } from "svelte";
import { screen, fireEvent, within, waitFor } from "@testing-library/svelte";
import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import GettingStartedView from "../views/GettingStartedView.svelte";
import { createOnboardingState } from "./onboarding.svelte.js";
import { loading } from "./app-state.js";

const plugins = ["glances", "proxy", "dozzle", "goaccess"];
const order = ["history", "glances", "proxy", "dozzle", "goaccess", "telemetry"];
const actions = { history: "Turn on", glances: "Start the System Dashboard", dozzle: "Start Dozzle", goaccess: "Start the Network Dashboard" };
const blockedReason = "Needs a reverse proxy: choose one above.";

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
  ...(state === "blocked" ? { reason: blockedReason } : {}),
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
  let posts;
  let onboarding;
  let onAnswered;
  let component;

  const answerOf = () => ({
    status: "success",
    onboarding: { show: true, offer: true, airgapped: false, welcome: "welcome text", firstInstance: "instance text", steps: Object.keys(server).map((n) => stepOf(n, server[n])) }
  });

  beforeEach(() => {
    server = Object.fromEntries(order.map((n) => [n, n === "goaccess" ? "blocked" : "pending"]));
    posts = [];
    loading.set(false);
    globalThis.fetch = vi.fn((url, options) => {
      const m = url.match(/^\/api\/system\/onboarding\/(\w+)$/);
      if (m && options?.method === "POST") {
        const body = JSON.parse(options.body);
        posts.push([m[1], body]);
        server[m[1]] = body.choice === "do" ? "done" : "skipped";
        return reply({ ...answerOf(), message: "ok" });
      }
      return reply(answerOf());
    });
    onAnswered = vi.fn();
    onboarding = createOnboardingState({ backendUrl: "", notify: { setLoading: vi.fn(), setError: vi.fn(), setSuccess: vi.fn() }, onAnswered });
  });
  afterEach(() => {
    if (component) unmount(component);
    component = null;
    vi.unstubAllGlobals();
  });

  async function show(props = {}) {
    await onboarding.fetchOnboarding();
    component = mount(GettingStartedView, { target: document.body, props: { onboarding, settings: {}, onNewInstance: vi.fn(), onSetUpProxy: vi.fn(), ...props } });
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
    expect(screen.getByTestId("onboarding-progress").textContent).toBe("0 of 6 answered");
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
    expect(screen.getByTestId("onboarding-progress").textContent).toBe("0 of 4 answered");
  });

  it("skips a step and stores it on the server", async () => {
    await show();
    const skip = within(stepEl("history")).getByRole("button", { name: "Skip" });
    expect(skip.classList).toContain("btn-neutral");
    await fireEvent.click(skip);
    await waitFor(() => expect(stepEl("history").dataset.state).toBe("skipped"));
    expect(posts).toEqual([["history", { choice: "skip" }]]);
    expect(screen.getByTestId("onboarding-progress").textContent).toBe("1 of 6 answered");
    expect(stepEl("history").textContent).toContain("Still possible any time: history place.");
    expect(stepEl("history").textContent).not.toContain("history undo");
  });

  it("starts a tool, busy while it loads, then opens it with a button", async () => {
    let release;
    const original = globalThis.fetch;
    globalThis.fetch = vi.fn((url, options) =>
      url === "/api/system/onboarding/dozzle" ? new Promise((r) => (release = () => r(original(url, options)))) : original(url, options)
    );
    await show({ settings: { dozzle: { title: "Dozzle", url: "/dozzle/", running: true } } });
    const start = within(stepEl("dozzle")).getByRole("button", { name: "Start Dozzle" });
    expect(start.classList).toContain("btn-start");
    fireEvent.click(start);
    await waitFor(() => expect(within(stepEl("dozzle")).getByRole("status").textContent).toContain("Loading…"));
    release();
    const open = await waitFor(() => within(stepEl("dozzle")).getByRole("link", { name: /Open Dozzle/ }));
    expect(open.getAttribute("href")).toBe("/dozzle/");
    expect(open.classList).toContain("btn");
    expect(onAnswered).toHaveBeenCalled();
  });

  it("greys out the Network Dashboard until there is a reverse proxy", async () => {
    await show();
    expect(within(stepEl("goaccess")).getByText(blockedReason)).toBeInTheDocument();
    expect(within(stepEl("goaccess")).getByRole("button", { name: "Start the Network Dashboard" })).toBeDisabled();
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

  it("offers the first instance at any time", async () => {
    const onNewInstance = vi.fn();
    await show({ onNewInstance });
    expect(screen.getByText(/instance text/)).toBeInTheDocument();
    await fireEvent.click(screen.getByRole("button", { name: "Create your first instance" }));
    expect(onNewInstance).toHaveBeenCalled();
  });
});
