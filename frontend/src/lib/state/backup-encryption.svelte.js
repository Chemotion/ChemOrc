// The encryption of an instance's new snapshots.
import { ask } from "./ask.svelte.js";
import { reportError, readJSON } from "../util/http-error.js";
import { runRequest } from "../util/run-request.js";
import { createLoad } from "./load-state.svelte.js";
import { getJSON, instancePath, sendJSON } from "./api.js";

// view is what the page gets; locked: whether the instance refuses to tell
export function createBackupEncryption({ notify, getSelectedInstance, locked }) {
  // asking and switching the encryption on, while the key-loss warning counts
  let encryptionSwitchingOn = $state(false);
  // the instance's snapshot encryption (GET .../backups/encryption): enabled,
  // keyId, keyStored, keyFile, algorithm, warning. The secret key never
  // comes to the browser; exporting it is `instance backup encryption key
  // export` on the CLI.
  let encryption = $state(null);
  const encryptionLoad = createLoad();

  async function fetchBackupEncryption() {
    const name = getSelectedInstance();
    if (!name || locked()) return;
    await encryptionLoad.load(
      () => getJSON(instancePath(name, "backups", "encryption")),
      (data) => {
        encryption = data;
      }
    );
  }

  // setBackupEncryption switches the encryption of new snapshot sets on
  // (keeping the instance's key, or making a new one with newKey) or off.
  // Switching on needs the key-loss warning confirmed first.
  async function setBackupEncryption(enabled, newKey = false) {
    const name = getSelectedInstance();
    if (!name) return;
    encryptionSwitchingOn = enabled;
    try {
      await switchEncryption(name, enabled, newKey);
    } finally {
      encryptionSwitchingOn = false;
    }
  }

  async function switchEncryption(name, enabled, newKey) {
    if (enabled) {
      const warning = (encryption && encryption.warning) || "";
      const action = newKey ? "Make a new key and encrypt the new snapshots with it?" : "Encrypt the new snapshots?";
      if (!(await ask(`${warning}\n\n${action}`, { action: "Encrypt", role: "start", title: "Encrypt New Snapshots" }))) return;
    } else {
      const question = "Stop encrypting new snapshots? The sets taken so far stay encrypted and still need their key.";
      if (!(await ask(question, { action: "Stop Encrypting", role: "stop", title: "Stop Encrypting" }))) return;
    }
    await runRequest(notify, async () => {
      const res = await sendJSON(instancePath(name, "backups", "encryption"), "POST", { enabled, newKey, iUnderstandKeyLoss: enabled });
      const data = await readJSON(res);
      if (res.ok) {
        encryption = data;
        notify.setSuccess(enabled ? `New snapshots are encrypted (key ${data.keyId}).` : "New snapshots are no longer encrypted.");
      } else {
        reportError(res, data, notify.setError, "Failed to change the backup encryption");
      }
    }, "Request failed: ");
  }

  // reset: another instance is selected
  function reset() {
    encryptionLoad.reset();
    encryption = null;
  }

  const view = {
    get encryptionSwitchingOn() {
      return encryptionSwitchingOn;
    },
    get encryption() {
      return encryption;
    },
    get encryptionLoading() { return encryptionLoad.loading; },
    get encryptionError() { return encryptionLoad.error; },
    fetchBackupEncryption,
    setBackupEncryption
  };

  return { view, reset };
}
