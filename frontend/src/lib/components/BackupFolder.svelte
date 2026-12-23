<script>
  // The folder on this computer of one kind of backups (snapshots or
  // archives): where they are, and the form to choose another folder, which
  // moves them there. The controller and its state are those of
  // backup-folder.js.
  import DataState from "./DataState.svelte";
  import ErrorText from "./ErrorText.svelte";
  import { loading } from "../state/app-state.js";
  import { KIND_WORDS } from "../util/backup-place.js";
  import { folderNote } from "../util/backup-folder.js";

  let { folder, idPrefix } = $props();
  const where = $derived(folder.state);
  const kinds = $derived(KIND_WORDS[where.kind]);
</script>

<DataState
  loading={folder.loading}
  error={folder.error}
  empty={!where.folder}
  emptyText={`The folder of the ${kinds} is not available.`}
  failedText={`The folder of the ${kinds} could not be loaded.`}
  onRetry={() => folder.fetchFolder()}
>
  <div class="schedule-section" style="display: flex; flex-direction: column; gap: 8px; font-size: 13px;">
    <div id={idPrefix + "-now"}>
      Folder: <code>{where.folder.folder}</code> <span class="section-note" style="display: inline;">({folderNote(where.folder)})</span>
    </div>
    {#if !where.open}
      {@render result()}
      <div style="display: flex; gap: 8px; flex-wrap: wrap;">
        <button class="btn btn-neutral btn-sm" disabled={$loading || where.working} onclick={() => folder.openForm()}>Choose Another Folder</button>
        {#if where.folder.chosen}
          <button class="btn btn-neutral btn-sm" disabled={$loading || where.working} onclick={() => folder.useOwn()}>Back to the Instance's Folder</button>
        {/if}
      </div>
    {:else}
      <p class="section-note" style="margin: 0;">
        A full path, on another disk or a network mount if you like. It must be empty or hold only these {kinds}; the {kinds} there now are moved into it.
      </p>
      <div class="setting-row">
        <label for={idPrefix + "-path"}>Folder</label>
        <input id={idPrefix + "-path"} type="text" placeholder="/mnt/backups/eln" bind:value={where.path} disabled={where.working} />
      </div>
      {@render result()}
      <div style="display: flex; gap: 8px; flex-wrap: wrap;">
        <button class="btn btn-neutral" disabled={where.working || $loading || !where.path.trim()} onclick={() => folder.check()}>Check the Folder</button>
        <button class="btn btn-save" disabled={where.working || $loading || !where.path.trim()} onclick={() => folder.save()}>Save and Move</button>
        <button class="btn btn-neutral" disabled={where.working} onclick={() => folder.closeForm()}>Close</button>
      </div>
    {/if}
  </div>
</DataState>

{#snippet result()}
  {#if where.result}
    <div id={idPrefix + "-result"} role={where.result.ok ? "status" : "alert"}>
      {#if where.result.ok}<div class="alert alert-success">{where.result.text}</div>{:else}<span class="danger-text"><ErrorText text={where.result.text} /></span>{/if}
    </div>
  {/if}
{/snippet}
