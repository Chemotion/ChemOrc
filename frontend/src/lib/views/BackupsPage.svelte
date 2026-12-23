<script>
  // The Backups page: the selected instance's snapshots and archives
  // (BackupsView), and why its buttons are off when they are.
  import BackupsView from "./BackupsView.svelte";
  import NoInstance from "../components/NoInstance.svelte";
  import { loading, selectedInstance, selectedInstanceRetired, selectedInstanceUpgradeRequired } from "../state/app-state.js";

  let { backups, onOpenRestoreBackupModal, onOpenRecoverSite, onExecuteRestoreArchive, onRestoreSnapshot, onTriggerPortionBackup, onNewInstance } = $props();
</script>

{#if $selectedInstance}
  <section class="backups-block" aria-labelledby="block-backups" data-testid="backups-block">
    <div class="title-row">
      <h2 id="block-backups" class="block-title">Backups of <span class="instance-name">{$selectedInstance}</span></h2>
      <button type="button" class="btn btn-neutral btn-sm" disabled={$loading || backups.refreshing} onclick={() => backups.refreshAll()}>Refresh</button>
    </div>
    {#if $selectedInstanceRetired}
      <div class="note" role="status">
        <strong>Retired.</strong>
        <span class="instance-name">{$selectedInstanceRetired.replacedBy}</span> replaced this instance on
        {$selectedInstanceRetired.since}. Its backups are kept, but no new ones are taken of it.
      </div>
    {/if}
    {#if $selectedInstanceUpgradeRequired}
      <div class="note warn" role="alert">
        <strong>Upgrade required.</strong>
        {$selectedInstanceUpgradeRequired}
      </div>
    {/if}
    <BackupsView {backups} {onOpenRestoreBackupModal} {onOpenRecoverSite} {onExecuteRestoreArchive} {onRestoreSnapshot} {onTriggerPortionBackup} />
  </section>
{:else}
  <NoInstance purpose="to see and manage its backups" {onNewInstance} />
{/if}

<style>
  .backups-block {
    display: flex;
    flex-direction: column;
    gap: 10px;
    font-family: var(--font-body);
  }
  .title-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
  }
  .block-title {
    margin: 0;
    font-size: 24px;
    font-weight: 600;
    color: var(--dc-ink);
  }
  .note {
    padding: 12px 16px;
    border: 1px solid var(--dc-line);
    border-radius: 8px;
    background: var(--dc-panel);
    color: var(--dc-ink2);
    font-size: 13px;
  }
  .note.warn {
    border-color: var(--dc-warn-line);
    background: var(--dc-warn-bg);
    color: var(--dc-warn);
  }
</style>
