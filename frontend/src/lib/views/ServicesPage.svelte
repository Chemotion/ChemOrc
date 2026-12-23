<script>
  // The Services page: where each service of the selected instance comes from,
  // its version, settings file and logs (ServicesPanel). An instance below the ELN version
  // chemOrc manages has nothing to change here before its upgrade.
  import ServicesPanel from "../components/ServicesPanel.svelte";
  import NoInstance from "../components/NoInstance.svelte";
  import { selectedInstance, selectedInstanceUpgradeRequired } from "../state/app-state.js";

  import { APPLY_LABEL, DISCARD_LABEL } from "../state/service-switches.svelte.js";

  let { switches, onNewInstance, ...rest } = $props(); // rest: ServicesPanel's own

  let panel = $state(); // none while the ELN must be upgraded first
  let working = $state(false);
</script>

{#if $selectedInstance}
  <section class="services-page" aria-labelledby="block-service-versions" data-testid="services-page">
    <div class="page-head">
      <h2 id="block-service-versions" class="page-title">Services of <span class="instance-name">{$selectedInstance}</span></h2>
      {#if panel}
        <div class="page-buttons">
          {#if switches.pending}
            <button type="button" class="btn btn-apply btn-sm" disabled={working} onclick={switches.apply}>{APPLY_LABEL}</button>
          {/if}
          <button type="button" class="btn btn-neutral btn-sm" disabled={working} onclick={() => (switches.pending ? switches.discard() : panel.refresh())}
            >{switches.pending ? DISCARD_LABEL : "Refresh"}</button
          >
        </div>
      {/if}
    </div>
    {#if $selectedInstanceUpgradeRequired}
      <div class="upgrade-note" role="alert">
        <strong>Upgrade required.</strong>
        {$selectedInstanceUpgradeRequired}
      </div>
    {:else}
      <!-- another instance starts from nothing -->
      {#key $selectedInstance}
        <ServicesPanel bind:this={panel} bind:working {switches} instanceName={$selectedInstance} {...rest} />
      {/key}
    {/if}
  </section>
{:else}
  <NoInstance purpose="to see and change its services" {onNewInstance} />
{/if}

<style>
  .services-page {
    display: flex;
    flex-direction: column;
    gap: 10px;
    font-family: var(--font-body);
  }
  .page-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 16px;
  }
  .page-buttons {
    display: flex;
    flex: none;
    gap: 8px;
  }
  .page-title {
    margin: 0;
    font-size: 24px;
    font-weight: 600;
    color: var(--dc-ink);
  }
  .upgrade-note {
    padding: 12px 16px;
    border: 1px solid var(--dc-warn-line);
    border-radius: 8px;
    background: var(--dc-warn-bg);
    color: var(--dc-warn);
    font-size: 13px;
  }
</style>
