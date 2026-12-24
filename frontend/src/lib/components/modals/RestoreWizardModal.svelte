<script>
  import Lede from "../Lede.svelte";
  import { modal } from "../../util/modal.js";
  import { rollbackSnapshotLabel } from "../../state/instance-actions.js";

  let {
    instanceActions,
    loading,
    restoreArchiveId,
    restoreRemote = null,
    restoreMoveBackups = $bindable(),
    restoreMoveSchedules = $bindable(),
    restoreNameWarned = $bindable(),
    restoreRemoveRetired = $bindable(),
    restoreResult,
    restoreStep = $bindable(),
    restoreTakeName = $bindable(),
    rollbackName = $bindable(),
    rollbackSnapshot = $bindable(),
    rollbackSnapshots,
    rollbackSnapshotsError,
    selectedInstance,
    showRollbackModal = $bindable(),
  } = $props();
</script>

<!-- Restore Wizard (restore by replacement) -->
{#if showRollbackModal}
  <div class="modal-backdrop">
    <div class="modal-card" use:modal>
      <div class="modal-header">
        <h2>Restore <span class="instance-name">{selectedInstance}</span>{restoreStep === 3 ? ": done" : ` (step ${restoreStep} of 2)`}</h2>
        <button class="modal-close" aria-label="Close dialog" onclick={() => (showRollbackModal = false)}>&times;</button>
      </div>
      {#if restoreStep === 1}
        <div class="modal-body">
          <Lede
            short="Make a new instance from a snapshot. Nothing is overwritten."
            full="A restore never overwrites {selectedInstance}: it is turned off and retired, and a new instance made from the snapshot takes over its address and port. Any failure puts everything back."
            label="Restoring"
          />
          {#if restoreRemote && restoreArchiveId}
            <p id="restore-remote-source">Source: archive <code>{restoreArchiveId}</code> at <code>{restoreRemote.location}</code> (made into a full snapshot first).</p>
          {:else if restoreRemote}
            <p id="restore-remote-source">Source: snapshot <code>{restoreRemote.stamp}</code> at <code>{restoreRemote.location}</code> (fetched to this computer first).</p>
          {:else if restoreArchiveId}
            <p>Source: archive <code>{restoreArchiveId}</code> (made into a full snapshot first).</p>
          {:else}
            <div class="form-group">
              <label for="rollback-snapshot">Full snapshot to restore</label>
              {#if rollbackSnapshotsError}
                <div class="empty-state-sm" role="alert">
                  <span class="danger-text">The snapshots could not be listed. {rollbackSnapshotsError}</span>
                  <div style="margin-top: 8px;">
                    <button type="button" class="btn btn-neutral btn-sm" onclick={() => instanceActions.loadRestoreSnapshots()}>Try again</button>
                  </div>
                </div>
              {:else if rollbackSnapshots === null}
                <small style="color: var(--text-muted); display: block;" role="status" aria-live="polite">Loading…</small>
              {:else if rollbackSnapshots.length === 0}
                <small style="color: var(--text-muted); display: block;">
                  <span class="instance-name">{selectedInstance}</span> has no full snapshot (database-only snapshots can't be restored). Take one first.
                </small>
              {:else}
                <select id="rollback-snapshot" bind:value={rollbackSnapshot}>
                  {#if !rollbackSnapshot}
                    <option value="" disabled>The snapshot you chose is no longer there: choose another</option>
                  {/if}
                  {#each rollbackSnapshots as s, i}
                    <option value={s.timestampStr}>{rollbackSnapshotLabel(s, i === 0)}</option>
                  {/each}
                </select>
              {/if}
            </div>
          {/if}
        </div>
        <div class="modal-footer">
          <button type="button" class="btn btn-neutral" onclick={() => (showRollbackModal = false)}>Cancel</button>
          <button
            type="button"
            class="btn btn-neutral"
            disabled={!restoreArchiveId && !restoreRemote && (!rollbackSnapshots || rollbackSnapshots.length === 0 || !rollbackSnapshot)}
            onclick={() => (restoreStep = 2)}>Next</button
          >
        </div>
      {:else if restoreStep === 2}
        <form onsubmit={(e) => { e.preventDefault(); instanceActions.executeReplaceInstance(); }}>
          <div class="modal-body">
            <div class="form-group">
              <label class="check top">
                <input type="checkbox" bind:checked={restoreTakeName} onchange={() => (restoreNameWarned = !restoreTakeName)} />
                The new instance takes the name <strong class="instance-name">{selectedInstance}</strong>
              </label>
              {#if !restoreTakeName}
                <p class="warning-text" role="alert">
                  Scripts, schedules and bookmarks that refer to "<span class="instance-name">{selectedInstance}</span>" may break, and the name goes to the retired
                  instance. Keep the name unless you have a reason.
                </p>
                <label for="rollback-name">Name of the new instance</label>
                <input id="rollback-name" type="text" bind:value={rollbackName} required />
              {/if}
            </div>
            <div class="form-group">
              <label class="check top">
                <input type="checkbox" bind:checked={restoreMoveBackups} />
                Move the backups (snapshots, the archive and its password) to the new instance
              </label>
            </div>
            <div class="form-group">
              <label class="check top">
                <input type="checkbox" bind:checked={restoreMoveSchedules} />
                Move the backup schedules to the new instance (the retired one keeps none)
              </label>
            </div>
            <div class="form-group">
              <label class="check top">
                <input type="checkbox" bind:checked={restoreRemoveRetired} />
                Remove the old instance once the new one runs (otherwise it is kept, retired and off)
              </label>
            </div>
          </div>
          <div class="modal-footer">
            <button type="button" class="btn btn-neutral" onclick={() => (restoreStep = 1)}>Back</button>
            <button type="submit" class="btn btn-start" disabled={loading || (!restoreTakeName && !rollbackName.trim())}>Restore</button>
          </div>
        </form>
      {:else}
        <div class="modal-body">
          {#if restoreResult}
            <p>{restoreResult.message}</p>
            <p>
              <span class="instance-name">{restoreResult.result.newName}</span> now runs; the old instance is
              {#if restoreResult.result.retiredRemoved}removed{:else}<span class="instance-name">{restoreResult.result.retiredName}</span> (retired, off){/if}.
            </p>
            <p>What changed, for scripts that use these names (refer to instances by their given name to be safe):</p>
            <ul class="porting-summary">
              {#each restoreResult.porting || [] as line}
                <li><code>{line}</code></li>
              {/each}
            </ul>
          {/if}
        </div>
        <div class="modal-footer">
          <button type="button" class="btn btn-neutral" onclick={() => (showRollbackModal = false)}>Close</button>
        </div>
      {/if}
    </div>
  </div>
{/if}
