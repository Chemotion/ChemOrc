<script>
  import { modal } from "../../util/modal.js";

  let {
    instanceActions,
    selectedConfigName,
    selectedInstance,
    showConfigEditorModal = $bindable(),
    showConfigRestartConfirmModal = $bindable(),
  } = $props();
</script>

<!-- 12b. Restart-to-apply Confirm Modal, offered after a config change
     (a key, a saved file or a restored image's file) while the instance was
     running. Reuses the
     same terminal-log streaming overlay as every other instance action via
     instanceActions.performAction("restart") — see instance-actions.js. -->
{#if showConfigRestartConfirmModal}
  <div class="modal-backdrop">
    <div class="modal-card" use:modal>
      <div class="modal-header">
        <h2>Restart Instance to Apply Changes</h2>
        <button
          class="modal-close" aria-label="Close dialog"
          on:click={() => (showConfigRestartConfirmModal = false)}
          >&times;</button
        >
      </div>
      <div class="modal-body">
        <p>
          The configuration for <strong>{selectedConfigName}</strong> changed and
          <strong class="instance-name">{selectedInstance}</strong> is currently running. Restart it now
          to apply the change?
        </p>
      </div>
      <div class="modal-footer">
        <button
          type="button"
          class="btn btn-neutral"
          on:click={() => (showConfigRestartConfirmModal = false)}>Not Now</button
        >
        <button
          type="button"
          class="btn btn-start"
          on:click={() => {
            showConfigRestartConfirmModal = false;
            showConfigEditorModal = false;
            instanceActions.performAction("restart");
          }}>Restart Now</button
        >
      </div>
    </div>
  </div>
{/if}
