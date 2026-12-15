<script>
  import { modal } from "../../util/modal.js";
  import { createEventDispatcher } from "svelte";
  import OperationProgress from "../OperationProgress.svelte";
  import ComposeSourcePicker from "../ComposeSourcePicker.svelte";

  const dispatch = createEventDispatcher();

  export let show = false;
  export let loading = false;
  export let progress; // what the running operation does
  export let showTerminalLogs = false;
  export let terminalOutput = [];

  let newInstanceName = "";
  let newInstanceAddress = "http://localhost";
  let newInstancePort = "";
  // the compose file ("use"): from ComposeSourcePicker, "embedded" by default
  let newInstanceUse = "embedded";

  // closed: the next opening starts empty
  $: if (!show) {
    newInstanceName = "";
    newInstanceAddress = "http://localhost";
    newInstancePort = "";
    newInstanceUse = "embedded";
  }

  function handleSubmit() {
    if (!newInstanceName.trim()) return;
    dispatch("create", {
      name: newInstanceName,
      address: newInstanceAddress,
      port: newInstancePort,
      use: newInstanceUse
    });
  }

  function handleClose() {
    dispatch("close");
  }
</script>

{#if show}
  <div class="modal-backdrop">
    <div class="modal-card" use:modal>
      <div class="modal-header">
        <h2>Configure New Instance</h2>
        {#if !loading}
          <button
            class="modal-close" aria-label="Close dialog"
            on:click={handleClose}>&times;</button
          >
        {/if}
      </div>
      {#if showTerminalLogs}
        <div class="modal-body">
          <div
            class="terminal-logs"
            style="background: #121214; color: #a9b1d6; font-family: monospace; font-size: 12px; padding: 14px; border-radius: var(--radius-md); border: 1px solid var(--border-color); height: 320px; overflow-y: auto; white-space: pre-wrap; margin-bottom: 8px; box-shadow: inset 0 2px 8px rgba(0,0,0,0.5);"
          >
            {#each terminalOutput as line}
              <div style="line-height: 1.5; border-bottom: 1px solid rgba(255,255,255,0.02); padding: 2px 0;">
                {line}
              </div>
            {/each}
            {#if loading && terminalOutput.length === 0}
              <div style="color: var(--text-secondary); font-style: italic;">
                Initializing instance builder...
              </div>
            {/if}
          </div>
        </div>
        <div
          class="modal-footer"
          style="justify-content: space-between; align-items: center;"
        >
          <div style="display: flex; align-items: center; gap: 8px;">
            {#if loading}
              <span
                class="pulse-dot"
                style="background-color: var(--color-primary);"
              ></span>
              <OperationProgress {progress} line fallback="Creating the instance…" />
            {:else}
              <span
                style="font-size: 13px; color: var(--color-danger); font-weight: 600;"
                >Creation failed</span
              >
            {/if}
          </div>
          {#if !loading}
            <button
              type="button"
              class="btn btn-neutral"
              on:click={handleClose}
            >
              Close
            </button>
          {/if}
        </div>
      {:else}
        <form on:submit|preventDefault={handleSubmit}>
          <div class="modal-body">
            <div class="form-group">
              <label for="new-inst-name">Instance Name</label>
              <input
                id="new-inst-name"
                type="text"
                bind:value={newInstanceName}
                placeholder="e.g. production-eln"
                required
              />
            </div>
            <div class="form-group">
              <label for="new-inst-addr">Web Access Address</label>
              <input
                id="new-inst-addr"
                type="text"
                bind:value={newInstanceAddress}
                placeholder="e.g. http://localhost or http://eln.example.org"
                required
              />
            </div>
            <div class="form-group">
              <label for="new-inst-port">Custom Port (Optional)</label>
              <input
                id="new-inst-port"
                type="number"
                bind:value={newInstancePort}
                placeholder="e.g. 4001 (leave empty for auto-assign)"
                min="1"
                max="65535"
              />
            </div>
            <ComposeSourcePicker purpose="new" bind:value={newInstanceUse} />
          </div>
          <div class="modal-footer">
            <button
              type="button"
              class="btn btn-neutral"
              on:click={handleClose}>Cancel</button
            >
            <button type="submit" class="btn btn-start" disabled={loading}
              >Create</button
            >
          </div>
        </form>
      {/if}
    </div>
  </div>
{/if}
