<script>
  // When the backups are taken, saved as one with the button below.
  import DataState from "../DataState.svelte";
  import PeriodSelect from "../PeriodSelect.svelte";
  import { loading, selectedInstanceRetired, selectedInstanceUpgradeRequired } from "../../state/app-state.js";
  import { cronWords, placeInfo } from "../../util/backup-status.js";

  let { backups } = $props();

  const locked = $derived(!!$selectedInstanceUpgradeRequired);
  const off = $derived(locked || !!$selectedInstanceRetired || !backups.backupScheduleSupported || $loading);
  const snapshotPlace = $derived(placeInfo(backups, "snapshot", locked));
  const snapshotLabel = $derived(
    !snapshotPlace.remote ? "Snapshots taken here:" : snapshotPlace.local ? "Snapshots taken here and sent to the remote place:" : "Snapshots sent to the remote place:"
  );
  const archivePlace = $derived(placeInfo(backups, "archive", locked));
  const archiveLabel = $derived(
    !archivePlace.remote ? "Archives made here:" : archivePlace.local ? "Archives made here and copied to the remote place:" : "Archives made at the remote place:"
  );
</script>

{#if !backups.scheduleLoaded}
  <DataState
    loading={backups.scheduleLoading}
    error={backups.scheduleError}
    empty
    emptyText="The schedule has not been read."
    failedText="The schedule could not be loaded."
    onRetry={() => backups.fetchBackupSchedule()}
  />
{:else}
  <div class="kinds">
    <div class="kind">
      <h4>Snapshots</h4>
      <PeriodSelect
        id="backup-period-select"
        cronId="backup-cron-expr"
        label={snapshotLabel}
        job="snapshot"
        value={backups.backupPeriodicity}
        bind:cron={backups.backupCronValue}
        disabled={off}
        {backups}
        onchange={(v) => backups.handleBackupPeriodicityChange(v)}
      />
      {#if backups.backupCronEnabled}
        <label class="check" title="Each scheduled snapshot reads itself through right after it is taken (`snapshot --verify`)">
          <input type="checkbox" bind:checked={backups.snapshotVerify} disabled={off} />
          Verify each scheduled snapshot
        </label>
      {/if}
    </div>
    <div class="kind">
      <h4>Archives</h4>
      <PeriodSelect
        id="archive-period-select"
        cronId="archive-cron-expr"
        label={archiveLabel}
        job="archive"
        value={backups.archivePeriodicity}
        bind:cron={backups.archiveCronValue}
        disabled={off}
        {backups}
        onchange={(v) => backups.handleArchivePeriodicityChange(v)}
      />
      {#if backups.coupledPrune}
        <p class="note-text" id="coupled-clean-up">
          Saved with it: the clean-up of the archives on this computer, {cronWords(backups, backups.pruneJob("archive-local"), backups.pruneOf("archive-local").cron)}.
        </p>
      {/if}
    </div>
  </div>
  <div class="setting-row">
    {#if backups.scheduleUnsaved}
      <span role="status" data-testid="schedule-unsaved">The schedule has unsaved changes.</span>
    {:else}
      <span></span>
    {/if}
    <button id="btn-save-backup-schedule" type="button" class="btn btn-save" disabled={off} onclick={() => backups.saveBackupSchedule()}>Save Schedule</button>
  </div>
{/if}

<style>
  .kinds {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(300px, 1fr));
    gap: 24px;
    align-items: start;
  }
  .kind {
    display: flex;
    flex-direction: column;
    gap: 8px;
    min-width: 0;
  }
  h4 {
    margin: 0;
    font-size: 15px;
  }
</style>
