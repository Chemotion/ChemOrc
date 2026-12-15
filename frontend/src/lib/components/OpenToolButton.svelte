<script>
  // Opens a web tool in a new tab: a link that looks like the button it is,
  // and a disabled button that says why while there is nothing to open. The
  // tool is served by this dashboard's server, behind its sign-in.
  let { href, label, running, reason } = $props();
</script>

{#if running && href}
  <a class="btn btn-save btn-sm" {href} target="_blank" rel="noopener noreferrer">{label}<span aria-hidden="true">&nbsp;↗</span></a>
{:else}
  <span title={reason}>
    <button type="button" class="btn btn-save btn-sm" disabled>{label}<span aria-hidden="true">&nbsp;↗</span></button>
  </span>
{/if}
