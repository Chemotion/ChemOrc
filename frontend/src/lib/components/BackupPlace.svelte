<script>
  // The remote place of one kind of backups (snapshots or archives): where
  // they are kept, the form to choose a bucket or server, and whether they
  // are kept on this computer too. The controller and its state are those of
  // backup-place.js.
  import DataState from "./DataState.svelte";
  import ArchiveLocationFields from "./ArchiveLocationFields.svelte";
  import ErrorText from "./ErrorText.svelte";
  import { loading } from "../state/app-state.js";
  import { KIND_WORDS, isElsewhere } from "../util/backup-place.js";

  let { location, idPrefix } = $props();
  const where = $derived(location.state);
  const kinds = $derived(KIND_WORDS[where.kind || "archive"]);
</script>

<DataState
  loading={location.loading}
  error={location.error}
  empty={!where.place}
  emptyText={`The place of the ${kinds} is not available.`}
  failedText={`The place of the ${kinds} could not be loaded.`}
  onRetry={() => location.fetchPlace()}
>
  <div style="display: flex; flex-direction: column; gap: 8px; font-size: 13px;">
    <div id={idPrefix + "-now"}>
      {#if where.place.problem}
        Not known
      {:else if where.place.location}
        <code>{where.place.location}</code>
      {:else}
        No remote place: the {kinds} are kept on this computer only.
      {/if}
    </div>
    {#if where.place.problem}
      <span class="danger-text" id={idPrefix + "-problem"}>{where.place.problem}</span>
    {/if}
    {#if where.place.location}
      <div class="setting-row">
        <label for={idPrefix + "-keep"}>Kept</label>
        <select
          id={idPrefix + "-keep"}
          value={where.place.local ? "both" : "only"}
          disabled={where.working || $loading}
          onchange={(e) => {
            const both = e.target.value === "both";
            e.target.value = where.place.local ? "both" : "only";
            location.setLocal(both);
          }}
        >
          <option value="both">On this computer and there</option>
          <option value="only">Only there</option>
        </select>
      </div>
    {/if}
    {#if where.place.folderArchives}
      <p style="font-size: 12px; margin: 0; color: var(--text-muted, #a0aec0);">
        Older archives are still in <code>{where.place.folder}</code>; they are not listed here.
      </p>
    {/if}
    {#if !where.open}
      <div style="display: flex; gap: 8px; flex-wrap: wrap;">
        <button class="btn btn-apply" disabled={$loading || where.working} onclick={() => location.openForm()}>{isElsewhere(where.place) ? "Change" : "Set a remote place"}</button>
        {#if isElsewhere(where.place)}
          <button class="btn btn-neutral" disabled={$loading || where.working} onclick={() => location.local()}>Keep them in the instance's folder again</button>
        {/if}
      </div>
    {:else}
      <ArchiveLocationFields
        {where}
        place={where.place}
        idPrefix={where.kind || "archive"}
        passwordLabel={`Password of the ${kinds} there`}
        passwordNote={`Only if the location already holds ${kinds}.`}
        neededNote={`There are ${kinds} there already. Give their password.`}
        onselectscheme={(scheme) => location.selectScheme(scheme)}
        onkeyfile={(text) => location.readKeyFile(text)}
      />
      <label class="check">
        <input type="checkbox" checked={!!where.keepLocal} disabled={where.working} onchange={(e) => (where.keepLocal = e.target.checked)} />
        Keep them on this computer too
      </label>
      {#if where.result}
        <div id={idPrefix + "-result"} role={where.result.ok ? "status" : "alert"}>
          {#if where.result.ok}<div class="alert alert-success">{where.result.text}</div>{:else}<span class="danger-text"><ErrorText text={where.result.text} /></span>{/if}
        </div>
      {/if}
      {#if where.takeOver}
        <div id={idPrefix + "-takeover"} class="alert alert-warning" role="alert" style="flex-direction: column; align-items: flex-start;">
          <p style="margin: 0 0 8px 0;">{where.takeOver.text}</p>
          <button class="btn btn-apply" disabled={where.working || $loading} onclick={() => location.confirmTakeOver()}>Use them as this instance's</button>
        </div>
      {/if}
      <div style="display: flex; gap: 8px; flex-wrap: wrap;">
        <button class="btn btn-neutral" disabled={where.working || $loading || !where.location.trim()} onclick={() => location.test()}>Test connection</button>
        <button class="btn btn-save" disabled={where.working || $loading || !where.location.trim()} onclick={() => location.save()}>Save</button>
        <button class="btn btn-neutral" disabled={where.working} onclick={() => location.closeForm()}>Close</button>
      </div>
      {#if isElsewhere(where.place)}
        <div>
          <button class="btn btn-neutral" disabled={where.working || $loading} onclick={() => location.local()}>Keep them in the instance's folder again</button>
        </div>
      {/if}
    {/if}
  </div>
</DataState>
