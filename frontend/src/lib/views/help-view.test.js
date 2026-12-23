import "@testing-library/jest-dom";
import { render, screen, fireEvent } from "@testing-library/svelte";
import { describe, it, expect, afterEach, vi } from "vitest";
import HelpView from "./HelpView.svelte";

const json = (data, status = 200) => Promise.resolve(new Response(JSON.stringify(data), { status }));
const links = { gettingStarted: "https://docs.example.org/start", elnDocs: "https://docs.example.org/eln", chemOrcDocs: "https://docs.example.org/chemorc", helpdesk: "https://help.example.org" };
const tools = { supportBundlePII: false, supportBundleHref: () => "/api/system/support-bundle" };

describe("the Help page", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("links to the addresses the API names, in a new tab, and has the support bundle", async () => {
    vi.stubGlobal("fetch", vi.fn(() => json(links)));
    render(HelpView, { tools });
    for (const [name, url] of [
      [/Getting Started/, links.gettingStarted],
      [/chemOrc documentation/, links.chemOrcDocs],
      [/Chemotion ELN documentation/, links.elnDocs],
      [/Chemotion helpdesk/, links.helpdesk]
    ]) {
      const link = await screen.findByRole("link", { name });
      expect(link).toHaveAttribute("href", url);
      expect(link).toHaveAttribute("target", "_blank");
    }
    expect(screen.getAllByRole("link")[0]).toHaveAccessibleName(/Getting Started/);
    expect(globalThis.fetch).toHaveBeenCalledWith("/api/system/help-links");
    expect(screen.getByTestId("support-bundle-panel")).toBeInTheDocument();
  });

  it("says when the links can not be read, keeps the support bundle and tries again", async () => {
    let fail = true;
    vi.stubGlobal("fetch", vi.fn(() => (fail ? json({ error: "stopped" }, 500) : json(links))));
    render(HelpView, { tools });
    expect(await screen.findByText(/The links could not be read\. stopped/)).toBeInTheDocument();
    expect(screen.getByTestId("support-bundle-panel")).toBeInTheDocument();
    fail = false;
    await fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(await screen.findByRole("link", { name: /Chemotion helpdesk/ })).toBeInTheDocument();
  });
});
