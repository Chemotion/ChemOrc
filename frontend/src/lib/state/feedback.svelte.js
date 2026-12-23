// What the page tells the user about its actions: whether one is running (the
// buttons are disabled meanwhile), and the green and the red message above the
// page. `notify` is what every state module gets to report through.
import { nextLoadingCount } from "../util/loading.js";

const SUCCESS_SHOWN = 5000; // ms

export function createFeedback() {
  // loading tracks in-flight work: every setLoading(true) adds one, every
  // setLoading(false) takes one off, so buttons stay disabled until the last
  // request ends (see lib/util/loading.js).
  let loadingCount = $state(0);
  const loading = $derived(loadingCount > 0);
  let success = $state("");
  let error = $state("");

  // An error stays until it is dismissed or the next action replaces it; only
  // a success message times out. A new one starts the time again.
  let timer = null;
  function setSuccess(message) {
    clearTimeout(timer);
    success = message;
    timer = message ? setTimeout(() => setSuccess(""), SUCCESS_SHOWN) : null;
  }

  return {
    get loading() {
      return loading;
    },
    get success() {
      return success;
    },
    set success(message) {
      setSuccess(message);
    },
    get error() {
      return error;
    },
    set error(message) {
      error = message;
    },
    // clear: a new action starts, or the user goes to another page
    clear() {
      error = "";
      setSuccess("");
    },
    // stop: the page is left
    stop() {
      clearTimeout(timer);
    },
    notify: {
      setLoading: (on) => (loadingCount = nextLoadingCount(loadingCount, on)),
      setError: (message) => (error = message),
      setSuccess
    }
  };
}
