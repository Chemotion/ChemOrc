import { render, screen, fireEvent, waitFor, cleanup } from "@testing-library/svelte";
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
  let checks;
  let check;
  let downloads;

  beforeEach(() => {
    calls = [];
    answer = () => streamed("success", "done");
    notify = { setLoading: vi.fn(), setError: vi.fn(), setSuccess: vi.fn() };
    instances.set(["alpha", "beta"]);
    checks = [];
    check = () => Promise.resolve({ ok: true, status: 200, text: () => Promise.resolve('{"name":"p"}') });
    downloads = [];
    vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function () {
      downloads.push(this.getAttribute("href"));
    });
    globalThis.fetch = vi.fn((url, options) => {
      if (!options || !options.body) {
        checks.push(url);
        return check();
      }
      calls.push({ url, body: JSON.parse(options.body), method: options.method });
      return answer();
    });
  });
  afterEach(() => {
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  function setup(part) {
    const tools = createSystemToolsState({ notify });
    render(ParcelPanel, { tools, part });
  }

  const type = (label, value) => fireEvent.input(screen.getByLabelText(label), { target: { value } });

  it("shows only the controls of its own part", () => {
    setup("use");
    expect(screen.getByRole("heading", { name: "Use the parcel" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Upgrade Instance" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Build and Download Parcel" })).not.toBeInTheDocument();
    cleanup();
    setup("build");
    expect(screen.getByRole("heading", { name: "Build the parcel" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Load Images" })).not.toBeInTheDocument();
  });

  it("loads the images of a parcel by its path, and shows the answer", async () => {
    answer = () => streamed("success", "Loaded the images of the parcel: a, b");
    setup("use");
    const load = screen.getByRole("button", { name: "Load Images" });
    expect(load.disabled).toBe(true);
    await type("Parcel file", " /srv/x.parcel ");
    await fireEvent.click(load);
    await waitFor(() => expect(notify.setSuccess).toHaveBeenCalledWith("Loaded the images of the parcel: a, b"));
    expect(calls).toEqual([{ url: "/api/system/parcel/load", method: "POST", body: { path: "/srv/x.parcel" } }]);
  });

  it("creates an instance from a parcel, and upgrades one with a start", async () => {
    setup("use");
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
    setup("use");
    const options = () => [...screen.getByLabelText("Instance to upgrade").querySelectorAll("option")].map((o) => o.textContent.trim());
    expect(options()).toEqual(["instance to upgrade", "alpha", "beta (will be turned off)"]);
    selectedInstanceStatus.set("Exited");
    selectedInstance.set("");
  });

  const name = "air-4.1.0-linux-amd64-20261209-140559.parcel.tar.gz";
  const built = () =>
    Promise.resolve({
      ok: true,
      status: 200,
      text: () => Promise.resolve(`pulling\n${JSON.stringify({ status: "success", message: "Built the parcel", download: { id: "abc123", name, keptMinutes: 60 } })}\n`)
    });
  const buildButton = () => screen.getByRole("button", { name: "Build and Download Parcel" });
  const pick = (content) =>
    fireEvent.change(screen.getByLabelText("Parcel request file"), {
      target: { files: [new File([content], "a.parcel-request.yml")] }
    });

  it("asks for no path on the server", () => {
    setup("build");
    expect(screen.getByLabelText("Parcel request file").getAttribute("accept")).toBe(".yml,.yaml");
    expect(screen.queryByLabelText("Source of the parcel")).not.toBeInTheDocument();
    expect(screen.queryByLabelText("Parcel file to write")).not.toBeInTheDocument();
  });

  it("builds a parcel from a picked request, a compose spec or one image, never naming a file to write", async () => {
    setup("build");
    expect(buildButton().disabled).toBe(true);
    await pick("chemorc_version: 1\n");
    expect(buildButton().disabled).toBe(false);
    await fireEvent.click(buildButton());
    await waitFor(() => expect(calls.length).toBe(1));
    expect(calls[0]).toEqual({ url: "/api/system/parcel/export", method: "POST", body: { requestContent: "chemorc_version: 1\n" } });

    await fireEvent.change(screen.getByLabelText("What to build from"), { target: { value: "image" } });
    expect(buildButton().disabled).toBe(true);
    await type("Source of the parcel", "complat/chemotion:spectra-4.0.1");
    await type("Platform", "linux/arm64");
    await waitFor(() => expect(buildButton().disabled).toBe(false));
    await fireEvent.click(buildButton());
    await waitFor(() => expect(calls.length).toBe(2));
    expect(calls[1].url).toBe("/api/system/parcel/image");
    expect(calls[1].body).toEqual({ image: "complat/chemotion:spectra-4.0.1", platform: "linux/arm64" });

    await fireEvent.change(screen.getByLabelText("What to build from"), { target: { value: "compose" } });
    await type("Source of the parcel", "");
    await waitFor(() => expect(buildButton().disabled).toBe(false));
    await fireEvent.click(buildButton());
    await waitFor(() => expect(calls.length).toBe(3));
    expect(calls[2]).toEqual({ url: "/api/system/parcel/export", method: "POST", body: { use: "", platform: "linux/arm64" } });
  });

  it("forgets the picked request when another kind is chosen", async () => {
    setup("build");
    await pick("x");
    await fireEvent.change(screen.getByLabelText("What to build from"), { target: { value: "image" } });
    await fireEvent.change(screen.getByLabelText("What to build from"), { target: { value: "request" } });
    expect(buildButton().disabled).toBe(true);
  });

  it("starts the download by itself and offers it again while the server keeps it", async () => {
    answer = built;
    setup("build");
    await pick("x");
    await fireEvent.click(buildButton());
    const done = await screen.findByTestId("parcel-download");
    expect(done).toHaveTextContent(`${name}: the download has started.`);
    expect(done).toHaveTextContent("works for one hour");
    expect(downloads).toEqual(["/api/system/parcel/download?id=abc123"]);

    const again = screen.getByRole("link", { name: "Download again" });
    expect(again.getAttribute("href")).toBe("/api/system/parcel/download?id=abc123");
    await fireEvent.click(again);
    await waitFor(() => expect(downloads.length).toBe(2));
    expect(checks).toEqual(["/api/system/parcel/download?id=abc123&check=true"]);

    check = () => Promise.resolve({ ok: false, status: 404, json: () => Promise.resolve({ error: "this parcel is no longer kept here; build it again" }) });
    await fireEvent.click(again);
    await waitFor(() => expect(notify.setError).toHaveBeenLastCalledWith("this parcel is no longer kept here; build it again"));
    expect(downloads.length).toBe(2);
    expect(screen.queryByTestId("parcel-download")).toBeNull(); // what is gone is not offered
  });

  it("offers no download after a failed build", async () => {
    answer = built;
    setup("build");
    await pick("x");
    await fireEvent.click(buildButton());
    await screen.findByTestId("parcel-download");
    answer = () => streamed("error", "docker save failed");
    await fireEvent.click(buildButton());
    await waitFor(() => expect(notify.setError).toHaveBeenLastCalledWith("docker save failed"));
    expect(screen.queryByTestId("parcel-download")).not.toBeInTheDocument();
    expect(downloads.length).toBe(1);
  });

  it("shows a failed stream and a refused request", async () => {
    answer = () => streamed("error", "the parcel is for another chemOrc version");
    setup("use");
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
});
