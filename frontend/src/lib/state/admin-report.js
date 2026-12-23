// What the dashboard says about the admin account given with a new instance.
// `admin` is {state, error} from GET /api/instances/{name}/setup: "pending"
// (waiting for the first start), "done", "failed", or "" when the server
// knows of none; `asked` whether this dashboard gave one. The details are
// kept in the server's memory only, so after a restart of the dashboard
// they are gone: that is said, never taken for a secured account.
// settled: nothing more is to come for it.

const lost = (name) =>
  `The admin account of ${name} was not set up: the dashboard was restarted since the instance was created, and the details given are kept in its memory only. Secure it on the Users page.`;

// still pending when the following ends (watchAdmin): said as an error, the
// message that stays, as the user may look at the page only later
const waits = (name) =>
  `The admin account of ${name} is still waiting to be set up. The Users page shows whether the default one is still in place.`;

// adminReport is what to say when the download of the images ended
// (phase "setup") or after a start from the dashboard (phase "start").
export function adminReport(name, phase, asked, admin) {
  const state = admin?.state || "";
  if (state === "done") {
    return { success: `The admin account of ${name} is set up with the e-mail address and password you gave.`, settled: true };
  }
  if (state === "failed") {
    return { error: `The admin account of ${name} was not set up: ${admin.error || "unknown error"}. Secure it on the Users page.`, settled: true };
  }
  if (state === "pending") {
    return phase === "setup" ? { note: "Its admin account is set up after the first Start.", settled: false } : { error: waits(name), settled: false };
  }
  if (asked) return { error: lost(name), settled: true };
  return { settled: true };
}

// The server sets the account up after another operation has ended and the ELN
// answers, which can take minutes: it is asked often in the first minute, then
// less often, for about ten minutes.
const OFTEN = 2000; // ms
const OFTEN_TRIES = 30;
const LATER = 10000; // ms
const TRIES = OFTEN_TRIES + 54;

// watchAdmin asks for the admin state after a start until it is no longer
// pending, at most `tries` times; it returns the last {state, error}, or
// null once `stopped` says that nobody waits for it any more. A readState
// that throws had no answer: it is asked again.
export async function watchAdmin(readState, { tries = TRIES, stopped = () => false, wait = (ms) => new Promise((r) => setTimeout(r, ms)) } = {}) {
  let admin = { state: "", error: "" };
  for (let i = 0; i < tries; i++) {
    try {
      const data = await readState();
      admin = { state: data?.admin || "", error: data?.adminError || "" };
    } catch {
      admin = { state: "pending", error: "" }; // no answer: ask again
    }
    if (stopped()) return null;
    if (admin.state !== "pending") return admin;
    await wait(i < OFTEN_TRIES ? OFTEN : LATER);
    if (stopped()) return null;
  }
  return admin;
}
