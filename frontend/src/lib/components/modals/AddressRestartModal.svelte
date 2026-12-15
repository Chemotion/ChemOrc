<script>
  import { modal } from "../../util/modal.js";

  let {
    instanceActions,
    selectedInstance,
    showAddressRestartModal = $bindable(),
  } = $props();
</script>

<!-- Restart offer after the address changed while the instance runs (the
     CLI asks the same; the instance reads its PUBLIC_URL when it starts). -->
{#if showAddressRestartModal}
  <div class="modal-backdrop">
    <div class="modal-card" use:modal>
      <div class="modal-header">
        <h2>Restart Instance to Use the New Address</h2>
        <button class="modal-close" aria-label="Close dialog" on:click={() => (showAddressRestartModal = false)}>&times;</button>
      </div>
      <div class="modal-body">
        <p>
          The address of <strong class="instance-name">{selectedInstance}</strong> changed while it runs. It reads the new address
          when it starts again. Restart it now?
        </p>
      </div>
      <div class="modal-footer">
        <button type="button" class="btn btn-neutral" on:click={() => (showAddressRestartModal = false)}>Not Now</button>
        <button
          type="button"
          class="btn btn-start"
          on:click={() => {
            showAddressRestartModal = false;
            instanceActions.performAction("restart");
          }}>Restart Now</button
        >
      </div>
    </div>
  </div>
{/if}
