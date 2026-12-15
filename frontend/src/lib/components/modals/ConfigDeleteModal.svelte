<script>
  import { modal } from "../../util/modal.js";

  let {
    selectedConfigName,
    selectedInstance,
    servicesConfigsController,
    showConfigDeleteConfirmModal = $bindable(),
    showConfigRestartConfirmModal = $bindable(),
  } = $props();
</script>

<!-- 12. Delete Configuration Confirm Modal -->
{#if showConfigDeleteConfirmModal}
  <div class="modal-backdrop">
    <div class="modal-card modal-danger" use:modal>
      <div class="modal-header">
        <h2>Restore the Image's File</h2>
        <button
          class="modal-close" aria-label="Close dialog"
          on:click={() => (showConfigDeleteConfirmModal = false)}
          >&times;</button
        >
      </div>
      <div class="modal-body">
        <p>
          Give <strong class="instance-name">{selectedInstance}</strong> the eln image's own <strong
            >{selectedConfigName}</strong
          > back?
        </p>
        <p class="warning-text">
          The instance's copy (with every change made to it) is removed, and the
          image's file is written back into the instance's app volume. The ELN
          reads it at its next start.
        </p>
      </div>
      <div class="modal-footer">
        <button
          type="button"
          class="btn btn-neutral"
          on:click={() => (showConfigDeleteConfirmModal = false)}>Cancel</button
        >
        <button
          type="button"
          class="btn btn-delete"
          on:click={async () => {
            const res = await servicesConfigsController.executeDeleteConfig(selectedInstance, selectedConfigName);
            if (res && res.changed && res.wasRunning) {
              showConfigRestartConfirmModal = true;
            }
          }}>Restore</button
        >
      </div>
    </div>
  </div>
{/if}
