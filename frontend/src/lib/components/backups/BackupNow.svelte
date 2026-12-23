<script>
  // Taking a backup now: a full snapshot, an archive, or (less often) only
  // the database.
  import Lede from "../Lede.svelte";
  import { loading, selectedInstanceRetired } from "../../state/app-state.js";

  let { backups, onTriggerPortionBackup } = $props();
  const off = $derived($loading || !!$selectedInstanceRetired);
</script>

<section class="card" aria-labelledby="backup-now-title">
  <h3 class="section-title" id="backup-now-title">Back up now</h3>
  <Lede
    short="A full snapshot is what a restore needs."
    full="A full snapshot holds the database, the data, the instance folder and its settings: what a restore needs. A database-only snapshot is a quick dump for manual use; it can't be restored on its own."
    label="Manual operations"
    class="note-text"
  />
  <div class="buttons">
    <button
      class="btn btn-start main"
      disabled={off}
      title="Database, data, the instance folder and its settings: what a restore needs"
      onclick={() => backups.executeBackupInstance()}
    >
      Full Snapshot
    </button>
    <button
      class="btn btn-start main"
      disabled={off}
      title="Add to the incremental, encrypted history"
      onclick={() => backups.executeBackupArchive()}
    >
      Archive
    </button>
    {#if onTriggerPortionBackup}
      <button
        class="btn btn-neutral btn-sm"
        disabled={off}
        title="A quick database dump for manual use; it can't be restored on its own"
        onclick={() => onTriggerPortionBackup("db")}
      >
        Database Only
      </button>
    {/if}
  </div>
</section>

<style>
  .buttons {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 12px;
    margin-top: 10px;
  }
  .main {
    flex: 1 1 200px;
    max-width: 280px;
  }
</style>
