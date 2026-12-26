// The common Markdown, read into plain objects for a preview
// (components/MarkdownPreview.svelte): never HTML, so nothing in a text can act
// on the page. HTML in the text stays text, as the ELN's start page has it.
//
// Blocks: {type: "heading", level, inline}, {type: "paragraph", inline},
// {type: "list", ordered, start, items: [blocks]}, {type: "quote", blocks},
// {type: "code", text}, {type: "rule"}.
// Inline: {type: "text"|"code", text}, {type: "strong"|"em", inline},
// {type: "link", href, inline}, {type: "image", text}, {type: "break"}.
//
// The text may be anyone's, and it is read at each key press: the time grows
// with its length only. So a pattern that is tried at every place has a limit
// for each of its parts, and quotes, lists and marks in each other are read
// down to MAX_DEPTH, below which they stay text.
const MAX_DEPTH = 20;

const RULE = /^ {0,3}([-*_])[ \t]*(?:\1[ \t]*){2,}$/;
const HEADING = /^ {0,3}(#{1,6})(?:[ \t]|$)/;
const FENCE = /^ {0,3}(`{3,}|~{3,})/;
const QUOTE = /^ {0,3}> ?/;
const ITEM = /^( {0,3})([-*+]|\d{1,9}[.)])([ \t]+|$)/;
const UNDERLINE = /^ {0,3}(=+|-+)[ \t]*$/;

const isBlank = (line) => line.trim() === "";
const startsBlock = (line) => RULE.test(line) || HEADING.test(line) || FENCE.test(line) || QUOTE.test(line) || ITEM.test(line);

// closesFence: the line is only the marks that opened the code, or more of them.
function closesFence(line, marks) {
  const end = line.match(FENCE);
  return Boolean(end) && end[1].startsWith(marks) && isBlank(line.slice(end[0].length));
}

export function parseMarkdown(text) {
  return parseBlocks(String(text ?? "").replace(/\r\n?/g, "\n").replace(/\t/g, "    ").split("\n"));
}

function parseBlocks(lines, depth = 0) {
  if (depth > MAX_DEPTH) return [{ type: "paragraph", inline: [{ type: "text", text: lines.join("\n") }] }];
  const blocks = [];
  let i = 0;
  while (i < lines.length) {
    const line = lines[i];
    if (isBlank(line)) {
      i++;
      continue;
    }
    const fence = line.match(FENCE);
    if (fence) {
      const code = [];
      i++;
      while (i < lines.length && !closesFence(lines[i], fence[1])) code.push(lines[i++]);
      i++;
      blocks.push({ type: "code", text: code.join("\n") });
      continue;
    }
    if (RULE.test(line)) {
      blocks.push({ type: "rule" });
      i++;
      continue;
    }
    const heading = line.match(HEADING);
    if (heading) {
      const title = line.slice(heading[0].length).trim().replace(/(^|[ \t])#+$/, "");
      blocks.push({ type: "heading", level: heading[1].length, inline: parseInline(title.trimEnd()) });
      i++;
      continue;
    }
    if (QUOTE.test(line)) {
      const inner = [];
      while (i < lines.length && !isBlank(lines[i]) && (QUOTE.test(lines[i]) || !startsBlock(lines[i]))) inner.push(lines[i++].replace(QUOTE, ""));
      blocks.push({ type: "quote", blocks: parseBlocks(inner, depth + 1) });
      continue;
    }
    if (ITEM.test(line)) {
      const [list, next] = parseList(lines, i, depth);
      blocks.push(list);
      i = next;
      continue;
    }
    const paragraph = [];
    let level = 0;
    while (i < lines.length && !isBlank(lines[i])) {
      const underline = paragraph.length > 0 && lines[i].match(UNDERLINE);
      if (underline) {
        level = underline[1][0] === "=" ? 1 : 2;
        i++;
        break;
      }
      if (paragraph.length > 0 && startsBlock(lines[i])) break;
      paragraph.push(lines[i++].trimStart());
    }
    const inline = parseInline(paragraph.join("\n").trimEnd());
    blocks.push(level ? { type: "heading", level, inline } : { type: "paragraph", inline });
  }
  return blocks;
}

// parseList reads the list that starts at line i, and says where it ends.
function parseList(lines, i, depth) {
  const kind = (marker) => marker.slice(-1);
  const first = lines[i].match(ITEM);
  const ordered = /\d/.test(first[2]);
  const list = { type: "list", ordered, start: ordered ? parseInt(first[2], 10) : 1, items: [] };
  while (i < lines.length) {
    const item = lines[i].match(ITEM);
    if (!item || RULE.test(lines[i]) || kind(item[2]) !== kind(first[2])) break;
    const gap = item[3].length > 4 ? 1 : item[3].length || 1;
    const indent = item[1].length + item[2].length + gap;
    const inner = [lines[i++].slice(indent)];
    const indented = (line) => line.length > indent && isBlank(line.slice(0, indent));
    while (i < lines.length) {
      if (isBlank(lines[i])) {
        // a blank line belongs to the item only if more of it follows
        let next = i;
        while (next < lines.length && isBlank(lines[next])) next++;
        if (next === lines.length || !indented(lines[next])) break;
        for (; i < next; i++) inner.push("");
      } else if (indented(lines[i])) {
        inner.push(lines[i++].slice(indent));
      } else if (!startsBlock(lines[i]) && !isBlank(lines[i - 1])) {
        inner.push(lines[i++].trimStart());
      } else break;
    }
    list.items.push(parseBlocks(inner, depth + 1));
    let next = i;
    while (next < lines.length && isBlank(lines[next])) next++;
    if (next < lines.length && ITEM.test(lines[next])) i = next;
  }
  return [list, i];
}

// What follows a link's text: the address and maybe a title, in brackets.
const TARGET = /\(\s{0,9}<?([^\s<>]{0,2000}?)>?(?:\s{1,9}(?:"[^"]{0,500}"|'[^']{0,500}'))?\s{0,9}\)/y;
const AUTOLINK = /<((?:https?:\/\/|mailto:)[^\s<>]{1,2000}|[^\s<>@]{1,64}@[^\s<>@]{1,255}\.[^\s<>@]{1,63})>/y;
const ESCAPED = /\\[!-/:-@[-`{-~]/y;
const CODE = /(`+)(?!`)([\s\S]*?[^`])\1(?!`)/y;
const TICKS = /`+/y;
const SPACES = / +/y;
const MARK = /(\*\*|__|\*|_)(?=\S)/y;

// matchAt is what pattern (a sticky one) finds in text right at i.
function matchAt(pattern, text, i) {
  pattern.lastIndex = i;
  return pattern.exec(text);
}

// lastTicks: where the last run of each length of "`" in text starts. Code
// that no later run closes is not looked for.
function lastTicks(text) {
  const last = new Map();
  for (const run of text.matchAll(/`+/g)) last.set(run[0].length, run.index);
  return last;
}

// bracketEnds: for each "[" of text the "]" that closes it.
function bracketEnds(text) {
  const ends = new Map();
  const open = [];
  for (let i = 0; i < text.length; i++) {
    if (text[i] === "\\") i++;
    else if (text[i] === "[") open.push(i);
    else if (text[i] === "]" && open.length > 0) ends.set(open.pop(), i);
  }
  return ends;
}

// linkTarget: only a web or mail address is followed from the preview.
function linkTarget(href) {
  return /^(https?:\/\/|mailto:)/i.test(href) ? href : "";
}

function parseInline(text, depth = 0) {
  if (depth > MAX_DEPTH) return [{ type: "text", text }];
  const out = [];
  const add = (s) => {
    const last = out[out.length - 1];
    if (last?.type === "text") last.text += s;
    else out.push({ type: "text", text: s });
  };
  // the marks that nothing further on closes: not looked for again
  const unclosed = new Set();
  const ends = bracketEnds(text);
  const lastRun = lastTicks(text);
  let i = 0;
  while (i < text.length) {
    const spaces = matchAt(SPACES, text, i)?.[0].length || 0;
    const lineEnd = i + (spaces || 1);
    if ((spaces > 1 || text[i] === "\\") && text[lineEnd] === "\n") {
      out.push({ type: "break" });
      i = lineEnd + 1;
      i += matchAt(SPACES, text, i)?.[0].length || 0;
      continue;
    }
    if (spaces) {
      add(text.slice(i, lineEnd));
      i = lineEnd;
      continue;
    }
    if (matchAt(ESCAPED, text, i)) {
      add(text[i + 1]);
      i += 2;
      continue;
    }
    const ticks = matchAt(TICKS, text, i);
    const code = ticks && lastRun.get(ticks[0].length) > i && matchAt(CODE, text, i);
    if (code) {
      const inner = code[2].replace(/\n/g, " ");
      const framed = inner.startsWith(" ") && inner.endsWith(" ") && !isBlank(inner);
      out.push({ type: "code", text: framed ? inner.slice(1, -1) : inner });
      i += code[0].length;
      continue;
    }
    if (ticks) {
      add(ticks[0]);
      i += ticks[0].length;
      continue;
    }
    const image = text[i] === "!" && text[i + 1] === "[";
    const open = image ? i + 1 : i;
    const end = ends.get(open);
    const target = end !== undefined && matchAt(TARGET, text, end + 1);
    if (target) {
      const label = text.slice(open + 1, end);
      if (image) out.push({ type: "image", text: label });
      else out.push({ type: "link", href: linkTarget(target[1]), inline: parseInline(label, depth + 1) });
      i = end + 1 + target[0].length;
      continue;
    }
    const auto = matchAt(AUTOLINK, text, i);
    if (auto) {
      out.push({ type: "link", href: linkTarget(auto[1]) || `mailto:${auto[1]}`, inline: [{ type: "text", text: auto[1] }] });
      i += auto[0].length;
      continue;
    }
    const mark = matchAt(MARK, text, i)?.[1];
    const wordBefore = mark && i > 0 && /[\p{L}\p{N}]/u.test(text[i - 1]);
    if (mark && !unclosed.has(mark) && !(mark[0] === "_" && wordBefore)) {
      const rest = text.slice(i);
      const close = closing(rest, mark);
      if (close > 0) {
        out.push({ type: mark.length === 2 ? "strong" : "em", inline: parseInline(rest.slice(mark.length, close), depth + 1) });
        i += close + mark.length;
        continue;
      }
      unclosed.add(mark);
    }
    add(text[i] === "\n" ? " " : text[i]);
    i++;
  }
  return out;
}

// escaped: an odd number of backslashes stands before text[i].
function escaped(text, i) {
  let from = i;
  while (text[from - 1] === "\\") from--;
  return (i - from) % 2 === 1;
}

// closing: where the emphasis that opens text with mark ends, -1 when it
// doesn't.
function closing(text, mark) {
  for (let i = mark.length + 1; i <= text.length - mark.length; i++) {
    if (/\s/.test(text[i - 1]) || !text.startsWith(mark, i) || escaped(text, i)) continue;
    if (mark.length === 1 && (text[i + 1] === mark || text[i - 1] === mark)) {
      // a double mark inside a single one
      if (text[i + 1] === mark) i++;
      continue;
    }
    if (mark[0] === "_" && /[\p{L}\p{N}]/u.test(text[i + mark.length] || "")) continue;
    return i;
  }
  return -1;
}
