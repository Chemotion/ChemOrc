<script>
  // The All Instances page: every instance with its state, services and
  // backups, as the header of the Instance page has them for one.
  import { onMount } from "svelte";
  import DataState from "../components/DataState.svelte";
  import NoInstance from "../components/NoInstance.svelte";
  import { COLUMNS, overviewRow, overviewSums, sortRows } from "../util/overview.js";

  // onOpen(name, page): switch to the instance and open "instance",
  // "services" or "backups"
  let { overview, onOpen, onNewInstance } = $props();

  onMount(() => {
    overview.read();
    return () => overview.stop();
  });

  let onlyAttention = $state(false);
  const rows = $derived(overview.instances.map((i) => overviewRow(i, overview.health[i.name])));
  const sums = $derived(overviewSums(rows));
  const shown = $derived(sortRows(onlyAttention ? rows.filter((r) => r.problems.length > 0) : rows, overview.sort));
</script>

<div class="overview">
  <div class="head">
    <h2>All Instances</h2>
    <span class="read-at" role="status">
      {#if overview.loading}Reading…{:else if overview.readAt}Read at {overview.readAt.toLocaleTimeString()}{/if}
    </span>
    <button type="button" class="btn btn-sm btn-neutral" disabled={overview.loading} onclick={() => overview.read()}>Read again</button>
  </div>

  {#if overview.readAt && rows.length === 0}
    <NoInstance purpose="to see it here" {onNewInstance} />
  {:else}
    {#if overview.error && rows.length > 0}
      <p class="problem" role="alert">Could not be read again, this is the former state: {overview.error}</p>
    {/if}
    <DataState
      loading={overview.loading}
      error={rows.length === 0 ? overview.error : ""}
      empty={rows.length === 0}
      failedText="The instances could not be read."
      onRetry={() => overview.read()}
    >
      <dl class="sums" data-testid="overview-sums">
        <div><dt>running</dt><dd class:warn={sums.up < sums.instances} class:up={sums.up === sums.instances}>{sums.up} of {sums.instances}</dd></div>
        <div><dt>need attention</dt><dd class:warn={sums.attention > 0}>{sums.attention}</dd></div>
        <div><dt>backups overdue</dt><dd class:warn={sums.overdue > 0}>{sums.overdue}</dd></div>
        {#if sums.retired > 0}<div><dt>retired</dt><dd>{sums.retired}</dd></div>{/if}
      </dl>
      <label class="only"><input type="checkbox" bind:checked={onlyAttention} /> Only what needs attention</label>

      <div class="scroll">
        <table aria-label="Instances">
          <thead>
            <tr>
              {#each COLUMNS as c (c.key)}
                {@const sorted = overview.sort.key === c.key}
                <th scope="col" aria-sort={sorted ? (overview.sort.down ? "descending" : "ascending") : undefined}>
                  <button type="button" class="link sorter" class:sorted title="Sort by this column" onclick={() => overview.sortBy(c.key)}>{c.label}<span class="arrow" aria-hidden="true">{sorted ? (overview.sort.down ? "▼" : "▲") : ""}</span></button>
                </th>
              {/each}
            </tr>
          </thead>
          {#each shown as r (r.name)}
            <tbody class:retired={r.retired}>
              <tr>
                <td>
                  <button type="button" class="link instance-name" title="Open the Instance page of {r.name}" onclick={() => onOpen(r.name, "instance")}>{r.name}</button>
                  {#if r.address}<div class="sub">{#if r.linked}<a href={r.address} target="_blank" rel="noopener noreferrer">{r.address}</a>{:else}{r.address}{/if}</div>{/if}
                </td>
                <td>{r.elnVersion || "–"}</td>
                <td class="state" class:up={r.up} class:warn={!r.up && !r.retired}>● {r.retired ? "RETIRED" : r.up ? "UP" : r.status === "Exited" ? "DOWN" : r.status}</td>
                <td>
                  {#if r.healthPending}<span class="none">Reading…</span>{/if}
                  {#if !r.healthPending}{r.containers || "–"}{/if}
                  {#if r.jobs}<div class="sub">{r.jobs}</div>{/if}
                </td>
                <td title={r.users ? `Signed in within the last ${r.usersMonths} months, of all users` : undefined}>
                  {#if r.healthPending}<span class="none">Reading…</span>{:else}{r.users || "–"}{/if}
                </td>
                <td>
                  <button type="button" class="link" title="Open the Services page of {r.name}" onclick={() => onOpen(r.name, "services")}>{r.servicesUnread ? "–" : `${r.servicesOn} of ${r.services}`}</button>
                  {#if r.elsewhere > 0}<div class="sub">{r.elsewhere} from another server</div>{/if}
                </td>
                <td>
                  <button type="button" class="link" class:warn={r.freshness?.snapshotStale} title="Open the Backups page of {r.name}" onclick={() => onOpen(r.name, "backups")}>{r.freshness?.snapshot ?? "–"}</button>
                  {#if r.freshness}<div class="sub">{r.freshness.limit}</div>{/if}
                </td>
                <td class:warn={r.freshness?.archiveStale}>{r.freshness?.archive ?? "–"}</td>
              </tr>
              {#if r.problems.length > 0}
                <tr class="problems">
                  <td colspan="8">
                    <ul aria-label="Problems of {r.name}">{#each r.problems as p, i (i)}<li>{p}</li>{/each}</ul>
                  </td>
                </tr>
              {/if}
            </tbody>
          {:else}
            <tbody><tr><td colspan="8">{overview.loading ? "Nothing so far." : "Nothing needs attention."}</td></tr></tbody>
          {/each}
        </table>
      </div>

    </DataState>
  {/if}
</div>

<style>
  .overview {
    display: flex;
    flex-direction: column;
    gap: 16px;
    font-family: var(--font-body);
  }
  .head {
    display: flex;
    align-items: center;
    gap: 12px;
    flex-wrap: wrap;
  }
  h2 {
    margin: 0;
    font-size: 24px;
    font-weight: 600;
  }
  .read-at {
    margin-left: auto;
    font-size: 12px;
    color: var(--dc-mut);
  }
  .sums {
    display: flex;
    flex-wrap: wrap;
    gap: 10px;
    margin: 0 0 12px;
  }
  .sums div {
    min-width: 120px;
    padding: 8px 14px;
    background: var(--dc-panel2);
    border: 1px solid var(--dc-line);
    border-radius: 8px;
  }
  dt {
    font: 500 10.5px var(--font-mono);
    color: var(--dc-mut);
    text-transform: uppercase;
    letter-spacing: 0.08em;
  }
  dd {
    margin: 0;
    font: 600 14px var(--font-mono);
    color: var(--dc-ink);
  }
  .only {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    margin-bottom: 10px;
    font-size: 13px;
  }
  .scroll {
    overflow-x: auto;
    background: var(--dc-panel);
    border: 1px solid var(--dc-line);
    border-radius: 10px;
  }
  table {
    width: 100%;
    border-collapse: collapse;
    font-size: 13px;
  }
  th,
  td {
    padding: 8px 12px;
    text-align: left;
    vertical-align: top;
  }
  th {
    font: 500 10.5px var(--font-mono);
    color: var(--dc-mut);
    text-transform: uppercase;
    letter-spacing: 0.06em;
    vertical-align: bottom;
  }
  th:first-child {
    min-width: 210px;
  }
  tbody tr:not(.problems) td {
    border-top: 1px solid var(--dc-line);
  }
  .state {
    font: 600 12px var(--font-mono);
    white-space: nowrap;
  }
  .sub {
    font-size: 11.5px;
    color: var(--dc-mut);
  }
  .sub a {
    color: inherit;
    overflow-wrap: anywhere;
  }
  .none {
    color: var(--dc-mut);
  }
  .link {
    padding: 0;
    border: 0;
    background: none;
    color: inherit;
    font: inherit;
    text-align: left;
    cursor: pointer;
  }
  .link.instance-name {
    color: var(--instance-name);
    font-weight: 600;
    font-style: italic;
  }
  .sorter {
    letter-spacing: inherit;
    text-transform: inherit;
  }
  .sorter.sorted {
    color: var(--dc-ink);
  }
  .arrow {
    display: inline-block;
    width: 0; /* sorting moves no column */
    margin-left: 3px;
  }
  .link:hover {
    text-decoration: underline;
  }
  .retired {
    opacity: 0.6;
  }
  .problems td {
    padding-top: 0;
  }
  .problems ul {
    margin: 0;
    padding-left: 18px;
    color: var(--dc-warn);
    font-size: 12.5px;
  }
  .problem {
    margin: 0;
    color: var(--dc-warn);
    font-size: 13px;
  }
  .up {
    color: var(--dc-up);
  }
  .warn {
    color: var(--dc-warn);
  }
</style>
