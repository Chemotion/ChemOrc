<script>
  // The footer's chemOrc update: the button appears only when a newer release
  // is out; an air-gapped installation is told why there is none.
  let { update } = $props();
  const info = $derived(update.info);
</script>

{#if info?.airgapped}
  <span class="rail-meta wrap" data-testid="chemorc-update-airgapped">Air-gapped: update chemOrc by hand</span>
{:else if info?.available}
  <button class="btn btn-apply btn-sm" data-testid="chemorc-update" onclick={() => update.update()}>
    Update chemOrc to {info.latest}
  </button>
{/if}
{#if update.error}
  <span class="rail-meta wrap" role="alert">{update.error}</span>
{/if}
{#if update.message}
  <span class="rail-meta wrap" role="status">{update.message}</span>
{/if}
