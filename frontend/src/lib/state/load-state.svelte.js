// The state of one fetch for DataState: is a request running, did the last one
// fail, and with what. A newer run (or a reset, e.g. when another instance is
// selected) makes any answer still on its way stale: it is dropped, so data of
// a former selection never shows up as the current one's.
import { errorText, readJSON } from "../util/http-error.js";

// getJSON: the parsed body of a GET, or an Error carrying the server's error.
export async function getJSON(url) {
  const res = await fetch(url);
  if (res.ok) return readJSON(res);
  let data = null;
  try {
    data = await readJSON(res);
  } catch (e) {
    data = null;
  }
  throw new Error(errorText(data, `The request failed (HTTP ${res.status}).`));
}

export function createLoad() {
  let loading = $state(false);
  let error = $state("");
  let run = 0;

  return {
    get loading() {
      return loading;
    },
    get error() {
      return error;
    },
    // load(fetcher, apply): apply(data) runs only if this run is still the
    // newest. Resolves true when the data was applied.
    async load(fetcher, apply) {
      const mine = ++run;
      loading = true;
      error = "";
      try {
        const data = await fetcher();
        if (mine !== run) return false;
        apply(data);
        return true;
      } catch (e) {
        if (mine !== run) return false;
        error = (e && e.message) || String(e);
        return false;
      } finally {
        if (mine === run) loading = false;
      }
    },
    // reset: forget a running request and any failure.
    reset() {
      run++;
      loading = false;
      error = "";
    }
  };
}

// createAreaFetcher: for the plain controllers, whose data lives in
// instance-areas.svelte.js.
// fetchArea(area, fetcher, apply) reports {loading, error} of that area through
// bindings.setFetchState(area, state) (when given), keeps only the newest run
// per area, and reset() drops every answer still on its way. Resolves true
// when the data was applied.
export function createAreaFetcher(bindings) {
  const runs = {};
  const report = (area, state) => bindings.setFetchState?.(area, state);
  return {
    async fetchArea(area, fetcher, apply) {
      const mine = (runs[area] = (runs[area] || 0) + 1);
      report(area, { loading: true, error: "" });
      try {
        const data = await fetcher();
        if (mine !== runs[area]) return false;
        apply(data);
        report(area, { loading: false, error: "" });
        return true;
      } catch (e) {
        if (mine === runs[area]) report(area, { loading: false, error: (e && e.message) || String(e) });
        return false;
      }
    },
    reset() {
      for (const area of Object.keys(runs)) {
        runs[area]++;
        report(area, { loading: false, error: "" });
      }
    }
  };
}
