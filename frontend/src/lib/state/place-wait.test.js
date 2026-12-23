import { describe, it, expect, vi } from "vitest";
import { createPlaceController, newLocationState } from "../util/backup-place.js";
import { placeWait } from "./place-wait.svelte.js";

describe("the wait for a place", () => {
  it("is known to the page, with the API's limit, while a place is tried, and ends with it", async () => {
    let answer;
    globalThis.fetch = vi.fn(() => new Promise((resolve) => (answer = () => resolve(new Response("{}", { status: 200 })))));
    const state = newLocationState();
    state.place = { backends: [], reachSeconds: 20, location: "", set: [] };
    state.location = "s3:https://s3.example.org/bucket/eln";
    const controller = createPlaceController({
      backendUrl: "",
      getInstance: () => "inst",
      notify: { setLoading() {}, setError() {}, setSuccess() {} },
      state
    });
    const trying = controller.test();
    expect(placeWait.seconds).toBe(20);
    answer();
    await trying;
    expect(placeWait.seconds).toBe(0);
  });
});
