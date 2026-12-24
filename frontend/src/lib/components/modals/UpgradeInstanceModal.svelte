<script>
  import { modal } from "../../util/modal.js";
  import ComposeSourcePicker from "../ComposeSourcePicker.svelte";

  let {
    instanceActions,
    loading,
    selectedInstance,
    showUpgradeModal = $bindable(),
    upgradeAction = $bindable(),
    upgradeStartAfter = $bindable(),
    upgradeTakeSnapshot = $bindable(),
    upgradeUse = $bindable(),
  } = $props();
</script>

<!-- Upgrade Instance Modal -->
{#if showUpgradeModal}
  <div class="modal-backdrop">
    <div class="modal-card" use:modal>
      <div class="modal-header">
        <h2>Upgrade Instance: <span class="instance-name">{selectedInstance}</span></h2>
        <button class="modal-close" aria-label="Close dialog" onclick={() => (showUpgradeModal = false)}>&times;</button>
      </div>
      <form onsubmit={(e) => { e.preventDefault(); instanceActions.executeUpgradeInstance(); }}>
        <div class="modal-body">
          <ComposeSourcePicker purpose="upgrade" instance={selectedInstance} bind:value={upgradeUse} />
          <div class="form-group">
            <label for="upgrade-action">Action</label>
            <select
              id="upgrade-action"
              bind:value={upgradeAction}
              style="width: 100%;"
            >
              <option value="all">Download and upgrade now</option>
              <option value="prepare">Prepare: download and take a snapshot, upgrade later</option>
              <option value="upgrade-only">Upgrade now (prepared earlier)</option>
              <option value="pull-only">Download only</option>
            </select>
            <small style="color: var(--text-muted); display: block; margin-top: 4px;">
              Staged upgrades let you prepare in advance and upgrade during a maintenance window.
            </small>
          </div>
          {#if upgradeAction === "all"}
            <label class="check">
              <input type="checkbox" bind:checked={upgradeTakeSnapshot} />
              Take a snapshot first
            </label>
            {#if !upgradeTakeSnapshot}
              <small style="color: var(--text-muted); display: block; margin: -4px 0 8px 0;">
                Without a snapshot there is no way back through chemOrc if the upgrade goes wrong: snapshots of an ELN 3 instance can't be restored by it.
              </small>
            {/if}
          {/if}
          <label class="check">
            <input type="checkbox" bind:checked={upgradeStartAfter} disabled={upgradeAction === "prepare" || upgradeAction === "pull-only"} />
            Start the instance after upgrading
          </label>
        </div>
        <div class="modal-footer">
          <button type="button" class="btn btn-neutral" onclick={() => (showUpgradeModal = false)}>Cancel</button>
          <button type="submit" class="btn btn-start" disabled={loading}>
            {upgradeAction === "all" ? "Upgrade" : upgradeAction === "prepare" ? "Prepare" : upgradeAction === "upgrade-only" ? "Upgrade (prepared)" : "Pull Image"}
          </button>
        </div>
      </form>
    </div>
  </div>
{/if}
