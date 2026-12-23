import { tick } from "svelte";

// flushPromises lets every promise that is already settled run its
// continuations (and those of the body of a Response), and the DOM update
// after them: what a test needs before it checks that something did NOT
// happen. It waits for turns of the event loop, not for a time.
export async function flushPromises() {
  for (let i = 0; i < 3; i++) {
    await new Promise((resolve) => setTimeout(resolve, 0));
    for (let j = 0; j < 20; j++) await Promise.resolve();
    await tick();
  }
}
