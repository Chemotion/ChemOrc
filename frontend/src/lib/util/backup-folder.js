// The folder on this computer of an instance's snapshots or archives: its
// own folder, or another one chosen for them (another disk, a network
// mount). The dashboard's side of `instance settings backups snapshots
// folder` and `... archives folder`. Choosing another folder moves the
// backups there: the server says how much moves, and the move is asked for
// first. The state is a plain object the caller makes reactive (a $state);
// this module only changes it.

import { ask } from "../state/ask.svelte.js";
import { errorText, isBusyAnswer, readAnswer } from "./http-error.js";
import { createLoad } from "../state/load-state.svelte.js";
import { KIND_WORDS } from "./backup-place.js";
import { getJSON, instancePath, sendJSON } from "../state/api.js";

// newFolderState is the state of one kind's folder (kind: snapshot or
// archive).
export function newFolderState(kind) {
  return { kind, folder: null, open: false, path: "", result: null, working: false };
}

// folderNote says, in a few words, what the folder is.
export function folderNote(folder) {
  if (!folder) return "";
  const parts = [folder.chosen ? "chosen" : "the instance's own folder", folder.size || "0 B"];
  if (folder.network) parts.push(`on ${folder.network}`);
  return parts.join(", ");
}

// changeText is the server's account of a change, with its warnings.
export function changeText(change) {
  return [change.message, ...(change.warnings || [])].filter(Boolean).join(" ");
}

// keptFolderLines are the lines the removal of an instance shows for the
// folders chosen for its backups (folders: the answers for each kind): a
// removal never touches them.
export function keptFolderLines(folders) {
  return (folders || [])
    .filter((f) => f && f.chosen && f.folder)
    .map((f) => `The ${KIND_WORDS[f.kind] || f.kind} in ${f.folder} stay there: a folder chosen for backups is never deleted.`);
}

// fetchChosenFolders reads the folders of both kinds of an instance's
// backups; one that can't be read is left out.
export async function fetchChosenFolders(name) {
  const answers = await Promise.all(
    ["snapshot", "archive"].map((kind) =>
      getJSON(`${instancePath(name, "backups", "folder")}?kind=${kind}`).catch(() => null)
    )
  );
  return answers.filter(Boolean);
}

export function createLocalFolderController({ getInstance, notify, state, afterChange }) {
  const folderLoad = createLoad();
  const kinds = KIND_WORDS[state.kind];
  let run = 0; // the newest request; an older one still under way ends nothing

  // begin marks the form as working, and gives what ends that
  function begin() {
    const mine = ++run;
    state.working = true;
    return () => {
      if (mine === run) state.working = false;
    };
  }

  function reset() {
    folderLoad.reset();
    run++;
    state.folder = null;
    state.open = false;
    state.path = "";
    state.result = null;
    state.working = false;
  }

  function fetchFolder() {
    const name = getInstance();
    if (!name) return Promise.resolve(false);
    return folderLoad.load(
      () => getJSON(`${instancePath(name, "backups", "folder")}?kind=${state.kind}`),
      (folder) => {
        state.folder = folder;
      }
    );
  }

  function openForm() {
    state.path = state.folder && state.folder.chosen ? state.folder.folder : "";
    state.result = null;
    state.open = true;
  }

  function closeForm() {
    state.open = false;
    state.result = null;
  }

  // post: one request; resolves {res, data}, or null when it could not be
  // made (the error is in the result).
  async function post(url, body) {
    const name = getInstance();
    const end = begin();
    try {
      const res = await sendJSON(url, "POST", body);
      const data = await readAnswer(res);
      return { res, data };
    } catch (e) {
      if (getInstance() === name) state.result = { ok: false, text: "Request failed: " + e.message };
      return null;
    } finally {
      end();
    }
  }

  // check tries the folder of the form; nothing changes.
  async function check() {
    const name = getInstance();
    if (!name) return false;
    state.result = null;
    const answer = await post(instancePath(name, "backups", "folder", "check"), { kind: state.kind, path: state.path.trim() });
    if (!answer || getInstance() !== name) return false;
    const { res, data } = answer;
    if (res.status === 409 && isBusyAnswer(data)) return false;
    state.result = res.ok ? { ok: true, text: changeText(data || {}) } : { ok: false, text: errorText(data, "The folder could not be tried.") };
    return res.ok;
  }

  // save keeps the backups in the folder of the form (path "" is the
  // instance's own). When there are backups to move, the server answers
  // 409 with confirm "move" and what moves; that is asked first.
  async function save(path = state.path.trim()) {
    const name = getInstance();
    if (!name) return false;
    state.result = null;
    notify.setError("");
    const url = instancePath(name, "backups", "folder");
    let answer = await post(url, { kind: state.kind, path });
    if (!answer || getInstance() !== name) return false;
    let { res, data } = answer;
    if (res.status === 409 && data && data.confirm === "move") {
      const change = data.change || {};
      const where = path ? change.to || path : "the instance's own folder";
      const question = `${changeText(change)} Move the ${kinds} to ${where}? Large backups take a while to move onto another disk.`;
      if (!(await ask(question, { action: "Move Them", title: `Move the ${KIND_WORDS[state.kind].replace(/^./, (c) => c.toUpperCase())}` }))) {
        state.result = { ok: true, text: "Nothing was changed." };
        return false;
      }
      answer = await post(url, { kind: state.kind, path, move: true });
      if (!answer || getInstance() !== name) return false;
      ({ res, data } = answer);
    }
    if (res.status === 409 && isBusyAnswer(data)) return false;
    if (!res.ok) {
      state.result = { ok: false, text: errorText(data, "The folder could not be changed.") };
      return false;
    }
    state.folder = data.folder;
    state.open = false;
    const warnings = (data.change && data.change.warnings) || [];
    notify.setSuccess([`The ${kinds} are kept in ${data.folder.folder} from now on.`, ...warnings].join(" "));
    if (afterChange) await afterChange();
    return true;
  }

  return {
    state,
    get loading() {
      return folderLoad.loading;
    },
    get error() {
      return folderLoad.error;
    },
    reset,
    fetchFolder,
    openForm,
    closeForm,
    check,
    save,
    useOwn: () => save("")
  };
}
