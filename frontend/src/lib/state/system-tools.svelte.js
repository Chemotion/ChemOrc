// System tools of the Settings page: the history of chemOrc's own files
// (`system history`), the support bundle (`system maintain support-bundle`)
// and the air-gap parcels (`system maintain parcel`). Runes state like system-settings.svelte.js; toast/loading
// feedback goes back through the caller's `notify` callbacks.
import { ask } from "./ask.svelte.js";
import { reportError, streamResult, readJSON } from "../util/http-error.js";
import { createLoad, getJSON } from "./load-state.svelte.js";

// supportBundleUrl is the download of the support bundle; withPII adds the
// last lines of the ELN's own log files, which hold users' personal data.
export function supportBundleUrl(backendUrl, withPII) {
  return `${backendUrl}/api/system/support-bundle${withPII ? "?with-pii=true" : ""}`;
}

// onInstancesChanged: a parcel made or upgraded an instance.
export function createSystemToolsState({ backendUrl, notify, onInstancesChanged }) {
  let history = $state(null); // {enabled, repoExists, entries: [{id, date, subject}]}, null until read
  const historyLoad = createLoad();
  // the record or diff being looked at: {title, text}, null when none
  let historyDetail = $state(null);
  let diffFrom = $state("");
  let diffTo = $state("");
  let supportBundlePII = $state(false);
  // the entries of the credentials file that belong to no instance
  // ([{key, stamp, places, backupKeys, hasPassword, backupsKept}]), null until read
  let keptLogins = $state(null);
  const keptLoginsLoad = createLoad();

  async function call(path, options, failure) {
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    try {
      const res = await fetch(`${backendUrl}/api/system/history${path}`, options);
      const data = await readJSON(res);
      if (!res.ok) {
        reportError(res, data, notify.setError, failure);
        return null;
      }
      return data;
    } catch (e) {
      notify.setError(`${failure}: ${e.message}`);
      return null;
    } finally {
      notify.setLoading(false);
    }
  }

  const post = (path, body, failure) =>
    call(
      path,
      { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body || {}) },
      failure
    );

  function fetchHistory() {
    return historyLoad.load(
      () => getJSON(`${backendUrl}/api/system/history`),
      (data) => {
        history = data;
      }
    );
  }

  async function enableHistory() {
    const data = await post("/enable", {}, "Failed to turn the history on");
    if (data) {
      history = data.history;
      notify.setSuccess(data.message);
    }
  }

  // disableHistory turns the history off; deleteRepo drops its repository
  // (and the secrets old records hold) too.
  async function disableHistory(deleteRepo) {
    if (deleteRepo) {
      const question = "Delete the history too? It holds old copies of the instances' secret keys.";
      if (!(await ask(question, { action: "Delete", role: "delete", title: "Delete the History" }))) return;
    }
    const data = await post("/disable", { delete: !!deleteRepo }, "Failed to turn the history off");
    if (data) {
      history = data.history;
      historyDetail = null;
      notify.setSuccess(data.message);
    }
  }

  async function pruneHistory() {
    const question = "Drop every older record of the history? It then starts again from the current state.";
    if (!(await ask(question, { action: "Drop", role: "delete", title: "Drop Older Records" }))) return;
    const data = await post("/prune", {}, "Failed to prune the history");
    if (data) {
      history = data.history;
      historyDetail = null;
      notify.setSuccess(data.message);
    }
  }

  // restoreHistory puts chemOrc's files back as they were in a record (files
  // only, not data).
  async function restoreHistory(id) {
    const question = `Put chemOrc's files back as they were in ${id}? Files only: volumes, images and containers stay as they are.`;
    if (!(await ask(question, { action: "Restore", title: "Restore the Files" }))) return;
    const data = await post("/restore", { id }, "Failed to restore the files");
    if (!data) return;
    const parts = [`Restored ${data.restored.length} file(s) from ${id}.`];
    if (data.kept.length) parts.push(`Left as they are (they did not exist then): ${data.kept.join(", ")}.`);
    if (data.composeRestored.length) {
      parts.push(
        `The compose file of ${data.composeRestored.join(", ")} is back as it was. If that is from before an upgrade, the database does not fit it: roll back with Restore from Backup instead.`
      );
    }
    notify.setSuccess(parts.join(" "));
    await fetchHistory();
  }

  // The record or diff being fetched shows at once, as "loading", then its
  // text or the failure (with a retry); a newer click or closing it drops an
  // answer still on its way.
  let detailRun = 0;
  async function loadDetail(title, path) {
    const mine = ++detailRun;
    const retry = () => loadDetail(title, path);
    historyDetail = { title, text: "", loading: true, error: "", retry };
    notify.setLoading(true);
    try {
      const data = await getJSON(`${backendUrl}/api/system/history${path}`);
      if (mine === detailRun) historyDetail = { title, text: data.text, loading: false, error: "", retry };
    } catch (e) {
      if (mine === detailRun) historyDetail = { title, text: "", loading: false, error: e.message, retry };
    } finally {
      notify.setLoading(false);
    }
  }

  function showRecord(id) {
    return loadDetail(`Record ${id}`, `/show?id=${encodeURIComponent(id)}`);
  }

  // diffRecord shows the changes of one record, or between two (the older first).
  function diffRecord(from, to) {
    if (!from) return;
    const query = `?from=${encodeURIComponent(from)}${to ? `&to=${encodeURIComponent(to)}` : ""}`;
    return loadDetail(to ? `Changes from ${from} to ${to}` : `Changes of ${from}`, `/diff${query}`);
  }

  // runParcel runs one parcel operation (POST path with body) and waits for
  // its streamed answer: the lines of the work, then {"status": ..., "message":
  // ...}. A parcel is large, so it can take minutes; progress is in the log.
  // It returns the status line when the operation succeeded, else null.
  async function runParcel(path, body, failure) {
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    try {
      const res = await fetch(`${backendUrl}${path}`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(body)
      });
      const text = await res.text();
      if (!res.ok) {
        let data = {};
        try {
          data = JSON.parse(text);
        } catch {
          data = { error: text };
        }
        reportError(res, data, notify.setError, failure);
        return null;
      }
      // no status line: the stream broke off
      const result = streamResult(text);
      if (result && result.status === "success") {
        if (/\/parcel\/(import|upgrade)$/.test(path)) await onInstancesChanged?.();
        notify.setSuccess(result.message);
        return result;
      }
      notify.setError((result && result.message) || failure);
      return null;
    } catch (e) {
      notify.setError(`${failure}: ${e.message}`);
      return null;
    } finally {
      notify.setLoading(false);
    }
  }

  const parcelDownloadHref = (id) => `${backendUrl}/api/system/parcel/download?id=${encodeURIComponent(id)}`;

  // checkParcelDownload says whether the server still keeps a built parcel,
  // and shows why not.
  async function checkParcelDownload(id) {
    notify.setError("");
    try {
      const res = await fetch(`${backendUrl}/api/system/parcel/download?id=${encodeURIComponent(id)}&check=true`);
      if (res.ok) return true;
      reportError(res, await readJSON(res), notify.setError, "Failed to download the parcel");
    } catch (e) {
      notify.setError(`Failed to download the parcel: ${e.message}`);
    }
    return false;
  }

  function fetchKeptLogins() {
    return keptLoginsLoad.load(
      () => getJSON(`${backendUrl}/api/system/credentials/kept`),
      (data) => {
        keptLogins = data.kept;
      }
    );
  }

  // forgetKeptLogin drops the entry of a removed instance from the credentials
  // file after the user was told what that costs. The answer carries the file's
  // new status: a copy of it is needed again (notify.setCredentials).
  async function forgetKeptLogin(key) {
    const question = `Forget the logins and passwords kept under ${key}? chemOrc can then no longer open its backups at the remote places, nor its archives. Nothing is deleted at the remote places; without the logins nobody can read them. Keep a copy of the credentials file first.`;
    if (!(await ask(question, { action: "Forget", role: "delete", title: "Forget Kept Logins" }))) return;
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    try {
      const res = await fetch(`${backendUrl}/api/system/credentials/forget`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ key })
      });
      const data = await readJSON(res);
      if (!res.ok) {
        reportError(res, data, notify.setError, "Failed to forget the kept logins");
        return;
      }
      keptLogins = data.kept;
      if (notify.setCredentials) notify.setCredentials(data.credentials);
      notify.setSuccess(`Forgot the logins kept under ${key}.`);
    } catch (e) {
      notify.setError(`Failed to forget the kept logins: ${e.message}`);
    } finally {
      notify.setLoading(false);
    }
  }

  // reset drops what was read, when the session ends.
  function reset() {
    history = null;
    historyLoad.reset();
    historyDetail = null;
    diffFrom = "";
    diffTo = "";
    supportBundlePII = false;
    keptLogins = null;
    keptLoginsLoad.reset();
  }

  return {
    reset,
    runParcel,
    parcelDownloadHref,
    checkParcelDownload,
    reportParcelError: (message) => notify.setError(message),
    get history() {
      return history;
    },
    get loadingHistory() {
      return historyLoad.loading;
    },
    get historyError() {
      return historyLoad.error;
    },
    get historyDetail() {
      return historyDetail;
    },
    closeHistoryDetail() {
      detailRun++;
      historyDetail = null;
    },
    get diffFrom() {
      return diffFrom;
    },
    set diffFrom(v) {
      diffFrom = v;
    },
    get diffTo() {
      return diffTo;
    },
    set diffTo(v) {
      diffTo = v;
    },
    get supportBundlePII() {
      return supportBundlePII;
    },
    set supportBundlePII(v) {
      supportBundlePII = v;
    },
    supportBundleHref() {
      return supportBundleUrl(backendUrl, supportBundlePII);
    },
    get keptLogins() {
      return keptLogins;
    },
    fetchKeptLogins,
    forgetKeptLogin,
    fetchHistory,
    enableHistory,
    disableHistory,
    pruneHistory,
    restoreHistory,
    showRecord,
    diffRecord
  };
}
