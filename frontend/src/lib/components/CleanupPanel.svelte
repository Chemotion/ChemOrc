<script>
  // Cleanup: the two steps of `system maintain cleanup`, in its order —
  // stale Docker resources (containers, volumes and networks, and unused
  // Chemotion images), then retired instances. One Scan reads both halves of
  // the first step; each half shows its own result and is removed with its
  // own confirmation.
  import { loading } from "../state/app-state.js";
  import DataState from "./DataState.svelte";

  let { settings } = $props();

  // The stale resources and the images are read when the step is shown (the
  // retired instances are scanned on request). Images already read are not
  // read again on a later visit: that would reset the boxes ticked.
  $effect(() => {
    if (!settings.staleLoaded && !settings.loadingStale && !settings.staleError) settings.fetchStaleResources();
  });
  $effect(() => {
    if (!settings.imageCleanup && !settings.loadingImages && !settings.imagesError) settings.fetchImageCandidates();
  });

  // A size in bytes for people (binary units, like the CLI).
  function size(n) {
    const units = ["B", "KiB", "MiB", "GiB", "TiB"];
    let v = n || 0;
    let i = 0;
    while (v >= 1024 && i < units.length - 1) {
      v /= 1024;
      i++;
    }
    return `${i === 0 ? v : v.toFixed(1)} ${units[i]}`;
  }

  // How a candidate is shown: its tags, or its short ID when it has none.
  function imageName(c) {
    const tags = (c.refs || []).filter((r) => !r.includes("@"));
    return tags.length > 0 ? tags.join(", ") : `<untagged> ${c.id.replace("sha256:", "").slice(0, 12)}`;
  }
</script>

<div class="panel cleanup-panel" style="padding: 20px;" data-testid="cleanup-panel">
  <div class="panel-header" style="margin-bottom: 12px; border-bottom: 1px solid var(--border-color, #2d3748); padding-bottom: 10px;">
    <h3 style="margin: 0; font-size: 18px; font-weight: 600;">Cleanup</h3>
  </div>
  <p class="step-intro">
    The steps of <code>system maintain cleanup</code>, in the same order. Each step scans first and removes only what
    you confirm.
  </p>

  <!-- 1. Stale containers, volumes and networks, and unused images -->
  <section class="cleanup-step" data-testid="cleanup-step">
    <div class="step-head">
      <h4>1. Stale Docker resources</h4>
      <button
        class="btn btn-neutral btn-sm"
        disabled={settings.loadingStale || settings.loadingImages || $loading}
        onclick={() => settings.scanStale()}
      >
        {settings.loadingStale || settings.loadingImages ? "Scanning Stale Resources" : "Scan Stale Resources"}
      </button>
    </div>
    <p class="step-text">
      What is no longer used and takes up disk space. The containers, volumes and networks are pruned together; the
      images are picked one by one and removed separately.
    </p>

    <div data-testid="resource-cleanup">
    <h5>Containers, volumes and networks</h5>
    <p class="step-text">
      Stale containers, volumes, and networks created by older versions or deleted instances can be safely pruned to reclaim disk space.
    </p>

    <DataState
      loading={settings.loadingStale || (!settings.staleLoaded && !settings.staleError)}
      error={settings.staleError}
      empty={settings.staleResources.length === 0}
      emptyText="No stale containers, volumes or networks found."
      failedText="The scan failed."
      onRetry={() => settings.fetchStaleResources()}
    >
      <div class="step-table">
        <table>
          <thead>
            <tr>
              <th>Type</th>
              <th>Name/ID</th>
              <th>Instance/Project Label</th>
            </tr>
          </thead>
          <tbody>
            {#each settings.staleResources as item}
              <tr>
                <td style="text-transform: capitalize;">{item.Type}</td>
                <td class="mono">{item.Name || item.ID}</td>
                <td class="muted">{item.Instance} ({item.LabelKey})</td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>

      <button
        class="btn btn-delete step-wide"
        disabled={$loading}
        onclick={() => settings.pruneStaleResources()}
      >
        Prune Containers, Volumes and Networks
      </button>
    </DataState>
    </div>

    <div data-testid="image-cleanup">
      <h5>Unused Chemotion images</h5>
      <p class="step-text">
        Chemotion images no container uses. This installation's images that nothing references any more are selected; Chemotion images this installation didn't use are not. Images any container uses, and those this installation references, are never listed.
      </p>

      <DataState
        loading={settings.loadingImages || (!settings.imageCleanup && !settings.imagesError)}
        error={settings.imagesError}
        empty={!settings.imageCleanup || settings.imageCleanup.tracked.length + settings.imageCleanup.untracked.length === 0}
        emptyText="No unused Chemotion images found."
        failedText="The scan failed."
        onRetry={() => settings.fetchImageCandidates()}
      >
        {#each [["This installation's images, no longer used", settings.imageCleanup.tracked], ["Chemotion images this installation didn't use", settings.imageCleanup.untracked]] as [title, group]}
          {#if group.length > 0}
            <h6>{title}</h6>
            <div class="step-table">
              <table>
                <tbody>
                  {#each group as c}
                    <tr>
                      <td style="width: 28px;">
                        <input
                          type="checkbox"
                          aria-label={imageName(c)}
                          checked={settings.selectedImages.includes(c.id)}
                          onchange={() => settings.toggleImage(c.id)}
                        />
                      </td>
                      <td class="mono">{imageName(c)}</td>
                      <td style="white-space: nowrap;">{size(c.size)}</td>
                      <td class="muted">{c.reason}{c.general ? "; a general-purpose image, other software may use it" : ""}</td>
                    </tr>
                  {/each}
                </tbody>
              </table>
            </div>
          {/if}
        {/each}

        {#if settings.imageWarning()}
          <div class="alert alert-warning" data-testid="image-warning" style="margin-bottom: 12px; font-size: 13px;">{settings.imageWarning()}</div>
        {/if}

        <button
          class="btn btn-delete step-wide"
          disabled={$loading || settings.selectedImages.length === 0}
          onclick={() => settings.removeSelectedImages()}
        >
          Remove Selected Images ({settings.selectedImages.length})
        </button>
      </DataState>
    </div>
  </section>

  <!-- 2. Retired instances (instances a restore replaced) -->
  <section class="cleanup-step" data-testid="cleanup-step">
    <div class="step-head">
      <h4>2. Retired instances</h4>
      <button
        class="btn btn-neutral btn-sm"
        disabled={settings.loadingRetired || $loading}
        onclick={() => settings.fetchRetiredInstances()}
      >
        {settings.loadingRetired ? "Scanning Retired" : "Scan Retired"}
      </button>
    </div>
    <p class="step-text">
      Instances a restore replaced. They stay off; remove them once the new instance works. Their backups are kept.
      After removing one, scan above again to list the images only it used.
    </p>
    <div data-testid="retired-cleanup">
      <DataState
        loading={settings.loadingRetired}
        error={settings.retiredError}
        empty={!settings.retiredCleanup || settings.retiredCleanup.length === 0}
        emptyText={settings.retiredCleanup === null ? "Scan to list the retired instances." : "No retired instances."}
        failedText="The scan failed."
        onRetry={() => settings.fetchRetiredInstances()}
      >
          {#each settings.retiredCleanup as r}
            <div class="retired-row">
              <span>
                <strong class="instance-name">{r.givenName}</strong>, retired {r.since}{#if r.replacedBy}, replaced by <span class="instance-name">{r.replacedBy}</span>{/if};
                frees {size((r.volumeBytes || 0) + (r.imageBytes || 0))}
              </span>
              <button class="btn btn-delete btn-sm" disabled={$loading} onclick={() => settings.removeRetiredInstance(r.givenName)}>
                Remove
              </button>
            </div>
          {/each}
      </DataState>
    </div>
  </section>
</div>

<style>
  .step-intro {
    font-size: 14px;
    margin: 0 0 8px;
    color: var(--text-muted);
  }
  .cleanup-step {
    padding: 16px 0;
    border-top: 1px solid var(--border-color);
  }
  .cleanup-step:first-of-type {
    border-top: none;
  }
  .step-head {
    display: flex;
    justify-content: space-between;
    align-items: center;
    gap: 12px;
    margin-bottom: 8px;
  }
  .step-head h4 {
    margin: 0;
    font-size: 15px;
    font-weight: 600;
  }
  h5,
  h6 {
    margin: 12px 0 6px;
    font-size: 14px;
    font-weight: 600;
  }
  h6 {
    font-size: 13px;
  }
  .step-text {
    font-size: 14px;
    margin: 0 0 12px;
    color: var(--text-muted);
  }
  .step-table {
    border: 1px solid var(--border-color);
    border-radius: 6px;
    overflow: hidden;
    margin-bottom: 12px;
    max-height: 250px;
    overflow-y: auto;
  }
  .step-table table {
    width: 100%;
    border-collapse: collapse;
    text-align: left;
    font-size: 13px;
  }
  .step-table th {
    padding: 10px;
    font-weight: 600;
    background-color: var(--bg-tertiary);
    border-bottom: 2px solid var(--border-color);
  }
  .step-table td {
    padding: 8px 10px;
  }
  .step-table tr {
    border-bottom: 1px solid var(--border-color);
  }
  .mono {
    font-family: monospace;
  }
  .muted {
    color: var(--text-muted);
  }
  .step-wide {
    width: 100%;
    padding: 12px;
    font-weight: 600;
  }
  .retired-row {
    display: flex;
    justify-content: space-between;
    align-items: center;
    gap: 12px;
    padding: 8px 0;
    border-bottom: 1px solid var(--border-color);
    font-size: 14px;
  }
</style>
