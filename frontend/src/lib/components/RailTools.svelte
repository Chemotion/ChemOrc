<script>
  // The sidebar's "Tools": the web tools that are set up, each one click away
  // in a new tab. Traefik's dashboard is one while Traefik is the proxy. A
  // stopped one stays, greyed out, and says where to start it.
  let { settings } = $props();

  const entries = $derived(
    [
      { label: "Dozzle (Logs)", shown: settings.dozzle.configured, running: settings.dozzle.running, url: settings.dozzle.url },
      { label: settings.goaccess.title, shown: settings.goaccess.configured, running: settings.goaccess.running, url: settings.goaccess.url },
      { label: "Traefik Dashboard", shown: Boolean(settings.traefikDashboardUrl), running: settings.proxyStatus === "Running", url: settings.traefikDashboardUrl },
      { label: settings.glances.title, shown: settings.glances.configured, running: settings.glances.running, url: settings.glances.url }
    ].filter((e) => e.shown)
  );
</script>

{#if entries.length}
  <nav class="rail-tools" aria-label="Tools">
    <span class="rail-tools-title">Tools</span>
    {#each entries as e (e.label)}
      {#if e.running}
        <a class="rail-item" href={e.url} target="_blank" rel="noopener noreferrer"
          ><span class="rail-label">{e.label}<span aria-hidden="true">&nbsp;↗</span></span></a
        >
      {:else}
        <span class="rail-item rail-item-off" role="link" aria-disabled="true" title="Not running. Start it on the Plugins page."
          ><span class="rail-label">{e.label}<span aria-hidden="true">&nbsp;↗</span></span></span
        >
      {/if}
    {/each}
  </nav>
{/if}
