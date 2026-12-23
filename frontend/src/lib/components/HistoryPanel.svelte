<script>
  // The history of chemOrc's own files (`system history`).
  import { onMount } from "svelte";
  import { loading } from "../state/app-state.js";
  import DataState from "./DataState.svelte";
  import Lede from "./Lede.svelte";

  let { tools } = $props();

  onMount(() => tools.fetchHistory());

  // the full text of a chosen record, for the tooltip of its shortened select
  const recordTitle = (id) => {
    const e = tools.history?.entries.find((x) => x.id === id);
    return e ? `${e.id} ${e.subject}` : undefined;
  };
</script>

<!-- History of chemOrc's files (system history) -->
<div class="panel" style="padding: 20px;" data-testid="history-panel">
  <div class="panel-header" style="margin-bottom: 16px; border-bottom: 1px solid var(--border-color, #2d3748); padding-bottom: 10px; display: flex; justify-content: space-between; align-items: center;">
    <h3 style="margin: 0; font-size: 18px; font-weight: 600;">History of chemOrc's Files</h3>
    <button class="btn btn-neutral btn-sm" disabled={tools.loadingHistory || $loading} onclick={() => tools.fetchHistory()}>
      Refresh
    </button>
  </div>
  <Lede short="A git record of every change to chemOrc's settings (off by default)." full="chem_orc.yml and the instances' compose files in a local git repository, one record per action that changes them (off by default; needs git). It is not a backup: databases and attachments are not in it, and it keeps the instances' secret keys for as long as it lasts." label="The history" style="font-size: 14px; margin-top: 0; color: var(--text-muted, #a0aec0);" />

  <DataState
    loading={tools.loadingHistory}
    error={tools.historyError}
    empty={tools.history === null}
    emptyText="The history has not been read."
    failedText="The history could not be read."
    onRetry={() => tools.fetchHistory()}
  >
  {#if !tools.history.enabled}
    <div class="empty-state-sm">
      The history is off{tools.history.repoExists ? "; its old repository is kept (it holds secrets)" : ""}.
    </div>
    {#if tools.history.gitProblem}
      <p class="git-problem" role="alert" data-testid="history-git-problem">{tools.history.gitProblem}</p>
    {/if}
    <div style="display: flex; gap: 8px; margin-top: 12px;">
      <button class="btn btn-apply" disabled={$loading || !!tools.history.gitProblem} onclick={() => tools.enableHistory()}>Turn On</button>
      {#if tools.history.repoExists}
        <button class="btn btn-delete" disabled={$loading} onclick={() => tools.disableHistory(true)}>
          Delete the Old History
        </button>
      {/if}
    </div>
  {:else if tools.history.gitProblem}
    <p class="git-problem" role="alert" data-testid="history-git-problem">{tools.history.gitProblem}</p>
    <div style="display: flex; gap: 8px; flex-wrap: wrap;">
      <button class="btn btn-apply" disabled={$loading} onclick={() => tools.disableHistory(false)}>Turn Off</button>
    </div>
  {:else}
    {#if tools.history.entries.length === 0}
      <div class="empty-state-sm">No records yet.</div>
    {/if}
    <div style="border: 1px solid var(--border-color, #2d3748); border-radius: 6px; overflow: auto; max-height: 260px; margin-bottom: 12px;">
      <table style="width: 100%; border-collapse: collapse; text-align: left; font-size: 13px;">
        <tbody>
          {#each tools.history.entries as e (e.id)}
            <tr style="border-bottom: 1px solid var(--border-color, #2d3748);">
              <td style="padding: 8px; font-family: monospace;">{e.id}</td>
              <td style="padding: 8px; white-space: nowrap;">{e.date}</td>
              <td style="padding: 8px; overflow-wrap: anywhere;">{e.subject}</td>
              <td style="padding: 8px; white-space: nowrap; text-align: right;">
                <button class="btn btn-neutral btn-sm" disabled={$loading} onclick={() => tools.showRecord(e.id)}>Show</button>
                <button class="btn btn-neutral btn-sm" disabled={$loading} onclick={() => tools.diffRecord(e.id, "")}>Changes</button>
                <button class="btn btn-apply btn-sm" disabled={$loading} onclick={() => tools.restoreHistory(e.id)}>Restore</button>
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>

    <div class="wrap-row" style="margin-bottom: 12px; font-size: 13px;">
      Changes between
      <select class="fit-select" aria-label="Older record" title={recordTitle(tools.diffFrom)} bind:value={tools.diffFrom}>
        <option value="">older record</option>
        {#each tools.history.entries as e (e.id)}<option value={e.id} title={`${e.id} ${e.subject}`}>{e.id} {e.subject}</option>{/each}
      </select>
      and
      <select class="fit-select" aria-label="Newer record" title={recordTitle(tools.diffTo)} bind:value={tools.diffTo}>
        <option value="">newer record</option>
        {#each tools.history.entries as e (e.id)}<option value={e.id} title={`${e.id} ${e.subject}`}>{e.id} {e.subject}</option>{/each}
      </select>
      <button
        class="btn btn-neutral btn-sm"
        disabled={$loading || !tools.diffFrom || !tools.diffTo}
        onclick={() => tools.diffRecord(tools.diffFrom, tools.diffTo)}>Compare</button
      >
    </div>

    {#if tools.historyDetail}
      <div data-testid="history-detail" style="margin-bottom: 12px;">
        <div style="display: flex; justify-content: space-between; align-items: center;">
          <strong style="font-size: 13px;">{tools.historyDetail.title}</strong>
          <button class="btn btn-neutral btn-sm" onclick={() => tools.closeHistoryDetail()}>Close</button>
        </div>
        <p style="font-size: 12px; color: var(--text-muted, #a0aec0); margin: 4px 0;">
          Changes can show secrets (keys in the compose files, passwords in chem_orc.yml); they are not written to the log.
        </p>
        <DataState
          loading={tools.historyDetail.loading}
          error={tools.historyDetail.error}
          empty={tools.historyDetail.loading}
          failedText="It could not be loaded."
          onRetry={() => tools.historyDetail.retry()}
        >
          <pre style="max-height: 300px; overflow: auto; font-size: 12px; padding: 8px; border: 1px solid var(--border-color, #2d3748); border-radius: 6px;">{tools.historyDetail.text}</pre>
        </DataState>
      </div>
    {/if}

    <div style="display: flex; gap: 8px; flex-wrap: wrap;">
      <button class="btn btn-delete" disabled={$loading} onclick={() => tools.pruneHistory()}>
        Drop the Older Records
      </button>
      <button class="btn btn-apply" disabled={$loading} onclick={() => tools.disableHistory(false)}>Turn Off</button>
      <button class="btn btn-delete" disabled={$loading} onclick={() => tools.disableHistory(true)}>
        Turn Off and Delete the History
      </button>
    </div>
  {/if}
  </DataState>
</div>

<style>
  .git-problem {
    margin: 12px 0 0;
    font-size: 13px;
    color: var(--text-muted, #a0aec0);
  }
</style>
