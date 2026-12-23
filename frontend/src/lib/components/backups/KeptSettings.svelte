<script>
  // How long each place keeps its backups: the numbers of its retention and
  // when its clean-up runs, saved together for each place.
  import Lede from "../Lede.svelte";
  import { selectedInstanceUpgradeRequired } from "../../state/app-state.js";
  import { placesOf } from "../../util/backup-status.js";
  import KeptPlace from "./KeptPlace.svelte";
  import LockedNote from "./LockedNote.svelte";

  let { backups } = $props();
  const locked = $derived(!!$selectedInstanceUpgradeRequired);
</script>

<Lede
  short="“Delete old” follows these rules. On the command line it is called prune, and the numbers retention."
  full="The retention of the snapshots on this computer applies to every clean-up of them, scheduled or by hand; each other place follows it until it has its own. The newest restorable snapshot, and the newest archive, are always kept. Taking a backup never deletes one."
  label="What is kept"
  class="note-text"
/>
{#if locked}<LockedNote />{/if}
{#if backups.scheduleError}
  <div class="load-failed" role="alert">
    <span class="danger-text">The clean-up times could not be loaded. {backups.scheduleError}</span>
    <button type="button" class="btn btn-neutral btn-sm" onclick={() => backups.fetchBackupSchedule()}>Try again</button>
  </div>
{/if}
<div class="kinds">
  {#each [["snapshot", "Snapshots", "backup-retention-section"], ["archive", "Archives", "archive-retention-section"]] as [kind, title, id] (kind)}
    <div class="kind" {id}>
      <h4>{title}</h4>
      {#each placesOf(backups, kind, locked) as place (place)}
        <h5>{place.endsWith("-local") ? "On this computer" : "At the remote place"}</h5>
        <KeptPlace {backups} {place} {locked} idPrefix={place === "snapshot-local" ? "retention" : "retention-" + place} what={title.toLowerCase()} />
      {/each}
    </div>
  {/each}
</div>

<style>
  .load-failed {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px;
    font-size: 13px;
  }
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
  h5 {
    margin: 4px 0 0;
    font-size: 13px;
  }
</style>
