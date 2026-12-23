// The guided OpenID Connect sign-in. Its state comes from GET
// /api/system/sign-in/oidc, a checklist the server works out from facts, so
// it is right when the page is opened again days later. Every title and text
// of a step is the server's; this module and OidcGuide.svelte add only the
// controls. The client secret is typed into the form and sent in the body of
// one request: the server never sends it back, and the form forgets it once
// it is saved.
import { ask } from "./ask.svelte.js";
import { errorText, readJSON } from "../util/http-error.js";
import { createLoad, getJSON } from "./load-state.svelte.js";
import { restartInstance } from "../util/restart-instance.js";

// describeChange lists, in words, what saving `draft` changes of the sign-in
// `current`; empty when nothing. The secret is only ever said to be changed.
export function describeChange(current, draft) {
  const changes = [];
  const button = (label) => `"Login with ${label}"`;
  const label = draft.label.trim() || current.label;
  if (!current.enable) changes.push(`Show the button ${button(label)} on the start page.`);
  else if (current.label !== label) changes.push(`Change the button from ${button(current.label)} to ${button(label)}.`);
  if (current.issuer !== draft.issuer.trim()) changes.push(`Use the provider at ${draft.issuer.trim() || "…"}.`);
  if (current.clientId !== draft.clientId.trim()) changes.push(`Use the client ID ${draft.clientId.trim() || "…"}.`);
  if (draft.secret !== "") changes.push(current.hasSecret ? "Replace the saved client secret." : "Save the client secret.");
  return changes;
}

// canSave: what a save needs, in the form; the server checks all of it again
export function canSave(current, draft) {
  return draft.issuer.trim() !== "" && draft.clientId.trim() !== "" && (draft.secret !== "" || current.hasSecret);
}

// asJSON: the headers and body of a request with a JSON body
const asJSON = (body) => ({ headers: { "Content-Type": "application/json" }, body: JSON.stringify(body ?? {}) });

// reply: the parsed answer, or an Error with the server's words
async function reply(res) {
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

const idle = () => ({ busy: "", problem: "", checks: null, draft: null, baseline: null });

const formOf = (signIn, defaultLabel) => ({ label: signIn.label || defaultLabel, issuer: signIn.issuer, clientId: signIn.clientId, secret: "" });

// notify: the dashboard's messages (setLoading, setError, setSuccess)
export function createOidcGuide({ backendUrl, notify }) {
  let open = $state(false);
  let guide = $state(null);
  let announcement = $state("");
  const load = createLoad();
  // the steps the user opened or closed by hand: "<instance>/<key>" -> bool
  let opened = $state({});
  let perInstance = $state({});

  const instanceState = (name) => perInstance[name] ?? idle();

  function announce(text) {
    announcement = text;
  }

  function patch(name, values) {
    perInstance = { ...perInstance, [name]: { ...(perInstance[name] ?? idle()), ...values } };
  }

  // syncDrafts: a form the user has not changed follows the server.
  function syncDrafts() {
    const next = { ...perInstance };
    for (const inst of guide.instances) {
      const mine = { ...(next[inst.name] ?? idle()) };
      const clean = !mine.draft || JSON.stringify(mine.draft) === JSON.stringify(mine.baseline);
      if (clean) {
        mine.draft = formOf(inst.signIn, guide.defaultLabel);
        mine.baseline = { ...mine.draft };
      }
      next[inst.name] = mine;
    }
    perInstance = next;
  }

  function refresh() {
    return load.load(
      () => getJSON(`${backendUrl}/api/system/sign-in/oidc`),
      (data) => {
        guide = data;
        syncDrafts();
      }
    );
  }

  function show() {
    open = true;
    return refresh();
  }

  function hide() {
    open = false;
  }

  async function copy(text, what) {
    try {
      await navigator.clipboard.writeText(text);
      announce(`Copied ${what}.`);
    } catch {
      announce(`Could not copy ${what}. Select the text and copy it yourself.`);
    }
  }

  function edit(name, key, value) {
    patch(name, { draft: { ...instanceState(name).draft, [key]: value } });
  }

  function reset(name) {
    patch(name, { draft: { ...instanceState(name).baseline } });
  }

  // restart asks, then restarts the instance: the ELN reads its sign-in
  // settings only when it starts.
  async function restart(name) {
    const question = `Restart ${name} now? The ELN reads the sign-in only when it starts. It is unavailable for a few minutes, and users who are working in it are interrupted.`;
    if (!(await ask(question, { action: "Restart", role: "stop", title: "Restart the Instance" }))) return;
    patch(name, { busy: "restart", problem: "" });
    notify.setLoading(true);
    try {
      const failure = await restartInstance(backendUrl, name);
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

  async function save(name) {
    const mine = instanceState(name);
    patch(name, { busy: "sign-in", problem: "" });
    try {
      const answer = await reply(
        await fetch(`${backendUrl}/api/instances/${encodeURIComponent(name)}/sign-in/oidc`, {
          method: "POST",
          ...asJSON({ label: mine.draft.label.trim(), issuer: mine.draft.issuer.trim(), clientId: mine.draft.clientId.trim(), secret: mine.draft.secret })
        })
      );
      // saved: the secret is not kept in the form, and the form is the server's now
      patch(name, { draft: { ...mine.draft, secret: "" } });
      patch(name, { baseline: { ...instanceState(name).draft } });
      await refresh();
      patch(name, { busy: "" });
      if (!answer?.changed) {
        announce("Nothing was different.");
        return;
      }
      announce("The sign-in is saved. The instance has to restart for it to apply.");
      await restart(name);
    } catch (e) {
      patch(name, { busy: "", problem: e.message });
    }
  }

  async function disable(name) {
    if (!(await ask(`Switch the OpenID Connect button off for ${name}? What is saved stays, so you can switch it on again.`, { action: "Switch Off", role: "apply", title: "Switch the Sign-in Off" }))) return;
    patch(name, { busy: "disable", problem: "" });
    try {
      const answer = await reply(await fetch(`${backendUrl}/api/instances/${encodeURIComponent(name)}/sign-in/oidc/disable`, { method: "POST" }));
      await refresh();
      patch(name, { busy: "" });
      if (!answer?.changed) {
        announce("The sign-in was off already.");
        return;
      }
      announce("The sign-in is switched off. The instance has to restart for it to apply.");
      await restart(name);
    } catch (e) {
      patch(name, { busy: "", problem: e.message });
    }
  }

  async function runChecks(name) {
    patch(name, { busy: "check", problem: "", checks: null });
    try {
      const answer = await reply(await fetch(`${backendUrl}/api/instances/${encodeURIComponent(name)}/sign-in/oidc/test`, { method: "POST" }));
      const checks = Array.isArray(answer.checks) ? answer.checks : [];
      patch(name, { busy: "", checks });
      const failed = checks.filter((c) => !c.ok).length;
      announce(failed ? `${failed} of ${checks.length} checks failed.` : `All ${checks.length} checks passed.`);
      await refresh();
    } catch (e) {
      patch(name, { busy: "", problem: e.message });
    }
  }

  // is a step open: by the user's choice, else the first unfinished one
  function isOpen(name, steps, key) {
    const mine = opened[`${name}/${key}`];
    if (mine !== undefined) return mine;
    return (steps || []).find((s) => s.state !== "done")?.key === key;
  }

  function setOpen(name, key, value) {
    opened = { ...opened, [`${name}/${key}`]: value };
  }

  // forget drops everything the guide holds, secrets typed included, when the
  // session ends.
  function forget() {
    open = false;
    guide = null;
    announcement = "";
    load.reset();
    opened = {};
    perInstance = {};
  }

  return {
    get open() {
      return open;
    },
    get guide() {
      return guide;
    },
    get loading() {
      return load.loading;
    },
    get loadError() {
      return load.error;
    },
    get announcement() {
      return announcement;
    },
    instance: instanceState,
    show,
    hide,
    refresh,
    copy,
    edit,
    reset,
    forget,
    save,
    disable,
    restart,
    runChecks,
    isOpen,
    setOpen,
    announce
  };
}
