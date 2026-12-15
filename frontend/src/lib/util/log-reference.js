// The reference an error message quotes, "(reference 1a2b3c4d/5e6f7a)": the
// run (8 hex digits) and, after a slash, the operation (6 hex digits) of the
// lines in chem_orc.log. This module reads one typed or pasted, turns it into
// the query of GET /api/system/log, and splits a message around the
// references in it. Lengths are not fixed here: a reference of another
// length still works as long as it is hex.

const HEX = "[0-9a-f]{4,16}";
const WHOLE = new RegExp(`^(${HEX})(?:/(${HEX}))?$`);
const IN_MESSAGE = new RegExp(`\\(reference (${HEX}(?:/${HEX})?)\\)`, "g");

// parseReference: {run, op} (op is "" for a bare run id) from what a user
// typed or pasted: "1a2b3c4d/5e6f7a", "(reference 1a2b3c4d/5e6f7a)",
// " 1A2B3C4D / 5E6F7A ". Null when it is not a reference.
export function parseReference(text) {
  const bare = String(text ?? "")
    .toLowerCase()
    .replace(/reference/g, "")
    .replace(/[\s()[\]:.,;"'`]/g, "");
  const m = WHOLE.exec(bare);
  return m ? { run: m[1], op: m[2] || "" } : null;
}

// referenceText: the canonical text of a parsed reference.
export const referenceText = (ref) => (ref.op ? `${ref.run}/${ref.op}` : ref.run);

// logQuery: the query of GET /api/system/log. The server's `op` filter also
// takes a whole "<run>/<op>", but run and op are sent apart, which an older
// server reads as well. While a reference is set it alone picks the lines:
// the instance and since filters are not sent, so nothing they would hide can
// hide the reference's lines; `limit` still applies.
export function logQuery({ limit, since = "", instance = "", reference = null }) {
  const params = new URLSearchParams({ limit: String(limit) });
  if (reference) {
    params.set("run", reference.run);
    if (reference.op) params.set("op", reference.op);
    return params;
  }
  if (since.trim()) params.set("since", since.trim());
  if (instance) params.set("instance", instance);
  return params;
}

// splitReferences: a message as parts, {text} or {ref}, so a view can render
// each reference as a control without HTML. The parts joined back read as the
// message, each ref as "(reference <ref>)".
export function splitReferences(message) {
  const parts = [];
  let last = 0;
  for (const m of String(message ?? "").matchAll(IN_MESSAGE)) {
    if (m.index > last) parts.push({ text: message.slice(last, m.index) });
    parts.push({ ref: m[1] });
    last = m.index + m[0].length;
  }
  if (last < message.length) parts.push({ text: message.slice(last) });
  return parts;
}
