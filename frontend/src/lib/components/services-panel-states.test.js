import "@testing-library/jest-dom";
import { render, screen, fireEvent } from "@testing-library/svelte";
import { describe, it, expect, afterEach, vi } from "vitest";
import { flushPromises } from "../../test-flush.js";
import ServicesPanel from "./ServicesPanel.svelte";
import { createServiceSwitches } from "../state/service-switches.svelte.js";

const json = (data, status = 200) => Promise.resolve(new Response(JSON.stringify(data), { status }));
const defer = () => {
  let resolve;
  const promise = new Promise((r) => (resolve = r));
  return { promise, resolve };
};
const db = { name: "db", enabled: true, image: "pg", default_image: "pg", movable: false, options: [], runtime: { state: "running" } };
const noSwitches = () => createServiceSwitches({ backendUrl: "", notify: {}, getInstance: () => "", restart: () => true });

describe("ServicesPanel states", () => {
  const orig = globalThis.fetch;
  afterEach(() => (globalThis.fetch = orig));

  it("Loading…, then the services", async () => {
    const d = defer();
    globalThis.fetch = vi.fn((url) => (url.endsWith("/services") ? d.promise : json({ targets: [] })));
    render(ServicesPanel, { switches: noSwitches(), instanceName: "i" });
    expect(await screen.findByRole("status")).toHaveTextContent("Loading…");
    d.resolve(new Response(JSON.stringify([db]), { status: 200 }));
    expect(await screen.findByText("db")).toBeInTheDocument();
  });

  it("says there are none when the list is empty", async () => {
    globalThis.fetch = vi.fn((url) => (url.endsWith("/services") ? json([]) : json({ targets: [] })));
    render(ServicesPanel, { switches: noSwitches(), instanceName: "i" });
    expect(await screen.findByText("There are no services.")).toBeInTheDocument();
  });

  it("a failure is not the empty sentence; Try again reads it", async () => {
    let fail = true;
    globalThis.fetch = vi.fn((url) => (url.endsWith("/services") ? (fail ? json({ error: "stopped" }, 500) : json([db])) : json({ targets: [] })));
    render(ServicesPanel, { switches: noSwitches(), instanceName: "i" });
    expect(await screen.findByText(/The services could not be listed\. stopped/)).toBeInTheDocument();
    expect(screen.queryByText("There are no services.")).toBeNull();
    fail = false;
    await fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(await screen.findByText("db")).toBeInTheDocument();
  });
});
