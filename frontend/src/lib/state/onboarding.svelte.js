// The onboarding of the "Getting started" page (GET/POST
// /api/system/onboarding): the first instance is made first, then a few
// optional steps, each with its explanation from the server, to do or to skip
// while its images are downloaded. A plugin answered "yes" is set up by a job
// in the background (queued after the instance's setup): the server lists the
// jobs with each answer (toolJobs), and they are asked again while one waits
// or runs. Runes state like system-settings.svelte.js; toast/loading
// feedback goes back through the caller's `notify` callbacks.
import { reportError, readJSON } from "../util/http-error.js";
import { createLoad } from "./load-state.svelte.js";
import { getJSON, sendJSON } from "./api.js";

const ASK_EVERY = 2000; // ms
const JOB_ACTIVE = ["waiting", "downloading"];

// onAnswered is called after each stored answer (a tool may run now).
export function createOnboardingState({ notify, onAnswered = () => {} }) {
  // {show, offer, welcome, firstInstance, steps: [...]}, null until read
  let onboarding = $state(null);
  // the step whose action runs (a tool may pull its image: that takes a while)
  let busyStep = $state("");
  // the plugins' jobs by step: {state: waiting|downloading|failed, error}
  let toolJobs = $state({});
  // the page stays, though an instance exists, while the onboarding that
  // made it is going on
  let active = $state(false);
  let pollTimer = null;
  // an answer, the end of the onboarding or a reset makes a read that is on
  // its way stale: it is dropped and nothing is asked again for it
  let pollRun = 0;

  const jobsActive = () => Object.values(toolJobs).some((j) => JOB_ACTIVE.includes(j.state));

  function take(data) {
    onboarding = data.onboarding;
    toolJobs = data.toolJobs || {};
    pollRun += 1;
    clearTimeout(pollTimer);
    pollTimer = jobsActive() ? setTimeout(poll, ASK_EVERY) : null;
  }

  // poll reads the state again while a job runs, without the page's
  // loading marks; a plugin that is up or failed changes the sidebar.
  async function poll() {
    const mine = pollRun;
    try {
      const was = jobsActive();
      const data = await getJSON("/api/system/onboarding");
      if (mine !== pollRun) return;
      take(data);
      if (was && !jobsActive()) onAnswered();
    } catch {
      // the connection watch of the page says so; ask again
      if (mine !== pollRun) return;
      pollTimer = setTimeout(poll, ASK_EVERY);
    }
  }

  function stopPolling() {
    pollRun += 1;
    clearTimeout(pollTimer);
    pollTimer = null;
  }

  const readLoad = createLoad();
  function fetchOnboarding() {
    return readLoad.load(() => getJSON("/api/system/onboarding"), take);
  }

  // answer sends one step's choice ("do" or "skip", with what more it
  // takes). It returns true when it worked.
  async function answer(step, choice, failure, more = {}) {
    const mine = ++pollRun;
    // a page read on its way would land after this answer with the state before it
    readLoad.reset();
    busyStep = step;
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    try {
      const res = await sendJSON(`/api/system/onboarding/${step}`, "POST", { choice, ...more });
      const data = await readJSON(res);
      if (!res.ok) {
        reportError(res, data, notify.setError, failure);
        return false;
      }
      take(data);
      if (data.message) notify.setSuccess(data.message);
      onAnswered();
      return true;
    } catch (e) {
      notify.setError(`${failure}: ${e.message}`);
      return false;
    } finally {
      // it failed: the poll it made stale has to go on
      if (mine === pollRun && jobsActive()) {
        clearTimeout(pollTimer);
        pollTimer = setTimeout(poll, ASK_EVERY);
      }
      busyStep = "";
      notify.setLoading(false);
    }
  }

  return {
    get onboarding() {
      return onboarding;
    },
    get reading() {
      return readLoad.loading;
    },
    get readError() {
      return readLoad.error;
    },
    get busyStep() {
      return busyStep;
    },
    // visible: there is no instance yet, so the page is there
    get visible() {
      return !!onboarding && (onboarding.show || active);
    },
    get toolJobs() {
      return toolJobs;
    },
    // active: the first instance was made here and the steps go on
    get active() {
      return active;
    },
    begin() {
      active = true;
    },
    // finish ends the onboarding: the page goes
    finish() {
      active = false;
      // a plugin still being set up in the background is followed until it
      // is up or failed, so the sidebar shows it
      if (!jobsActive()) stopPolling();
    },
    // reset: the session ended; nothing of it is asked or kept
    reset() {
      active = false;
      stopPolling();
      readLoad.reset();
      onboarding = null;
      toolJobs = {};
      busyStep = "";
    },
    fetchOnboarding,
    // a plugin's "do" is set up by a job in the background
    doStep: (step, { background = false } = {}) => answer(step, "do", "That did not work", background ? { background: true } : {}),
    skipStep: (step) => answer(step, "skip", "Could not note the answer"),
    // the telemetry step's "do": what is agreed to
    share: (telemetry, email) => answer("telemetry", "do", "That did not work", { telemetry, email: email.trim() })
  };
}
