// The guided OpenID Connect sign-in. Its state comes from GET
// /api/system/sign-in/oidc, a checklist the server works out from facts, so
// it is right when the page is opened again days later. Every title and text
// of a step is the server's; this module and OidcGuide.svelte add only the
// controls. The client secret is typed into the form and sent in the body of
// one request: the server never sends it back, and the form forgets it once
// it is saved.
import { ask } from "./ask.svelte.js";
import { createLoad } from "./load-state.svelte.js";
import { createGuideBasics, firstUnfinished, reply } from "./sign-in-guide.svelte.js";
import { apiFetch, getJSON, instancePath, sendJSON } from "./api.js";

// describeChange lists, in words, what saving `draft` changes of the sign-in
// `current`; empty when nothing. The secret is only ever said to be changed.
export function describeChange(current, draft, redirectUri = "") {
  const changes = [];
  const button = (label) => `"Login with ${label}"`;
  const label = draft.label.trim() || current.label;
  if (!current.enable) changes.push(`Show the button ${button(label)} on the start page.`);
  else if (current.label !== label) changes.push(`Change the button from ${button(current.label)} to ${button(label)}.`);
  if (current.issuer !== draft.issuer.trim()) changes.push(`Use the provider at ${draft.issuer.trim() || "…"}.`);
  if (current.clientId !== draft.clientId.trim()) changes.push(`Use the client ID ${draft.clientId.trim() || "…"}.`);
  // the address the ELN names no longer fits the instance's own
  if (redirectUri && current.redirectUri && current.redirectUri !== redirectUri) changes.push(`Send users back to ${redirectUri}, the instance's address now.`);
  if (draft.secret !== "") changes.push(current.hasSecret ? "Replace the saved client secret." : "Save the client secret.");
  return changes;
}

// canSave: what a save needs, in the form; the server checks all of it again
export function canSave(current, draft) {
  return draft.issuer.trim() !== "" && draft.clientId.trim() !== "" && (draft.secret !== "" || current.hasSecret);
}

const formOf = (signIn, defaultLabel) => ({ label: signIn.label || defaultLabel, issuer: signIn.issuer, clientId: signIn.clientId, secret: "" });

// notify: the dashboard's messages (setLoading, setError, setSuccess)
export function createOidcGuide({ notify }) {
  let open = $state(false);
  let guide = $state(null);
  const load = createLoad();
  const basics = createGuideBasics({
    notify,
    refresh,
    requestChecks: (name) => apiFetch(instancePath(name, "sign-in", "oidc", "test"), { method: "POST" })
  });
  const { announce, patch, restart } = basics;

  function refresh() {
    return load.load(
      () => getJSON("/api/system/sign-in/oidc"),
      (data) => {
        guide = data;
        basics.syncDrafts(guide.instances, (inst) => formOf(inst.signIn, guide.defaultLabel));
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

  async function save(name) {
    const mine = basics.instance(name);
    patch(name, { busy: "sign-in", problem: "" });
    try {
      const answer = await reply(
        await sendJSON(instancePath(name, "sign-in", "oidc"), "POST", { label: mine.draft.label.trim(), issuer: mine.draft.issuer.trim(), clientId: mine.draft.clientId.trim(), secret: mine.draft.secret })
      );
      // saved: the secret is not kept in the form, and the form is the server's now
      patch(name, { draft: { ...mine.draft, secret: "" } });
      patch(name, { baseline: { ...basics.instance(name).draft } });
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
      const answer = await reply(await apiFetch(instancePath(name, "sign-in", "oidc", "disable"), { method: "POST" }));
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

  // is a step open: by the user's choice, else the first unfinished one
  function isOpen(name, steps, key) {
    return basics.openedByHand(name, key) ?? firstUnfinished(steps) === key;
  }

  // forget drops everything the guide holds, secrets typed included, when the
  // session ends.
  function forget() {
    open = false;
    guide = null;
    load.reset();
    basics.forget();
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
      return basics.announcement;
    },
    instance: basics.instance,
    show,
    hide,
    refresh,
    copy: basics.copy,
    edit: basics.edit,
    reset: basics.undo,
    forget,
    save,
    disable,
    restart,
    runChecks: basics.runChecks,
    isOpen,
    setOpen: basics.setOpen,
    announce
  };
}
