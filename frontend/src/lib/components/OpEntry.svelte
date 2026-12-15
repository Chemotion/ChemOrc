<script>
  // One entry of the instance's Operations list: its name, a one-line
  // description, an (i) with the full use case, and its controls.
  import InfoTip from "./InfoTip.svelte";

  let { title, description, info, danger = false, children } = $props();
</script>

<li class="op-entry" class:op-danger={danger} data-testid="op-entry">
  <div class="op-text">
    <div class="op-title-row">
      <span class="op-title">{title}</span>
      <InfoTip text={info} label={title} />
    </div>
    <span class="op-desc">{description}</span>
  </div>
  <div class="op-controls">
    {@render children?.()}
  </div>
</li>

<style>
  .op-entry {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px 16px;
    flex-wrap: wrap;
    padding: 11px 13px;
    background: var(--dc-panel);
    border: 1px solid var(--dc-line);
    border-radius: 8px;
    list-style: none;
  }
  .op-entry.op-danger {
    border-color: var(--dc-danger-line);
  }
  .op-text {
    display: flex;
    flex-direction: column;
    gap: 3px;
    min-width: 0;
    flex: 1 1 260px;
  }
  .op-title-row {
    display: flex;
    align-items: center;
    gap: 8px;
  }
  .op-title {
    font: 600 13px var(--font-mono);
    color: var(--dc-ink);
  }
  .op-danger .op-title {
    color: var(--dc-danger);
  }
  .op-desc {
    font: 400 12px var(--font-body);
    color: var(--dc-ink2);
  }
  .op-controls {
    display: flex;
    align-items: center;
    gap: 8px;
    flex-wrap: wrap;
    justify-content: flex-end;
  }
</style>
