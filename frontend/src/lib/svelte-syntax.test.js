// The components are written in Svelte 5's syntax (runes, callbacks, event
// attributes). A component that mixes in the older one falls back to the
// older rules for reactivity.
import { it, expect } from "vitest";
import { readFileSync, readdirSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { dirname, join } from "node:path";

const src = join(dirname(fileURLToPath(import.meta.url)), "..");
const OLD = [/^\s*export let\s/m, /^\s*\$:/m, /\bcreateEventDispatcher\b/, /\son:[a-zA-Z]+[|=]/, /<slot[\s/>]/, /\$\$(props|restProps|slots)\b/];
const isOld = (text) => OLD.some((pattern) => pattern.test(text));

it("no component uses the syntax of Svelte 4", () => {
  const files = readdirSync(src, { recursive: true }).filter((f) => f.endsWith(".svelte"));
  expect(files.length).toBeGreaterThan(50);
  expect(files.filter((f) => isOld(readFileSync(join(src, f), "utf8")))).toEqual([]);
});

it("the check sees the old ways and not the new ones", () => {
  for (const line of ["  export let name;", "$: double = n * 2;", "const dispatch = createEventDispatcher();", "<button on:click={go}>", "<form\n  on:submit|preventDefault={go}>", "<slot />", "{$$props.x}"]) {
    expect(isOld(line), line).toBe(true);
  }
  for (const line of ["let { name } = $props();", "<button onclick={go}>", "<p>on: this computer</p>", "cond ? 'a' : `on:${x}`"]) {
    expect(isOld(line), line).toBe(false);
  }
});
