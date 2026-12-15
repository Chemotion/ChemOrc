<script>
  import { modal } from "../../util/modal.js";

  let {
    destructiveConfirmText = $bindable(),
    destructiveDryRun = $bindable(),
    instanceActions,
    selectedInstance,
    showResetConfirmModal = $bindable(),
  } = $props();
</script>

<!-- 3. Reset the ELN's code: confirm modal -->
{#if showResetConfirmModal}
  <div class="modal-backdrop">
    <div class="modal-card modal-danger" use:modal>
      <div class="modal-header">
        <h2>Confirm Reset</h2>
        <button
          class="modal-close" aria-label="Close dialog"
          on:click={() => (showResetConfirmModal = false)}>&times;</button
        >
      </div>
      <div class="modal-body">
        <p>
          You are about to reset the ELN's code (the app volume) of instance <strong class="instance-name"
            >{selectedInstance}</strong
          >.
        </p>
        <p class="warning-text">
          This removes the app volume (the ELN's code) and any patches added to it;
          it is created again from the ELN's image the next time the instance
          starts. The database, attachments, spectra, settings and backups are
          kept. The instance must be off.
        </p>
        <div class="form-group">
          <label for="reset-confirm-name">Type <strong class="instance-name">{selectedInstance}</strong> to confirm</label>
          <input
            id="reset-confirm-name"
            type="text"
            bind:value={destructiveConfirmText}
            placeholder={selectedInstance}
            autocomplete="off"
            style="width: 100%; padding: 8px; border-radius: 4px; background: var(--bg-tertiary); border: 1px solid var(--border-color); color: var(--text-color);"
          />
        </div>
        <label class="check" style="margin-top: 8px;">
          <input type="checkbox" bind:checked={destructiveDryRun} />
          Preview only (dry-run): show what would be done without doing it
        </label>
      </div>
      <div class="modal-footer">
        <button
          type="button"
          class="btn btn-neutral"
          on:click={() => (showResetConfirmModal = false)}>Cancel</button
        >
        <button
          type="button"
          class="btn btn-delete"
          disabled={!destructiveDryRun && destructiveConfirmText !== selectedInstance}
          on:click={() => instanceActions.resetInstance()}
          >{destructiveDryRun ? "Preview Reset" : "Reset now"}</button
        >
      </div>
    </div>
  </div>
{/if}
