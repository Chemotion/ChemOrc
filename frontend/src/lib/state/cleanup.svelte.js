// The clean-up of the Advanced page: Docker resources nothing uses any more,
// images, and the retired instances.
import { ask } from "./ask.svelte.js";
import { reportError, errorText, streamResult, readJSON } from "../util/http-error.js";
import { runRequest } from "../util/run-request.js";
import { createLoad } from "./load-state.svelte.js";
import { apiFetch, getJSON, instancePath, sendJSON } from "./api.js";

// view is what the page gets; onInstancesChanged runs after a removal
export function createCleanup({ notify, onInstancesChanged }) {
  let staleResources = $state([]);
  const staleLoad = createLoad();
  let staleLoaded = $state(false);

  // Image cleanup (the CLI's `system maintain cleanup`): the
  // candidates from /api/system/cleanup/images; this
  // installation's are selected at first, the others not. Removal sends the
  // IDs selected, never "all".
  let imageCleanup = $state(null);
  let selectedImages = $state([]);
  const imagesLoad = createLoad();

  // Retired instances: the instances a restore replaced, from
  // /api/system/cleanup/retired, with the space removing each frees. Their
  // backups are kept when one is removed.
  let retiredCleanup = $state(null);
  const retiredLoad = createLoad();

  function fetchStaleResources() {
    return staleLoad.load(
      () => getJSON("/api/system/cleanup/stale"),
      (data) => {
        staleResources = data ?? [];
        staleLoaded = true;
      }
    );
  }

  // scanStale: the one Scan of the cleanup's stale Docker resources, which
  // reads the containers, volumes and networks and the unused images. Each
  // reports its own failure.
  function scanStale() {
    return Promise.all([fetchStaleResources(), fetchImageCandidates()]);
  }

  // staleSummary: what a prune removes, named for the confirmation.
  function staleSummary(list) {
    const count = (type) => list.filter((r) => r.Type === type).length;
    const parts = [];
    const containers = count("container");
    const volumes = count("volume");
    const networks = count("network");
    if (containers) parts.push(`${containers} container${containers === 1 ? "" : "s"}`);
    if (volumes) parts.push(`${volumes} volume${volumes === 1 ? "" : "s"} (their data is deleted and cannot be restored)`);
    if (networks) parts.push(`${networks} network${networks === 1 ? "" : "s"}`);
    return parts.join(", ");
  }

  async function pruneStaleResources() {
    const shown = staleResources;
    if (!(await ask(`Remove ${staleSummary(shown)}? Nothing else is touched.`, { action: "Remove", role: "delete", title: "Remove Stale Resources" }))) return;
    await runRequest(notify, async () => {
      const res = await apiFetch("/api/system/cleanup/prune", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        // only what was shown: a resource that became stale since is not removed
        body: JSON.stringify({ ids: shown.map((r) => r.ID) })
      });
      const data = await readJSON(res);
      if (res.ok) {
        notify.setSuccess(data.message || "Stale resources pruned successfully");
        await fetchStaleResources();
      } else {
        reportError(res, data, notify.setError, "Failed to prune stale resources");
      }
    });
  }

  function fetchImageCandidates() {
    return imagesLoad.load(
      () => getJSON("/api/system/cleanup/images"),
      (data) => {
        imageCleanup = data;
        selectedImages = (data.tracked || []).map((c) => c.id);
      }
    );
  }

  function fetchRetiredInstances() {
    return retiredLoad.load(
      () => getJSON("/api/system/cleanup/retired"),
      (data) => {
        retiredCleanup = data;
      }
    );
  }

  async function removeRetiredInstance(givenName) {
    if (!(await ask(`Remove the retired instance ${givenName}? Its backups are kept.`, { action: "Remove", role: "delete", title: "Remove Retired Instance" }))) return;
    await runRequest(notify, async () => {
      const res = await apiFetch(`${instancePath(givenName)}?force=true`, { method: "DELETE" });
      if (res.ok) {
        // the removal is a stream: its result is the closing status line
        const result = streamResult(await res.text());
        if (result && result.status === "success") {
          if (onInstancesChanged) await onInstancesChanged();
          notify.setSuccess(`Removed the retired instance ${givenName}.`);
        } else {
          notify.setError(
            result ? errorText({ cancelled: result.cancelled, error: result.message }, `Failed to remove ${givenName}`) : `The removal of ${givenName} ended without a result; check the log.`
          );
        }
      } else {
        reportError(res, await readJSON(res), notify.setError, `Failed to remove ${givenName}`);
      }
    });
    await fetchRetiredInstances();
  }

  function toggleImage(id) {
    selectedImages = selectedImages.includes(id) ? selectedImages.filter((x) => x !== id) : [...selectedImages, id];
  }

  // untrackedSelected: how many selected images this installation didn't use.
  function untrackedSelected() {
    const untracked = (imageCleanup?.untracked || []).map((c) => c.id);
    return selectedImages.filter((id) => untracked.includes(id)).length;
  }

  // The warning before the final yes when an image this installation didn't
  // use is selected (the CLI's wording); "" when there is none.
  function imageWarning() {
    const n = untrackedSelected();
    if (n === 0) return "";
    return `${n} of these were not used by this installation — another chemOrc folder or chemCLI on this computer may need them and would download them again; no container uses them now.`;
  }

  async function removeSelectedImages() {
    const ids = [...selectedImages];
    if (ids.length === 0) return;
    const warning = imageWarning();
    const question = `Remove ${ids.length} image(s)?` + (warning ? `\n\n${warning}` : "");
    if (!(await ask(question, { action: "Remove", role: "delete", title: "Remove Images" }))) return;
    await runRequest(notify, async () => {
      const res = await sendJSON("/api/system/cleanup/images/remove", "POST", { ids });
      const data = await readJSON(res);
      if (res.ok) {
        const failed = (data.removed || []).filter((r) => r.error).length;
        const done = (data.removed || []).length - failed;
        notify.setSuccess(`Removed ${done} image(s)` + (failed ? `; ${failed} not removed (see chem_orc.log)` : ""));
        await fetchImageCandidates();
      } else {
        reportError(res, data, notify.setError, "Failed to remove the images");
      }
    });
  }

  function reset() {
    for (const load of [staleLoad, imagesLoad, retiredLoad]) load.reset();
    staleResources = [];
    staleLoaded = false;
    imageCleanup = null;
    selectedImages = [];
    retiredCleanup = null;
  }

  const view = {
    get staleResources() {
      return staleResources;
    },
    get staleLoaded() {
      return staleLoaded;
    },
    get loadingStale() {
      return staleLoad.loading;
    },
    get staleError() {
      return staleLoad.error;
    },
    get retiredCleanup() {
      return retiredCleanup;
    },
    get loadingRetired() {
      return retiredLoad.loading;
    },
    get retiredError() {
      return retiredLoad.error;
    },
    fetchRetiredInstances,
    removeRetiredInstance,
    get imageCleanup() {
      return imageCleanup;
    },
    get selectedImages() {
      return selectedImages;
    },
    get loadingImages() {
      return imagesLoad.loading;
    },
    get imagesError() {
      return imagesLoad.error;
    },
    fetchStaleResources,
    pruneStaleResources,
    fetchImageCandidates,
    scanStale,
    toggleImage,
    imageWarning,
    removeSelectedImages
  };

  return { view, reset };
}
