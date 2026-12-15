import "@testing-library/jest-dom";
import { render, screen, fireEvent } from "@testing-library/svelte";
import { describe, it, expect, afterEach, vi } from "vitest";
import PatchModal from "./PatchModal.svelte";

const json = (data, status = 200) => Promise.resolve(new Response(JSON.stringify(data), { status }));
const defer = () => {
  let resolve;
  const promise = new Promise((r) => (resolve = r));
  return { promise, resolve };
};
const list = { supported: true, release: "v4.0.2", running: true, airgapped: false, patches: [] };
const feed = { instance: "i", eln: "4.0.2", generated: "2026-12-08T13:00:00Z", localPatches: [], lines: [] };

describe("PatchModal states", () => {
  const orig = globalThis.fetch;
  afterEach(() => (globalThis.fetch = orig));

  it("Loading… for the list and the feed, then the data and the empty sentences", async () => {
    const d = defer();
    globalThis.fetch = vi.fn((url) => (url.endsWith("/available") ? json(feed) : d.promise));
    render(PatchModal, { show: true, instanceName: "i" });
    expect(await screen.findByRole("status")).toHaveTextContent("Loading…");
    d.resolve(new Response(JSON.stringify(list), { status: 200 }));
    expect(await screen.findByText(/No patches: the instance runs/)).toBeInTheDocument();
    expect(await screen.findByText("No feed patches for this ELN version.")).toBeInTheDocument();
  });

  it("a failed list is not 'No patches'; Try again reads it", async () => {
    let fail = true;
    globalThis.fetch = vi.fn((url) => {
      if (url.endsWith("/available")) return json(feed);
      return fail ? json({ error: "instance down" }, 500) : json(list);
    });
    render(PatchModal, { show: true, instanceName: "i" });
    expect(await screen.findByText(/The patches could not be listed\. instance down/)).toBeInTheDocument();
    expect(screen.queryByText(/No patches:/)).toBeNull();
    fail = false;
    await fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(await screen.findByText(/No patches: the instance runs/)).toBeInTheDocument();
  });

  it("a failed feed shows its error with Try again", async () => {
    let fail = true;
    globalThis.fetch = vi.fn((url) => {
      if (url.endsWith("/available")) return fail ? json({ error: "no feed" }, 500) : json(feed);
      return json(list);
    });
    render(PatchModal, { show: true, instanceName: "i" });
    expect(await screen.findByText(/The patch feed could not be read\. no feed/)).toBeInTheDocument();
    fail = false;
    await fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(await screen.findByText("No feed patches for this ELN version.")).toBeInTheDocument();
  });
});
