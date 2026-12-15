import { render, screen, fireEvent, waitFor } from "@testing-library/svelte";
import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import ChemOrcLog from "./ChemOrcLog.svelte";
import ErrorText from "./ErrorText.svelte";

const entry = { level: "error", message: "boom", fields: {}, line: "2026-12-09 10:00:00 ERR boom" };

describe("chemOrc's own log, error reference", () => {
  let urls;
  let entries;
  beforeEach(() => {
    urls = [];
    entries = [entry];
    globalThis.fetch = vi.fn((url) => {
      urls.push(new URL(url, "http://x"));
      return Promise.resolve({ ok: true, status: 200, json: () => Promise.resolve({ entries, truncated: false }) });
    });
  });
  afterEach(() => vi.restoreAllMocks());

  const field = () => screen.getByLabelText("Error reference");
  const lastQuery = () => urls[urls.length - 1].searchParams;

  it("turns a pasted reference into run and op, and ignores the other filters", async () => {
    render(ChemOrcLog, { BACKEND_URL: "", selectedInstance: "eln1" });
    await waitFor(() => expect(urls.length).toBe(1));
    await fireEvent.input(screen.getByLabelText("Since"), { target: { value: "3d" } });
    await fireEvent.change(screen.getByLabelText("Since"));
    await waitFor(() => expect(lastQuery().get("since")).toBe("3d"));

    await fireEvent.input(field(), { target: { value: "  (reference 1A2B3C4D/5e6f7a) " } });
    await fireEvent.change(field());
    await waitFor(() => expect(lastQuery().get("run")).toBe("1a2b3c4d"));
    expect(lastQuery().get("op")).toBe("5e6f7a");
    expect(lastQuery().has("since")).toBe(false);
    expect(lastQuery().has("instance")).toBe(false);
    expect(field().value).toBe("1a2b3c4d/5e6f7a");
    expect(screen.getByLabelText("Since")).toBeDisabled();

    await fireEvent.click(screen.getByRole("button", { name: "Clear" }));
    await waitFor(() => expect(lastQuery().has("run")).toBe(false));
    expect(screen.getByLabelText("Since")).not.toBeDisabled();
    expect(screen.getByLabelText("Since").value).toBe("3d");
  });

  it("says what a reference without lines means", async () => {
    entries = [];
    render(ChemOrcLog, { BACKEND_URL: "", reference: "f503a02d" });
    expect(
      await screen.findByText("No lines for this reference in chemOrc's log. Older log files may have been removed.")
    ).toBeInTheDocument();
    expect(lastQuery().get("run")).toBe("f503a02d");
    expect(lastQuery().has("op")).toBe(false);
  });

  it("hints at invalid text and sends no request", async () => {
    render(ChemOrcLog, { BACKEND_URL: "" });
    await waitFor(() => expect(urls.length).toBe(1));
    await fireEvent.input(field(), { target: { value: "not a reference" } });
    await fireEvent.change(field());
    expect(await screen.findByTestId("chemorc-log-ref-hint")).toHaveTextContent("not an error reference");
    expect(urls.length).toBe(1);
  });
});

describe("a reference in an error message", () => {
  it("is a button that hands the reference over, the rest stays text", async () => {
    const open = vi.fn();
    render(ErrorText, { text: "Snapshot failed (reference 1a2b3c4d/5e6f7a): boom <b>x</b>", onOpenReference: open });
    const button = screen.getByRole("button", { name: "reference 1a2b3c4d/5e6f7a" });
    await fireEvent.click(button);
    expect(open).toHaveBeenCalledWith("1a2b3c4d/5e6f7a");
    expect(document.body).toHaveTextContent("Snapshot failed (reference 1a2b3c4d/5e6f7a): boom <b>x</b>");
    expect(document.querySelector("b")).toBeNull();
  });
});
