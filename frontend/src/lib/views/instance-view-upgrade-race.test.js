import { mount, unmount, tick } from "svelte";
import { screen, waitFor } from "@testing-library/svelte";
import { describe, it, expect, beforeEach, vi } from "vitest";
import { flushPromises } from "../../test-flush.js";
import InstanceView from "./InstanceView.svelte";
import { selectedInstance, selectedInstanceStatus, selectedInstanceUpgradeRequired, loading } from "../state/app-state.js";

const sources = (version) => ({ sources: version ? [{ version, selectable: true, kind: "pinned" }] : [] });
const json = (data) => new Response(JSON.stringify(data), { status: 200 });

describe("the upgrade entry of the Instance page", () => {
  beforeEach(() => {
    selectedInstance.set("a");
    selectedInstanceStatus.set("Up");
    selectedInstanceUpgradeRequired.set("");
    loading.set(false);
  });

  it("does not take the answer for the instance that was selected before", async () => {
    let answerA;
    globalThis.fetch = vi.fn((url) => {
      if (String(url).includes("instance=a")) return new Promise((resolve) => (answerA = () => resolve(json(sources("9.9.9")))));
      return Promise.resolve(json(sources("")));
    });
    const component = mount(InstanceView, { target: document.body, props: { address: "http://localhost:4000" } });
    await waitFor(() => expect(answerA).toBeDefined());
    // another instance is selected while an operation runs: nothing is read
    // for it until the operation ends
    loading.set(true);
    selectedInstance.set("b");
    await tick();
    answerA();
    await flushPromises();
    expect(document.body.innerHTML).not.toContain("9.9.9");
    loading.set(false);
    unmount(component);
  });
});
