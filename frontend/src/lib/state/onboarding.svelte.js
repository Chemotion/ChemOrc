// The onboarding of the "Getting started" page (GET/POST
// /api/system/onboarding): before the first instance exists, a few optional
// steps, each with its explanation from the server, to do or to skip. Runes
// state like system-settings.svelte.js; toast/loading feedback goes back through the
// caller's `notify` callbacks.
import { reportError } from "../util/http-error.js";
import { createLoad, getJSON } from "./load-state.svelte.js";

// onAnswered is called after each stored answer (a tool may run now).
export function createOnboardingState({ backendUrl, notify, onAnswered = () => {} }) {
  // {show, offer, welcome, firstInstance, steps: [...]}, null until read
  let onboarding = $state(null);
  // the step whose action runs (a tool may pull its image: that takes a while)
  let busyStep = $state("");

  function take(data) {
    onboarding = data.onboarding;
  }

  const readLoad = createLoad();
  function fetchOnboarding() {
    return readLoad.load(() => getJSON(`${backendUrl}/api/system/onboarding`), take);
  }

  // answer sends one step's choice ("do" or "skip", with what more it
  // takes). It returns true when it worked.
  async function answer(step, choice, failure, more = {}) {
    busyStep = step;
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    try {
      const res = await fetch(`${backendUrl}/api/system/onboarding/${step}`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ choice, ...more })
      });
      const data = await res.json();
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
      return !!onboarding && onboarding.show;
    },
    fetchOnboarding,
    doStep: (step) => answer(step, "do", "That did not work"),
    skipStep: (step) => answer(step, "skip", "Could not note the answer"),
    // the telemetry step's "do": what is agreed to
    share: (telemetry, email) => answer("telemetry", "do", "That did not work", { telemetry, email: email.trim() })
  };
}
