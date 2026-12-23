import "@testing-library/jest-dom";
import { render, screen, fireEvent, within } from "@testing-library/svelte";
import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import AddressesPanel from "../components/AddressesPanel.svelte";
import { groupAddresses, target, statusWord } from "./addresses.js";
import { selectedInstance } from "../state/app-state.js";

const json = (data, status = 200) => Promise.resolve(new Response(JSON.stringify(data), { status }));
const rows = [
  { host: "pubchem.ncbi.nlm.nih.gov", who: "eln", for: "names of molecules", without: "no look-up" },
  { host: "orcid.org", who: "eln", for: "sign-in", without: "no ORCID", when: "only with ORCID sign-in" },
  { host: "github.com", who: "chemorc", for: "download", without: "no update", off: "this installation is air-gapped" },
  { host: "recv.example.org", port: 8443, who: "chemorc", for: "usage", without: "none" }
];
const list = { addresses: rows, airgapped: false };

describe("the outgoing addresses helpers", () => {
  it("groups by who, in the order they come, and writes the port", () => {
    expect(groupAddresses(rows).map((g) => [g.who, g.rows.length])).toEqual([["eln", 2], ["chemorc", 2]]);
    expect(target(rows[3])).toBe("recv.example.org:8443");
    expect(target(rows[0])).toBe("pubchem.ncbi.nlm.nih.gov");
    expect(statusWord("certificate")).toBe("Wrong certificate");
  });
});

describe("the outgoing addresses panel", () => {
  const orig = globalThis.fetch;
  beforeEach(() => selectedInstance.set("testinst"));
  afterEach(() => (globalThis.fetch = orig));

  it("shows Loading…, then the table with when and off", async () => {
    let resolve;
    globalThis.fetch = vi.fn(() => new Promise((r) => (resolve = r)));
    render(AddressesPanel);
    expect(screen.getByRole("status")).toHaveTextContent("Loading…");
    resolve(new Response(JSON.stringify(list), { status: 200 }));
    expect(await screen.findByText("pubchem.ncbi.nlm.nih.gov")).toBeInTheDocument();
    expect(screen.getByText("only with ORCID sign-in")).toBeInTheDocument();
    expect(screen.getByText(/Not contacted here: this installation is air-gapped/)).toBeInTheDocument();
    expect(screen.getByText("recv.example.org:8443")).toBeInTheDocument();
    expect(screen.getByText(/contacts the listed addresses once/)).toBeInTheDocument();
  });

  it("lists each group collapsed, with its count, and opens it on a click", async () => {
    globalThis.fetch = vi.fn(() => json(list));
    render(AddressesPanel);
    await screen.findByText("pubchem.ncbi.nlm.nih.gov");
    const groups = screen.getAllByTestId("address-group");
    expect(groups).toHaveLength(2);
    for (const g of groups) expect(g).not.toHaveAttribute("open");
    expect(within(groups[0]).getByText("(2)")).toBeInTheDocument();
    await fireEvent.click(within(groups[0]).getByText("The ELN's containers (eln and worker)"));
    expect(groups[0]).toHaveAttribute("open");
  });

  it("says it failed, with the error, and retries", async () => {
    let fail = true;
    globalThis.fetch = vi.fn(() => (fail ? json({ error: "no luck" }, 500) : json(list)));
    render(AddressesPanel);
    expect(await screen.findByText(/The addresses could not be read\. no luck/)).toBeInTheDocument();
    fail = false;
    await fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(await screen.findByText("orcid.org")).toBeInTheDocument();
  });

  it("says when there are none", async () => {
    globalThis.fetch = vi.fn(() => json({ addresses: [], airgapped: false }));
    render(AddressesPanel);
    expect(await screen.findByText("There are none.")).toBeInTheDocument();
  });

  it("tests, and shows each result as a word, not only a colour", async () => {
    const tested = {
      addresses: rows.map((r, i) => ({ ...r, status: ["reachable", "certificate", "not tested", "blocked"][i], text: ["answered with HTTP 404", "the certificate is not the host's own", "this installation is air-gapped", "name not found"][i], from: i === 0 ? "the ELN's container" : "" })),
      summary: "1 reachable, 1 blocked or not reachable, 1 with a certificate that is not the host's own, 0 to try in a browser, 1 not tested"
    };
    globalThis.fetch = vi.fn((url, init) => (init?.method === "POST" ? json(tested) : json(list)));
    render(AddressesPanel);
    await fireEvent.click(await screen.findByRole("button", { name: "Test now" }));
    const results = await screen.findAllByTestId("address-result");
    expect(results[0]).toHaveTextContent("Reachable");
    expect(results[0]).toHaveTextContent("answered with HTTP 404 (from the ELN's container)");
    expect(results[1]).toHaveTextContent("Wrong certificate");
    expect(results[3]).toHaveTextContent("Blocked or not reachable");
    expect(results[3]).toHaveTextContent("name not found");
    expect(screen.getByTestId("addresses-summary")).toHaveTextContent("1 reachable");
    // the collapsed headings say how many of their addresses were not reached
    const groups = screen.getAllByTestId("address-group");
    expect(groups[0].querySelector("summary")).toHaveTextContent("(2 · 1 not reached)");
    expect(groups[1].querySelector("summary")).toHaveTextContent("(2 · 1 not reached)");
    const post = globalThis.fetch.mock.calls.find(([, init]) => init?.method === "POST");
    expect(post[0]).toBe("/api/system/addresses/test");
    expect(JSON.parse(post[1].body)).toEqual({ instance: "testinst" });
  });

  it("shows the error of a test that fails", async () => {
    globalThis.fetch = vi.fn((url, init) => (init?.method === "POST" ? json({ error: "docker is not running" }, 500) : json(list)));
    render(AddressesPanel);
    await fireEvent.click(await screen.findByRole("button", { name: "Test now" }));
    expect(await screen.findByTestId("addresses-test-error")).toHaveTextContent("The test failed. docker is not running");
  });

  it("disables Test now with the reason when air-gapped, and without an instance", async () => {
    globalThis.fetch = vi.fn(() => json({ ...list, airgapped: true }));
    render(AddressesPanel);
    const button = await screen.findByRole("button", { name: "Test now" });
    expect(button).toBeDisabled();
    expect(screen.getByTestId("addresses-reason")).toHaveTextContent("air-gapped");
    expect(within(screen.getByTestId("addresses-panel")).queryByTestId("address-result")).toBeNull();
  });

  it("disables Test now without an instance", async () => {
    selectedInstance.set("");
    globalThis.fetch = vi.fn(() => json(list));
    render(AddressesPanel);
    expect(await screen.findByRole("button", { name: "Test now" })).toBeDisabled();
    expect(screen.getByTestId("addresses-reason")).toHaveTextContent("Select an instance");
  });

  it("Refresh reads the list again", async () => {
    globalThis.fetch = vi.fn(() => json(list));
    render(AddressesPanel);
    await screen.findByText("pubchem.ncbi.nlm.nih.gov");
    expect(globalThis.fetch).toHaveBeenCalledTimes(1);
    await fireEvent.click(screen.getByRole("button", { name: "Refresh" }));
    await vi.waitFor(() => expect(globalThis.fetch).toHaveBeenCalledTimes(2));
    expect(globalThis.fetch.mock.calls[1][0]).toMatch(/\/api\/system\/addresses$/);
  });
});
