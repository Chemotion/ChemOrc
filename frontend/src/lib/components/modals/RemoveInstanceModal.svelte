<script>
  import { modal } from "../../util/modal.js";
  import { fetchChosenFolders, keptFolderLines } from "../../util/backup-folder.js";

  let {
    destructiveConfirmText = $bindable(),
    destructiveDryRun = $bindable(),
    instanceActions,
    removeForce = $bindable(),
    selectedInstance,
    showRemoveInstanceConfirmModal = $bindable(),
    backendUrl = "",
  } = $props();

  // the folders chosen for its backups, named as kept
  let keptLines = $state([]);
  $effect(() => {
    keptLines = [];
    if (!showRemoveInstanceConfirmModal || !selectedInstance) return;
    const name = selectedInstance;
    fetchChosenFolders(backendUrl, name).then((folders) => {
      if (name === selectedInstance) keptLines = keptFolderLines(folders);
    });
  });
</script>

<!-- 4. Remove Instance Confirm Modal -->
{#if showRemoveInstanceConfirmModal}
  <div class="modal-backdrop">
    <div class="modal-card modal-danger" use:modal>
      <div class="modal-header">
        <h2>Confirm Delete</h2>
        <button
          class="modal-close" aria-label="Close dialog"
          on:click={() => (showRemoveInstanceConfirmModal = false)}
          >&times;</button
        >
      </div>
      <div class="modal-body">
        <p>
          Are you sure you want to permanently delete instance <strong class="instance-name"
            >{selectedInstance}</strong
          >?
        </p>
        <p class="warning-text">
          This will remove all files, settings, databases, and Docker
          images/containers associated with this name.
        </p>
        <p id="remove-kept-backups">
          Its backups are kept: those in its folder are moved to
          <code>instances/&lt;name&gt;.removed-&lt;date&gt;/</code>.
          {keptLines.join(" ")}
        </p>
        <div class="form-group">
          <label for="remove-confirm-name">Type <strong class="instance-name">{selectedInstance}</strong> to confirm</label>
          <input
            id="remove-confirm-name"
            type="text"
            bind:value={destructiveConfirmText}
            placeholder={selectedInstance}
            autocomplete="off"
            style="width: 100%; padding: 8px; border-radius: 4px; background: var(--bg-tertiary); border: 1px solid var(--border-color); color: var(--text-color);"
          />
        </div>
        <label class="check" style="margin-top: 8px;">
          <input type="checkbox" bind:checked={removeForce} />
          Force: kill running containers first (needed if the instance is Up)
        </label>
        <label class="check" style="margin-top: 4px;">
          <input type="checkbox" bind:checked={destructiveDryRun} />
          Preview only (dry-run): show what would be done without doing it
        </label>
      </div>
      <div class="modal-footer">
        <button
          type="button"
          class="btn btn-neutral"
          on:click={() => (showRemoveInstanceConfirmModal = false)}
          >Cancel</button
        >
        <button
          type="button"
          class="btn btn-delete"
          disabled={!destructiveDryRun && destructiveConfirmText !== selectedInstance}
          on:click={() => instanceActions.removeInstance()}
          >{destructiveDryRun ? "Preview Removal" : "Remove Permanently"}</button
        >
      </div>
    </div>
  </div>
{/if}
