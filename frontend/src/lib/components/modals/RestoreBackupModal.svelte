<script>
  import { modal } from "../../util/modal.js";
  import AddressField from "../AddressField.svelte";

  let {
    instanceActions,
    loading,
    restoreAccessAddress = $bindable(),
    restoreDBFile = $bindable(),
    restoreDataFile = $bindable(),
    restoreExternalFile = $bindable(),
    restoreGivenName = $bindable(),
    restorePort = $bindable(),
    showRestoreBackupModal = $bindable(),
  } = $props();
  let addressOk = $state(false);

  // Enter submits like the button: not while it is disabled
  function submit() {
    if (loading || !addressOk) return;
    instanceActions.executeRestoreInstance();
  }
</script>

<!-- Restore Backup Modal -->
{#if showRestoreBackupModal}
  <div class="modal-backdrop">
    <div class="modal-card" use:modal style="max-width: 600px;">
      <div class="modal-header">
        <h2>Restore Instance from Backup</h2>
        <button class="modal-close" aria-label="Close dialog" onclick={() => (showRestoreBackupModal = false)}>&times;</button>
      </div>
      <form onsubmit={(e) => { e.preventDefault(); submit(); }}>
        <div class="modal-body" style="display: flex; flex-direction: column; gap: 16px;">
          <div class="form-group">
            <label for="restore-given-name">New Instance Name</label>
            <input
              id="restore-given-name"
              type="text"
              bind:value={restoreGivenName}
              placeholder="e.g. restored-eln"
              required
            />
          </div>
          <div class="form-group">
            <label for="restore-address">Access Address</label>
            <AddressField id="restore-address" bind:value={restoreAccessAddress} bind:valid={addressOk} required />
          </div>
          <div class="form-group">
            <label for="restore-port">Port (Optional)</label>
            <input
              id="restore-port"
              type="text"
              bind:value={restorePort}
              placeholder="e.g. 4002"
            />
          </div>
          <div class="form-group">
            <label for="restore-db-file">Database Backup File (Absolute path)</label>
            <input
              id="restore-db-file"
              type="text"
              bind:value={restoreDBFile}
              placeholder="e.g. /home/user/backups/db-backup.sql.gz"
              required
            />
          </div>
          <div class="form-group">
            <label for="restore-data-file">Data Backup File (Absolute path)</label>
            <input
              id="restore-data-file"
              type="text"
              bind:value={restoreDataFile}
              placeholder="e.g. /home/user/backups/data-backup.tar.gz"
              required
            />
          </div>
          <div class="form-group">
            <label for="restore-external-file">Instance Folder Archive (Optional, Absolute path; default: the .folder.tar.gz next to the dump)</label>
            <input
              id="restore-external-file"
              type="text"
              bind:value={restoreExternalFile}
              placeholder="e.g. /home/user/backups/external-backup.tar.gz"
            />
            <small>Restores the shared/services configuration folders (SciFinder/Indigo settings, license files, ...) alongside the database and data.</small>
          </div>
        </div>
        <div class="modal-footer">
          <button type="button" class="btn btn-neutral" onclick={() => (showRestoreBackupModal = false)}>Cancel</button>
          <button type="submit" class="btn btn-start" disabled={loading || !addressOk}>Restore & Create</button>
        </div>
      </form>
    </div>
  </div>
{/if}
