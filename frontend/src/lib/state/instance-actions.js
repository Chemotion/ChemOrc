// Instance lifecycle domain (start/stop/reset/create/remove, snapshots,
// restore by replacement, duplicate/upgrade/restore-from-backup): the requests
// and what follows them. Plain (non-runes) module: the state is elsewhere and
// comes as getter/setter `bindings` (the forms of the dialogs from
// instance-forms.svelte.js, the output from command-log.svelte.js, the
// selected instance and the page from App.svelte), plus a few cross-domain
// `callbacks` (instance status refresh, dashboard reload, user-list refresh).
import { ask, askText } from "./ask.svelte.js";
import { getJSON } from "./load-state.svelte.js";
import { errorText, isBusyAnswer, reportError, reportHttpError, readJSON } from "../util/http-error.js";

// rollbackSnapshotLabel mirrors the CLI's snapshot choice
// (cli/instance-backup-restore.go's snapshotChoiceLabel): "<stamp>  taken
// <time>, ELN <version>[  (newest)]"; the time is read off the stamp
// (YYYYMMDD-HHMMSS), as core does, so no timezone shifts it.
export function rollbackSnapshotLabel(s, newest) {
  const m = /^(\d{4})(\d{2})(\d{2})-(\d{2})(\d{2})(\d{2})$/.exec(s.timestampStr || "");
  const taken = m ? `${m[1]}-${m[2]}-${m[3]} ${m[4]}:${m[5]}:${m[6]}` : s.time;
  let label = `${s.timestampStr}  taken ${taken}, ELN ${s.elnVersion || "unknown"}`;
  if (newest) label += "  (newest)";
  return label;
}

export function createInstanceActionsController({ backendUrl, notify, bindings, callbacks }) {
  // The terminal output is a Svelte $state array (a deep proxy), so pushing
  // onto it is reactive and O(1); copying it per line would be O(n^2) on a
  // long image pull. The {"status":...} JSON line is the operation's result;
  // a stream that ends without one is a failure.
  async function readStreamResponse(res, onSuccess, onFailure) {
    const reader = res.body.getReader();
    const decoder = new TextDecoder();
    let done = false;
    let buffer = "";
    let gotResult = false;

    async function handleLine(line) {
      if (!line.trim()) return;
      let statusData = null;
      if (line.startsWith("{")) {
        try {
          const parsed = JSON.parse(line);
          if (parsed && typeof parsed === "object" && "status" in parsed) statusData = parsed;
        } catch (e) {
          // not JSON: an ordinary output line
        }
      }
      if (statusData) {
        gotResult = true;
        if (statusData.status === "success") {
          notify.setSuccess(statusData.message);
          if (onSuccess) await onSuccess(statusData.message);
        } else {
          notify.setError(errorText({ cancelled: statusData.cancelled, error: statusData.message }, "Failed to execute command"));
          if (onFailure) await onFailure();
        }
        return;
      }
      bindings.getTerminalOutput().push(line);
      setTimeout(() => {
        // the command log sits on top of the page: the last one in the document
        const logs = document.querySelectorAll(".terminal-logs");
        const el = logs[logs.length - 1];
        if (el) el.scrollTop = el.scrollHeight;
      }, 10);
    }

    while (!done) {
      const { value, done: readerDone } = await reader.read();
      done = readerDone;
      if (value) {
        buffer += decoder.decode(value, { stream: !done });
        const lines = buffer.split("\n");
        buffer = lines.pop();
        for (const line of lines) await handleLine(line);
      }
    }
    await handleLine(buffer);

    if (!gotResult) {
      notify.setError("The operation ended without a result; check the log.");
      await afterInstanceStatusRefresh();
    }
  }

  async function afterInstanceStatusRefresh() {
    const name = bindings.getSelectedInstance();
    await callbacks.fetchInstanceStatus(name);
    if (bindings.getSelectedInstanceStatus() === "Up") {
      if (bindings.getCurrentPage() === "users") {
        await callbacks.fetchUsers(name);
      }
    } else {
      callbacks.resetUsersForInstanceSwitch();
    }
  }

  // performAction resolves to whether the action worked.
  async function performAction(action) {
    const name = bindings.getSelectedInstance();
    if (!name) return false;
    let done = false;
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    bindings.setTerminalOutput([]);
    bindings.setShowTerminalLogs(true);
    try {
      let res = await fetch(`${backendUrl}/api/instances/${name}/${action}`, { method: "POST" });
      // A retired instance (one a restore replaced) is turned on only when
      // the user confirms it, after the backend's reason.
      // Any other 409 (busy) is left to the fetch wrapper's banner.
      if (res.status === 409) {
        let data = {};
        try {
          data = JSON.parse(await res.text());
        } catch (e) {
          data = {};
        }
        if (!data.retired) {
          bindings.setShowTerminalLogs(false);
          // the busy answer is shown by the page; any other 409 is an answer to show
          if (!isBusyAnswer(data)) notify.setError(errorText(data, `Failed to execute ${action}`));
          return false;
        }
        if (!(await ask(`${data.error} Turn it on anyway?`, { action: "Turn On", role: "start", title: "Turn On a Retired Instance" }))) {
          bindings.setShowTerminalLogs(false);
          return false;
        }
        res = await fetch(`${backendUrl}/api/instances/${name}/${action}?forceRetired=true`, { method: "POST" });
      }
      if (!res.ok) {
        await reportHttpError(res, notify.setError, `Failed to execute ${action}`);
        bindings.setShowTerminalLogs(false);
        return false;
      }
      await readStreamResponse(res, async () => {
        done = true;
        await afterInstanceStatusRefresh();
        // what waits for the ELN to answer (the admin account given at
        // creation) is followed without holding up the page
        if ((action === "start" || action === "restart") && callbacks.afterStart) callbacks.afterStart(name);
      });
    } catch (e) {
      notify.setError(`Connection error during ${action}: ` + e.message);
    } finally {
      notify.setLoading(false);
    }
    return done;
  }

  async function pingInstance() {
    const name = bindings.getSelectedInstance();
    if (!name) return;
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    try {
      const res = await fetch(`${backendUrl}/api/instances/${name}/ping`);
      const data = await readJSON(res);
      if (res.ok) {
        notify.setSuccess(`Ping response: ${data.ping}`);
      } else {
        reportError(res, data, notify.setError, "Server error", "Ping failed: ");
      }
    } catch (e) {
      notify.setError("Ping connection failed: " + e.message);
    } finally {
      notify.setLoading(false);
    }
  }

  async function resetInstance() {
    const name = bindings.getSelectedInstance();
    bindings.setShowResetConfirmModal(false);
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    bindings.setTerminalOutput([]);
    bindings.setShowTerminalLogs(true);
    try {
      const res = await fetch(
        `${backendUrl}/api/instances/${name}/reset${bindings.getDestructiveDryRun() ? "?dry-run=true" : ""}`,
        { method: "POST" }
      );
      if (!res.ok) {
        await reportHttpError(res, notify.setError, "Failed to reset instance");
        bindings.setShowTerminalLogs(false);
        return;
      }
      await readStreamResponse(res, afterInstanceStatusRefresh);
    } catch (e) {
      notify.setError("Reset connection failed: " + e.message);
    } finally {
      notify.setLoading(false);
    }
  }

  // The instance is made and the request answers at once; its images are
  // downloaded afterwards by the server (GET /api/instances/{name}/setup),
  // which leaves it off: the user starts it (the dashboard never asks for
  // the start).
  async function createInstance() {
    const form = bindings.getNewInstanceForm();
    if (!form.name.trim()) return;
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    // the compose file the picker resolved; "" lets the API use the built-in one
    const useVal = form.use || "";
    // the admin account goes with this request only: the form forgets it
    // whatever the answer (its password is not kept in the dashboard)
    const admin = bindings.takeNewInstanceAdmin ? bindings.takeNewInstanceAdmin() : null;
    try {
      const res = await fetch(`${backendUrl}/api/instances`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          name: form.name,
          address: form.address,
          port: form.port ? parseInt(form.port, 10) : 0,
          use: useVal,
          skipServices: form.skipServices || [],
          background: true,
          ...(form.proxy === false ? { proxy: false } : {}),
          ...(admin ? { admin } : {})
        })
      });

      if (!res.ok) {
        await reportHttpError(res, notify.setError, "Failed to create instance");
        // a failed creation took the new instance out again: read the list
        // again so the picker doesn't keep offering a name that isn't there
        await callbacks.refreshInstances();
        return;
      }
      const data = await readJSON(res);
      if (admin && data.name && bindings.noteAdminAsked) bindings.noteAdminAsked(data.name);
      bindings.resetNewInstanceForm();
      bindings.setShowNewInstanceModal(false);
      await callbacks.initDashboard();
      notify.setSuccess(data.message || "Instance created.");
      if (callbacks.watchSetup && data.name) await callbacks.watchSetup(data.name);
    } catch (e) {
      notify.setError("Creation request failed: " + e.message);
    } finally {
      notify.setLoading(false);
    }
  }

  async function removeInstance() {
    const name = bindings.getSelectedInstance();
    if (!name) return;
    bindings.setShowRemoveInstanceConfirmModal(false);
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    bindings.setTerminalOutput([]);
    bindings.setShowTerminalLogs(true);
    try {
      const params = new URLSearchParams();
      if (bindings.getRemoveForce()) params.set("force", "true");
      if (bindings.getDestructiveDryRun()) params.set("dry-run", "true");
      const qs = params.toString();
      const dryRun = bindings.getDestructiveDryRun();
      const res = await fetch(`${backendUrl}/api/instances/${name}${qs ? "?" + qs : ""}`, { method: "DELETE" });
      if (!res.ok) {
        await reportHttpError(res, notify.setError, "Failed to remove instance");
        bindings.setShowTerminalLogs(false);
        return;
      }
      await readStreamResponse(res, async (message) => {
        // a preview removed nothing: its log stays open to be read
        if (dryRun) return;
        bindings.setSelectedInstance("");
        bindings.setShowTerminalLogs(false);
        // the dashboard reads the instances and the selection the server
        // chose again (it clears the messages), then says what was done
        await callbacks.initDashboard();
        notify.setSuccess(message);
      });
    } catch (e) {
      notify.setError("Removal request failed: " + e.message);
    } finally {
      notify.setLoading(false);
    }
  }

  async function triggerPortionBackup(portion) {
    const name = bindings.getSelectedInstance();
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    try {
      const res = await fetch(`${backendUrl}/api/instances/${name}/backup`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ portion })
      });
      const data = await readJSON(res);
      if (res.ok) {
        // the new snapshot is in the list, and where it is kept shows
        if (callbacks.refreshBackupsList && bindings.getCurrentPage() === "backups") await callbacks.refreshBackupsList();
        notify.setSuccess(data.message || (portion === "db" ? "Database-only snapshot taken (it can't be restored on its own)." : "Full snapshot taken."));
      } else {
        reportError(res, data, notify.setError, "Failed to take the snapshot");
      }
    } catch (e) {
      notify.setError("Backup failed: " + e.message);
    } finally {
      notify.setLoading(false);
    }
  }

  // postWithKeyFile posts a restore; when the server answers 422 with
  // missingKeyId (the set is encrypted and its key is not stored here) it
  // asks for the path of the key file on the server's machine and posts
  // again with keyFile (used for that run only). Cancelling returns the
  // 422 response as it is.
  async function postWithKeyFile(url, body) {
    let req = { ...body };
    for (;;) {
      const res = await fetch(url, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(req)
      });
      const data = await readJSON(res);
      if (res.status !== 422 || !data.missingKeyId) return { res, data };
      const path = await askText(`This backup is encrypted with key ${data.missingKeyId}, which is not stored on this machine.`, {
        label: "Path of the key file (on the machine chemOrc runs on)",
        action: "Use This Key",
        title: "Key of the Backup"
      });
      if (!path) return { res, data };
      req = { ...body, keyFile: path };
    }
  }

  async function executeRestoreInstance() {
    const form = bindings.getRestoreInstanceForm();
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    try {
      const { res, data } = await postWithKeyFile(`${backendUrl}/api/instances/from-backup`, form);
      if (res.ok) {
        bindings.setShowRestoreBackupModal(false);
        // Refresh first: initDashboard() clears the success message.
        await callbacks.initDashboard();
        notify.setSuccess(data.message || "Instance restore process initiated successfully");
      } else {
        reportError(res, data, notify.setError, "Failed to restore instance");
      }
    } catch (e) {
      notify.setError(e.message);
    } finally {
      notify.setLoading(false);
    }
  }

  async function executeDuplicateInstance() {
    const name = bindings.getSelectedInstance();
    const duplicateName = bindings.getDuplicateName();
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    try {
      const { res, data } = await postWithKeyFile(`${backendUrl}/api/instances/${name}/duplicate`, { duplicateName });
      if (res.ok) {
        bindings.setShowDuplicateModal(false);
        // Refresh first: initDashboard() clears the success message.
        await callbacks.initDashboard();
        notify.setSuccess(data.message || "Instance duplicated successfully");
      } else {
        reportError(res, data, notify.setError, "Failed to duplicate instance");
      }
    } catch (e) {
      notify.setError(e.message);
    } finally {
      notify.setLoading(false);
    }
  }

  // Lists the full snapshots a restore can use (newest first) and
  // preselects the newest — what the CLI defaults to (the rollback of a
  // failed upgrade).
  // While it runs the list is null ("loading"); a failure is told apart from
  // "no snapshot" by setRollbackSnapshotsError. A newer call, or another
  // selected instance, drops an older answer.
  let snapshotsRun = 0;
  // chosen is the stamp of the snapshot to choose at first ("": the newest);
  // without it (Try again) the last one asked for stays.
  let wantedSnapshot = "";
  async function loadRestoreSnapshots(chosen) {
    if (chosen !== undefined) wantedSnapshot = chosen;
    const mine = ++snapshotsRun;
    const name = bindings.getSelectedInstance();
    bindings.setRollbackSnapshots(null);
    bindings.setRollbackSnapshot("");
    bindings.setRollbackSnapshotsError?.("");
    try {
      const data = await getJSON(`${backendUrl}/api/instances/${name}/backups?type=restorable`);
      if (mine !== snapshotsRun || name !== bindings.getSelectedInstance()) return;
      const list = Array.isArray(data) ? data : [];
      bindings.setRollbackSnapshots(list);
      // a chosen one that is gone meanwhile is not replaced by another: none
      // is chosen then, and the wizard says so
      const wanted = wantedSnapshot && list.some((s) => s.timestampStr === wantedSnapshot) ? wantedSnapshot : "";
      bindings.setRollbackSnapshot(wantedSnapshot ? wanted : list.length ? list[0].timestampStr : "");
    } catch (e) {
      if (mine !== snapshotsRun) return;
      bindings.setRollbackSnapshotsError?.(e.message);
    }
  }

  // Restore by replacement (POST .../replace): the wizard's choices go as
  // they are; the result (with the porting summary) is shown as its last
  // step.
  async function executeReplaceInstance() {
    const name = bindings.getSelectedInstance();
    const opts = bindings.getRestoreOptions();
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    try {
      const remoteStamp = opts.remote ? opts.remote.stamp || "" : "";
      const body = {
        stamp: opts.remote ? remoteStamp : opts.archiveId ? "" : bindings.getRollbackSnapshot(),
        archiveId: opts.archiveId || "",
        ...(opts.remote ? { remote: true } : {}),
        takeName: opts.takeName,
        newName: opts.takeName ? "" : opts.newName,
        moveBackups: opts.moveBackups,
        moveSchedules: opts.moveSchedules,
        removeRetired: opts.removeRetired
      };
      const { res, data } = await postWithKeyFile(`${backendUrl}/api/instances/${name}/replace`, body);
      if (res.ok) {
        bindings.setRestoreResult(data);
        await callbacks.initDashboard();
        notify.setSuccess(data.message || "Restored.");
      } else {
        reportError(res, data, notify.setError, "The restore failed; everything was put back");
      }
    } catch (e) {
      notify.setError(e.message);
    } finally {
      notify.setLoading(false);
    }
  }

  async function executeUpgradeInstance() {
    const name = bindings.getSelectedInstance();
    const form = bindings.getUpgradeForm();
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    try {
      const res = await fetch(`${backendUrl}/api/instances/${name}/upgrade`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(form)
      });
      const data = await readJSON(res);
      if (res.ok) {
        bindings.setShowUpgradeModal(false);
        // Refresh first: initDashboard() clears the success message.
        await callbacks.initDashboard();
        // data.warning: the API-client notice when the upgrade crosses into ELN 4
        const message = data.message || "Instance upgraded successfully";
        notify.setSuccess(data.warning ? `${message} ${data.warning}` : message);
      } else {
        reportError(res, data, notify.setError, "Failed to upgrade instance");
      }
    } catch (e) {
      notify.setError(e.message);
    } finally {
      notify.setLoading(false);
    }
  }

  return {
    performAction,
    pingInstance,
    resetInstance,
    createInstance,
    removeInstance,
    triggerPortionBackup,
    executeRestoreInstance,
    executeDuplicateInstance,
    loadRestoreSnapshots,
    executeReplaceInstance,
    executeUpgradeInstance
  };
}
