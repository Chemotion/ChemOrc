// What the guided OpenID Connect and Shibboleth set-ups have in common: how a
// step's state is shown, which steps are open, the line for screen readers,
// and per instance the form, the checks and the restart.
import { ask } from "./ask.svelte.js";
import { errorText, readJSON } from "../util/http-error.js";
import { restartInstance } from "../util/restart-instance.js";

// how a state is shown: a word and a sign, so colour is never the only hint
export const STATE_WORDS = { done: "Done", todo: "To do", waiting: "Waiting", problem: "Problem" };
export const STATE_SIGNS = { done: "✓", todo: "○", waiting: "◔", problem: "!" };

// firstUnfinished: the key of the first step that is not done, or "".
export function firstUnfinished(steps) {
  return (steps || []).find((s) => s.state !== "done")?.key ?? "";
}

// mailtoLink opens the user's e-mail program with the text of the registration.
export function mailtoLink(subject, body) {
  return `mailto:?subject=${encodeURIComponent(subject)}&body=${encodeURIComponent(body)}`;
}

// reply: the parsed answer, or an Error with the server's words
export async function reply(res) {
  // a refusal whose body is no JSON has the status for its words; an
  // answer that worked but cannot be read is an error of its own
  if (res.ok) return readJSON(res);
  let data = null;
  try {
    data = await readJSON(res);
  } catch {
    data = null;
  }
  throw new Error(errorText(data, `The request failed (HTTP ${res.status}).`));
}

// notify: the dashboard's messages; refresh reads the checklist again;
// requestChecks(name) sends the request that runs an instance's checks; more is
// what the guide keeps of an instance besides the rest, as it starts.
export function createGuideBasics({ notify, refresh, requestChecks, more = {} }) {
  let announcement = $state("");
  // the steps the user opened or closed by hand: "<scope>/<key>" -> bool
  let opened = $state({});
  let perInstance = $state({});

  const idle = () => ({ busy: "", problem: "", checks: null, draft: null, baseline: null, ...more });
  const instance = (name) => perInstance[name] ?? idle();

  function announce(text) {
    announcement = text;
  }

  function patch(name, values) {
    perInstance = { ...perInstance, [name]: { ...instance(name), ...values } };
  }

  // syncDrafts: a form the user has not changed follows the server. formOf
  // gives the form of an instance; follow(mine, inst) brings the rest along.
  function syncDrafts(instances, formOf, follow) {
    const next = { ...perInstance };
    for (const inst of instances) {
      const mine = { ...(next[inst.name] ?? idle()) };
      const clean = !mine.draft || JSON.stringify(mine.draft) === JSON.stringify(mine.baseline);
      if (clean) {
        mine.draft = formOf(inst);
        mine.baseline = { ...mine.draft };
      }
      follow?.(mine, inst);
      next[inst.name] = mine;
    }
    perInstance = next;
  }

  function edit(name, key, value) {
    patch(name, { draft: { ...instance(name).draft, [key]: value } });
  }

  // undo puts back what the form started from
  function undo(name) {
    patch(name, { draft: { ...instance(name).baseline } });
  }

  async function copy(text, what) {
    try {
      await navigator.clipboard.writeText(text);
      announce(`Copied ${what}.`);
    } catch {
      announce(`Could not copy ${what}. Select the text and copy it yourself.`);
    }
  }

  // restart asks, then restarts the instance: the ELN reads its sign-in
  // settings only when it starts.
  async function restart(name) {
    const question = `Restart ${name} now? The ELN reads the sign-in only when it starts. It is unavailable for a few minutes, and users who are working in it are interrupted.`;
    if (!(await ask(question, { action: "Restart", role: "stop", title: "Restart the Instance" }))) return;
    patch(name, { busy: "restart", problem: "" });
    notify.setLoading(true);
    try {
      const failure = await restartInstance(name);
      if (failure) {
        patch(name, { busy: "", problem: failure });
        return;
      }
      announce(`${name} restarted.`);
      await refresh();
      patch(name, { busy: "" });
    } catch (e) {
      patch(name, { busy: "", problem: e.message });
    } finally {
      notify.setLoading(false);
    }
  }

  async function runChecks(name) {
    patch(name, { busy: "check", problem: "", checks: null });
    try {
      const answer = await reply(await requestChecks(name));
      const checks = Array.isArray(answer.checks) ? answer.checks : [];
      patch(name, { busy: "", checks });
      const failed = checks.filter((c) => !c.ok).length;
      announce(failed ? `${failed} of ${checks.length} checks failed.` : `All ${checks.length} checks passed.`);
      await refresh();
    } catch (e) {
      patch(name, { busy: "", problem: e.message });
    }
  }

  // openedByHand: whether the user opened (true) or closed (false) a step;
  // undefined when they did neither
  const openedByHand = (scope, key) => opened[`${scope}/${key}`];

  function setOpen(scope, key, value) {
    opened = { ...opened, [`${scope}/${key}`]: value };
  }

  // forget drops all of it, what was typed included, when the session ends
  function forget() {
    announcement = "";
    opened = {};
    perInstance = {};
  }

  return {
    get announcement() {
      return announcement;
    },
    instance,
    announce,
    patch,
    syncDrafts,
    edit,
    undo,
    copy,
    restart,
    runChecks,
    openedByHand,
    setOpen,
    forget
  };
}
