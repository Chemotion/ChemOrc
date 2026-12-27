<script>
  // The frame of a guided sign-in set-up: its heading, what it is for, the line
  // for screen readers, and the checklist (children) once it is read. The
  // styles of what both guides show in their steps are here too.
  import DataState from "./DataState.svelte";
  import Lede from "./Lede.svelte";

  // guide: the state of the guide; about: {short, full, label} of the lede
  let { guide, id, title, about, onClose, children, ...rest } = $props();

  let heading = $state();
  $effect(() => {
    heading?.focus();
  });
</script>

<section class="sign-in-guide guide panel" aria-labelledby={id} {...rest}>
  <div class="guide-head">
    <h5 {id} tabindex="-1" bind:this={heading}>{title}</h5>
    <button type="button" class="btn btn-neutral" onclick={() => onClose()}>Close</button>
  </div>
  <Lede {...about} style="margin: 0; color: var(--text-secondary); font-size: 14px; max-width: 70ch;" />
  <p class="live" role="status" aria-live="polite">{guide.announcement}</p>

  <DataState loading={guide.loading} error={guide.loadError} empty={!guide.guide} failedText="The list could not be read." onRetry={() => guide.refresh()}>
    {#if guide.guide}
      {@render children()}
    {/if}
  </DataState>
</section>

<style>
  .guide { padding: 20px; display: flex; flex-direction: column; gap: 12px; }
  .guide-head { display: flex; justify-content: space-between; align-items: center; gap: 12px; }
  .guide-head h5 { margin: 0; font-size: 20px; font-weight: 600; }
  .live { margin: 0; min-height: 1.4em; font-size: 13px; color: var(--text-secondary); }
  :global(.sign-in-guide .state) {
    flex: none;
    display: inline-flex;
    align-items: center;
    gap: 6px;
    padding: 2px 10px;
    border-radius: 20px;
    border: 1px solid var(--border-color);
    font-size: 12px;
    font-weight: 600;
  }
  :global(.sign-in-guide .state-done) { color: var(--color-success); border-color: var(--color-success); }
  :global(.sign-in-guide .state-problem) { color: var(--color-danger); border-color: var(--color-danger); }
  :global(.sign-in-guide .state-waiting) { color: var(--color-warning); border-color: var(--color-warning); }
  :global(.sign-in-guide .state-todo) { color: var(--text-secondary); }
  :global(.sign-in-guide .copy-row) { display: flex; gap: 10px; align-items: center; flex-wrap: wrap; }
  :global(.sign-in-guide .copy-row code) { font-family: var(--font-mono); font-size: 12px; overflow-wrap: anywhere; }
  :global(.sign-in-guide .steps) { display: flex; flex-direction: column; gap: 8px; }
  :global(.sign-in-guide .step-text) { margin: 0; font-size: 14px; max-width: 70ch; }
  :global(.sign-in-guide .hint) { margin: 0; font-size: 12px; color: var(--text-secondary); max-width: 70ch; }
  :global(.sign-in-guide .actions) { display: flex; flex-wrap: wrap; gap: 10px; align-items: center; }
  :global(.sign-in-guide .actions:empty) { display: none; }
  :global(.sign-in-guide .values) { display: grid; grid-template-columns: max-content 1fr; gap: 6px 14px; margin: 0; font-size: 13px; align-items: center; }
  :global(.sign-in-guide .values dt) { color: var(--text-secondary); }
  :global(.sign-in-guide .values dd) { margin: 0; overflow-wrap: anywhere; }
  :global(.sign-in-guide .mail) { display: flex; flex-direction: column; gap: 8px; }
  :global(.sign-in-guide .mail-text) { font-family: var(--font-mono); font-size: 12px; resize: vertical; }
  :global(.sign-in-guide .login-preview) {
    align-self: flex-start;
    padding: 6px 14px;
    border: 1px solid var(--border-color);
    border-radius: var(--radius-sm);
    background-color: var(--bg-secondary);
    font-size: 13px;
  }
  :global(.sign-in-guide .change) { border-left: 3px solid var(--color-primary); padding: 4px 12px; font-size: 13px; }
  :global(.sign-in-guide .change ul) { margin: 6px 0; padding-left: 18px; }
  :global(.sign-in-guide .manual) { margin: 0; padding-left: 20px; font-size: 13px; display: flex; flex-direction: column; gap: 4px; }
  :global(.sign-in-guide .accounts) { margin: 0; font-size: 13px; }
  :global(.sign-in-guide .group) { margin: 12px 0 0; font-size: 15px; font-weight: 600; }
  :global(.sign-in-guide .address) { font-weight: 400; color: var(--text-muted); font-size: 13px; }
  :global(.sign-in-guide .visually-hidden) { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
</style>
