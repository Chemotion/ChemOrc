// Updating chemOrc itself from the dashboard (`system maintain update`): is a
// newer release out, and the button that downloads it, swaps it in and has
// the dashboard restart on it. The page then waits until the new program
// answers and reloads, so it runs the new page too.
import { ask } from "./ask.svelte.js";
import { errorText, readJSON } from "../util/http-error.js";

const PATH = "/api/system/chemorc-update";

// a release tag may carry a "v" the running version does not
const bare = (version) => String(version || "").replace(/^v/, "");

export function createChemOrcUpdateState({
  backendUrl,
  reload = () => window.location.reload(),
  pollMs = 1000,
  giveUpMs = 120000
}) {
  let info = $state(null); // {current, latest, available, airgapped, checkFailed}
  let updating = $state(""); // the version being installed while the dashboard restarts
  let error = $state("");
  let message = $state("");
  let stopped = false; // the session ended: the wait for the new program stops

  async function load() {
    try {
      const res = await fetch(`${backendUrl}${PATH}`);
      if (res.ok) info = await readJSON(res);
    } catch (e) {
      // the host details have their own message when the server is gone
    }
  }

  // the new program answers with its own version
  async function waitForNewProgram(target) {
    const until = Date.now() + giveUpMs;
    while (Date.now() < until) {
      await new Promise((resolve) => setTimeout(resolve, pollMs));
      if (stopped) return;
      try {
        const res = await fetch(`${backendUrl}${PATH}`);
        if (res.ok) {
          const data = await readJSON(res);
          if (bare(data.current) === bare(target)) {
            reload();
            return;
          }
        }
      } catch (e) {
        // the old program has stopped and the new one is not listening yet
      }
    }
    updating = "";
    error = `chemOrc ${target} is installed, but the dashboard did not come back. Start it again with the same command.`;
  }

  async function update() {
    if (!info?.available) return;
    const { current, latest } = info;
    const question =
      `Update chemOrc from version ${current} to version ${latest}? ` +
      "The program is replaced, the old one is kept as chemOrc.old (it cannot be run), " +
      "and this dashboard restarts on the new one. Running instances are not touched.";
    if (!(await ask(question, { action: `Update to ${latest}`, title: "Update chemOrc" }))) return;
    stopped = false;
    error = "";
    message = "";
    let res;
    let data = null;
    try {
      res = await fetch(`${backendUrl}${PATH}`, { method: "POST" });
      data = await readJSON(res);
    } catch (e) {
      error = `chemOrc could not be updated: ${e.message}`;
      return;
    }
    if (!res.ok) {
      error = errorText(data, `chemOrc could not be updated (HTTP ${res.status}).`);
      return;
    }
    if (!data.restarting) {
      message = data.message || ""; // a dry run: described, nothing changed
      return;
    }
    updating = data.version || latest;
    await waitForNewProgram(updating);
  }

  return {
    get info() {
      return info;
    },
    get updating() {
      return updating;
    },
    get error() {
      return error;
    },
    get message() {
      return message;
    },
    load,
    update,
    // reset: the session ended; the wait for a new program stops and what
    // was read is dropped
    reset() {
      stopped = true;
      info = null;
      updating = "";
      error = "";
      message = "";
    }
  };
}
