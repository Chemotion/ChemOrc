import { describe, it, expect } from "vitest";
import { readFileSync, readdirSync } from "node:fs";
import { join, dirname } from "node:path";
import { fileURLToPath } from "node:url";

// The dashboard must load fully from the chemOrc server: on an air-gapped
// host any outside request (such as Google Fonts) hangs or fails. Page markup and
// stylesheets may not reference anything but local files.
const root = join(dirname(fileURLToPath(import.meta.url)), "..");

function cssFiles(dir) {
  return readdirSync(dir, { withFileTypes: true }).flatMap((e) =>
    e.isDirectory() ? cssFiles(join(dir, e.name)) : e.name.endsWith(".css") ? [join(dir, e.name)] : []
  );
}

describe("no external requests", () => {
  it("index.html and the stylesheets load nothing from another host", () => {
    for (const file of [join(root, "index.html"), ...cssFiles(join(root, "src"))]) {
      const text = readFileSync(file, "utf8");
      expect(text, file).not.toMatch(/(href|src)\s*=\s*["']?(https?:)?\/\//i);
      expect(text, file).not.toMatch(/url\(\s*["']?(https?:)?\/\//i);
      expect(text, file).not.toMatch(/@import\s+["'](https?:)?\/\//i);
    }
  });
});
