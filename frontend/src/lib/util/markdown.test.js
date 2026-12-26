import { describe, expect, it } from "vitest";
import { parseMarkdown } from "./markdown.js";

const t = (text) => ({ type: "text", text });
const p = (...inline) => ({ type: "paragraph", inline });
const inline = (text) => parseMarkdown(text)[0].inline;

describe("parseMarkdown", () => {
  it("reads headings, both kinds, rules and paragraphs", () => {
    expect(parseMarkdown("# One #\n\nTwo\n===\nThree\n---\n\n---\nfour\nfive\r\n")).toEqual([
      { type: "heading", level: 1, inline: [t("One")] },
      { type: "heading", level: 1, inline: [t("Two")] },
      { type: "heading", level: 2, inline: [t("Three")] },
      { type: "rule" },
      p(t("four five"))
    ]);
    expect(parseMarkdown("#hashtag")).toEqual([p(t("#hashtag"))]);
  });

  it("reads lists, nested and with paragraphs", () => {
    expect(parseMarkdown("- a\n- b\n  - c\n\n  more\n\n3. x\n4. y")).toEqual([
      {
        type: "list", ordered: false, start: 1, items: [
          [p(t("a"))],
          [p(t("b")), { type: "list", ordered: false, start: 1, items: [[p(t("c"))]] }, p(t("more"))]
        ]
      },
      { type: "list", ordered: true, start: 3, items: [[p(t("x"))], [p(t("y"))]] }
    ]);
  });

  it("reads quotes and code", () => {
    expect(parseMarkdown("> a\nb\n\n```sh\n*x*\n```\nend")).toEqual([
      { type: "quote", blocks: [p(t("a b"))] },
      { type: "code", text: "*x*" },
      p(t("end"))
    ]);
    expect(parseMarkdown("````\n```bash\nx\n```\n````  \nend")).toEqual([{ type: "code", text: "```bash\nx\n```" }, p(t("end"))]);
    expect(parseMarkdown("```\n```bash\n```\nend")).toEqual([{ type: "code", text: "```bash" }, p(t("end"))]);
  });

  it("reads emphasis, code, breaks and escapes", () => {
    expect(inline("**b** *i* _j_ `a*b*` \\*no\\* snake_case_name 2 * 3 * 4")).toEqual([
      { type: "strong", inline: [t("b")] }, t(" "),
      { type: "em", inline: [t("i")] }, t(" "),
      { type: "em", inline: [t("j")] }, t(" "),
      { type: "code", text: "a*b*" }, t(" *no* snake_case_name 2 * 3 * 4")
    ]);
    expect(inline("*a **b** c*")).toEqual([{ type: "em", inline: [t("a "), { type: "strong", inline: [t("b")] }, t(" c")] }]);
    expect(inline("a  \nb\\\nc")).toEqual([t("a"), { type: "break" }, t("b"), { type: "break" }, t("c")]);
    expect(inline("**a\\\\** *b\\*c*")).toEqual([{ type: "strong", inline: [t("a\\")] }, t(" "), { type: "em", inline: [t("b*c")] }]);
    expect(inline("**open")).toEqual([t("**open")]);
  });

  it("reads links and pictures, and follows only web and mail addresses", () => {
    expect(inline('[a *b*](https://x.example.org/c "t") ![logo](l.png) <me@example.org>')).toEqual([
      { type: "link", href: "https://x.example.org/c", inline: [t("a "), { type: "em", inline: [t("b")] }] }, t(" "),
      { type: "image", text: "logo" }, t(" "),
      { type: "link", href: "mailto:me@example.org", inline: [t("me@example.org")] }
    ]);
    expect(inline("[x](javascript:alert(1))")[0].href).toBe("");
    expect(inline("[x](/users)")[0].href).toBe("");
    expect(inline("[![logo](l.png) a [b] (c)](https://x.example.org)")).toEqual([
      { type: "link", href: "https://x.example.org", inline: [{ type: "image", text: "logo" }, t(" a [b] (c)")] }
    ]);
  });

  it("keeps HTML as text, and ends on odd input", () => {
    expect(inline("<b>x</b>")).toEqual([t("<b>x</b>")]);
    for (const odd of ["", null, "-", ">", "```", "1.", "[", "![](", "****", "- \n\n-", "`", "\\"]) expect(Array.isArray(parseMarkdown(odd))).toBe(true);
    const start = performance.now();
    parseMarkdown("[[]" + "()[]".repeat(26));
    parseMarkdown("[".repeat(3000) + "*a ".repeat(3000) + "`".repeat(3000));
    parseMarkdown("[[]" + "()[]".repeat(1000) + "](");
    expect(performance.now() - start).toBeLessThan(1000);
  });

  it("takes no longer than the text is long, and never fails, whatever is in it", () => {
    const parts = ["[", "]", "(", "[](", "![](", "[a](", "](", "<", "<a@", ".", '"', " ", "\\", "*", "**", "_", "`", "``", "a", "#", "- ", "> ", "1. ", "\n", "\n  "];
    const size = 20000;
    const slow = [];
    const read = (text, name) => {
      const start = performance.now();
      parseMarkdown(text);
      if (performance.now() - start > 1000) slow.push(name);
    };
    for (const a of parts) for (const b of parts) read((a + b).repeat(size / 4 / (a + b).length), a + b);
    for (const [before, after] of [["# a", "b"], ["- a", "  b"], ["[a](", "x"], ["<a@", "x"], ["a", "\n"]])
      for (const fill of [" ", "\n", ".", "#", " #"]) read(before + fill.repeat(size) + after, before + fill);
    // runs of "`" of ever other lengths, none closed
    read(Array.from({ length: 2000 }, (_, n) => "`".repeat(n + 1)).join(" "), "runs of `");
    expect(slow).toEqual([]);
  }, 60000);

  it("reads quotes, lists and marks in each other down to a limit, and the rest as text", () => {
    const depthOf = (v) => (v && typeof v === "object" ? 1 + Math.max(0, ...Object.values(v).map(depthOf)) : 0);
    for (const deep of [">".repeat(5000) + "x", "- ".repeat(5000) + "x", "*a **b ".repeat(2000) + "** c*".repeat(2000), "[".repeat(5000) + "](x)".repeat(5000)])
      expect(depthOf(parseMarkdown(deep))).toBeLessThan(150);
    expect(JSON.stringify(parseMarkdown(">".repeat(50) + "x"))).toContain("x");
  });

  it("reads headings with closing marks", () => {
    expect(parseMarkdown("# A # b ##  ")).toEqual([{ type: "heading", level: 1, inline: [t("A # b")] }]);
    expect(parseMarkdown("## C#")).toEqual([{ type: "heading", level: 2, inline: [t("C#")] }]);
    expect(parseMarkdown("#")).toEqual([{ type: "heading", level: 1, inline: [] }]);
  });
});
