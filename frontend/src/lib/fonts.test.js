import { readFileSync, existsSync } from "node:fs";
import { resolve } from "node:path";
const css = readFileSync(resolve(__dirname, "design-tokens.css"), "utf8");
import { describe, it, expect } from "vitest";

describe("self-hosted fonts", () => {
  it("declares Inter and JetBrains Mono from files that ship in public/fonts", () => {
    const urls = [...css.matchAll(/url\('\/fonts\/([^']+)'\)/g)].map((m) => m[1]);
    expect(urls.length).toBeGreaterThanOrEqual(2);
    for (const file of urls) {
      expect(existsSync(resolve(__dirname, "../../public/fonts", file)), file).toBe(true);
    }
    expect(css).toContain("font-family: 'Inter'");
    expect(css).toContain("font-family: 'JetBrains Mono'");
    expect(css).toContain("--font-body: 'Inter', system-ui");
    expect(css).toContain("--font-mono: 'JetBrains Mono', ui-monospace");
  });

  it("swaps in the web fonts without blocking text and fetches nothing remote", () => {
    const faces = css.match(/@font-face\s*{[^}]*}/g);
    for (const face of faces) expect(face).toContain("font-display: swap");
    expect(css).not.toMatch(/url\(['"]?https?:/);
    expect(css).not.toMatch(/IBM Plex/i);
  });

  it("ships a licence beside each family", () => {
    for (const f of ["Inter-OFL.txt", "JetBrainsMono-OFL.txt"]) {
      expect(existsSync(resolve(__dirname, "../../public/fonts", f)), f).toBe(true);
    }
  });
});
