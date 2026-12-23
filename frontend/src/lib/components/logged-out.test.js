import "@testing-library/jest-dom";
import { render, screen, fireEvent } from "@testing-library/svelte";
import { describe, it, expect, afterEach, vi } from "vitest";
import { tick } from "svelte";
import { get } from "svelte/store";
import AskDialog from "./AskDialog.svelte";
import ServiceLogs from "./ServiceLogs.svelte";
import { asking, ask } from "../state/ask.svelte.js";
import { loggedOut } from "../state/app-state.js";

describe("when the session has ended", () => {
  const orig = globalThis.fetch;
  afterEach(() => {
    globalThis.fetch = orig;
    loggedOut.set(false);
    asking.current = null;
  });

  it("the question dialog ignores Escape", async () => {
    render(AskDialog);
    ask("Remove it?");
    await tick();
    expect(await screen.findByTestId("ask-dialog")).toBeInTheDocument();
    loggedOut.set(true);
    await tick();
    await fireEvent.keyDown(window, { key: "Escape" });
    expect(asking.current).not.toBeNull();
  });

  it("the question dialog still takes Escape while signed in", async () => {
    render(AskDialog);
    const answer = ask("Remove it?");
    await tick();
    await fireEvent.keyDown(window, { key: "Escape" });
    expect(await answer).toBe(false);
    expect(get(loggedOut)).toBe(false);
  });

  it("the service logs stop following", async () => {
    let signal;
    globalThis.fetch = vi.fn((url, init) => {
      if (String(url).includes("follow=true")) {
        signal = init.signal;
        return new Promise(() => {});
      }
      return Promise.resolve(new Response(JSON.stringify({ logs: "" }), { status: 200 }));
    });
    render(ServiceLogs, { selectedInstance: "a", BACKEND_URL: "", services: [{ name: "eln" }], service: "eln" });
    await fireEvent.click(await screen.findByRole("button", { name: "Follow Live" }));
    expect(signal).toBeDefined();
    expect(signal.aborted).toBe(false);
    loggedOut.set(true);
    await tick();
    expect(signal.aborted).toBe(true);
  });
});
