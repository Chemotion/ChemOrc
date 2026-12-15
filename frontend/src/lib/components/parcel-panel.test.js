import { render, screen, fireEvent, waitFor } from "@testing-library/svelte";
import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import ParcelPanel from "./ParcelPanel.svelte";
import { createSystemToolsState } from "../state/system-tools.svelte.js";
import { instances, selectedInstance, selectedInstanceStatus } from "../state/app-state.js";

const streamed = (status, message, code = 200) =>
  Promise.resolve({
    ok: code < 300,
    status: code,
    text: () => Promise.resolve(`some output line\n{"status": "${status}", "message": ${JSON.stringify(message)}}\n`)
  });

describe("parcel panel", () => {
  let calls;
  let notify;
  let answer;
  let suggestions;
  let suggest;

  beforeEach(() => {
    calls = [];
    answer = () => streamed("success", "done");
    notify = { setLoading: vi.fn(), setError: vi.fn(), setSuccess: vi.fn() };
    instances.set(["alpha", "beta"]);
    suggestions = [];
    suggest = (url) => {
      const request = new URL(url, "http://x").searchParams.get("request");
      if (request === "/srv/unreadable.yml") return Promise.resolve({ ok: false, status: 400, json: () => Promise.resolve({ error: "no" }) });
      const path = request.replace(/[^/]*$/, "") + "air-4.1.0-linux-amd64-20261209-140559.parcel.tar";
      return Promise.resolve({ ok: true, status: 200, json: () => Promise.resolve({ name: "air-4.1.0-linux-amd64-20261209-140559.parcel.tar", path }) });
    };
    globalThis.fetch = vi.fn((url, options) => {
      if (!options || !options.body) {
        suggestions.push(url);
        return suggest(url);
      }
      calls.push({ url, body: JSON.parse(options.body), method: options.method });
      return answer(url);
    });
  });
  afterEach(() => vi.unstubAllGlobals());

  function setup() {
    const tools = createSystemToolsState({ backendUrl: "", notify });
    render(ParcelPanel, { tools });
  }

  const type = (label, value) => fireEvent.input(screen.getByLabelText(label), { target: { value } });

  it("loads the images of a parcel by its path, and shows the answer", async () => {
    answer = () => streamed("success", "Loaded the images of the parcel: a, b");
    setup();
    const load = screen.getByRole("button", { name: "Load Images" });
    expect(load.disabled).toBe(true);
    await type("Parcel file", " /srv/x.parcel ");
    await fireEvent.click(load);
    await waitFor(() => expect(notify.setSuccess).toHaveBeenCalledWith("Loaded the images of the parcel: a, b"));
    expect(calls).toEqual([{ url: "/api/system/parcel/load", method: "POST", body: { path: "/srv/x.parcel" } }]);
  });

  it("creates an instance from a parcel, and upgrades one with a start", async () => {
    setup();
    await type("Parcel file", "/srv/x.parcel");
    const create = screen.getByRole("button", { name: "Create Instance" });
    expect(create.disabled).toBe(true);
    await type("Name of the new instance", "fresh");
    await type("Address of the new instance", "http://localhost:4100");
    await fireEvent.click(create);
    await waitFor(() => expect(calls.length).toBe(1));
    expect(calls[0]).toEqual({
      url: "/api/system/parcel/import",
      method: "POST",
      body: { path: "/srv/x.parcel", name: "fresh", address: "http://localhost:4100" }
    });

    const upgrade = screen.getByRole("button", { name: "Upgrade Instance" });
    expect(upgrade.disabled).toBe(true);
    await fireEvent.change(screen.getByLabelText("Instance to upgrade"), { target: { value: "beta" } });
    await fireEvent.click(screen.getByLabelText("start it afterwards"));
    await fireEvent.click(upgrade);
    await waitFor(() => expect(calls.length).toBe(2));
    expect(calls[1]).toEqual({
      url: "/api/instances/beta/parcel/upgrade",
      method: "POST",
      body: { path: "/srv/x.parcel", startAfter: true }
    });
  });

  it("marks only a running instance as one that will be turned off", () => {
    selectedInstance.set("beta");
    selectedInstanceStatus.set("Up");
    setup();
    const options = () => [...screen.getByLabelText("Instance to upgrade").querySelectorAll("option")].map((o) => o.textContent.trim());
    expect(options()).toEqual(["instance to upgrade", "alpha", "beta (will be turned off)"]);
    selectedInstanceStatus.set("Exited");
    selectedInstance.set("");
  });

  it("builds a parcel from a request, a compose spec or one image", async () => {
    setup();
    const build = screen.getByRole("button", { name: "Build Parcel" });
    expect(build.disabled).toBe(true);
    await type("Source of the parcel", "/srv/a.parcel-request.yml");
    await type("Parcel file to write", "/srv/out.parcel");
    expect(build.disabled).toBe(false);
    await fireEvent.click(build);
    await waitFor(() => expect(calls.length).toBe(1));
    expect(calls[0]).toEqual({
      url: "/api/system/parcel/export",
      method: "POST",
      body: { request: "/srv/a.parcel-request.yml", out: "/srv/out.parcel" }
    });

    await fireEvent.change(screen.getByLabelText("What to build from"), { target: { value: "image" } });
    await type("Source of the parcel", "complat/chemotion:spectra-4.0.1");
    await type("Platform", "linux/arm64");
    await fireEvent.click(screen.getByRole("button", { name: "Build Parcel" }));
    await waitFor(() => expect(calls.length).toBe(2));
    expect(calls[1].url).toBe("/api/system/parcel/image");
    expect(calls[1].body).toEqual({ image: "complat/chemotion:spectra-4.0.1", platform: "linux/arm64", out: "/srv/out.parcel" });

    await fireEvent.change(screen.getByLabelText("What to build from"), { target: { value: "compose" } });
    await type("Source of the parcel", "");
    await fireEvent.click(screen.getByRole("button", { name: "Build Parcel" }));
    await waitFor(() => expect(calls.length).toBe(3));
    expect(calls[2].url).toBe("/api/system/parcel/export");
    expect(calls[2].body.use).toBe("");
  });

  it("shows a failed stream and a refused request", async () => {
    answer = () => streamed("error", "the parcel is for another chemOrc version");
    setup();
    await type("Parcel file", "/srv/x.parcel");
    await fireEvent.click(screen.getByRole("button", { name: "Load Images" }));
    await waitFor(() => expect(notify.setError).toHaveBeenCalledWith("the parcel is for another chemOrc version"));

    answer = () =>
      Promise.resolve({ ok: false, status: 400, text: () => Promise.resolve('{"error":"/srv/x.parcel is not a file on this machine","ref":"r/1"}') });
    await fireEvent.click(screen.getByRole("button", { name: "Load Images" }));
    await waitFor(() =>
      expect(notify.setError).toHaveBeenLastCalledWith("/srv/x.parcel is not a file on this machine (reference r/1)")
    );
  });

  it("labels the request source as a file", () => {
    setup();
    expect(screen.getByLabelText("Source of the parcel").getAttribute("placeholder")).toBe("path of the parcel request file");
  });

  it("offers the parcel file to write once the request is named, never over what the user typed", async () => {
    setup();
    const out = () => screen.getByLabelText("Parcel file to write");
    await type("Source of the parcel", "/srv/a/air.parcel-request.yml");
    await fireEvent.change(screen.getByLabelText("Source of the parcel"));
    await waitFor(() => expect(out().value).toBe("/srv/a/air-4.1.0-linux-amd64-20261209-140559.parcel.tar"));
    expect(suggestions).toEqual(["/api/system/parcel/suggest?request=%2Fsrv%2Fa%2Fair.parcel-request.yml"]);

    // a new request while the field still holds the suggestion: refilled
    await type("Source of the parcel", "/srv/b/air.parcel-request.yml");
    await fireEvent.change(screen.getByLabelText("Source of the parcel"));
    await waitFor(() => expect(out().value).toBe("/srv/b/air-4.1.0-linux-amd64-20261209-140559.parcel.tar"));

    // typed by the user: kept
    await type("Parcel file to write", "/mnt/usb/mine.tar");
    await type("Source of the parcel", "/srv/c/air.parcel-request.yml");
    await fireEvent.change(screen.getByLabelText("Source of the parcel"));
    await waitFor(() => expect(suggestions.length).toBe(3));
    expect(out().value).toBe("/mnt/usb/mine.tar");
  });

  it("offers nothing for a request that can't be read, or for another kind of parcel", async () => {
    setup();
    await type("Source of the parcel", "/srv/unreadable.yml");
    await fireEvent.change(screen.getByLabelText("Source of the parcel"));
    await waitFor(() => expect(suggestions.length).toBe(1));
    expect(screen.getByLabelText("Parcel file to write").value).toBe("");

    await fireEvent.change(screen.getByLabelText("What to build from"), { target: { value: "image" } });
    await type("Source of the parcel", "x/y:1");
    await fireEvent.change(screen.getByLabelText("Source of the parcel"));
    expect(suggestions.length).toBe(1);
  });
});
