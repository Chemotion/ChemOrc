<script>
  // The rows of one kind of backups. What is here shows even while the remote
  // place is read or did not answer; that half is then said to be missing.
  import { loading, selectedInstance, selectedInstanceRetired } from "../../state/app-state.js";
  import { halves, localTime, placeName, rowsOf } from "../../util/backup-status.js";
  import ErrorText from "../ErrorText.svelte";

  let { backups, kind, locked, onRestoreSnapshot, onExecuteRestoreArchive } = $props();

  const snap = $derived(kind === "snapshot");
  const many = $derived(snap ? "snapshots" : "archives");
  const read = $derived(halves(backups, kind, locked));
  const rows = $derived(rowsOf(backups, kind, locked));
  const localError = $derived(snap ? backups.snapshotsError : backups.archivesError);
  const anyEncrypted = $derived(snap && rows.some((r) => r.encrypted));
  const marked = $derived(rows.some((r) => r.goes.length));
  const retired = $derived(!!$selectedInstanceRetired);
  const waiting = $derived(read.local === "loading" || read.remote === "loading");
  const failed = $derived(read.local === "failed" || read.remote === "failed" || read.place.state === "problem");
  const where = $derived(read.place.state === "ok" ? read.place.remote : "");

  const WHERE = { here: "this computer", there: "remote", both: "both", unsent: "this computer, not sent yet", unknown: "not checked" };

  async function retryPlace() {
    await backups.locations[kind].fetchPlace();
    backups.fetchRemoteList(kind, { keepMessages: true });
  }

  function restore(row) {
    if (snap) {
      if (row.fullHere) onRestoreSnapshot(row.stamp);
      else onExecuteRestoreArchive("", { kind: "snapshot", stamp: row.stamp, location: where });
    } else if (row.local) {
      onExecuteRestoreArchive(row.local.id);
    } else {
      onExecuteRestoreArchive(row.remote.id, { kind: "archive", stamp: "", location: where });
    }
  }
  const nameOf = (row) => (snap ? row.stamp : (row.id || "").substring(0, 8));
  const restorable = (row) => !snap || row.fullHere || row.fullThere;
</script>

{#if !snap}
  <div id="archive-verification" class="verification">
    <button class="btn btn-neutral btn-sm" disabled={$loading} onclick={() => backups.verifyBackup("")}>Verify Archive</button>
    {#if backups.archiveVerification}
      {#if backups.archiveVerification.ok}
        <span class="badge badge-success pill">intact</span>
      {:else}
        <span class="badge badge-danger pill">damaged</span>
        <span class="danger-text">{backups.archiveVerification.reason}</span>
      {/if}
      <span class="muted">checked {localTime(backups.archiveVerification.time)}</span>
    {:else if backups.verificationError}
      <span class="danger-text" role="alert">The last check could not be read: {backups.verificationError}</span>
      <button class="btn btn-neutral btn-sm" onclick={() => backups.fetchArchiveVerification()}>Try again</button>
    {:else if backups.verificationLoading}
      <span class="muted" role="status" aria-live="polite">Loading…</span>
    {:else}
      <span class="muted">The archive was never verified.</span>
    {/if}
  </div>
{/if}

{#if read.local === "failed"}
  <div class="half-note" role="alert">
    <span class="danger-text">The {many} could not be loaded. <ErrorText text={localError} /></span>
    <button type="button" class="btn btn-neutral btn-sm" onclick={() => backups.fetchBackupsList()}>Try again</button>
  </div>
{/if}
{#if read.remote === "failed"}
  <div class="half-note" role="alert">
    <span class="danger-text">The {many} at the remote place could not be listed. <ErrorText text={backups.remoteError(kind)} /></span>
    <button type="button" class="btn btn-neutral btn-sm" onclick={() => backups.fetchRemoteList(kind)}>Try again</button>
  </div>
{:else if read.place.state === "failed"}
  <div class="half-note" role="alert">
    <span class="danger-text">Where the {many} are kept could not be read, so any kept only at a remote place are not listed.</span>
    <button type="button" class="btn btn-neutral btn-sm" onclick={retryPlace}>Try again</button>
  </div>
{:else if read.place.state === "problem"}
  <p class="half-note danger-text">The remote place can't be read, so the {many} kept only there are not listed: {read.place.problem}</p>
{/if}
{#if rows.some((r) => r.where === "unknown")}
  <p class="note-text" id={kind + "-where-note"}>The remote place did not answer, so where each {kind} is was not checked.</p>
{/if}

{#if rows.length}
  <div class="table-wrapper">
    <table class="backups-table" aria-label={snap ? "Snapshots" : "Archives"}>
      <thead>
        <tr>
          <th>When</th>
          {#if snap}<th>ELN version</th>{/if}
          <th>Where</th>
          {#if anyEncrypted}<th>Encryption</th>{/if}
          {#if snap}<th>Checked</th>{/if}
          <th>Clean-up</th>
          <th>Actions</th>
        </tr>
      </thead>
      <tbody>
        {#each rows as row (row.key)}
          <tr data-backup={nameOf(row)} class:row-prune={row.goes.length}>
            <td>
              {#if localTime(row.time)}<div>{localTime(row.time)}</div>{/if}
              <div class="mono muted" title={snap ? row.stamp : row.id}>{nameOf(row)}</div>
              {#if snap && row.local && row.incomplete}<div class="muted">incomplete</div>{/if}
            </td>
            {#if snap}<td>{row.elnVersion || "unknown"}</td>{/if}
            <td class:warn-text={row.where === "unsent"}>{WHERE[row.where]}</td>
            {#if anyEncrypted}
              <td>
                {#if !row.encrypted}
                  plain
                {:else if row.keyId}
                  key <code>{row.keyId}</code>{#if row.keyMissing}<span class="danger-text"> (key not here)</span>{/if}
                {:else}
                  encrypted
                {/if}
              </td>
            {/if}
            {#if snap}
              <td>
                {#if row.verified}
                  <span class="badge pill {row.verified.ok ? 'badge-success' : 'badge-danger'}">{row.verified.ok ? "intact" : "damaged"}</span>
                  {#if !row.verified.ok}<div class="danger-text">{row.verified.reason}</div>{/if}
                  <div class="muted">{localTime(row.verified.time)}</div>
                {:else if row.local}
                  <span class="muted">not verified</span>
                {/if}
              </td>
            {/if}
            <td>
              {#if row.goes.length}
                <span class="badge badge-danger pill">deleted by the next clean-up</span>
                {#each row.goes as g (g.place)}
                  <div class="danger-text">{placeName(g.place)}: {g.reason}</div>
                {/each}
              {:else}
                {@const why = row.stays.map((s) => s.reason).filter(Boolean)}
                <span class="muted" title={why.join(" · ")}><span aria-hidden="true">—</span><span class="sr-only">kept: {why.join(", ")}</span></span>
              {/if}
            </td>
            <td>
              <div class="actions">
                {#if restorable(row)}
                  <button class="btn btn-start btn-sm" aria-label={"Restore " + nameOf(row)} disabled={$loading || retired} onclick={() => restore(row)}>Restore</button>
                {:else}
                  <span class="muted why-not">{row.incomplete ? "Incomplete: can't be restored" : "Database only: can't be restored on its own"}</span>
                {/if}
                {#if snap && row.local}
                  <button class="btn btn-neutral btn-sm" aria-label={"Verify " + row.stamp} disabled={$loading} onclick={() => backups.verifyBackup(row.stamp)}>Verify</button>
                {/if}
              </div>
            </td>
          </tr>
        {/each}
      </tbody>
    </table>
  </div>
  {#if waiting}
    <p class="note-text" role="status" aria-live="polite">{read.local === "loading" ? "Reading this computer…" : "Reading the remote place…"}</p>
  {/if}
{:else if waiting}
  <div class="empty-state-sm" role="status" aria-live="polite">Loading…</div>
{:else if !failed}
  <div class="empty-state-sm">No {many} of <span class="instance-name">{$selectedInstance}</span> yet.</div>
{/if}

{#if marked}
  <div class="delete-old">
    <button type="button" class="btn btn-delete" id={snap ? "btn-prune-backups" : "btn-prune-archives"} disabled={$loading} onclick={() => backups.deleteOld(kind)}>
      Delete Old {snap ? "Snapshots" : "Archives"} Now
    </button>
  </div>
{/if}

<style>
  .verification,
  .half-note {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px 12px;
    margin: 0 0 10px;
    font-size: 13px;
  }
  .table-wrapper {
    max-height: 520px;
    overflow-y: auto;
    border: 1px solid var(--dc-line);
    border-radius: 6px;
  }
  .backups-table {
    width: 100%;
    border-collapse: collapse;
    text-align: left;
    font-size: 13px;
  }
  .backups-table th {
    position: sticky;
    top: 0;
    z-index: 1;
    padding: 8px 10px;
    background: var(--dc-panel2);
    color: var(--dc-mut);
    font-weight: 600;
  }
  .backups-table td {
    padding: 8px 10px;
    vertical-align: top;
    overflow-wrap: break-word;
  }
  .backups-table tbody tr {
    border-top: 1px solid var(--dc-line);
  }
  .backups-table .mono {
    white-space: nowrap;
  }
  .actions {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
  }
  .actions button {
    white-space: nowrap;
  }
  .why-not {
    max-width: 180px;
  }
  .delete-old {
    display: flex;
    justify-content: flex-end;
    margin-top: 12px;
  }
  .sr-only {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
  }
</style>
