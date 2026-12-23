<script>
  import { modal } from "../../util/modal.js";
  import OperationProgress from "../OperationProgress.svelte";
  import { CANCELLED_TEXT } from "../../util/http-error.js";

  let {
    errorMessage,
    // out of the way, the command goes on: the Logs page its hint names is readable
    hidden = false,
    loading,
    operationProgress,
    showNewInstanceModal,
    showTerminalLogs = $bindable(),
    terminalCommandFailed,
    terminalOutput,
  } = $props();
</script>

<!-- 1.5 Command Execution Log Modal -->
{#if showTerminalLogs && !showNewInstanceModal && !hidden}
  <div class="modal-backdrop">
    <div class="modal-card" use:modal style="max-width: 850px; width: 90%;">
      <div class="modal-header">
        <h2>Command Execution Log</h2>
        {#if !loading}
          <button
            class="modal-close" aria-label="Close dialog"
            on:click={() => {
              showTerminalLogs = false;
            }}>&times;</button
          >
        {/if}
      </div>
      <div class="modal-body">
        <div
          class="terminal-logs"
          style="background: #121214; color: #a9b1d6; font-family: monospace; font-size: 12px; padding: 14px; border-radius: var(--radius-md); border: 1px solid var(--border-color); height: 320px; overflow-y: auto; white-space: pre-wrap; margin-bottom: 8px; box-shadow: inset 0 2px 8px rgba(0,0,0,0.5);"
        >
          {#each terminalOutput as line}
            <div
              style="line-height: 1.5; border-bottom: 1px solid rgba(255,255,255,0.02); padding: 2px 0;"
            >
              {line}
            </div>
          {/each}
          {#if loading && terminalOutput.length === 0}
            <div style="color: var(--text-secondary); font-style: italic;">
              Connecting to virtualizer process...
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
              style="background-color: var(--color-primary); margin-right: 6px;"
            ></span>
            <OperationProgress progress={operationProgress.now} line fallback="Executing command…" />
          {:else if terminalCommandFailed}
            <span
              style="font-size: 13px; color: var(--color-danger); font-weight: 600;"
              >{errorMessage === CANCELLED_TEXT ? "Cancelled" : "Command failed"}</span
            >
          {:else}
            <span
              style="font-size: 13px; color: var(--color-success); font-weight: 600;"
              >Command completed successfully</span
            >
          {/if}
        </div>
        {#if !loading}
          <button
            type="button"
            class="btn btn-neutral"
            on:click={() => {
              showTerminalLogs = false;
            }}
          >
            Close
          </button>
        {/if}
      </div>
    </div>
  </div>
{/if}
