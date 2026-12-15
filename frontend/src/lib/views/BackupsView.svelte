<script>
  import { selectedInstance, selectedInstanceRetired, loading } from "../state/app-state.js";
  import DataState from "../components/DataState.svelte";
  import ArchiveLocationFields from "../components/ArchiveLocationFields.svelte";
  import ErrorText from "../components/ErrorText.svelte";
  import { describePlace, isElsewhere } from "../util/archive-location.js";

  let { backups, onOpenRestoreBackupModal, onOpenRecoverSite, onExecuteRestoreArchive, onTriggerPortionBackup } = $props();

  // where the archives are kept: the controller and its state (archive-location.js)
  const location = $derived(backups.archiveLocation);
  const where = $derived(location.state);
</script>

{#if !$selectedInstance}
  <div class="panel" style="padding: 20px;">
    <div class="empty-state">
      <p>No instance selected. Choose an instance in the picker at the top, or create a new one.</p>
    </div>
  </div>
{:else}
<div class="backups-page-layout">
  <div class="backups-grid">
    <!-- Left Column: Backup Schedule -->
    <div class="panel" style="padding: 20px;">
      <div class="panel-header" style="margin-bottom: 16px; border-bottom: 1px solid var(--border-color, #2d3748); padding-bottom: 10px;">
        <h3 style="margin: 0; font-size: 18px; font-weight: 600;">Backup Schedule Settings</h3>
      </div>

      {#if !backups.backupScheduleSupported}
        <div class="alert alert-warning" style="margin-bottom: 16px; font-size: 14px;">
          <strong>Notice:</strong> Backup scheduling is not available on this system (no crontab or Task Scheduler). Configure automatic backups with your own scheduler.
        </div>
      {/if}

      <div style="display: flex; flex-direction: column; gap: 20px;">
        <!-- Manual Backup & Restore Section -->
        <div class="schedule-section" style="border: 1px solid var(--border-color, #2d3748); padding: 16px; border-radius: 6px; background-color: var(--bg-secondary, #1a202c);">
          <h4 style="margin: 0 0 4px 0; font-size: 15px; font-weight: 600;">Manual Operations</h4>
          <p style="font-size: 12px; margin: 0 0 12px 0; color: var(--text-muted, #a0aec0);">
            A full snapshot holds the database, the data, the instance folder and its settings: what a restore needs. A
            database-only snapshot is a quick dump for manual use; it can't be restored on its own.
          </p>
          <div style="display: flex; gap: 12px; flex-wrap: wrap;">
            <button
              class="btn btn-start"
              style="flex: 1; padding: 10px; font-weight: 600;"
              disabled={$loading || !!$selectedInstanceRetired}
              title="Database, data, the instance folder and its settings: what a restore needs"
              onclick={() => backups.executeBackupInstance()}
            >
              Full Snapshot
            </button>
            {#if onTriggerPortionBackup}
              <button
                class="btn btn-start"
                style="flex: 1; padding: 10px; font-weight: 600;"
                disabled={$loading || !!$selectedInstanceRetired}
                title="A quick database dump for manual use; it can't be restored on its own"
                onclick={() => onTriggerPortionBackup("db")}
              >
                Database Only
              </button>
            {/if}
            <button
              class="btn btn-start"
              style="flex: 1; padding: 10px; font-weight: 600;"
              disabled={$loading}
              title="Make a new instance from backup files (a database dump and a data archive)"
              onclick={() => onOpenRestoreBackupModal()}
            >
              Restore Backup
            </button>
            {#if onOpenRecoverSite}
              <button
                class="btn btn-start"
                style="flex: 1; padding: 10px; font-weight: 600;"
                disabled={$loading}
                title="Rebuild every instance whose backups are in a folder, or at a bucket or server (after a move, or a lost work folder)"
                onclick={() => onOpenRecoverSite()}
              >
                Recover Instances
              </button>
            {/if}
          </div>
        </div>

        <!-- All Instances Section -->
        <div class="schedule-section" id="all-instances-section" style="border: 1px solid var(--border-color, #2d3748); padding: 16px; border-radius: 6px; background-color: var(--bg-secondary, #1a202c);">
          <h4 style="margin: 0 0 4px 0; font-size: 15px; font-weight: 600;">All Instances</h4>
          <p style="font-size: 12px; margin: 0 0 12px 0; color: var(--text-muted, #a0aec0);">Back up every instance in one go, or on one schedule. Retired instances are skipped.</p>
          <div style="display: flex; gap: 12px; margin-bottom: 12px;">
            <button class="btn btn-start" style="flex: 1;" disabled={$loading} onclick={() => backups.runAllInstances("snapshot")}>
              Snapshot All Instances
            </button>
            <button class="btn btn-start" style="flex: 1;" disabled={$loading} onclick={() => backups.runAllInstances("archive")}>
              Archive All Instances
            </button>
          </div>
          <div style="display: flex; gap: 12px; margin-bottom: 12px;">
            <button class="btn btn-delete" style="flex: 1;" disabled={$loading} onclick={() => backups.runAllInstances("prune-snapshot")}>
              Prune Snapshots of All Instances
            </button>
            <button class="btn btn-delete" style="flex: 1;" disabled={$loading} onclick={() => backups.runAllInstances("prune-archive")}>
              Prune Archives of All Instances
            </button>
          </div>
          <DataState
            loading={backups.allScheduleLoading}
            error={backups.allScheduleError}
            empty={!backups.allScheduleLoaded}
            failedText="The schedule of all instances could not be loaded."
            onRetry={() => backups.fetchAllInstancesSchedule()}
          >
            <div class="setting-row" style="margin-bottom: 8px;">
              <label for="all-snapshot-toggle">Daily snapshots of all instances ({backups.dailyWhen("snapshot")})</label>
              <label class="switch">
                <input
                  id="all-snapshot-toggle"
                  type="checkbox"
                  checked={backups.allSchedule.snapshotEnabled}
                  disabled={!backups.backupScheduleSupported || $loading}
                  onchange={(e) => {
                    const wanted = e.target.checked;
                    // the switch shows what is true until the change is saved
                    e.target.checked = backups.allSchedule.snapshotEnabled;
                    backups.setAllInstancesSchedule("snapshot", wanted);
                  }}
                />
                <span class="slider"></span>
              </label>
            </div>
            {#if backups.allSchedule.snapshotEnabled}
              <div class="setting-row" style="margin-bottom: 8px;">
                <label for="all-snapshot-verify" title="Each scheduled snapshot reads itself through right after it is taken (`snapshot --verify`)">Verify the scheduled snapshots of all instances</label>
                <label class="switch">
                  <input
                    id="all-snapshot-verify"
                    type="checkbox"
                    checked={backups.allSchedule.snapshotVerify || false}
                    disabled={!backups.backupScheduleSupported || $loading}
                    onchange={(e) => {
                      const wanted = e.target.checked;
                      e.target.checked = backups.allSchedule.snapshotVerify || false;
                      backups.setAllInstancesSchedule("snapshot-verify", wanted);
                    }}
                  />
                  <span class="slider"></span>
                </label>
              </div>
            {/if}
            <div class="setting-row">
              <label for="all-archive-toggle">Daily archives of all instances ({backups.dailyWhen("archive")})</label>
              <label class="switch">
                <input
                  id="all-archive-toggle"
                  type="checkbox"
                  checked={backups.allSchedule.archiveEnabled}
                  disabled={!backups.backupScheduleSupported || $loading}
                  onchange={(e) => {
                    const wanted = e.target.checked;
                    e.target.checked = backups.allSchedule.archiveEnabled;
                    backups.setAllInstancesSchedule("archive", wanted);
                  }}
                />
                <span class="slider"></span>
              </label>
            </div>
          </DataState>
        </div>

        <!-- The instance's schedule: the sections below show once it is read -->
        {#if !backups.scheduleLoaded}
          <DataState
            loading={backups.scheduleLoading}
            error={backups.scheduleError}
            empty
            emptyText="The schedule has not been read."
            failedText="The schedule could not be loaded."
            onRetry={() => backups.fetchBackupSchedule()}
          />
        {/if}

        {#if backups.scheduleLoaded}
        <!-- Backup Creation Section -->
        <div class="schedule-section" style="border: 1px solid var(--border-color, #2d3748); padding: 16px; border-radius: 6px; background-color: var(--bg-secondary, #1a202c);">
          <h4 style="margin: 0 0 12px 0; font-size: 15px; font-weight: 600;">Backup Creation</h4>
          <div style="display: flex; flex-direction: column; gap: 12px;">
            <div class="setting-row">
              <label for="backup-enabled-toggle">Enable Automatic Backup Creation</label>
              <label class="switch">
                <input
                  id="backup-enabled-toggle"
                  type="checkbox"
                  checked={backups.backupCronEnabled}
                  disabled={!backups.backupScheduleSupported || $loading}
                  onchange={(e) => backups.handleBackupPeriodicityChange(e.target.checked ? "daily" : "disabled")}
                />
                <span class="slider"></span>
              </label>
            </div>

            {#if backups.backupCronEnabled}
              <div style="display: flex; flex-direction: column; gap: 8px; margin-top: 8px;">
                <label for="backup-period-select" style="font-size: 13px; color: var(--text-muted, #a0aec0);">Periodicity:</label>
                <select
                  id="backup-period-select"
                  value={backups.backupPeriodicity}
                  style="width: 100%;"
                  disabled={$loading}
                  onchange={(e) => backups.handleBackupPeriodicityChange(e.target.value)}
                >
                  {#each backups.periodNames("snapshot") as period}
                    <option value={period}>{backups.periodLabel("snapshot", period)}</option>
                  {/each}
                  <option value="custom">Custom (Cron Expression)</option>
                </select>

                <label class="check" title="Each scheduled snapshot reads itself through right after it is taken (`snapshot --verify`)">
                  <input type="checkbox" bind:checked={backups.snapshotVerify} disabled={$loading} />
                  Verify each scheduled snapshot
                </label>

                {#if backups.backupPeriodicity === "custom"}
                  <div style="display: flex; flex-direction: column; gap: 4px; margin-top: 8px;">
                    <label for="backup-cron-expr" style="font-size: 12px; color: var(--text-muted, #a0aec0);">Cron Expression:</label>
                    <input
                      id="backup-cron-expr"
                      type="text"
                      bind:value={backups.backupCronValue}
                      placeholder={"e.g. " + backups.dailyCron("snapshot")}
                      style="padding: 8px; border-radius: 4px; background: var(--bg-tertiary, #2d3748); border: 1px solid var(--border-color, #4a5568); color: var(--text-color, #fff); font-family: monospace;"
                      disabled={$loading}
                    />
                  </div>
                {/if}
              </div>
            {/if}
          </div>
        </div>

        {/if}

        <!-- Where the archives are -->
        <div class="schedule-section" id="archive-location-section" style="border: 1px solid var(--border-color, #2d3748); padding: 16px; border-radius: 6px; background-color: var(--bg-secondary, #1a202c);">
          <h4 style="margin: 0 0 4px 0; font-size: 15px; font-weight: 600;">Where the archives are</h4>
          <DataState
            loading={location.loading}
            error={location.error}
            empty={!where.place}
            emptyText="The place of the archives is not available."
            failedText="The place of the archives could not be loaded."
            onRetry={() => location.fetchPlace()}
          >
            <div style="display: flex; flex-direction: column; gap: 8px; font-size: 13px;">
              <div id="archive-location-now">
                {#if where.place.location}<code>{describePlace(where.place)}</code>{:else}{describePlace(where.place)}{/if}
              </div>
              {#if where.place.problem}
                <span class="danger-text" id="archive-location-problem">{where.place.problem}</span>
              {/if}
              {#if where.place.folderArchives}
                <p style="font-size: 12px; margin: 0; color: var(--text-muted, #a0aec0);">
                  Older archives are still in <code>{where.place.folder}</code>; they are not listed here.
                </p>
              {/if}
              {#if !where.open}
                <div style="display: flex; gap: 8px; flex-wrap: wrap;">
                  <button class="btn btn-apply" disabled={$loading} onclick={() => location.openForm()}>Change</button>
                  {#if isElsewhere(where.place)}
                    <button class="btn btn-neutral" disabled={$loading} onclick={() => location.local()}>Keep them in the instance's folder again</button>
                  {/if}
                </div>
              {:else}
                <ArchiveLocationFields {where} place={where.place} onselectscheme={(scheme) => location.selectScheme(scheme)} onkeyfile={(text) => location.readKeyFile(text)} />
                {#if where.result}
                  <div id="archive-location-result" role={where.result.ok ? "status" : "alert"}>
                    {#if where.result.ok}<div class="alert alert-success">{where.result.text}</div>{:else}<span class="danger-text"><ErrorText text={where.result.text} /></span>{/if}
                  </div>
                {/if}
                {#if where.takeOver}
                  <div id="archive-location-takeover" class="alert alert-warning" role="alert" style="flex-direction: column; align-items: flex-start;">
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
        </div>

        <!-- Snapshot Encryption Section -->
        <div class="schedule-section" id="backup-encryption-section" style="border: 1px solid var(--border-color, #2d3748); padding: 16px; border-radius: 6px; background-color: var(--bg-secondary, #1a202c);">
          <h4 style="margin: 0 0 4px 0; font-size: 15px; font-weight: 600;">Snapshot Encryption</h4>
          <p style="font-size: 12px; margin: 0 0 12px 0; color: var(--text-muted, #a0aec0);">
            Encrypts new snapshot sets with age. Restic archives are always encrypted by restic.
          </p>
          <DataState
            loading={backups.encryptionLoading}
            error={backups.encryptionError}
            empty={!backups.encryption}
            emptyText="Not available."
            failedText="The encryption could not be loaded."
            onRetry={() => backups.fetchBackupEncryption()}
          >
            <div style="display: flex; flex-direction: column; gap: 8px; font-size: 13px;">
              <div>
                Status:
                {#if backups.encryption.enabled}
                  <span class="badge badge-success" style="font-size: 11px; padding: 2px 8px; border-radius: 12px;">ON</span>
                {:else}
                  <span class="badge" style="font-size: 11px; padding: 2px 8px; border-radius: 12px;">OFF</span>
                {/if}
              </div>
              {#if backups.encryption.keyId}
                <div>
                  Key: <code>{backups.encryption.keyId}</code>
                  {#if backups.encryption.keyStored}
                    (stored in <code>{backups.encryption.keyPath}</code>)
                  {:else}
                    <span class="danger-text">(not on this machine)</span>
                  {/if}
                </div>
              {/if}
              <p class="danger-text" id="backup-key-loss-warning" style="font-size: 12px; margin: 4px 0;">{backups.encryption.warning}</p>
              <p style="font-size: 12px; margin: 0; color: var(--text-muted, #a0aec0);">
                Copy the key with <code>chemorc instance backup encryption key export</code>; it is never sent to the browser.
              </p>
              <div style="display: flex; gap: 8px; flex-wrap: wrap;">
                {#if backups.encryption.enabled}
                  <button class="btn btn-apply" disabled={$loading} onclick={() => backups.setBackupEncryption(false)}>Turn off</button>
                  <button class="btn btn-apply" disabled={$loading} onclick={() => backups.setBackupEncryption(true, true)}>New key</button>
                {:else}
                  <button class="btn btn-apply" disabled={$loading} onclick={() => backups.setBackupEncryption(true)}>Turn on</button>
                {/if}
              </div>
            </div>
          </DataState>
        </div>

        {#if backups.scheduleLoaded}
        <!-- Backup Pruning Section -->
        <div class="schedule-section" style="border: 1px solid var(--border-color, #2d3748); padding: 16px; border-radius: 6px; background-color: var(--bg-secondary, #1a202c);">
          <h4 style="margin: 0 0 12px 0; font-size: 15px; font-weight: 600;">Backup Pruning (Retention Cleanup)</h4>
          <div style="display: flex; flex-direction: column; gap: 12px;">
            <div class="setting-row">
              <label for="prune-enabled-toggle">Enable Automatic Backup Pruning</label>
              <label class="switch">
                <input
                  id="prune-enabled-toggle"
                  type="checkbox"
                  checked={backups.pruneCronEnabled}
                  disabled={!backups.backupScheduleSupported || $loading}
                  onchange={(e) => backups.handlePrunePeriodicityChange(e.target.checked ? "daily" : "disabled")}
                />
                <span class="slider"></span>
              </label>
            </div>

            {#if backups.pruneCronEnabled}
              <div style="display: flex; flex-direction: column; gap: 8px; margin-top: 8px;">
                <label for="prune-period-select" style="font-size: 13px; color: var(--text-muted, #a0aec0);">Periodicity:</label>
                <select
                  id="prune-period-select"
                  value={backups.prunePeriodicity}
                  style="width: 100%;"
                  disabled={$loading}
                  onchange={(e) => backups.handlePrunePeriodicityChange(e.target.value)}
                >
                  {#each backups.periodNames("prune") as period}
                    <option value={period}>{backups.periodLabel("prune", period)}</option>
                  {/each}
                  <option value="custom">Custom (Cron Expression)</option>
                </select>

                {#if backups.prunePeriodicity === "custom"}
                  <div style="display: flex; flex-direction: column; gap: 4px; margin-top: 8px;">
                    <label for="prune-cron-expr" style="font-size: 12px; color: var(--text-muted, #a0aec0);">Cron Expression:</label>
                    <input
                      id="prune-cron-expr"
                      type="text"
                      bind:value={backups.pruneCronValue}
                      placeholder={"e.g. " + backups.dailyCron("prune")}
                      style="padding: 8px; border-radius: 4px; background: var(--bg-tertiary, #2d3748); border: 1px solid var(--border-color, #4a5568); color: var(--text-color, #fff); font-family: monospace;"
                      disabled={$loading}
                    />
                  </div>
                {/if}
              </div>
            {/if}
          </div>
        </div>

        {/if}

        <!-- Backup Retention Section -->
        <div class="schedule-section" id="backup-retention-section" style="border: 1px solid var(--border-color, #2d3748); padding: 16px; border-radius: 6px; background-color: var(--bg-secondary, #1a202c);">
          <h4 style="margin: 0 0 4px 0; font-size: 15px; font-weight: 600;">What a Prune Keeps</h4>
          <p style="font-size: 12px; margin: 0 0 12px 0; color: var(--text-muted, #a0aec0);">
            Applies to every prune of this instance, scheduled or by hand, to the snapshots and to the restic archives alike. The newest restorable snapshot, and the newest archive, are always kept.
          </p>
          <DataState
            loading={backups.retentionLoading}
            error={backups.retentionError}
            empty={!backups.retentionDraft}
            emptyText="Not available."
            failedText="The retention could not be loaded."
            onRetry={() => backups.fetchBackupRetention()}
          >
            <div style="display: grid; grid-template-columns: 1fr 90px; gap: 8px 12px; align-items: center; font-size: 13px;">
              {#each [
                ["keepDays", "retention-keep-days", "All snapshots of the last … days", 0, 3650],
                ["keepWeekly", "retention-keep-weekly", `Snapshots per week, up to ${backups.retention.weeklyUntilDays} days`, 0, 7],
                ["keepMonthly", "retention-keep-monthly", "Monthly snapshots (one per month)", 0, 1200]
              ] as [key, id, label, min, max] (key)}
                <label for={id}>{label}</label>
                <input
                  {id}
                  type="number"
                  {min}
                  {max}
                  step="1"
                  bind:value={backups.retentionDraft[key]}
                  disabled={$loading}
                  style="padding: 6px 8px; border-radius: 4px; background: var(--bg-tertiary, #2d3748); border: 1px solid var(--border-color, #4a5568); color: var(--text-color, #fff);"
                />
              {/each}
            </div>
            <div style="display: flex; gap: 8px; margin-top: 12px;">
              <button id="btn-save-retention" class="btn btn-save" disabled={$loading} onclick={() => backups.saveBackupRetention()}>Save Retention</button>
              <button class="btn btn-neutral" disabled={$loading} onclick={() => backups.resetRetentionDraft()}>Defaults</button>
            </div>
          </DataState>
        </div>

        {#if backups.scheduleLoaded}
        <!-- Incremental Archive Schedule Section -->
        <div class="schedule-section" style="border: 1px solid var(--border-color, #2d3748); padding: 16px; border-radius: 6px; background-color: var(--bg-secondary, #1a202c);">
          <h4 style="margin: 0 0 4px 0; font-size: 15px; font-weight: 600;">Restic Archives Schedule</h4>
          <p style="font-size: 12px; margin: 0 0 12px 0; color: var(--text-muted, #a0aec0);">One-click schedule incremental backups with sensible defaults.</p>
          <div style="display: flex; flex-direction: column; gap: 12px;">
            <div class="setting-row">
              <label for="archive-enabled-toggle">Enable Daily Archives ({backups.dailyWhen("archive")})</label>
              <label class="switch">
                <input
                  id="archive-enabled-toggle"
                  type="checkbox"
                  checked={backups.archiveCronEnabled}
                  disabled={!backups.backupScheduleSupported || $loading}
                  onchange={(e) => backups.handleArchiveScheduleChange(e.target.checked)}
                />
                <span class="slider"></span>
              </label>
            </div>
          </div>
        </div>

        <!-- Save Changes Button -->
        <button
          id="btn-save-backup-schedule"
          class="btn btn-save"
          style="width: 100%; padding: 12px; font-weight: 600;"
          disabled={!backups.backupScheduleSupported || $loading}
          onclick={() => backups.saveBackupSchedule()}
        >
          Save Schedule Configuration
        </button>
        {/if}
      </div>
    </div>

    <!-- Right Column: Backups List & Pruning -->
    <div class="panel" style="padding: 20px;">
      <div class="panel-header" style="margin-bottom: 16px; border-bottom: 1px solid var(--border-color, #2d3748); padding-bottom: 10px; display: flex; justify-content: space-between; align-items: center;">
        <h3 style="margin: 0; font-size: 18px; font-weight: 600;">Backups & Archives</h3>
        <button
          class="btn btn-neutral btn-sm"
          onclick={() => backups.fetchBackupsList()}
          disabled={$loading}
        >
          Refresh List
        </button>
      </div>

      <!-- Tab Navigation inside Backup panel -->
      <div style="display: flex; gap: 12px; margin-bottom: 16px; border-bottom: 1px solid var(--border-color, #2d3748); padding-bottom: 8px;">
        <button
          class="tab-btn"
          class:active={backups.activeBackupTab === "snapshot"}
          style="background: none; border: none; color: {backups.activeBackupTab === 'snapshot' ? 'var(--color-primary, #3182ce)' : 'var(--text-muted, #a0aec0)'}; font-size: 14px; font-weight: 600; cursor: pointer; padding: 6px 12px; border-radius: 4px; transition: all 0.2s;"
          onclick={() => backups.changeBackupTab("snapshot")}
        >
          Snapshots
        </button>
        <button
          class="tab-btn"
          class:active={backups.activeBackupTab === "archive"}
          style="background: none; border: none; color: {backups.activeBackupTab === 'archive' ? 'var(--color-primary, #3182ce)' : 'var(--text-muted, #a0aec0)'}; font-size: 14px; font-weight: 600; cursor: pointer; padding: 6px 12px; border-radius: 4px; transition: all 0.2s;"
          onclick={() => backups.changeBackupTab("archive")}
        >
          Incremental Archives
        </button>
      </div>

      {#if backups.activeBackupTab === "snapshot"}
        <p style="font-size: 14px; margin-top: 0; color: var(--text-muted, #a0aec0);">
          Existing standard file-based snapshots for instance <strong class="instance-name">{$selectedInstance}</strong>. Pruned backups are deleted permanently based on your retention rules.
        </p>

        <DataState
          loading={backups.snapshotsLoading || (!backups.snapshotsLoaded && !backups.snapshotsError)}
          error={backups.snapshotsError}
          empty={backups.backupsList.length === 0}
          emptyText="No snapshots found in the backups directory."
          failedText="The snapshots could not be loaded."
          onRetry={() => backups.fetchBackupsList()}
        >
          <div
            class="backups-table-wrapper"
            style="margin-top: 10px; max-height: 400px; overflow-y: auto; border: 1px solid var(--border-color, #2d3748); border-radius: 6px;"
          >
            <table
              class="backups-table"
              style="width: 100%; border-collapse: collapse; text-align: left;"
            >
              <thead>
                <tr
                  style="background-color: var(--bg-tertiary, #1a202c); border-bottom: 2px solid var(--border-color, #2d3748);"
                >
                  <th style="padding: 12px; font-size: 13px; font-weight: 600; color: var(--text-muted, #a0aec0);">Snapshot Timestamp</th>
                  <th style="padding: 12px; font-size: 13px; font-weight: 600; color: var(--text-muted, #a0aec0);">ELN Version</th>
                  <th style="padding: 12px; font-size: 13px; font-weight: 600; color: var(--text-muted, #a0aec0);">Status</th>
                  <th style="padding: 12px; font-size: 13px; font-weight: 600; color: var(--text-muted, #a0aec0);">Reason</th>
                  <th style="padding: 12px; font-size: 13px; font-weight: 600; color: var(--text-muted, #a0aec0);">Encryption</th>
                  <th style="padding: 12px; font-size: 13px; font-weight: 600; color: var(--text-muted, #a0aec0);">Verified</th>
                </tr>
              </thead>
              <tbody>
                {#each backups.backupsList as backup}
                  <tr
                    style="border-bottom: 1px solid var(--border-color, #2d3748);"
                    class:row-prune={!backup.keep}
                  >
                    <td style="padding: 12px; font-family: monospace; font-size: 13px;">{backup.timestampStr}</td>
                    <td style="padding: 12px; font-size: 13px;">{backup.elnVersion || "N/A"}</td>
                    <td style="padding: 12px;">
                      {#if backup.keep}
                        <span class="badge badge-success" style="font-size: 11px; padding: 2px 8px; border-radius: 12px;">KEEP</span>
                      {:else}
                        <span class="badge badge-danger" style="font-size: 11px; padding: 2px 8px; border-radius: 12px;">PRUNE</span>
                      {/if}
                    </td>
                    <td style="padding: 12px; font-size: 13px;" class:danger-text={!backup.keep}>{backup.reason}</td>
                    <td style="padding: 12px; font-size: 13px;">
                      {#if backup.encrypted}
                        key <code>{backup.keyId || "?"}</code>
                        {#if !backup.keyPresent}<span class="danger-text"> (key not here)</span>{/if}
                      {:else}
                        plain
                      {/if}
                    </td>
                    <td style="padding: 12px; font-size: 13px;">
                      {#if backup.verified}
                        {#if backup.verified.ok}
                          <span class="badge badge-success" style="font-size: 11px; padding: 2px 8px; border-radius: 12px;">intact</span>
                        {:else}
                          <span class="badge badge-danger" style="font-size: 11px; padding: 2px 8px; border-radius: 12px;">DAMAGED</span>
                          <span class="danger-text">{backup.verified.reason}</span>
                        {/if}
                        <span style="color: var(--text-muted, #a0aec0);">{new Date(backup.verified.time).toLocaleString()}</span>
                      {:else}
                        not verified
                      {/if}
                      <button
                        class="btn btn-neutral btn-sm"
                        style="font-size: 12px; padding: 2px 8px; margin-left: 6px;"
                        disabled={$loading}
                        onclick={() => backups.verifyBackup(backup.timestampStr)}
                      >
                        Verify
                      </button>
                    </td>
                  </tr>
                {/each}
              </tbody>
            </table>
          </div>

          <div style="margin-top: 20px; display: flex; flex-direction: column; gap: 12px;">
            {#if backups.backupsList.some((b) => !b.keep)}
              <div class="alert alert-warning" style="font-size: 14px; margin: 0;">
                  Warning: Cleaning up backups will permanently delete all backup files marked as <strong>PRUNE</strong>.
              </div>
              <button
                type="button"
                class="btn btn-delete"
                id="btn-prune-backups"
                style="width: 100%; padding: 12px; font-weight: 600;"
                disabled={$loading}
                onclick={() => backups.executePruneBackups()}
              >
                Clean Up Snapshots
              </button>
            {:else}
              <p style="color: var(--text-muted, #718096); font-size: 14px; text-align: center; margin: 0; padding: 10px;">
                All snapshots are within the retention limit. Nothing to prune.
              </p>
            {/if}
          </div>
        </DataState>
      {:else}
        <!-- Incremental Archives Tab -->
        <p style="font-size: 14px; margin-top: 0; color: var(--text-muted, #a0aec0);">
          Incremental restic-based archives for instance <strong class="instance-name">{$selectedInstance}</strong>. Incremental backups run efficiently by backing up only modified data.
        </p>

        <div style="margin-bottom: 16px;">
          <button
            class="btn btn-start"
            style="width: 100%; padding: 10px; font-weight: 600;"
            disabled={$loading}
            onclick={() => backups.executeBackupArchive()}
          >
            Create Incremental Archive Now
          </button>
        </div>

        <div id="archive-verification" style="margin-bottom: 16px; display: flex; align-items: center; gap: 12px; font-size: 13px;">
          <button
            class="btn btn-neutral btn-sm"
            style="font-size: 12px; padding: 4px 10px;"
            disabled={$loading}
            onclick={() => backups.verifyBackup("")}
          >
            Verify Archive
          </button>
          {#if backups.archiveVerification}
            {#if backups.archiveVerification.ok}
              <span class="badge badge-success" style="font-size: 11px; padding: 2px 8px; border-radius: 12px;">intact</span>
            {:else}
              <span class="badge badge-danger" style="font-size: 11px; padding: 2px 8px; border-radius: 12px;">DAMAGED</span>
              <span class="danger-text">{backups.archiveVerification.reason}</span>
            {/if}
            <span style="color: var(--text-muted, #a0aec0);">checked {new Date(backups.archiveVerification.time).toLocaleString()}</span>
          {:else if backups.verificationError}
            <span class="danger-text" role="alert">The last check could not be read: {backups.verificationError}</span>
            <button class="btn btn-neutral btn-sm" onclick={() => backups.fetchArchiveVerification()}>Try again</button>
          {:else if backups.verificationLoading}
            <span style="color: var(--text-muted, #a0aec0);" role="status" aria-live="polite">Loading…</span>
          {:else}
            <span style="color: var(--text-muted, #a0aec0);">The archive was never verified.</span>
          {/if}
        </div>

        <DataState
          loading={backups.archivesLoading || (!backups.archivesLoaded && !backups.archivesError)}
          error={backups.archivesError}
          empty={backups.archivesList.length === 0}
          emptyText="No incremental archives found."
          failedText="The archives could not be loaded."
          onRetry={() => backups.fetchBackupsList()}
        >
          <div
            class="backups-table-wrapper"
            style="margin-top: 10px; max-height: 400px; overflow-y: auto; border: 1px solid var(--border-color, #2d3748); border-radius: 6px;"
          >
            <div class="alert alert-warning" id="archive-password-note" style="margin-bottom: 12px; font-size: 13px;">
              The archive is locked with a password kept beside it (<code>archive/restic-password.txt</code> in the
              instance folder) and copied into every snapshot. Keep the password with any copy of the archive you take
              off this machine: without it the archive can't be read.
            </div>
            <table
              class="backups-table"
              style="width: 100%; border-collapse: collapse; text-align: left;"
            >
              <thead>
                <tr
                  style="background-color: var(--bg-tertiary, #1a202c); border-bottom: 2px solid var(--border-color, #2d3748);"
                >
                  <th style="padding: 12px; font-size: 13px; font-weight: 600; color: var(--text-muted, #a0aec0);">Archive ID</th>
                  <th style="padding: 12px; font-size: 13px; font-weight: 600; color: var(--text-muted, #a0aec0);">Created At</th>
                  <th style="padding: 12px; font-size: 13px; font-weight: 600; color: var(--text-muted, #a0aec0);">Hostname</th>
                  <th style="padding: 12px; font-size: 13px; font-weight: 600; color: var(--text-muted, #a0aec0);">Status</th>
                  <th style="padding: 12px; font-size: 13px; font-weight: 600; color: var(--text-muted, #a0aec0);">Reason</th>
                  <th style="padding: 12px; font-size: 13px; font-weight: 600; color: var(--text-muted, #a0aec0); text-align: center;">Actions</th>
                </tr>
              </thead>
              <tbody>
                {#each backups.archivesList as archive}
                  <tr style="border-bottom: 1px solid var(--border-color, #2d3748);" class:row-prune={!archive.keep}>
                    <td style="padding: 12px; font-family: monospace; font-size: 13px; font-weight: 600; color: var(--color-primary, #3182ce);" title={archive.id}>
                      {archive.id.substring(0, 8)}
                    </td>
                    <td style="padding: 12px; font-size: 13px;">
                      {new Date(archive.time).toLocaleString()}
                    </td>
                    <td style="padding: 12px; font-size: 13px; color: var(--text-muted, #a0aec0);">
                      {archive.hostname}
                    </td>
                    <td style="padding: 12px;">
                      {#if archive.keep}
                        <span class="badge badge-success" style="font-size: 11px; padding: 2px 8px; border-radius: 12px;">KEEP</span>
                      {:else}
                        <span class="badge badge-danger" style="font-size: 11px; padding: 2px 8px; border-radius: 12px;">PRUNE</span>
                      {/if}
                    </td>
                    <td style="padding: 12px; font-size: 13px;" class:danger-text={!archive.keep}>{archive.reason}</td>
                    <td style="padding: 12px; text-align: center;">
                      <button
                        class="btn btn-start btn-sm"
                        style="font-size: 12px; padding: 4px 10px;"
                        disabled={$loading}
                        onclick={() => onExecuteRestoreArchive(archive.id)}
                      >
                        Restore
                      </button>
                    </td>
                  </tr>
                {/each}
              </tbody>
            </table>
          </div>

          <div style="margin-top: 20px;">
            <button
              type="button"
              class="btn btn-delete"
              style="width: 100%; padding: 12px; font-weight: 600;"
              disabled={$loading}
              onclick={() => backups.executePruneArchives()}
            >
              Prune Old Archives
            </button>
          </div>
        </DataState>
      {/if}
    </div>
  </div>
</div>
{/if}

<style>
  .backups-grid {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(420px, 1fr));
    gap: 24px;
    align-items: start;
  }
</style>
