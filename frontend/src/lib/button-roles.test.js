// The button role colours and the instance-name colour are defined once in
// design-tokens.css. These tests read that file and the components as text:
// each role's text must stay readable on its background in both themes
// (WCAG AA, 4.5:1), and no component may fall back to the old class names.
import { describe, it, expect } from 'vitest';
import { readFileSync, readdirSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { dirname, join } from 'node:path';

const here = dirname(fileURLToPath(import.meta.url));
const tokensCss = readFileSync(join(here, 'design-tokens.css'), 'utf8');

// The declarations of the first rule whose selector is exactly `selector`.
function block(selector) {
  const start = tokensCss.indexOf(`${selector} {`);
  expect(start, `rule ${selector} in design-tokens.css`).toBeGreaterThanOrEqual(0);
  const body = tokensCss.slice(start, tokensCss.indexOf('}', start));
  const vars = {};
  for (const m of body.matchAll(/(--[\w-]+)\s*:\s*([^;]+);/g)) vars[m[1]] = m[2].trim();
  return vars;
}

const dark = block(':root');
// The light theme overrides the dark defaults; anything it leaves out is inherited.
const light = { ...dark, ...block(':root[data-theme="light"]') };
const themes = { dark, light };

function hex(theme, name) {
  const v = themes[theme][name];
  expect(v, `${name} in the ${theme} theme`).toMatch(/^#[0-9a-fA-F]{6}$/);
  return v;
}

function luminance(color) {
  const [r, g, b] = [1, 3, 5].map((i) => {
    const c = parseInt(color.slice(i, i + 2), 16) / 255;
    return c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
  });
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

function contrast(a, b) {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x);
  return (hi + 0.05) / (lo + 0.05);
}

const roles = ['save', 'start', 'stop', 'apply', 'delete', 'neutral'];

describe('button role colours', () => {
  for (const theme of Object.keys(themes)) {
    for (const role of roles) {
      it(`${role} text is readable on its background in the ${theme} theme`, () => {
        const rest = contrast(hex(theme, `--btn-${role}-ink`), hex(theme, `--btn-${role}-bg`));
        const hover = contrast(hex(theme, `--btn-${role}-hover-ink`), hex(theme, `--btn-${role}-hover-bg`));
        expect(rest).toBeGreaterThanOrEqual(4.5);
        expect(hover).toBeGreaterThanOrEqual(4.5);
      });
    }

    it(`stop and delete look different in the ${theme} theme`, () => {
      expect(hex(theme, '--btn-delete-bg')).not.toBe(hex(theme, '--btn-stop-bg'));
    });

    it(`instance names are readable on the page and the panels in the ${theme} theme`, () => {
      const name = hex(theme, '--instance-name');
      for (const surface of ['--dc-bg', '--dc-rail', '--dc-panel', '--dc-panel2']) {
        expect(contrast(name, hex(theme, surface)), `${surface}`).toBeGreaterThanOrEqual(4.5);
      }
    });
  }

  it('defines every role colour once, from its tokens', () => {
    for (const role of roles) {
      const rule = new RegExp(`^\\.btn-${role} \\{\\s*color: var\\(--btn-${role}-ink\\);`, 'gm');
      expect(tokensCss.match(rule), `.btn-${role}`).toHaveLength(1);
    }
    expect(tokensCss).toMatch(/^\.instance-name \{/m);
  });
});

describe('components', () => {
  const removed = ['btn-primary', 'btn-secondary', 'btn-success', 'btn-warning', 'btn-danger', 'btn-danger-outline', 'sbtn', 'ctrl'];
  const sources = [
    join(here, '..', 'App.svelte'),
    join(here, '..', 'app.css'),
    ...readdirSync(here, { recursive: true }).filter((f) => f.endsWith('.svelte') || f.endsWith('.css')).map((f) => join(here, f)),
  ];

  it('use only the role classes for buttons', () => {
    const found = [];
    for (const file of sources) {
      const text = readFileSync(file, 'utf8');
      for (const cls of removed) {
        if (new RegExp(`(^|[\\s"'.{])${cls}(?![\\w-])`, 'm').test(text)) found.push(`${file}: ${cls}`);
      }
    }
    expect(found).toEqual([]);
  });
});
