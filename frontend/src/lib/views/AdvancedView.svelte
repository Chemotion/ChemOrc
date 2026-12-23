<script>
  // The Advanced page: the history of chemOrc's files, the cleanup, the outgoing addresses
  // and telemetry, behind a warning.
  import HistoryPanel from "../components/HistoryPanel.svelte";
  import CleanupPanel from "../components/CleanupPanel.svelte";
  import AddressesPanel from "../components/AddressesPanel.svelte";
  import TelemetryPanel from "../components/TelemetryPanel.svelte";

  let { settings, tools } = $props();
</script>

<div class="page-layout" style="display: flex; flex-direction: column; gap: 24px;">
  <h2 style="margin: 0; font-size: 24px; font-weight: 600;">Advanced</h2>

  <div class="advanced-warning" role="note" data-testid="advanced-warning">
    <span class="advanced-warning-icon" aria-hidden="true">⚠</span>
    <p>
      Warning: Operations on this page can permanently break your installation. Avoid these unless explicitly
      suggested by Chemotion Support.
    </p>
  </div>

  {#if tools}<HistoryPanel {tools} />{/if}
  <CleanupPanel {settings} />
  <AddressesPanel />
  {#if settings}<TelemetryPanel {settings} />{/if}
</div>

<style>
  .advanced-warning {
    display: flex;
    align-items: flex-start;
    gap: 12px;
    padding: 14px 16px;
    border: 1px solid var(--dc-danger-line);
    border-left: 4px solid var(--dc-danger);
    border-radius: 8px;
    background: var(--dc-danger-bg);
    color: var(--dc-danger);
  }
  .advanced-warning p {
    margin: 0;
    font: 600 14px/1.5 var(--font-body);
  }
  .advanced-warning-icon {
    font-size: 18px;
    line-height: 1.2;
  }
</style>
