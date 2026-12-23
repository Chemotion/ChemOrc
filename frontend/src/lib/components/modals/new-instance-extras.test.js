import "@testing-library/jest-dom";
import { render, screen, fireEvent, waitFor } from "@testing-library/svelte";
import { describe, it, expect, vi, afterEach } from "vitest";
import NewInstanceModal from "./NewInstanceModal.svelte";

const services = [
  { name: "spectra", purpose: "Shows spectra" },
  { name: "pdftext", purpose: "Reads data sheets" }
];

function open(onCreate, props = {}) {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url) => {
      if (String(url).endsWith("/api/system/optional-services")) return { ok: true, json: async () => services };
      return { ok: true, json: async () => ({}) };
    })
  );
  render(NewInstanceModal, { props: { show: true, backendUrl: "", ...props }, events: { create: onCreate } });
}

async function fillAndSubmit() {
  await fireEvent.input(screen.getByLabelText("Instance Name"), { target: { value: "lab" } });
  await fireEvent.input(screen.getByPlaceholderText("e.g. https://eln.example.org"), { target: { value: "http://localhost" } });
  const create = screen.getByRole("button", { name: "Create" });
  await waitFor(() => expect(create).toBeEnabled());
  await fireEvent.click(create);
}

describe("the extra options of the new-instance form", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("are collapsed, and read nothing until opened", () => {
    open(vi.fn());
    expect(screen.getByText("Extra options").closest("details")).not.toHaveAttribute("open");
    expect(fetch.mock.calls.map((c) => String(c[0]))).not.toContain("/api/system/optional-services");
  });

  it("list the optional services, ticked, with what they are for; unticking leaves one out", async () => {
    const onCreate = vi.fn();
    open(onCreate);
    const details = screen.getByText("Extra options").closest("details");
    details.open = true;
    await fireEvent(details, new Event("toggle"));
    const spectra = await screen.findByRole("checkbox", { name: /spectra .* Shows spectra/ });
    expect(spectra).toBeChecked();
    expect(screen.getByRole("checkbox", { name: /pdftext/ })).toBeChecked();
    await fireEvent.click(spectra);
    await fillAndSubmit();
    await waitFor(() => expect(onCreate).toHaveBeenCalled());
    expect(onCreate.mock.calls[0][0].detail).toMatchObject({ name: "lab", skipServices: ["spectra"] });
  });

  it("offer no start: the instance is started with its Start button", async () => {
    const onCreate = vi.fn();
    open(onCreate);
    expect(screen.queryByRole("checkbox", { name: /Start when ready/ })).toBeNull();
    await fillAndSubmit();
    await waitFor(() => expect(onCreate).toHaveBeenCalled());
    expect("start" in onCreate.mock.calls[0][0].detail).toBe(false);
  });

  it("send every service when nothing was changed", async () => {
    const onCreate = vi.fn();
    open(onCreate);
    await fillAndSubmit();
    await waitFor(() => expect(onCreate).toHaveBeenCalled());
    expect(onCreate.mock.calls[0][0].detail).toMatchObject({ skipServices: [], port: "" });
  });

  it("read the services again when the first read failed", async () => {
    let fail = true;
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url) => {
        if (String(url).endsWith("/api/system/optional-services")) return fail ? { ok: false, status: 500, json: async () => ({}) } : { ok: true, json: async () => services };
        return { ok: true, json: async () => ({}) };
      })
    );
    render(NewInstanceModal, { props: { show: true, backendUrl: "" } });
    const details = screen.getByText("Extra options").closest("details");
    await fireEvent(details, new Event("toggle"));
    details.open = true;
    await fireEvent(details, new Event("toggle"));
    await waitFor(() => expect(fetch.mock.calls.filter((c) => String(c[0]).endsWith("/optional-services")).length).toBe(1));
    fail = false;
    details.open = false;
    details.open = true;
    await fireEvent(details, new Event("toggle"));
    await waitFor(() => expect(screen.getByText("Shows spectra", { exact: false })).toBeInTheDocument());
  });
});

describe("the steps of the new-instance form", () => {
  afterEach(() => vi.unstubAllGlobals());
  const steps = () => [...document.querySelectorAll(".step-title")].map((t) => t.textContent.trim());

  it("are numbered through to the extra options, with and without a reverse proxy", async () => {
    open(vi.fn());
    expect(steps()).toEqual(["1Name and address", "2Admin account (optional)", "3Extra options"]);
  });

  it("count the reverse proxy when one is set up", () => {
    open(vi.fn(), { proxyType: "nginx" });
    expect(steps()).toEqual(["1Name and address", "2Reverse proxy", "3Admin account (optional)", "4Extra options"]);
  });

  it("say that the optional services could not be listed, and list them on Try again", async () => {
    let fail = true;
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url) => {
        if (String(url).endsWith("/api/system/optional-services")) return fail ? { ok: false, status: 500, json: async () => ({ error: "no matrix" }) } : { ok: true, json: async () => services };
        return { ok: true, json: async () => ({}) };
      })
    );
    render(NewInstanceModal, { props: { show: true, backendUrl: "" } });
    const details = screen.getByText("Extra options").closest("details");
    details.open = true;
    await fireEvent(details, new Event("toggle"));
    const alert = await screen.findByText("The optional services could not be listed: no matrix");
    fail = false;
    await fireEvent.click(alert.closest("[role=alert]").querySelector("button"));
    expect(await screen.findByRole("checkbox", { name: /spectra/ })).toBeChecked();
    expect(screen.queryByText(/could not be listed/)).toBeNull();
  });
});

describe("the web access switch of the new-instance form", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("is on, with the address to type", () => {
    open(vi.fn(), { localAddress: "http://localhost" });
    expect(screen.getByRole("checkbox", { name: "Web access" })).toBeChecked();
    expect(screen.getByPlaceholderText("e.g. https://eln.example.org")).toBeEnabled();
  });

  it("off, shows the server's local address and sends no address, without an address check", async () => {
    const onCreate = vi.fn();
    open(onCreate, { localAddress: "http://localhost" });
    await fireEvent.click(screen.getByRole("checkbox", { name: "Web access" }));
    expect(screen.queryByLabelText("Web Access Address")).toBeNull();
    const shown = screen.getByLabelText("Local Access Address");
    expect(shown).toBeDisabled();
    expect(shown).toHaveValue("http://localhost");
    await fireEvent.input(screen.getByLabelText("Instance Name"), { target: { value: "lab" } });
    const create = screen.getByRole("button", { name: "Create" });
    expect(create).toBeEnabled();
    await fireEvent.click(create);
    await waitFor(() => expect(onCreate).toHaveBeenCalled());
    expect(onCreate.mock.calls[0][0].detail).toMatchObject({ name: "lab", address: "" });
    expect(fetch.mock.calls.map((c) => String(c[0]))).not.toContain("/api/system/address-check");
  });
});

describe("the admin account of the new-instance form", () => {
  afterEach(() => vi.unstubAllGlobals());
  const defaultAdmin = { email: "eln-admin@example.org" };

  async function fillAdmin(fields) {
    for (const [label, value] of Object.entries(fields)) {
      await fireEvent.input(screen.getByLabelText(label), { target: { value } });
    }
  }
  const complete = {
    "Admin e-mail address": "boss@example.org",
    "Admin first name": "Ada",
    "Admin last name": "Boss",
    "Admin password": "s3cret"
  };

  it("is optional and collapsed: left empty, none is sent", async () => {
    const onCreate = vi.fn();
    open(onCreate, { defaultAdmin });
    expect(screen.getByText("Admin account (optional)").closest("details")).not.toHaveAttribute("open");
    await fillAndSubmit();
    await waitFor(() => expect(onCreate).toHaveBeenCalled());
    expect(onCreate.mock.calls[0][0].detail.admin).toBeNull();
  });

  it("is sent when complete", async () => {
    const onCreate = vi.fn();
    open(onCreate, { defaultAdmin });
    await fillAdmin(complete);
    await fillAndSubmit();
    await waitFor(() => expect(onCreate).toHaveBeenCalled());
    expect(onCreate.mock.calls[0][0].detail.admin).toEqual({ email: "boss@example.org", firstname: "Ada", lastname: "Boss", password: "s3cret" });
  });

  it("keeps Create off while it is incomplete or uses a default", async () => {
    open(vi.fn(), { defaultAdmin });
    await fireEvent.input(screen.getByLabelText("Instance Name"), { target: { value: "lab" } });
    await fireEvent.input(screen.getByPlaceholderText("e.g. https://eln.example.org"), { target: { value: "http://localhost" } });
    const create = screen.getByRole("button", { name: "Create" });
    await fillAdmin({ "Admin e-mail address": "boss@example.org" });
    await waitFor(() => expect(create).toBeDisabled());
    await fillAdmin({ ...complete, "Admin e-mail address": "ELN-admin@example.org" });
    expect(screen.getByRole("status")).toHaveTextContent("other than the default");
    expect(create).toBeDisabled();
    // the abbreviation is not asked for: the account keeps the ELN's own
    expect(screen.queryByLabelText(/abbreviation/i)).toBeNull();
    await fillAdmin(complete);
    await waitFor(() => expect(create).toBeEnabled());
  });

  it("says at the fields that the details wait for the first Start, in memory only", () => {
    open(vi.fn(), { defaultAdmin });
    expect(screen.getByText(/after your first Start here; kept only in this dashboard's memory/)).toBeInTheDocument();
  });
});

describe("the reverse proxy step of the new-instance form", () => {
  afterEach(() => vi.unstubAllGlobals());

  function openWithProxy(onCreate, proxyType) {
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url, init) => {
        if (String(url).endsWith("/api/system/address-check")) {
          const a = JSON.parse(init.body).address;
          return { ok: true, json: async () => ({ ok: true, reason: "", publicHost: !a.includes("localhost") }) };
        }
        return { ok: true, json: async () => ({}) };
      })
    );
    render(NewInstanceModal, { props: { show: true, backendUrl: "", proxyType }, events: { create: onCreate } });
  }

  async function fill(address) {
    await fireEvent.input(screen.getByLabelText("Instance Name"), { target: { value: "lab" } });
    await fireEvent.input(screen.getByPlaceholderText("e.g. https://eln.example.org"), { target: { value: address } });
  }

  it("is not there without a proxy", () => {
    openWithProxy(vi.fn(), "");
    expect(screen.queryByText("Reverse proxy")).toBeNull();
  });

  it("is on for a public address and sends proxy false when turned off", async () => {
    const onCreate = vi.fn();
    openWithProxy(onCreate, "traefik");
    await fill("https://eln.example.org");
    const through = await screen.findByRole("checkbox", { name: "Reach it through the reverse proxy (traefik)" });
    expect(through).toBeChecked();
    await fireEvent.click(through);
    const create = screen.getByRole("button", { name: "Create" });
    await waitFor(() => expect(create).toBeEnabled());
    await fireEvent.click(create);
    await waitFor(() => expect(onCreate).toHaveBeenCalled());
    expect(onCreate.mock.calls[0][0].detail.proxy).toBe(false);
  });

  it("says a localhost address keeps its own port, and sends no opt-out", async () => {
    const onCreate = vi.fn();
    openWithProxy(onCreate, "nginx");
    await fill("http://localhost");
    const create = screen.getByRole("button", { name: "Create" });
    await waitFor(() => expect(create).toBeEnabled());
    expect(screen.getByText(/reached at its own port/)).toBeInTheDocument();
    expect(screen.queryByRole("checkbox", { name: /Reach it through/ })).toBeNull();
    await fireEvent.click(create);
    await waitFor(() => expect(onCreate).toHaveBeenCalled());
    expect(onCreate.mock.calls[0][0].detail.proxy).toBe(true);
  });
});
