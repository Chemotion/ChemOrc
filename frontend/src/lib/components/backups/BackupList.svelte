<script>
  // Every backup of the instance, one row each wherever it is kept: a tab
  // for the snapshots and one for the archives.
  import { tick } from "svelte";
  import { rowsOf } from "../../util/backup-status.js";
  import { selectedInstanceUpgradeRequired } from "../../state/app-state.js";
  import BackupTable from "./BackupTable.svelte";

  let { backups, tab = $bindable("snapshot"), onRestoreSnapshot, onExecuteRestoreArchive } = $props();

  const TABS = [
    ["snapshot", "Snapshots", "snapshots-section"],
    ["archive", "Archives", "archives-section"]
  ];
  const locked = $derived(!!$selectedInstanceUpgradeRequired);
  const counts = $derived(Object.fromEntries(TABS.map(([kind]) => [kind, rowsOf(backups, kind, locked).length])));

  async function onKeydown(event) {
    const at = TABS.findIndex(([kind]) => kind === tab);
    const to = { ArrowRight: at + 1, ArrowLeft: at - 1, Home: 0, End: TABS.length - 1 }[event.key];
    if (to === undefined) return;
    event.preventDefault();
    tab = TABS[(to + TABS.length) % TABS.length][0];
    await tick();
    document.getElementById("tab-" + tab)?.focus();
  }
</script>

<section class="card" aria-labelledby="backup-list-title">
  <h3 class="section-title" id="backup-list-title">Backups</h3>
  <div class="tabs" role="tablist" aria-label="Kind of backups">
    {#each TABS as [kind, title, panel] (kind)}
      <button
        type="button"
        role="tab"
        id={"tab-" + kind}
        aria-selected={tab === kind}
        aria-controls={panel}
        tabindex={tab === kind ? 0 : -1}
        onclick={() => (tab = kind)}
        onkeydown={onKeydown}
      >
        {title} <span class="count">{counts[kind]}</span>
      </button>
    {/each}
  </div>
  {#each TABS as [kind, , panel] (kind)}
    <div role="tabpanel" id={panel} aria-labelledby={"tab-" + kind} hidden={tab !== kind}>
      {#if tab === kind}
        <BackupTable {backups} {kind} {locked} {onRestoreSnapshot} {onExecuteRestoreArchive} />
      {/if}
    </div>
  {/each}
</section>

<style>
  .tabs {
    display: flex;
    gap: 4px;
    margin: 10px 0 12px;
    border-bottom: 1px solid var(--dc-line);
  }
  .tabs button {
    padding: 8px 14px;
    border: 0;
    border-bottom: 2px solid transparent;
    background: none;
    color: var(--dc-mut);
    font-size: 14px;
    font-weight: 600;
    cursor: pointer;
  }
  .tabs button[aria-selected="true"] {
    border-bottom-color: var(--dc-accent);
    color: var(--dc-ink);
  }
  .count {
    margin-left: 4px;
    padding: 0 7px;
    border-radius: 10px;
    background: var(--dc-panel2);
    color: var(--dc-ink2);
    font-size: 12px;
  }
</style>
