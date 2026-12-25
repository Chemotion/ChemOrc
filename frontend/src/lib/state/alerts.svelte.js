// The alerts about failed scheduled jobs (`system plugins alerts`): what is
// set up, and the two forms. The API never sends a secret back: an empty
// password keeps the stored one, and the webhook's address is typed anew.
import { ask } from "./ask.svelte.js";
import { reportError, readJSON } from "../util/http-error.js";
import { createLoad } from "./load-state.svelte.js";
import { getJSON, sendJSON } from "./api.js";

// the port each encryption usually has
export const USUAL_PORT = { starttls: 587, tls: 465, none: 587 };

export function createAlertsState({ notify }) {
  let status = $state(null); // {mail, hasPassword, webhook, webhookHost, airgapped, problem}
  let sources = $state([]); // the ELNs' own: {instance, mail, hasPassword}
  const load = createLoad();
  let mail = $state(emptyMail());
  let savedMail = emptyMail(); // the form as the last answer filled it
  let webhookUrl = $state("");

  function emptyMail() {
    return { to: "", from: "", host: "", port: USUAL_PORT.starttls, security: "starttls", username: "", password: "", passwordFrom: "" };
  }

  // take shows an answer. What is typed and not saved yet stays, except in the
  // form that was just saved or stopped (way: "mail" or "webhook").
  function take(data, way = "") {
    if (data.credentials) notify.setCredentials?.(data.credentials);
    status = data.status;
    if (data.sources) sources = data.sources;
    const m = status.mail;
    const typed = way !== "mail" && JSON.stringify(mail) !== JSON.stringify(savedMail);
    savedMail = m ? { ...emptyMail(), ...m, to: m.to.join(", ") } : emptyMail();
    if (!typed) mail = { ...savedMail };
    if (way === "webhook") webhookUrl = "";
  }

  const fetchStatus = () => load.load(() => getJSON("/api/system/alerts"), (data) => take(data));

  // post sends body and gives the answer to done, unless it is an error.
  async function post(path, body, failure, done) {
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    try {
      const res = await sendJSON(`/api/system/alerts/${path}`, "POST", body);
      const data = await readJSON(res);
      if (res.ok) done(data);
      else reportError(res, data, notify.setError, failure);
    } catch (e) {
      notify.setError(e.message);
    } finally {
      notify.setLoading(false);
    }
  }

  const changed = (way, text) => (data) => {
    take(data, way);
    notify.setSuccess(text);
  };

  return {
    get status() {
      return status;
    },
    get loading() {
      return load.loading;
    },
    get error() {
      return load.error;
    },
    get mail() {
      return mail;
    },
    get sources() {
      return sources;
    },
    // the ELN whose password is used if none is typed: only for its server and user name
    get passwordOf() {
      const s = sources.find((s) => s.instance === mail.passwordFrom);
      return s?.hasPassword && s.mail.host === mail.host.trim() && s.mail.username === mail.username.trim() ? s.instance : "";
    },
    get webhookUrl() {
      return webhookUrl;
    },
    set webhookUrl(value) {
      webhookUrl = value;
    },
    fetchStatus,
    // fills the form with the settings of an ELN, to change as wanted; saved later
    fillFrom(instance) {
      const s = sources.find((s) => s.instance === instance);
      if (s) mail = { ...emptyMail(), ...s.mail, to: mail.to, passwordFrom: instance };
    },
    // another encryption: its usual port, unless a port of one's own is given
    setSecurity(security) {
      if (Number(mail.port) === USUAL_PORT[mail.security]) mail.port = USUAL_PORT[security];
      mail.security = security;
    },
    // without encryption there is no sign-in, and its fields are not shown
    saveMail: () => post("mail", { ...mail, ...(mail.security === "none" ? { username: "", password: "", passwordFrom: "" } : {}), port: Number(mail.port) || 0 }, "The settings could not be saved", changed("mail", "Alerts go out by e-mail. Send a test alert to see that they arrive")),
    saveWebhook: () => post("webhook", { url: webhookUrl.trim() }, "The webhook could not be saved", changed("webhook", "Alerts go to the webhook. Send a test alert to see that they arrive")),
    async remove(way) {
      const what = way === "mail" ? "by e-mail" : "through the webhook";
      if (!(await ask(`Stop the alerts ${what}? The stored ${way === "mail" ? "password" : "address"} is forgotten.`, { action: "Stop", role: "delete", title: "Stop Alerts" }))) return;
      await post("remove", { way }, "The alerts could not be stopped", changed(way, `No more alerts ${what}`));
    },
    test: () =>
      post("test", {}, "The test alert could not be sent", (data) => {
        if (data.problem) notify.setError(`The test alert was not delivered${data.sent?.length ? " everywhere" : ""}: ${data.problem}`);
        else if (data.dryRun) notify.setSuccess("Dry run: nothing was sent");
        else notify.setSuccess("Sent a test alert. Check that it arrived");
      }),
    reset() {
      load.reset();
      status = null;
      sources = [];
      savedMail = emptyMail();
      mail = emptyMail();
      webhookUrl = "";
    }
  };
}
