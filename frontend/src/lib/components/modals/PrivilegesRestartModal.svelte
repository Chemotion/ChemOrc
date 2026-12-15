<script>
  import { modal } from "../../util/modal.js";

  let {
    instanceActions,
    selectedInstance,
    showPrivilegesRestartModal = $bindable(),
  } = $props();
</script>

<!-- Restart offer after the privileges changed while the instance runs
     (the CLI asks the same; its containers take the new privileges only
     when they are created again). -->
{#if showPrivilegesRestartModal}
  <div class="modal-backdrop">
    <div class="modal-card" use:modal>
      <div class="modal-header">
        <h2>Restart Instance to Apply the Privileges</h2>
        <button class="modal-close" aria-label="Close dialog" on:click={() => (showPrivilegesRestartModal = false)}>&times;</button>
      </div>
      <div class="modal-body">
        <p>
          The privileges of <strong class="instance-name">{selectedInstance}</strong> changed while it runs. Its services take
          them when they start again. Restart it now?
        </p>
      </div>
      <div class="modal-footer">
        <button type="button" class="btn btn-neutral" on:click={() => (showPrivilegesRestartModal = false)}>Not Now</button>
        <button
          type="button"
          class="btn btn-start"
          on:click={() => {
            showPrivilegesRestartModal = false;
            instanceActions.performAction("restart");
          }}>Restart Now</button
        >
      </div>
    </div>
  </div>
{/if}
