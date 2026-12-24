<script>
  import { modal } from "../../util/modal.js";

  let {
    duplicateName = $bindable(),
    instanceActions,
    loading,
    selectedInstance,
    showDuplicateModal = $bindable(),
  } = $props();
</script>

<!-- Duplicate Instance Modal -->
{#if showDuplicateModal}
  <div class="modal-backdrop">
    <div class="modal-card" use:modal>
      <div class="modal-header">
        <h2>Duplicate Instance: <span class="instance-name">{selectedInstance}</span></h2>
        <button class="modal-close" aria-label="Close dialog" onclick={() => (showDuplicateModal = false)}>&times;</button>
      </div>
      <form onsubmit={(e) => { e.preventDefault(); instanceActions.executeDuplicateInstance(); }}>
        <div class="modal-body">
          <div class="form-group">
            <label for="dup-name">New Duplicate Instance Name</label>
            <input
              id="dup-name"
              type="text"
              bind:value={duplicateName}
              placeholder="e.g. clone-eln"
              required
            />
          </div>
        </div>
        <div class="modal-footer">
          <button type="button" class="btn btn-neutral" onclick={() => (showDuplicateModal = false)}>Cancel</button>
          <button type="submit" class="btn btn-start" disabled={loading}>Duplicate</button>
        </div>
      </form>
    </div>
  </div>
{/if}
