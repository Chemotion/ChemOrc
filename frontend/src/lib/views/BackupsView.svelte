<script>
  // The selected instance's backups: whether it is backed up, a backup now,
  // the list of them, the folded settings, and the other ways to restore.
  import { tick } from "svelte";
  import { selectedInstanceUpgradeRequired } from "../state/app-state.js";
  import { encryptionSummary, keptSummary, placesSummary, scheduleSummary, placesOf } from "../util/backup-status.js";
  import BackupStatus from "../components/backups/BackupStatus.svelte";
  import BackupNow from "../components/backups/BackupNow.svelte";
  import BackupList from "../components/backups/BackupList.svelte";
  import SettingsSection from "../components/backups/SettingsSection.svelte";
  import ScheduleSettings from "../components/backups/ScheduleSettings.svelte";
  import PlaceSettings from "../components/backups/PlaceSettings.svelte";
  import KeptSettings from "../components/backups/KeptSettings.svelte";
  import EncryptionSettings from "../components/backups/EncryptionSettings.svelte";
  import OtherRestore from "../components/backups/OtherRestore.svelte";

  let { backups, onOpenRestoreBackupModal, onOpenRecoverSite, onExecuteRestoreArchive, onRestoreSnapshot, onTriggerPortionBackup } = $props();

  // an instance below the ELN version chemOrc manages can be backed up and
  // restored, not set up: its settings answer with the need to upgrade
  const locked = $derived(!!$selectedInstanceUpgradeRequired);
  const keptUnsaved = $derived(["snapshot", "archive"].some((kind) => placesOf(backups, kind, locked).some((p) => backups.keptUnsaved(p))));

  let tab = $state("snapshot");
  let open = $state({ schedule: false, places: false, kept: false, encryption: false });

  // the link of a warning: open the setting, or show the list, and go there
  async function goto({ section, tab: kind }) {
    if (section) open[section] = true;
    else tab = kind;
    await tick();
    const target = section ? document.querySelector(`#settings-${section} > summary`) : document.getElementById("tab-" + kind);
    target?.focus();
    target?.scrollIntoView?.({ block: "nearest" });
  }
</script>

<div class="backups-page">
  {#if !backups.backupScheduleSupported}
    <div class="alert alert-warning">
      <strong>Notice:</strong> Backup scheduling is not available on this system (no crontab or Task Scheduler). Configure automatic backups with your own scheduler.
    </div>
  {/if}

  <BackupStatus {backups} ongoto={goto} />
  <BackupNow {backups} {onTriggerPortionBackup} />
  <BackupList {backups} bind:tab {onRestoreSnapshot} {onExecuteRestoreArchive} />

  <SettingsSection id="settings-schedule" title="Schedule" present={scheduleSummary(backups)} unsaved={backups.scheduleUnsaved} bind:open={open.schedule}>
    <ScheduleSettings {backups} />
  </SettingsSection>
  <SettingsSection id="settings-places" title="Where they are kept" present={placesSummary(backups, locked)} bind:open={open.places}>
    <PlaceSettings {backups} />
  </SettingsSection>
  <SettingsSection id="settings-kept" title="How long they are kept" present={keptSummary(backups, locked)} unsaved={keptUnsaved} bind:open={open.kept}>
    <KeptSettings {backups} />
  </SettingsSection>
  <SettingsSection id="settings-encryption" title="Encryption" present={encryptionSummary(backups, locked)} bind:open={open.encryption}>
    <EncryptionSettings {backups} />
  </SettingsSection>

  <OtherRestore {backups} {onOpenRestoreBackupModal} {onOpenRecoverSite} />
</div>

<style>
  .backups-page {
    display: flex;
    flex-direction: column;
    gap: 16px;
  }
  .backups-page :global(.card) {
    padding: 16px 20px;
    border: 1px solid var(--dc-line);
    border-radius: var(--radius-lg);
    background: var(--dc-panel);
    scroll-margin-top: 16px;
  }
  .backups-page :global(.section-title) {
    margin: 0;
    color: var(--dc-ink);
    font-size: 18px;
    font-weight: 600;
  }
  .backups-page :global(.note-text) {
    margin: 4px 0 0;
    color: var(--dc-mut);
    font-size: 12px;
  }
  .backups-page :global(.muted) {
    color: var(--dc-mut);
  }
  .backups-page :global(.warn-text) {
    color: var(--dc-warn);
  }
  .backups-page :global(.mono) {
    font-family: monospace;
  }
  .backups-page :global(.pill) {
    padding: 2px 8px;
    border-radius: 12px;
    font-size: 11px;
  }
  .backups-page :global(.link-button) {
    padding: 0;
    border: 0;
    background: none;
    color: var(--dc-accent);
    font-size: 13px;
    text-decoration: underline;
    cursor: pointer;
  }
</style>
