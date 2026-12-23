<script>
  // The top of the Backups page: for each kind, when it was last backed up,
  // when it runs, where it is kept and what its last check found, with a
  // warning only where something is wrong.
  import { selectedInstance, selectedInstanceRetired, selectedInstanceUpgradeRequired, selectedInstanceBackupFreshness } from "../../state/app-state.js";
  import { statusOf } from "../../util/backup-status.js";

  let { backups, ongoto } = $props();

  const KINDS = [
    ["snapshot", "Snapshots", "Snapshot — a full copy, restored in one step"],
    ["archive", "Archives", "Archive — an incremental, encrypted history"]
  ];
  // what the server says of the selected instance's newest backups
  const freshness = $derived(
    $selectedInstanceBackupFreshness && $selectedInstanceBackupFreshness.instance === $selectedInstance ? $selectedInstanceBackupFreshness : null
  );
  const statuses = $derived(
    KINDS.map(([kind, title, explain]) => ({
      ...statusOf(backups, kind, { locked: !!$selectedInstanceUpgradeRequired, retired: !!$selectedInstanceRetired, freshness }),
      title,
      explain
    }))
  );
</script>

<div class="status-cards">
  {#each statuses as s (s.kind)}
    <section class="card status-card" aria-labelledby={"status-" + s.kind} data-testid={"status-" + s.kind}>
      <div>
        <h3 class="section-title" id={"status-" + s.kind}>{s.title}</h3>
        <p class="note-text">{s.explain}</p>
      </div>
      <dl>
        <dt>Last backup</dt>
        <dd>{s.last}</dd>
        <dt>Runs</dt>
        <dd>{s.schedule}</dd>
        <dt>Kept</dt>
        <dd>{s.where}</dd>
        <dt>Last check</dt>
        <dd class:bad={s.check.state === "damaged"}>{s.check.words}</dd>
      </dl>
      {#if s.warnings.length}
        <ul class="warnings">
          {#each s.warnings as w (w.id)}
            <li data-warning={w.id}>
              <span>{w.text}</span>
              <button type="button" class="link-button" aria-label={`${w.link} (${s.title.toLowerCase()})`} onclick={() => ongoto(w)}>{w.link}</button>
            </li>
          {/each}
        </ul>
      {/if}
    </section>
  {/each}
</div>

<style>
  .status-cards {
    display: grid;
    grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
    gap: 16px;
    align-items: start;
  }
  @media (max-width: 900px) {
    .status-cards {
      grid-template-columns: minmax(0, 1fr);
    }
  }
  .status-card {
    display: flex;
    flex-direction: column;
    gap: 12px;
  }
  dl {
    display: grid;
    grid-template-columns: max-content minmax(0, 1fr);
    gap: 4px 14px;
    margin: 0;
    font-size: 13px;
  }
  dt {
    color: var(--dc-mut);
  }
  dd {
    margin: 0;
    color: var(--dc-ink);
    overflow-wrap: anywhere;
  }
  dd.bad {
    color: var(--dc-danger);
  }
  .warnings {
    display: flex;
    flex-direction: column;
    gap: 6px;
    margin: 0;
    padding: 0;
    list-style: none;
  }
  .warnings li {
    display: flex;
    flex-wrap: wrap;
    gap: 2px 8px;
    padding: 8px 10px;
    border: 1px solid var(--dc-warn-line);
    border-radius: 6px;
    background: var(--dc-warn-bg);
    color: var(--dc-warn);
    font-size: 13px;
  }
</style>
