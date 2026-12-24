import "@testing-library/jest-dom";
import { render, screen, fireEvent } from "@testing-library/svelte";
import { describe, it, expect, afterEach, vi } from "vitest";
import ServiceLogs from "./ServiceLogs.svelte";
import ChemOrcLog from "./ChemOrcLog.svelte";
import { flushPromises } from "../../test-flush.js";

const json = (data, status = 200) => Promise.resolve(new Response(JSON.stringify(data), { status }));
const defer = () => {
  let resolve;
  const promise = new Promise((r) => (resolve = r));
  return { promise, resolve };
};

describe("service logs states", () => {
  const orig = globalThis.fetch;
  afterEach(() => (globalThis.fetch = orig));

  it("shows Loading…, then the lines", async () => {
    const d = defer();
    globalThis.fetch = vi.fn(() => d.promise);
    render(ServiceLogs, { selectedInstance: "a", BACKEND_URL: "", services: [] });
    expect(await screen.findByRole("status")).toHaveTextContent("Loading…");
    d.resolve(new Response(JSON.stringify({ logs: "line one" }), { status: 200 }));
    expect(await screen.findByText(/line one/)).toBeInTheDocument();
    expect(screen.queryByText("Loading…")).toBeNull();
  });

  it("says there are no lines when there are none", async () => {
    globalThis.fetch = vi.fn(() => json({ logs: "" }));
    render(ServiceLogs, { selectedInstance: "a", BACKEND_URL: "", services: [] });
    expect(await screen.findByText("There are no log lines.")).toBeInTheDocument();
  });

  it("shows a failure, not the empty sentence, and Try again reads it", async () => {
    let fail = true;
    globalThis.fetch = vi.fn(() => (fail ? json({ error: "not running" }, 500) : json({ logs: "back again" })));
    render(ServiceLogs, { selectedInstance: "a", BACKEND_URL: "", services: [] });
    expect(await screen.findByText(/The logs could not be loaded\. not running/)).toBeInTheDocument();
    expect(screen.queryByText("There are no log lines.")).toBeNull();
    fail = false;
    await fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(await screen.findByText(/back again/)).toBeInTheDocument();
  });

  it("drops the lines of the former instance, and its late answer", async () => {
    const slow = defer();
    let calls = 0;
    globalThis.fetch = vi.fn((url) => {
      calls++;
      if (url.includes("/instances/a/")) return calls === 1 ? json({ logs: "from a" }) : slow.promise;
      return json({ logs: "from b" });
    });
    const view = render(ServiceLogs, { selectedInstance: "a", BACKEND_URL: "", services: [] });
    expect(await screen.findByText(/from a/)).toBeInTheDocument();
    await view.rerender({ selectedInstance: "b" });
    expect(await screen.findByText(/from b/)).toBeInTheDocument();
    expect(screen.queryByText(/from a/)).toBeNull();
  });
});

describe("when the service logs are read", () => {
  const orig = globalThis.fetch;
  afterEach(() => (globalThis.fetch = orig));
  const services = [{ name: "eln" }, { name: "db" }];

  it("reads once when a service or a filter is chosen", async () => {
    globalThis.fetch = vi.fn(() => json({ logs: "lines" }));
    const view = render(ServiceLogs, { selectedInstance: "a", services });
    await flushPromises();
    expect(fetch).toHaveBeenCalledTimes(1);
    await fireEvent.change(screen.getByLabelText("Service"), { target: { value: "db" } });
    await flushPromises();
    expect(fetch).toHaveBeenCalledTimes(2);
    expect(String(fetch.mock.calls[1][0])).toContain("service=db");
    await fireEvent.change(screen.getByLabelText("Tail Lines"), { target: { value: "500" } });
    await flushPromises();
    expect(fetch).toHaveBeenCalledTimes(3);
    expect(String(fetch.mock.calls[2][0])).toContain("tail=500");
    await view.rerender({ service: "eln" });
    await flushPromises();
    expect(fetch).toHaveBeenCalledTimes(4);
    expect(String(fetch.mock.calls[3][0])).toContain("service=eln");
  });

  it("stops following when all services are chosen", async () => {
    let signal;
    globalThis.fetch = vi.fn((url, init) => {
      if (String(url).includes("follow=true")) {
        signal = init.signal;
        return new Promise(() => {});
      }
      return json({ logs: "" });
    });
    const view = render(ServiceLogs, { selectedInstance: "a", services, service: "eln" });
    await fireEvent.click(await screen.findByRole("button", { name: "Follow Live" }));
    expect(signal.aborted).toBe(false);
    await view.rerender({ service: "all" });
    expect(signal.aborted).toBe(true);
    expect(screen.getByRole("button", { name: "Follow Live" })).toBeDisabled();
  });
});

describe("chemOrc's own log states", () => {
  const orig = globalThis.fetch;
  afterEach(() => (globalThis.fetch = orig));

  it("Loading…, then lines; empty says so", async () => {
    const d = defer();
    globalThis.fetch = vi.fn(() => d.promise);
    render(ChemOrcLog, { BACKEND_URL: "", selectedInstance: "" });
    expect(await screen.findByRole("status")).toHaveTextContent("Loading…");
    d.resolve(new Response(JSON.stringify({ entries: [{ level: "info", line: "hello line" }] }), { status: 200 }));
    expect(await screen.findByText("hello line")).toBeInTheDocument();
    globalThis.fetch = vi.fn(() => json({ entries: [] }));
    await fireEvent.click(screen.getByRole("button", { name: "Refresh" }));
    expect(await screen.findByText("No log lines match.")).toBeInTheDocument();
  });

  it("a failure is not 'No log lines match.', and Try again reads it", async () => {
    let fail = true;
    globalThis.fetch = vi.fn(() => (fail ? json({ error: "log locked" }, 500) : json({ entries: [{ level: "info", line: "ok line" }] })));
    render(ChemOrcLog, { BACKEND_URL: "", selectedInstance: "" });
    expect(await screen.findByText(/The log could not be read\. log locked/)).toBeInTheDocument();
    expect(screen.queryByText("No log lines match.")).toBeNull();
    fail = false;
    await fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(await screen.findByText("ok line")).toBeInTheDocument();
  });
});
