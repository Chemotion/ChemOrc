// The test fixture of the per-page specs: the page with the API mocked
// (mocks.js), a record of every request the page sent, and three checks that
// run after each test: no request outside the mocks, no uncaught page error,
// no console error. A test that expects one of the latter says so with
// app.allowConsoleError().
import { test as base, expect } from "@playwright/test";
import { mockApi, defaultState } from "./mocks.js";

export { expect };

// the modal card with the given heading
export function dialog(page, heading) {
  return page.locator(".modal-card").filter({ has: page.getByRole("heading", { name: heading }) });
}

// openNewInstance opens the New instance dialog from the square button beside
// the side bar's title and returns it: the one place that knows where that
// button is. From the second instance on it opens the list of them first.
export async function openNewInstance(page) {
  await page.getByRole("button", { name: /^(New|Switch) instance$/ }).click();
  const inList = page.getByRole("group", { name: "Instances", exact: true }).getByRole("button", { name: "New instance", exact: true });
  if (await inList.isVisible()) await inList.click();
  return dialog(page, "Configure New Instance");
}

// openSettings unfolds one setting of the Backups page: "schedule", "places",
// "kept" or "encryption".
export async function openSettings(page, id) {
  await page.locator(`#settings-${id} > summary`).click();
}

// openService opens a service on the Services page and returns its line.
export async function openService(page, name) {
  await page.getByRole("button", { name: "Services", exact: true }).click();
  const line = page.getByTestId(`service-${name}`);
  await line.getByRole("button", { name: `Details of ${name}` }).click();
  return line;
}

// the toasts at the top of the page (success and error messages)
export function toasts(page) {
  return page.locator(".floating-toasts");
}

// Chromium logs every 4xx/5xx answer as a console error of its own
// ("Failed to load resource"); the failure cases answer such statuses on
// purpose, and the page's own handling of them is what the tests assert.
const RESOURCE_LOG = /^Failed to load resource/;

export const test = base.extend({
  app: async ({ page }, use) => {
    const state = defaultState();
    const problems = [];
    const allowed = [];
    // the dashboard asks in its own dialogs, never in the browser's
    page.on("dialog", async (d) => {
      problems.push(`browser dialog: ${d.message()}`);
      await d.dismiss();
    });
    page.on("pageerror", (e) => problems.push(`uncaught page error: ${e.message}`));
    page.on("console", (m) => {
      if (m.type() !== "error" || RESOURCE_LOG.test(m.text())) return;
      if (allowed.some((re) => re.test(m.text()))) return;
      problems.push(`console error: ${m.text()}`);
    });
    await mockApi(page, state);

    const app = {
      page,
      state,
      // answers one request: app.on("POST /api/x", { status: 500, json: {...} })
      // or a function of { body, query, state }
      on(key, answer) {
        state.overrides[key] = answer;
      },
      allowConsoleError(re) {
        allowed.push(re);
      },
      // the requests the page sent so far, by method and path (string: exact; RegExp)
      sent(method, path) {
        return state.calls.filter(
          (c) => c.method === method && (path instanceof RegExp ? path.test(c.path) : c.path === path)
        );
      },
      // everything but the reads: what a click on a control caused (the
      // check of an address while it is typed asks, it changes nothing)
      writes() {
        return state.calls.filter((c) => c.method !== "GET" && c.path !== "/api/system/address-check");
      },
      // answers the next question (AskDialog.svelte); returns the texts it showed
      answer(accept, text) {
        const seen = [];
        const card = page.getByTestId("ask-dialog");
        (async () => {
          await card.waitFor();
          const shown = await card.locator(".modal-body").innerText();
          if (text !== undefined) await card.getByRole("textbox").fill(text);
          const buttons = card.locator(".modal-footer button");
          // known before what a yes starts can show its result; a no is
          // known once the dialog is gone, when nothing more can follow
          if (accept) seen.push(shown);
          await (accept ? buttons.last() : buttons.first()).click();
          await card.waitFor({ state: "detached" });
          if (!accept) seen.push(shown);
        })().catch(() => {}); // the test ended without a question; its own checks say so
        return seen;
      },
      // replaces the clipboard by a list: what the page copied, in order
      // (call before app.open)
      async trackClipboard() {
        await page.addInitScript(() => {
          window.__copied = [];
          Object.defineProperty(navigator, "clipboard", {
            value: { writeText: async (text) => void window.__copied.push(text) },
            configurable: true
          });
        });
        return () => page.evaluate(() => window.__copied);
      },
      // switches with the button beside the side bar's title
      async switchTo(name) {
        await page.getByRole("button", { name: "Switch instance", exact: true }).click();
        await page.getByRole("group", { name: "Instances" }).getByRole("button", { name, exact: true }).click();
      },
      forget() {
        state.calls.length = 0;
      },
      // opens the dashboard on the Instance page of "testinst"
      async open(pageName) {
        await page.goto("/");
        await expect(page.getByRole("group", { name: "testinst", exact: true })).toBeVisible();
        // the start-up reads are over once the workspace files and the
        // operation state were asked (the last two steps of the start)
        await expect.poll(() => state.calls.some((c) => c.path === "/api/workspace/files")).toBe(true);
        await expect.poll(() => state.calls.some((c) => c.path === "/api/operations/current")).toBe(true);
        if (pageName) await page.getByRole("navigation", { name: "Main" }).getByRole("button", { name: pageName, exact: true }).click();
      }
    };
    await use(app);

    expect(state.unknown, "requests the mocks do not know").toEqual([]);
    expect(problems, "page and console errors").toEqual([]);
  }
});
