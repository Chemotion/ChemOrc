// The settings of the ELN's .env as a form: what GET .../env-settings
// describes (titles, explanations, kinds, values), what the user changed, and
// the two requests: save the changed values, and send a test e-mail with them.
// Titles and explanations come from the server; nothing here repeats them.
import { errorText, isQuiet409, readJSON } from "../util/http-error.js";

// What each setting of the form starts as: a switch its position, a secret
// nothing (the server never sends it), anything else its text.
export function initialDraft(settings) {
  const draft = {};
  for (const group of settings?.groups || []) {
    for (const s of group.settings) {
      draft[s.name] = s.kind === "switch" ? !!s.enabled : s.kind === "secret" ? "" : s.value || "";
    }
  }
  return draft;
}

// The values that differ from what the file has, by variable name: the text
// a switch writes (`on`/`off`), a secret that was typed, "" for a secret that
// is to be removed. Unchanged settings are not sent.
export function changedValues(settings, draft, removed = {}) {
  const out = {};
  for (const group of settings?.groups || []) {
    for (const s of group.settings) {
      const now = draft[s.name];
      if (s.kind === "switch") {
        if (now !== !!s.enabled) out[s.name] = now ? s.on : s.off;
      } else if (s.kind === "secret") {
        if (removed[s.name] && s.hasValue) out[s.name] = "";
        else if (!removed[s.name] && now) out[s.name] = now;
      } else if (now !== (s.value || "")) {
        out[s.name] = now;
      }
    }
  }
  return out;
}

// A choice keeps a value the list doesn't have as an option of its own.
export function choiceOptions(setting) {
  const options = [...(setting.choices || [])];
  const value = setting.value || "";
  if (value !== "" && !options.some((o) => o.value === value)) {
    options.push({ value, label: `As it is now: ${value}` });
  }
  return options;
}

// The names of every setting of the form.
export function settingNames(settings) {
  return (settings?.groups || []).flatMap((g) => g.settings.map((s) => s.name));
}

export function createEnvSettings(backendUrl) {
  let settings = $state(null);
  let draft = $state({});
  let removed = $state({}); // secrets to remove at the next save
  let loadError = $state("");
  let loading = $state(false);
  let saving = $state(false);
  let saveError = $state("");
  let saved = $state(false);
  let testTo = $state("");
  let testing = $state(false);
  let testResult = $state(null); // {ok, text}
  let run = 0; // the newest load; an older answer is dropped

  const changes = $derived(changedValues(settings, draft, removed));

  function adopt(next) {
    settings = next;
    draft = initialDraft(next);
    removed = {};
  }

  async function load(instance) {
    const mine = ++run;
    loading = true;
    loadError = "";
    try {
      const res = await fetch(`${backendUrl}/api/instances/${instance}/env-settings`);
      const data = await readJSON(res);
      if (mine !== run) return;
      if (!res.ok) throw new Error(errorText(data, "The settings could not be read."));
      adopt(data);
    } catch (e) {
      if (mine === run) loadError = e.message;
    } finally {
      if (mine === run) loading = false;
    }
  }

  // Saves the changed values; resolves to {changed, wasRunning}, or null when
  // it failed (saveError says why; what was typed stays).
  async function save(instance) {
    if (saving || Object.keys(changes).length === 0) return null;
    saving = true;
    saveError = "";
    saved = false;
    try {
      const res = await fetch(`${backendUrl}/api/instances/${instance}/env-settings`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ values: changes })
      });
      const data = await readJSON(res);
      if (!res.ok) {
        if (!isQuiet409(res, data)) saveError = errorText(data, "The settings could not be saved.");
        return null;
      }
      adopt(data.settings);
      saved = true;
      return { changed: !!data.changed, wasRunning: !!data.wasRunning };
    } catch (e) {
      saveError = e.message;
      return null;
    } finally {
      saving = false;
    }
  }

  // Sends a test e-mail with the changed, unsaved values laid over the saved
  // ones. Nothing is saved.
  async function sendTestMail(instance) {
    if (testing) return;
    testing = true;
    testResult = null;
    try {
      const res = await fetch(`${backendUrl}/api/instances/${instance}/env-settings/test-mail`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ to: testTo.trim(), values: changes })
      });
      const data = await readJSON(res);
      if (res.ok) testResult = { ok: true, text: data.message || "The mail server accepted the e-mail." };
      else if (!isQuiet409(res, data)) testResult = { ok: false, text: errorText(data, "The test e-mail could not be sent.") };
    } catch (e) {
      testResult = { ok: false, text: e.message };
    } finally {
      testing = false;
    }
  }

  return {
    get settings() { return settings; },
    get draft() { return draft; },
    get removed() { return removed; },
    get changes() { return changes; },
    get changed() { return Object.keys(changes).length > 0; },
    get loading() { return loading; },
    get loadError() { return loadError; },
    get saving() { return saving; },
    get saveError() { return saveError; },
    get saved() { return saved; },
    get testing() { return testing; },
    get testResult() { return testResult; },
    get testTo() { return testTo; },
    set testTo(v) { testTo = v; },
    setValue(name, value) {
      draft[name] = value;
      saved = false;
    },
    remove(name, on) {
      removed[name] = on;
      if (on) draft[name] = "";
      saved = false;
    },
    load,
    save,
    sendTestMail
  };
}
