// The guided Shibboleth setup. Its state comes from GET
// /api/system/sign-in/shibboleth, a checklist the server works out from facts,
// so it is right when the page is opened again days later. Every title and
// text of a step is the server's; this module and ShibbolethGuide.svelte add
// only the controls. The state of the proxy (its type, whether it runs) comes
// from the proxy's own status answer.
import { ask } from "./ask.svelte.js";
import { errorText, readJSON } from "../util/http-error.js";
import { createLoad, getJSON } from "./load-state.svelte.js";
import { restartInstance } from "../util/restart-instance.js";
import { saveFile } from "../util/download.js";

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

const ATTRIBUTE_WORDS = [
  ["uid", "ID of the user"],
  ["email", "e-mail address"],
  ["first_name", "first name"],
  ["last_name", "last name"]
];

// describeChange lists, in words, what saving `draft` changes of the sign-in
// `current`; empty when nothing.
export function describeChange(current, draft) {
  const changes = [];
  const button = (label) => `"Login with ${label}"`;
  if (!current.enable && draft.enable) changes.push(`Show the button ${button(draft.label)} on the start page.`);
  else if (current.enable && !draft.enable) changes.push(`Take the button ${button(current.label)} off the start page.`);
  else if (current.label !== draft.label) {
    changes.push(
      draft.enable ? `Change the button from ${button(current.label)} to ${button(draft.label)}.` : `Keep the name ${button(draft.label)} for when the button is switched on.`
    );
  }
  for (const [key, word] of ATTRIBUTE_WORDS) {
    if (current[key] !== draft[key]) changes.push(`Take the ${word} from "${draft[key]}" instead of "${current[key]}".`);
  }
  return changes;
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

// the Apaches the first step offers, and which of them are the institution's
export const APACHES = ["chemorc", "own", "own-shibboleth"];
export const isOwnApache = (apache) => apache === "own" || apache === "own-shibboleth";

// download saves text as a file on this computer, without a request
export function download(name, text) {
  saveFile(name, new Blob([text], { type: "text/plain" }));
}

const idle = () => ({ busy: "", problem: "", checks: null, draft: null, baseline: null, appId: "" });

// notify: the dashboard's messages (setLoading, setError, setSuccess);
// noteRestartInstances: names the proxy's change left answering 404;
// onProxyChanged: the proxy form reads its status again.
export function createShibbolethGuide({ backendUrl, notify, noteRestartInstances, onProxyChanged }) {
  let open = $state(false);
  let guide = $state(null);
  // the proxy's own status answer: type, running, help text, air-gapped
  let proxy = $state({ status: "Unknown", type: "", airgapped: false });
  let announcement = $state("");
  let problem = $state(""); // of the proxy, or of reading the checklist
  let busy = $state(""); // which area is working: "proxy", "apache", "idp", "off"
  const load = createLoad();

  // the form of the Apache step: a choice not yet saved, or null
  let apacheDraft = $state(null);
  let apacheProblem = $state("");
  // why instances are to restart: "port" (the Apache step) or "type" (the IdP)
  let restartWhy = $state("type");
  // the instances that still show the button after Shibboleth was taken off
  let stillOn = $state([]);
  let offProblem = $state("");
  // the family of distributions whose commands the install step shows
  let family = $state("");

  // the form of the IdP step
  let idpChanging = $state(false);
  let idpMode = $state("address");
  let idpSource = $state("");
  let idpFile = $state({ name: "", content: "" });
  let idpContact = $state("");
  let idpKeyBits = $state(0);
  let idpReport = $state(null);
  let idpProblem = $state("");

  // the steps the user opened or closed by hand: key -> bool
  let opened = $state({});
  let perInstance = $state({});

  const instanceState = (name) => perInstance[name] ?? idle();

  function announce(text) {
    announcement = text;
  }

  // syncDrafts: a form the user has not changed follows the server.
  function syncDrafts() {
    const next = { ...perInstance };
    for (const inst of guide.instances) {
      const mine = { ...(next[inst.name] ?? idle()) };
      const clean = !mine.draft || JSON.stringify(mine.draft) === JSON.stringify(mine.baseline);
      if (clean) {
        mine.draft = { ...inst.signIn };
        mine.baseline = { ...inst.signIn };
      }
      if (!mine.appId || mine.appIdFrom !== inst.appId) {
        mine.appId = inst.appId;
        mine.appIdFrom = inst.appId;
      }
      next[inst.name] = mine;
    }
    perInstance = next;
  }

  function patch(name, values) {
    perInstance = { ...perInstance, [name]: { ...(perInstance[name] ?? idle()), ...values } };
  }

  function refresh() {
    return load.load(
      async () => {
        const [steps, status] = await Promise.all([getJSON(`${backendUrl}/api/system/sign-in/shibboleth`), getJSON(`${backendUrl}/api/system/proxy/status`)]);
        return { steps, status };
      },
      ({ steps, status }) => {
        guide = steps;
        proxy = { status: status.status || "Unknown", type: status.type || "", airgapped: status.airgapped === true };
        if (!idpContact) idpContact = steps.contact || "";
        if (!idpKeyBits) idpKeyBits = steps.keyBitsDefault || 0;
        if (!family || !steps.own?.commands?.some((c) => c.for === family)) family = steps.own?.commands?.[0]?.for ?? "";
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

  // ---- the proxy ----

  async function startProxy() {
    busy = "proxy";
    problem = "";
    try {
      await reply(await fetch(`${backendUrl}/api/system/proxy/start`, { method: "POST" }));
      announce("The proxy is starting.");
      await Promise.all([refresh(), onProxyChanged?.()]);
    } catch (e) {
      problem = e.message;
    } finally {
      busy = "";
    }
  }

  // ---- the IdP ----

  function idpBody() {
    return idpMode === "file" ? { content: idpFile.content } : { source: idpSource.trim() };
  }

  // No IdP's metadata is larger (core.IdpMetadataMaxBytes).
  const IDP_FILE_MAX_BYTES = 2 * 1024 * 1024;

  function chooseIdpFile(file) {
    if (!file) return Promise.resolve();
    if (file.size > IDP_FILE_MAX_BYTES) {
      idpFile = { name: "", content: "" };
      idpReport = null;
      idpProblem = `${file.name} is too large to be IdP metadata.`;
      return Promise.resolve();
    }
    return file.text().then((content) => {
      idpFile = { name: file.name, content };
      idpReport = null;
      idpProblem = "";
    });
  }

  function forgetIdpReport() {
    idpReport = null;
    idpProblem = "";
  }

  async function checkIdp() {
    busy = "idp-check";
    idpReport = null;
    idpProblem = "";
    try {
      idpReport = await reply(await fetch(`${backendUrl}/api/system/sign-in/shibboleth/idp/check`, { method: "POST", ...asJSON(idpBody()) }));
      announce(`The metadata describes ${idpReport.name || idpReport.entityId}.`);
    } catch (e) {
      idpProblem = e.message;
      announce("The metadata can't be used.");
    } finally {
      busy = "";
    }
  }

  async function useIdp() {
    if (!idpReport) return;
    if (ownsProxy() && changesToApache()) {
      const question = `The proxy is ${proxy.type} now. Only Apache can do Shibboleth, so the proxy becomes an Apache. Its ports and the kind of its certificate stay. The proxy restarts, and the instances behind it have to restart too.`;
      if (!(await ask(question, { action: "Change to Apache", role: "apply", title: "Change the Proxy to Apache" }))) return;
    }
    busy = "idp";
    idpProblem = "";
    notify.setLoading(true);
    try {
      const answer = await reply(await fetch(`${backendUrl}/api/system/sign-in/shibboleth/idp`, { method: "POST", ...asJSON({ ...idpBody(), contact: idpContact.trim(), ...(ownsProxy() && idpKeyBits ? { keyBits: Number(idpKeyBits) } : {}) }) }));
      idpChanging = false;
      idpReport = null;
      restartWhy = "type";
      noteRestartInstances?.(Array.isArray(answer.restartInstances) ? answer.restartInstances : []);
      announce(ownsProxy() ? `The proxy now sends sign-ins to ${answer.idp?.name || answer.idp?.entityId || "your IdP"}.` : `The files for your Apache are made for ${answer.idp?.name || answer.idp?.entityId || "your IdP"}.`);
      await Promise.all([refresh(), onProxyChanged?.()]);
    } catch (e) {
      idpProblem = e.message;
    } finally {
      busy = "";
      notify.setLoading(false);
    }
  }

  // changesToApache: the proxy is a type that chemOrc turns into an Apache; any
  // other type (Traefik) the server refuses, and says what to do first
  function changesToApache() {
    return proxy.type === "nginx";
  }

  // ownsProxy: the Apache is chemOrc's own (chosen, or by default)
  function ownsProxy() {
    return !guide?.apache || guide.apache === "chemorc";
  }

  // ---- the Apache ----

  const apacheChoice = () => apacheDraft ?? { apache: guide?.apache || "chemorc", elsewhere: guide?.elsewhere === true };

  function chooseApache(apache) {
    apacheDraft = { apache, elsewhere: isOwnApache(apache) ? apacheChoice().elsewhere : false };
  }

  function setElsewhere(value) {
    apacheDraft = { ...apacheChoice(), elsewhere: value };
  }

  async function useApache() {
    const choice = apacheChoice();
    busy = "apache";
    apacheProblem = "";
    notify.setLoading(true);
    try {
      const answer = await reply(await fetch(`${backendUrl}/api/system/sign-in/shibboleth/apache`, { method: "POST", ...asJSON(choice) }));
      apacheDraft = null;
      restartWhy = "port";
      noteRestartInstances?.(Array.isArray(answer.restartInstances) ? answer.restartInstances : []);
      announce("The Apache is chosen.");
      await refresh();
    } catch (e) {
      apacheProblem = e.message;
    } finally {
      busy = "";
      notify.setLoading(false);
    }
  }

  // ---- take Shibboleth off ----

  async function takeOff() {
    if (!(await ask("Take Shibboleth off? The Apache stops answering as a Shibboleth service provider. Registrations with your IdP stay as they are.", { action: "Take Shibboleth Off", role: "stop", title: "Take Shibboleth Off" }))) return;
    busy = "off";
    offProblem = "";
    stillOn = [];
    notify.setLoading(true);
    try {
      const answer = await reply(await fetch(`${backendUrl}/api/system/sign-in/shibboleth/off`, { method: "POST" }));
      stillOn = Array.isArray(answer.stillOn) ? answer.stillOn : [];
      announce("Shibboleth is off.");
      await Promise.all([refresh(), onProxyChanged?.()]);
    } catch (e) {
      offProblem = e.message;
    } finally {
      busy = "";
      notify.setLoading(false);
    }
  }

  function changeIdp() {
    idpChanging = true;
    idpMode = "address";
    idpSource = guide?.idpMetadata?.startsWith("https://") ? guide.idpMetadata : "";
    idpFile = { name: "", content: "" };
    forgetIdpReport();
  }

  function cancelChangeIdp() {
    idpChanging = false;
    forgetIdpReport();
  }

  // ---- an instance ----

  // act runs one request of an instance and reads the checklist again.
  async function act(name, what, run, after) {
    patch(name, { busy: what, problem: "" });
    try {
      const answer = await run();
      await refresh();
      patch(name, { busy: "" });
      await after?.(answer);
    } catch (e) {
      patch(name, { busy: "", problem: e.message });
    }
  }

  function noteRegistration(name, state, said) {
    return act(name, "register", async () => reply(await fetch(`${backendUrl}/api/instances/${encodeURIComponent(name)}/sign-in/shibboleth/registration`, { method: "POST", ...asJSON({ state }) })), () => announce(said));
  }

  const markSent = (name) => noteRegistration(name, "sent", "Noted: the registration is sent.");
  const markConfirmed = (name) => noteRegistration(name, "confirmed", "Noted: the IdP's people confirmed the registration.");
  async function startOver(name) {
    if (!(await ask("Forget that this instance was registered with the IdP? You can send the registration again afterwards.", { action: "Start Over", role: "apply", title: "Start the Registration Over" }))) return;
    return noteRegistration(name, "", "The registration is forgotten.");
  }

  function metadataHref(name) {
    return `${backendUrl}/api/instances/${encodeURIComponent(name)}/sign-in/shibboleth/metadata`;
  }

  async function copy(text, what) {
    try {
      await navigator.clipboard.writeText(text);
      announce(`Copied ${what}.`);
    } catch {
      announce(`Could not copy ${what}. Select the text and copy it yourself.`);
    }
  }

  function saveAppId(name) {
    const appId = instanceState(name).appId.trim();
    return act(name, "app-id", async () => reply(await fetch(`${backendUrl}/api/instances/${encodeURIComponent(name)}/sign-in/shibboleth/app-id`, { method: "POST", ...asJSON({ appId }) })), () => announce("The applicationId is saved."));
  }

  function setAppId(name, value) {
    patch(name, { appId: value });
  }

  function editSignIn(name, key, value) {
    patch(name, { draft: { ...instanceState(name).draft, [key]: value } });
  }

  function resetSignIn(name) {
    const mine = instanceState(name);
    patch(name, { draft: { ...mine.baseline } });
  }

  async function saveSignIn(name) {
    const mine = instanceState(name);
    await act(
      name,
      "sign-in",
      async () => reply(await fetch(`${backendUrl}/api/instances/${encodeURIComponent(name)}/sign-in/shibboleth`, { method: "POST", ...asJSON(mine.draft) })),
      async (answer) => {
        // the saved form is the server's now
        patch(name, { baseline: { ...mine.draft } });
        await refresh();
        if (!answer?.changed) {
          announce("Nothing was different.");
          return;
        }
        announce("The sign-in is saved. The instance has to restart for it to apply.");
        await restart(name);
      }
    );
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

  async function runChecks(name) {
    patch(name, { busy: "check", problem: "", checks: null });
    try {
      const answer = await reply(await fetch(`${backendUrl}/api/instances/${encodeURIComponent(name)}/sign-in/shibboleth/check`, { method: "POST" }));
      const checks = Array.isArray(answer.checks) ? answer.checks : [];
      patch(name, { busy: "", checks });
      const failed = checks.filter((c) => !c.ok).length;
      announce(failed ? `${failed} of ${checks.length} checks failed.` : `All ${checks.length} checks passed.`);
      await refresh();
    } catch (e) {
      patch(name, { busy: "", problem: e.message });
    }
  }

  // is a step open: by the user's choice, else the first unfinished one of
  // its list; the steps of the instances only once the proxy is ready
  function isOpen(scope, steps, key) {
    const mine = opened[`${scope}/${key}`];
    if (mine !== undefined) return mine;
    if (scope !== "setup" && firstUnfinished(guide?.steps) !== "") return false;
    return firstUnfinished(steps) === key;
  }

  function setOpen(scope, key, value) {
    opened = { ...opened, [`${scope}/${key}`]: value };
  }

  // forget drops everything the guide holds, drafts and the IdP's metadata
  // included, when the session ends.
  function forget() {
    open = false;
    guide = null;
    proxy = { status: "Unknown", type: "", airgapped: false };
    announcement = "";
    problem = "";
    busy = "";
    load.reset();
    apacheDraft = null;
    apacheProblem = "";
    restartWhy = "type";
    stillOn = [];
    offProblem = "";
    family = "";
    idpChanging = false;
    idpMode = "address";
    idpSource = "";
    idpFile = { name: "", content: "" };
    idpContact = "";
    idpKeyBits = 0;
    idpReport = null;
    idpProblem = "";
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
    get proxy() {
      return proxy;
    },
    get loading() {
      return load.loading;
    },
    get loadError() {
      return load.error;
    },
    get problem() {
      return problem;
    },
    get busy() {
      return busy;
    },
    get announcement() {
      return announcement;
    },
    get idpChanging() {
      return idpChanging;
    },
    get idpMode() {
      return idpMode;
    },
    set idpMode(v) {
      idpMode = v;
      forgetIdpReport();
    },
    get idpSource() {
      return idpSource;
    },
    set idpSource(v) {
      idpSource = v;
      forgetIdpReport();
    },
    get apache() {
      return apacheChoice().apache;
    },
    get elsewhere() {
      return apacheChoice().elsewhere;
    },
    get apacheChanged() {
      return apacheDraft !== null && (apacheDraft.apache !== (guide?.apache || "chemorc") || apacheDraft.elsewhere !== (guide?.elsewhere === true));
    },
    get apacheProblem() {
      return apacheProblem;
    },
    get restartWhy() {
      return restartWhy;
    },
    // the proxy form changed the proxy: its reason counts now
    noteProxyChange() {
      restartWhy = "type";
    },
    get stillOn() {
      return stillOn;
    },
    get offProblem() {
      return offProblem;
    },
    get family() {
      return family;
    },
    set family(v) {
      family = v;
    },
    get idpKeyBits() {
      return idpKeyBits;
    },
    set idpKeyBits(v) {
      idpKeyBits = Number(v);
    },
    ownsProxy,
    changesToApache,
    chooseApache,
    setElsewhere,
    useApache,
    takeOff,
    download,
    get idpFile() {
      return idpFile;
    },
    get idpContact() {
      return idpContact;
    },
    set idpContact(v) {
      idpContact = v;
    },
    get idpReport() {
      return idpReport;
    },
    get idpProblem() {
      return idpProblem;
    },
    instance: instanceState,
    show,
    hide,
    refresh,
    startProxy,
    chooseIdpFile,
    checkIdp,
    useIdp,
    changeIdp,
    cancelChangeIdp,
    markSent,
    markConfirmed,
    startOver,
    metadataHref,
    copy,
    saveAppId,
    setAppId,
    editSignIn,
    resetSignIn,
    forget,
    saveSignIn,
    restart,
    runChecks,
    isOpen,
    setOpen,
    announce
  };
}
