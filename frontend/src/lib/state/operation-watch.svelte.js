// Whether an operation holds the page: one that this page requested itself, or
// one of another tab or session. The server runs one changing operation at a
// time, so the page is blocked while either runs (BlockingOverlays.svelte, or
// the command log for an operation that streams its output).
//
// The background jobs (an instance's setup, its admin account, an onboarding
// step) don't block: the page stays in use and shows them itself; each is
// handed over once (onBackgroundJob).
import { readJSON } from "../util/http-error.js";
import { apiFetch } from "./api.js";

const ASK_EVERY = 3000; // ms
const BACKGROUND_JOB = /^(setup|onboarding|admin) /;

export function createOperationWatch({ onRemoteFinished, onBackgroundJob }) {
  let inFlight = 0; // the changing requests of this page that have not ended
  let own = $state(false);
  let remote = $state(""); // the operation of another tab or session, in words
  // derived: an own operation followed by another's is one wait for the page
  const running = $derived(own || !!remote);
  let watching = false; // the recurring question is already going on
  let followedJob = "";
  let timer;
  let stopped = false;
  let watchRun = 0; // a new watch, or the end of the session, makes a question on its way stale

  // begin counts a changing request of this page; it returns what ends it.
  function begin() {
    inFlight += 1;
    own = true;
    return () => {
      inFlight = Math.max(0, inFlight - 1);
      own = inFlight > 0;
    };
  }

  function forget() {
    remote = "";
    followedJob = "";
    watching = false;
  }

  // watch discovers an operation started by another tab or an earlier session
  // (e.g. after a page reload mid-upgrade) and blocks the page until it
  // completes. It is the authoritative watcher: /api/operations/current is
  // exempt from the single-operation gate, so it always answers accurately
  // (a busy 409 only says "busy right now"). It goes on while a background job
  // runs, as another operation may follow it.
  async function watch() {
    if (stopped) return;
    const mine = ++watchRun;
    clearTimeout(timer);
    watching = true;
    try {
      const res = await apiFetch("/api/operations/current");
      if (mine !== watchRun) return;
      if (!res.ok) {
        forget();
        return;
      }
      const data = await readJSON(res);
      if (stopped || mine !== watchRun) return; // left while waiting: schedule nothing
      const job = data.active && BACKGROUND_JOB.test(data.operation || "") ? data.operation : "";
      // a request of this page's own is not another's operation, unless one
      // was already being waited for
      if (data.active && !job && (inFlight === 0 || remote)) {
        followedJob = "";
        remote = data.title || data.operation || "operation";
        timer = setTimeout(watch, ASK_EVERY);
        return;
      }
      const finished = !!remote;
      remote = "";
      if (!job) forget();
      // the remote operation just finished: unblock and refresh everything
      if (finished) await onRemoteFinished();
      if (stopped || mine !== watchRun) return;
      if (job) {
        follow(job);
        timer = setTimeout(watch, ASK_EVERY);
      }
    } catch (e) {
      if (mine === watchRun) forget();
    }
  }

  // follow hands a background job ("setup <instance>", "admin <instance>" or
  // "onboarding <step>") to the part of the page that shows it, once.
  function follow(job) {
    if (job === followedJob) return;
    followedJob = job;
    const [kind, name] = job.split(" ");
    onBackgroundJob(kind, name);
  }

  return {
    get own() {
      return own;
    },
    get remote() {
      return remote;
    },
    get running() {
      return running;
    },
    begin,
    watch,
    // wake: a request was refused as busy; watch what holds the gate, unless
    // that goes on already
    wake() {
      if (!watching) watch();
    },
    // reset: the session ended
    reset() {
      watchRun += 1;
      clearTimeout(timer);
      forget();
    },
    // stop: the page is left
    stop() {
      stopped = true;
      clearTimeout(timer);
    }
  };
}
