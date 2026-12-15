import { describe, it, expect, vi, afterEach } from "vitest";
import { createAddressController } from "./address.js";

const reply = (data, status = 200) =>
  Promise.resolve({ ok: status < 300, status, json: () => Promise.resolve(data) });

function setup(fetchImpl) {
  globalThis.fetch = vi.fn(fetchImpl);
  const notify = { setLoading: vi.fn(), setError: vi.fn(), setSuccess: vi.fn() };
  const bindings = { setAddress: vi.fn(), setFetchState: vi.fn() };
  return { notify, bindings, controller: createAddressController({ backendUrl: "", notify, bindings }) };
}

describe("address controller", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("reads the address of the instance", async () => {
    const { controller, bindings } = setup(() => reply({ address: "http://localhost:4000" }));
    await controller.fetchAddress("inst");
    expect(globalThis.fetch).toHaveBeenCalledWith("/api/instances/inst/address");
    expect(bindings.setAddress).toHaveBeenCalledWith("http://localhost:4000");
  });

  it("reports the failure, and sets nothing, when the address cannot be read", async () => {
    const { controller, bindings } = setup(() => reply({ error: "no" }, 400));
    await controller.fetchAddress("inst");
    expect(bindings.setAddress).not.toHaveBeenCalled();
    expect(bindings.setFetchState).toHaveBeenLastCalledWith("address", { loading: false, error: "no" });
  });

  it("posts the new address and returns the answer, with the restart flag", async () => {
    const answer = { address: "https://a.example", changed: true, restartNeeded: true, message: "Address set." };
    const { controller, notify, bindings } = setup(() => reply(answer));
    const res = await controller.setAddress("inst", "https://a.example");
    const [url, options] = globalThis.fetch.mock.calls[0];
    expect(url).toBe("/api/instances/inst/address");
    expect(options.method).toBe("POST");
    expect(JSON.parse(options.body)).toEqual({ address: "https://a.example" });
    expect(res.restartNeeded).toBe(true);
    expect(bindings.setAddress).toHaveBeenCalledWith("https://a.example");
    expect(notify.setSuccess).toHaveBeenCalledWith("Address set.");
  });

  it("reports a refusal with its reference and returns null", async () => {
    const { controller, notify, bindings } = setup(() => reply({ error: "invalid address: x", ref: "r/1" }, 400));
    const res = await controller.setAddress("inst", "x");
    expect(res).toBeNull();
    expect(notify.setError).toHaveBeenLastCalledWith("invalid address: x (reference r/1)");
    expect(bindings.setAddress).not.toHaveBeenCalled();
  });
});
