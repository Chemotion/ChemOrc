<script>
  // One place of the backups (GET/POST .../backups/retention?place=, and its
  // clean-up in the schedule). The snapshots on this computer have the
  // retention every other place follows until it has its own.
  import DataState from "../DataState.svelte";
  import PeriodSelect from "../PeriodSelect.svelte";
  import { loading, selectedInstanceRetired } from "../../state/app-state.js";

  let { backups, place, idPrefix, what, locked = false } = $props();

  const retention = $derived(backups.retentionOf(place));
  const draft = $derived(backups.draftOf(place));
  const ownNote = $derived(retention && retention.own === false ? "Follows the retention of the snapshots on this computer until it is saved here." : "");
  const unsaved = $derived(backups.keptUnsaved(place));
  const scheduleOff = $derived(locked || !!$selectedInstanceRetired || !backups.backupScheduleSupported || $loading);
</script>

<DataState
  loading={backups.retentionLoadingOf(place)}
  error={backups.retentionErrorOf(place)}
  empty={!draft}
  emptyText="Not available."
  failedText="The retention could not be loaded."
  onRetry={() => backups.fetchBackupRetention(place)}
>
  {#if ownNote}
    <p class="note-text">{ownNote}</p>
  {/if}
  <div class="numbers">
    {#each [
      ["keepDays", idPrefix + "-keep-days", `All ${what} of the last … days`, 0, 3650],
      ["keepWeekly", idPrefix + "-keep-weekly", `${what.charAt(0).toUpperCase() + what.slice(1)} per week, up to ${retention.weeklyUntilDays} days`, 0, 7],
      ["keepMonthly", idPrefix + "-keep-monthly", `Monthly ${what} (one per month)`, 0, 1200]
    ] as [key, id, label, min, max] (key)}
      <label for={id}>{label}</label>
      <input {id} type="number" {min} {max} step="1" bind:value={draft[key]} disabled={locked || $loading} />
    {/each}
  </div>
</DataState>
{#if backups.scheduleLoaded}
  <PeriodSelect
    id={"prune-" + place + "-select"}
    cronId={"prune-" + place + "-cron"}
    label="Clean-up (deletes the old ones):"
    job={backups.pruneJob(place)}
    value={backups.prunePeriodOf(place)}
    bind:cron={() => backups.pruneOf(place).cron, (v) => backups.setPruneCron(place, v)}
    disabled={scheduleOff}
    {backups}
    onchange={(v) => backups.handlePruneChange(place, v)}
  />
{/if}
<div class="save-row">
  <button
    type="button"
    id={"btn-save-" + idPrefix}
    class="btn btn-save btn-sm"
    disabled={locked || $loading || (!draft && !unsaved)}
    onclick={() => backups.saveKept(place)}>Save</button
  >
  <button type="button" class="btn btn-neutral btn-sm" disabled={locked || $loading || !draft} onclick={() => backups.resetRetentionDraft(place)}>Defaults</button>
  {#if unsaved}<span class="note-text" role="status">Not saved yet.</span>{/if}
</div>

<style>
  .numbers {
    display: grid;
    grid-template-columns: minmax(0, 1fr) 90px;
    gap: 8px 12px;
    align-items: center;
    font-size: 13px;
  }
  .numbers input {
    padding: 6px 8px;
  }
  .save-row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px;
    margin-bottom: 8px;
  }
</style>
