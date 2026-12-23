<script>
  // The empty state of a page that needs a selected instance: says what the
  // page is for and points to selecting or creating one.
  import { instances } from "../state/app-state.js";

  let { purpose, onNewInstance } = $props();
</script>

<div class="no-instance" data-testid="no-instance">
  <p class="no-instance-title">No instance selected.</p>
  <p class="no-instance-text">
    {#if $instances.length > 0}
      Choose an instance with the button beside the title of the side bar {purpose}, or create a new one.
    {:else}
      There is no instance yet. Create one {purpose}.
    {/if}
  </p>
  {#if onNewInstance}
    <button class="btn btn-start" onclick={() => onNewInstance()}>+ New Instance</button>
  {/if}
</div>

<style>
  .no-instance {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 10px;
    padding: 40px 16px;
    background: var(--dc-panel);
    border: 1px solid var(--dc-line);
    border-radius: 10px;
    text-align: center;
  }
  .no-instance-title {
    margin: 0;
    font: 600 15px var(--font-body);
    color: var(--dc-ink);
  }
  .no-instance-text {
    margin: 0 0 4px;
    font: 400 13px var(--font-body);
    color: var(--dc-ink2);
    max-width: 520px;
  }
</style>
