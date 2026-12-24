<script>
  // The Help page: where to read, whom to ask (the addresses come from GET
  // /api/system/help-links) and the support bundle for whoever answers.
  import SupportBundlePanel from "../components/SupportBundlePanel.svelte";
  import DataState from "../components/DataState.svelte";
  import { createLoad } from "../state/load-state.svelte.js";
  import { getJSON } from "../state/api.js";

  let { tools, instanceNames = [] } = $props();

  let links = $state(null);
  const request = createLoad();
  const load = () => request.load(() => getJSON("/api/system/help-links"), (data) => (links = data));
  load();

  const entries = $derived(
    links
      ? [
          { url: links.gettingStarted, title: "Getting Started", text: "First steps with chemOrc." },
          { url: links.chemOrcDocs, title: "chemOrc documentation", text: "Installing and looking after instances." },
          { url: links.elnDocs, title: "Chemotion ELN documentation", text: "Using and setting up the ELN itself." },
          { url: links.helpdesk, title: "Chemotion helpdesk", text: "Ask the Chemotion team for help with a problem." }
        ]
      : []
  );
</script>

<div class="help-page">
  <h2 class="page-title">Help</h2>
  <div class="panel help-links" data-testid="help-links">
    <DataState
      loading={!links && !request.error}
      error={request.error}
      empty={false}
      failedText="The links could not be read."
      onRetry={load}
    >
      <ul>
        {#each entries as e (e.title)}
          <li>
            <a href={e.url} target="_blank" rel="noopener noreferrer">{e.title}<span aria-hidden="true">&nbsp;↗</span></a>
            <span class="help-text">{e.text}</span>
          </li>
        {/each}
      </ul>
    </DataState>
  </div>
  {#if tools}<SupportBundlePanel {tools} {instanceNames} />{/if}
</div>

<style>
  .help-page {
    display: flex;
    flex-direction: column;
    gap: 24px;
  }
  .page-title {
    margin: 0;
    font-size: 24px;
    font-weight: 600;
  }
  .help-links {
    padding: 20px;
  }
  ul {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 12px;
  }
  li {
    display: flex;
    flex-direction: column;
    gap: 2px;
    font-size: 14px;
  }
  .help-text {
    font-size: 12.5px;
    color: var(--text-muted);
  }
</style>
