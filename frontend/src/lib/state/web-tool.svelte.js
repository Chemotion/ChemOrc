// One plugin that is a web tool (Dozzle, the Network Dashboard): its status,
// port and settings, from /api/system/<name>/status, and its start, stop and
// configure. The dashboard's server serves the tool's pages under `path`, so
// the same link works locally and through `gui connect`.
import { reportError, readJSON } from "../util/http-error.js";
import { createLoad } from "./load-state.svelte.js";
import { apiFetch, getJSON, serverUrl } from "./api.js";

// name: the API's; title: in messages. settings: the tool's own settings
// with their values until the server says otherwise; each is sent with
// configure and read back from the status when that has it.
export function createWebTool({ notify, name, title, settings: initial = {} }) {
  let status = $state("Unknown");
  // the configured port, else the server's default: no copy of it here
  let port = $state("");
  let path = $state("");
  let info = $state({}); // the whole status, for what only one tool has
  const settings = $state({ ...initial });
  // what was typed and not saved yet isn't overwritten by a status
  let loaded = false;

  // the status fetch's own state, for the card's badge and failure line
  const statusLoad = createLoad();

  function fetchStatus(reload = false) {
    return statusLoad.load(
      () => getJSON(`/api/system/${name}/status`),
      (data) => {
        status = data.status || "Unknown";
        path = data.path || "";
        info = data;
        if (loaded && !reload) return;
        port = data.port || data.defaultPort || "";
        for (const key of Object.keys(settings)) {
          if (data[key] !== undefined) settings[key] = data[key];
        }
        loaded = true;
      }
    );
  }

  async function post(action, done, failed, body) {
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    try {
      const options = { method: "POST" };
      if (body) {
        options.headers = { "Content-Type": "application/json" };
        options.body = JSON.stringify(body);
      }
      const res = await apiFetch(`/api/system/${name}/${action}`, options);
      if (res.ok) {
        notify.setSuccess(done);
        await fetchStatus(Boolean(body));
      } else {
        reportError(res, await readJSON(res), notify.setError, failed);
      }
    } catch (e) {
      notify.setError(e.message);
    } finally {
      notify.setLoading(false);
    }
  }

  // reset: the session ended; the next login reads the tool again
  function reset() {
    statusLoad.reset();
    status = "Unknown";
    port = "";
    path = "";
    info = {};
    Object.assign(settings, initial);
    loaded = false;
  }

  return {
    title,
    reset,
    settings,
    get status() {
      return status;
    },
    get statusLoading() {
      return statusLoad.loading;
    },
    get statusError() {
      return statusLoad.error;
    },
    get running() {
      return status === "Running";
    },
    get configured() {
      return status !== "Not Configured" && status !== "Unknown";
    },
    // where its pages are, "" until the server has said so
    get url() {
      return path ? serverUrl(path) : "";
    },
    get info() {
      return info;
    },
    get port() {
      return port;
    },
    set port(v) {
      port = v;
    },
    fetchStatus,
    start: () => post("start", `${title} started successfully`, `Failed to start ${title}`),
    stop: () => post("stop", `${title} stopped successfully`, `Failed to stop ${title}`),
    // port 0: the one it has, else the first free one
    save: () =>
      post("configure", `${title} configuration saved successfully`, `Failed to configure ${title}`, {
        port: parseInt(port) || 0,
        ...settings
      })
  };
}
