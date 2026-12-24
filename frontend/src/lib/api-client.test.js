// Every request goes through the API client (state/api.js): nothing else calls
// fetch or replaces it.
import { it, expect } from "vitest";
import { readFileSync, readdirSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { dirname, join, relative } from "node:path";

const src = join(dirname(fileURLToPath(import.meta.url)), "..");
const CLIENT = "lib/state/api.js";
// a call of fetch, bare or through the window, and a new value for it
const DIRECT = /(?<![\w.$])((window|globalThis|self)\s*(\?\.|\.)\s*)?fetch\s*(\?\.)?\(|(window|globalThis|self)\s*(\.\s*fetch|\[\s*["']fetch["']\s*\])\s*=(?!=)/;

const code = (text) => text.replace(/^\s*(\/\/|\*|\/\*).*$/gm, "");

it("no source but the API client calls or replaces fetch", () => {
  const files = readdirSync(src, { recursive: true }).filter((f) => /\.(svelte|js)$/.test(f) && !/\.test\.|^test-/.test(f));
  const found = files.map((f) => relative(src, join(src, f))).filter((f) => f !== CLIENT && DIRECT.test(code(readFileSync(join(src, f), "utf8"))));
  expect(found).toEqual([]);
  expect(DIRECT.test(code(readFileSync(join(src, CLIENT), "utf8")))).toBe(true);
});

it("the check sees the ways to get at fetch", () => {
  for (const line of ['fetch("/api/x")', "await window.fetch(url)", "globalThis.fetch (url)", "window.fetch = mine", 'window["fetch"] = mine']) {
    expect(DIRECT.test(line), line).toBe(true);
  }
  for (const line of ["apiFetch(path)", "this.prefetch()", "load.fetch(x)", "window.fetch === wrapped"]) {
    expect(DIRECT.test(line), line).toBe(false);
  }
});
