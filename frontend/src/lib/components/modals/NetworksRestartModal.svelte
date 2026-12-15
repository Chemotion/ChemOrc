<script>
  import { modal } from "../../util/modal.js";

  let {
    instanceActions,
    selectedInstance,
    showNetworksRestartModal = $bindable(),
  } = $props();
</script>

<!-- Restart offer after the networks changed while the instance runs (the
     CLI asks the same; its containers join the new networks only when they
     are created again). -->
{#if showNetworksRestartModal}
  <div class="modal-backdrop">
    <div class="modal-card" use:modal>
      <div class="modal-header">
        <h2>Restart Instance to Apply the Networks</h2>
        <button class="modal-close" aria-label="Close dialog" on:click={() => (showNetworksRestartModal = false)}>&times;</button>
      </div>
      <div class="modal-body">
        <p>
          The networks of <strong class="instance-name">{selectedInstance}</strong> changed while it runs. Its services join
          them when they start again. Restart it now?
        </p>
      </div>
      <div class="modal-footer">
        <button type="button" class="btn btn-neutral" on:click={() => (showNetworksRestartModal = false)}>Not Now</button>
        <button
          type="button"
          class="btn btn-start"
          on:click={() => {
            showNetworksRestartModal = false;
            instanceActions.performAction("restart");
          }}>Restart Now</button
        >
      </div>
    </div>
  </div>
{/if}
