// A link to the dashboard's Logs page on one service of one instance:
// `#logs/<instance>/<service>`, each part URL-encoded. The page reads it when
// it opens and when it changes, so the link works from a notice, a new tab or
// a bookmark.
const PREFIX = "#logs";

export function logsHash(instance, service) {
  if (!instance) return PREFIX;
  const base = `${PREFIX}/${encodeURIComponent(instance)}`;
  return service ? `${base}/${encodeURIComponent(service)}` : base;
}

// What a hash names: { instance, service } ("" for the selected instance, "all"
// for every service), or null for any other hash.
export function logsTarget(hash) {
  if (hash === PREFIX) return { instance: "", service: "all" };
  if (!hash.startsWith(`${PREFIX}/`)) return null;
  const [instance, service = ""] = hash.slice(PREFIX.length + 1).split("/");
  try {
    return { instance: decodeURIComponent(instance), service: decodeURIComponent(service) || "all" };
  } catch {
    return null;
  }
}
