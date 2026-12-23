<script>
  // The ways to a new instance from backups kept elsewhere, and the runs
  // for every instance, apart from the selected one's backups.
  import { loading } from "../../state/app-state.js";

  let { backups, onOpenRestoreBackupModal, onOpenRecoverSite } = $props();
</script>

<section class="card" aria-labelledby="other-restore-title">
  <h3 class="section-title" id="other-restore-title">Other ways to restore</h3>
  <p class="note-text">Both make new instances.</p>
  <div class="buttons">
    <button class="btn btn-neutral" disabled={$loading} title="Make a new instance from backup files (a database dump and a data archive)" onclick={() => onOpenRestoreBackupModal()}>
      From Backup Files…
    </button>
    {#if onOpenRecoverSite}
      <button
        class="btn btn-neutral"
        disabled={$loading}
        title="Rebuild every instance whose backups are in a folder, or at a bucket or server (after a move, or a lost work folder)"
        onclick={() => onOpenRecoverSite()}
      >
        Recover a Whole Site…
      </button>
    {/if}
  </div>
  <div class="all" data-testid="all-instances-card">
    <p class="note-text">Back up every instance now, one after the other. Retired instances are skipped.</p>
    <div class="buttons">
      <button class="btn btn-start" disabled={$loading} onclick={() => backups.runAllInstances("snapshot")}>Snapshot All Instances</button>
      <button class="btn btn-start" disabled={$loading} onclick={() => backups.runAllInstances("archive")}>Archive All Instances</button>
    </div>
  </div>
</section>

<style>
  .buttons {
    display: flex;
    flex-wrap: wrap;
    gap: 12px;
    margin-top: 10px;
  }
  .all {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 8px 16px;
    margin-top: 16px;
    padding-top: 14px;
    border-top: 1px solid var(--dc-line);
  }
  .all p,
  .all .buttons {
    margin: 0;
  }
</style>
