<script>
  // Shows what the running operation does (operation-progress.svelte.js). In
  // one line where its output is shown anyway; else with a bar for a count
  // and the end of the output.
  import { elapsedText } from "../state/operation-progress.svelte.js";
  import { logsHash } from "../util/logs-link.js";

  // limit: the seconds a place may take to answer; shown against the time
  let { progress, line = false, fallback = "", limit = 0 } = $props();

  const counted = $derived(progress.total > 1);
  const what = $derived(progress.step || (line && progress.title) || (line && fallback) || "");
</script>

{#snippet time()}
  {#if limit > 0}
    <span class="op-time">{Math.min(progress.elapsed, limit)} s of up to {limit} s</span>
  {:else if progress.elapsed > 0}<span class="op-time">{elapsedText(progress.elapsed)}</span>{/if}
{/snippet}

{#snippet pull()}
  {#if progress.logsHint}
    <span class="op-notice" role="status" data-testid="logs-hint">
      The ELN has been starting for {progress.logsHint.minutes} minutes. Have a look at its log:
      <a href={logsHash(progress.logsHint.instance, progress.logsHint.service)}>its Logs page</a>{#if progress.logsHint.dozzle}
        or <a href={progress.logsHint.dozzle} target="_blank" rel="noopener noreferrer">Dozzle</a>{/if}.
    </span>
  {/if}
  {#if progress.notice}<span class="op-notice" role="status">{progress.notice}</span>{/if}
  {#if progress.pulling}
    <button type="button" class="btn btn-sm btn-neutral op-cancel" disabled={progress.cancelling} onclick={progress.cancelPull}>
      {progress.cancelling ? "Cancelling…" : "Cancel pull"}
    </button>
  {/if}
{/snippet}

{#if line}
  <span class="op-line">
    {what}{counted ? ` (${progress.done} of ${progress.total})` : ""}
    {@render time()}
    {@render pull()}
  </span>
{:else}
  <div class="op">
    <div class="op-head">
      <span class="op-step" aria-live="polite">{what}</span>
      {@render time()}
    </div>
    {#if counted}
      <!-- the thing in work isn't done yet -->
      <progress max={progress.total} value={Math.max(0, progress.done - 1)} aria-label="Progress"></progress>
      <div class="op-count">{progress.done} of {progress.total}</div>
    {/if}
    {#if progress.lines.length}
      <pre class="op-lines">{progress.lines.join("\n")}</pre>
    {/if}
    {@render pull()}
  </div>
{/if}

<style>
  .op {
    width: 100%;
    display: flex;
    flex-direction: column;
    gap: 8px;
    text-align: left;
    font-size: 13px;
    color: var(--text-secondary);
  }
  .op-head {
    display: flex;
    justify-content: space-between;
    gap: 16px;
    min-height: 1.5em;
  }
  .op-step {
    overflow-wrap: anywhere;
  }
  .op-line {
    font-size: 13px;
    color: var(--text-secondary);
    overflow-wrap: anywhere;
  }
  .op-time {
    font-variant-numeric: tabular-nums;
    margin-left: 8px;
  }
  .op-notice {
    display: block;
    color: var(--color-warning);
    margin: 4px 0;
  }
  .op-cancel {
    align-self: flex-end;
  }
  .op-line .op-cancel {
    margin-left: 12px;
  }
  .op-count {
    text-align: right;
  }
  progress {
    width: 100%;
  }
  .op-lines {
    margin: 0;
    box-sizing: border-box;
    height: calc(12em + 22px); /* eight whole lines */
    overflow: hidden;
    display: flex;
    flex-direction: column;
    justify-content: flex-end;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    padding: 10px 12px;
    font-family: var(--font-mono, monospace);
    font-size: 12px;
    line-height: 1.5;
    background: #121214;
    color: #a9b1d6;
    border: 1px solid var(--border-color);
    border-radius: var(--radius-md);
  }
</style>
