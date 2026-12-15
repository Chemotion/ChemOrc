import "@testing-library/jest-dom";
import { render, screen, fireEvent } from "@testing-library/svelte";
import { describe, it, expect, afterEach, vi } from "vitest";
import GettingStartedView from "./GettingStartedView.svelte";
import ComposeSourcePicker from "../components/ComposeSourcePicker.svelte";
import { createOnboardingState } from "../state/onboarding.svelte.js";

const json = (data, status = 200) => Promise.resolve(new Response(JSON.stringify(data), { status }));
const notify = { setLoading() {}, setError() {}, setSuccess() {} };
const defer = () => {
  let resolve;
  const promise = new Promise((r) => (resolve = r));
  return { promise, resolve };
};

describe("Getting started states", () => {
  const orig = globalThis.fetch;
  afterEach(() => (globalThis.fetch = orig));

  it("Loading…, then the steps; a failure says so with Try again", async () => {
    const d = defer();
    globalThis.fetch = vi.fn(() => d.promise);
    const onboarding = createOnboardingState({ backendUrl: "", notify });
    render(GettingStartedView, { onboarding, settings: {}, onNewInstance() {}, onSetUpProxy() {} });
    const p = onboarding.fetchOnboarding();
    expect(await screen.findByRole("status")).toHaveTextContent("Loading…");
    d.resolve(new Response(JSON.stringify({ onboarding: { show: true, welcome: "Welcome", firstInstance: "x", steps: [] } }), { status: 200 }));
    await p;
    expect(await screen.findByText("Welcome")).toBeInTheDocument();
    expect(screen.queryByText("Loading…")).toBeNull();

    globalThis.fetch = vi.fn(() => json({ error: "no server" }, 500));
    await onboarding.fetchOnboarding();
    expect(await screen.findByText(/The steps could not be loaded\. no server/)).toBeInTheDocument();
    globalThis.fetch = vi.fn(() => json({ onboarding: { show: true, welcome: "Again", firstInstance: "x", steps: [] } }));
    await fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(await screen.findByText("Again")).toBeInTheDocument();
  });
});

describe("ComposeSourcePicker failure", () => {
  const orig = globalThis.fetch;
  afterEach(() => (globalThis.fetch = orig));

  it("keeps the built-in choice, says the list could not be read, and Try again loads it", async () => {
    let fail = true;
    globalThis.fetch = vi.fn(() =>
      fail
        ? json({ error: "offline" }, 500)
        : json({ default: "embedded", sources: [{ kind: "built-in", value: "embedded", label: "Built in", selectable: true }, { kind: "pinned", value: "u", label: "ELN 4.0.1", selectable: true }] })
    );
    render(ComposeSourcePicker, { purpose: "new" });
    expect(await screen.findByText(/The other ELN versions could not be listed: offline/)).toBeInTheDocument();
    expect(screen.getByRole("option", { name: /Built into this chemOrc/ })).toBeInTheDocument();
    fail = false;
    await fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(await screen.findByRole("option", { name: "ELN 4.0.1" })).toBeInTheDocument();
    expect(screen.queryByText(/could not be listed/)).toBeNull();
  });
});
