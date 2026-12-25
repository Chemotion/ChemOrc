// The setup of a created instance: its images are downloaded after the
// request that created it has answered, and the instance is turned on when
// they are there if that was asked (GET /api/instances/{name}/setup). This
// follows one instance: its state is asked while it is waiting, downloading or
// starting, and what the running operation does is followed meanwhile
// (operation-progress.svelte.js). A failed setup stays until Retry runs it
// again (POST /api/instances/{name}/setup).
import { createOperationProgress } from "./operation-progress.svelte.js";
import { errorText, isQuiet409, readJSON } from "../util/http-error.js";
import { apiFetch, instancePath, sendJSON } from "./api.js";

const ASK_EVERY = 2000; // ms
const ACTIVE = ["waiting", "downloading", "starting"];

export function createInstanceSetup({ onFinished = () => {}, onAdminPending = () => {} }) {
  const progress = createOperationProgress();
  let name = $state("");
  let now = $state({ state: "none", error: "", start: true });
  // the admin account given at creation: {state, error} (see admin-report.js)
  let admin = $state({ state: "", error: "" });
  let retryError = $state("");
  let timer = null;
  let run = 0; // a late answer for another instance or an earlier watch is dropped

  const active = () => ACTIVE.includes(now.state);

  async function ask(mine) {
    let data = null;
    let gone = false;
    try {
      const res = await apiFetch(instancePath(name, "setup"));
      data = res.ok ? await readJSON(res) : null;
      gone = res.status === 400 || res.status === 404;
    } catch {
      // the connection watch of the page says so; what is known stays
    }
    if (mine !== run) return;
    // the instance was removed meanwhile: nothing is left to follow
    if (gone) return reset();
    if (data) {
      const wasActive = active();
      now = { state: data.state || "none", error: data.error || "", start: data.start !== false };
      admin = { state: data.admin || "", error: data.adminError || "" };
      if (admin.state === "pending") onAdminPending(name);
      // the progress goes on from poll to poll: starting it again would
      // blank what it shows and the cancel that was asked for
      if (!active()) progress.stop();
      else if (!wasActive) progress.start();
      if (wasActive && !active()) await onFinished(name, now.state, admin);
    }
    if (mine !== run) return;
    clearTimeout(timer);
    timer = active() ? setTimeout(() => ask(mine), ASK_EVERY) : null;
  }

  function stop() {
    run += 1;
    clearTimeout(timer);
    timer = null;
    progress.stop();
  }

  // reset: the session ended, or the instance is gone; nothing of it is
  // followed or kept
  function reset() {
    stop();
    name = "";
    now = { state: "none", error: "", start: true };
    admin = { state: "", error: "" };
    retryError = "";
  }

  return {
    get name() {
      return name;
    },
    get state() {
      return now.state;
    },
    get error() {
      return now.error;
    },
    get start() {
      return now.start;
    },
    get admin() {
      return admin;
    },
    get active() {
      return active();
    },
    get retryError() {
      return retryError;
    },
    get progress() {
      return progress.now;
    },
    // watch follows instance `instanceName` (the one being set up goes on
    // being followed when another is selected meanwhile).
    watch(instanceName) {
      if (!instanceName || (active() && name !== instanceName)) return;
      stop();
      name = instanceName;
      now = { state: "none", error: "", start: true };
      admin = { state: "", error: "" };
      retryError = "";
      return ask(run);
    },
    stop,
    reset,
    async retry() {
      retryError = "";
      try {
        const res = await sendJSON(instancePath(name, "setup"), "POST", { start: now.start });
        if (!res.ok) {
          let data = null;
          try {
            data = await readJSON(res);
          } catch {
            data = null;
          }
          if (!isQuiet409(res, data)) retryError = errorText(data, "The download could not be started again.");
          return;
        }
        stop();
        now = { state: "waiting", error: "", start: now.start };
        progress.start();
        const mine = run;
        timer = setTimeout(() => ask(mine), ASK_EVERY);
      } catch (e) {
        retryError = "The download could not be started again: " + e.message;
      }
    }
  };
}
