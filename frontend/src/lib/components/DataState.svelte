<script>
  // The three honest states of an area that shows fetched data, besides the
  // data itself:
  //   failed  - `error` is set: what could not be loaded, the error, and (when
  //             the area has a fetch of its own) a "Try again" button;
  //   loading - a request is running (`loading`) and there is nothing earlier
  //             to show (`empty`): "Loading…";
  //   empty   - nothing to show and nothing running: `emptyText`.
  // Otherwise the children (the data) are shown, also while a refresh runs.
  import ErrorText from "./ErrorText.svelte";

  let {
    loading = false,
    error = "",
    empty = false,
    emptyText = "Nothing to show.",
    failedText = "Could not be loaded.",
    loadingText = "Loading…",
    onRetry,
    onOpenReference,
    children
  } = $props();
</script>

{#if error}
  <div class="empty-state-sm data-state-failed" role="alert">
    <span class="danger-text">{failedText} <ErrorText text={error} {onOpenReference} /></span>
    {#if onRetry}
      <div style="margin-top: 8px;">
        <button type="button" class="btn btn-neutral btn-sm" onclick={() => onRetry()}>Try again</button>
      </div>
    {/if}
  </div>
{:else if empty && loading}
  <div class="empty-state-sm" role="status" aria-live="polite">{loadingText}</div>
{:else if empty}
  <div class="empty-state-sm">{emptyText}</div>
{:else}
  {@render children?.()}
{/if}
