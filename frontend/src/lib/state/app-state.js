import { writable } from "svelte/store";

export const apiToken = writable("");
export const loading = writable(false);
export const successMessage = writable("");
export const errorMessage = writable("");

export const instances = writable([]);
export const selectedInstance = writable("");
export const selectedInstanceStatus = writable("Unknown");
// the ELN version of the selected instance (GET /api/instances/:name, elnVersion), "" until read
export const selectedInstanceElnVersion = writable("");

export const workspaceFiles = writable([]);
export const workspaceFilesLoading = writable(false);
// the last read of the file list failed with this (""), and whether a read
// has succeeded yet
export const workspaceFilesError = writable("");
export const workspaceFilesLoaded = writable(false);
// Why the selected instance must be upgraded before anything but upgrade,
// stop, backups and remove works on it (ELN below the minimum), or "".
export const selectedInstanceUpgradeRequired = writable("");
// the retired mark of the selected instance ({since, replacedBy}), null
// when it is not retired
export const selectedInstanceRetired = writable(null);
// the backup freshness of the selected instance (GET /api/instances/:name,
// backupFreshness: ages of the newest full snapshot and archive, the limit,
// overdue or not), null until read
export const selectedInstanceBackupFreshness = writable(null);
// the patch feed state of the selected instance (GET /api/instances/:name,
// patchFeed: the offers of the last check and the local patch count), null
// when the feed was never checked
export const selectedInstancePatchFeed = writable(null);

// whether the session ended (the login gate is up): what reads it stops
// handling input and streams meant for the signed-in page
export const loggedOut = writable(false);
