import "@testing-library/jest-dom";
import { render, screen, fireEvent, waitFor } from "@testing-library/svelte";
import { tick } from "svelte";
import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import ParcelRequestCard from "./ParcelRequestCard.svelte";
import { selectedInstance } from "../state/app-state.js";

const json = (data, status = 200) => Promise.resolve(new Response(JSON.stringify(data), { status }));

describe("the parcel request of the selected instance", () => {
  beforeEach(() => selectedInstance.set("testinst"));
  afterEach(() => {
    selectedInstance.set("");
    vi.unstubAllGlobals();
  });

  it("is offered for each target ELN version", async () => {
    vi.stubGlobal("fetch", vi.fn(() => json({ targets: [{ version: "4.0.2", upgrade: true }, { version: "4.0.0", upgrade: false }] })));
    render(ParcelRequestCard, { step: 2 });
    const link = await screen.findByRole("link", { name: "Download parcel request" });
    expect(link).toHaveAttribute("href", "/api/instances/testinst/parcel-request?eln_version=4.0.2");
    expect(screen.getByRole("option", { name: "ELN 4.0.0 (runs now: load its images again)" })).toBeInTheDocument();
    await fireEvent.change(screen.getByRole("combobox", { name: "ELN version of the parcel request" }), { target: { value: "4.0.0" } });
    await waitFor(() => expect(link).toHaveAttribute("href", "/api/instances/testinst/parcel-request?eln_version=4.0.0"));
  });

  it("is not offered when its versions can't be read, which is said", async () => {
    vi.stubGlobal("fetch", vi.fn(() => json({ error: "no versions" }, 500)));
    render(ParcelRequestCard, { step: 2 });
    expect(await screen.findByRole("alert")).toHaveTextContent("The ELN versions of testinst could not be read.");
    expect(screen.queryByRole("link", { name: "Download parcel request" })).toBeNull();
  });

  it("names the versions of the instance shown, not a former one's that answer late", async () => {
    let late;
    vi.stubGlobal(
      "fetch",
      vi.fn((url) => (url.includes("/testinst/") ? new Promise((resolve) => (late = resolve)) : json({ targets: [{ version: "4.2.0", upgrade: false }] })))
    );
    render(ParcelRequestCard, { step: 2 });
    await waitFor(() => expect(late).toBeTypeOf("function"));
    selectedInstance.set("new");
    expect(await screen.findByRole("option", { name: /4\.2\.0/ })).toBeInTheDocument();
    late(new Response(JSON.stringify({ targets: [{ version: "3.9.9", upgrade: false }] }), { status: 200 }));
    await new Promise((r) => setTimeout(r, 0));
    await tick();
    expect(screen.queryByRole("option", { name: /3\.9\.9/ })).toBeNull();
    expect(screen.getByRole("option", { name: /4\.2\.0/ })).toBeInTheDocument();
  });
});
