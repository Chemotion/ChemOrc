// The outgoing internet addresses (`system check addresses`): how the table
// is grouped and how a result is worded. The wording of the results comes
// from the server; only the status word is set here.

export const GROUP_TITLES = {
  eln: "The ELN's containers (eln and worker)",
  spectra: "The spectra service",
  browser: "A user's browser, from the ELN's pages",
  chemorc: "chemOrc, on this machine",
  docker: "Docker, on this machine"
};

// groupAddresses: the rows in the order they come, one group per who.
export function groupAddresses(rows) {
  const groups = [];
  for (const row of rows || []) {
    let group = groups.find((g) => g.who === row.who);
    if (!group) {
      group = { who: row.who, title: GROUP_TITLES[row.who] || row.who, rows: [] };
      groups.push(group);
    }
    group.rows.push(row);
  }
  return groups;
}

// target: the host as an address needs it, with the port if not 443.
export const target = (row) => (row.port && row.port !== 443 ? `${row.host}:${row.port}` : row.host);

export const STATUS_WORDS = {
  reachable: "Reachable",
  blocked: "Blocked or not reachable",
  certificate: "Wrong certificate",
  browser: "Try in a browser",
  "not tested": "Not tested"
};

export const statusWord = (status) => STATUS_WORDS[status] || status;

// the style of the tag; the word beside it says the same
export const statusClass = (status) =>
  status === "reachable" ? "badge-success" : status === "blocked" || status === "certificate" ? "badge-danger" : "badge-muted";
