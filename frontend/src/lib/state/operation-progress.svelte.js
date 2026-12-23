import { readJSON } from "../util/http-error.js";
// What the running operation is doing (GET /api/operations/current: its
// title, the step it is on, how far it got, the end of its output), asked
// once a second while the page waits for it. Reading it is exempt from the
// single-operation gate.
const ASK_EVERY = 1000; // ms
// a quick operation is over before anybody could read what it does
const FIRST_AFTER = 400; // ms

const nothing = () => ({ title: "", step: "", done: 0, total: 0, lines: [], elapsed: 0, pulling: false, notice: "", logsHint: null, cancelling: false, cancelPull: null });

// outside the single-operation gate: it ends what holds it
export const CANCEL_PULL_PATH = "/api/operations/current/cancel-pull";

export function createOperationProgress({ backendUrl }) {
  let now = $state(nothing());
  let timer = null;
  let run = 0; // a late answer for an operation that is over is dropped
  let started = 0; // by this page's clock

  async function ask(mine) {
    try {
      const res = await fetch(`${backendUrl}/api/operations/current`);
      const data = res.ok ? await readJSON(res) : null;
      if (mine !== run) return;
      if (data?.active) {
        // the server knows when it started, but its clock may differ
        if (data.seconds !== undefined) started = Math.min(started, Date.now() - data.seconds * 1000);
        now = {
          title: data.title || data.operation || "",
          step: data.step || "",
          done: data.done || 0,
          total: data.total || 0,
          lines: data.lines || [],
          elapsed: 0,
          pulling: !!data.pulling, // images are being downloaded: that can be cancelled
          notice: data.notice || "",
          // a start that waited long for the ELN: where its log is
          logsHint: data.logsHint || null,
          cancelling: !!data.pulling && now.cancelling,
          cancelPull
        };
      }
    } catch {
      // the connection watch of the page says so; what is known stays
    }
    if (mine !== run) return;
    now.elapsed = Math.floor((Date.now() - started) / 1000);
    timer = setTimeout(() => ask(mine), ASK_EVERY);
  }

  // The operation itself then ends with "cancelled", where its result goes.
  async function cancelPull() {
    if (now.cancelling) return;
    now.cancelling = true;
    try {
      const res = await fetch(`${backendUrl}${CANCEL_PULL_PATH}`, { method: "POST" });
      if (!res.ok) now.cancelling = false; // nothing to cancel any more, or it was refused
    } catch {
      now.cancelling = false;
    }
  }

  function stop() {
    run += 1;
    clearTimeout(timer);
    timer = null;
    now = nothing();
  }

  return {
    get now() {
      return now;
    },
    start() {
      stop();
      started = Date.now();
      const mine = run;
      timer = setTimeout(() => ask(mine), FIRST_AFTER);
    },
    stop
  };
}

// elapsedText is 75 as "1:15", 3675 as "1:01:15".
export function elapsedText(seconds) {
  const two = (n) => String(n).padStart(2, "0");
  const h = Math.floor(seconds / 3600);
  const m = Math.floor((seconds % 3600) / 60);
  return h ? `${h}:${two(m)}:${two(seconds % 60)}` : `${m}:${two(seconds % 60)}`;
}
