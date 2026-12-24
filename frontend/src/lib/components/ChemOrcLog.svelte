<script>
  // chemOrc's own log (`system check log`, GET /api/system/log): the newest
  // lines of chem_orc.log and its rotated files, as the CLI prints them,
  // optionally only those of the selected instance or since a time.
  import { untrack } from "svelte";
  import { errorText, readJSON } from "../util/http-error.js";
  import DataState from "./DataState.svelte";
  import { parseReference, referenceText, logQuery } from "../util/log-reference.js";
  import { apiFetch } from "../state/api.js";

  // reference: the error reference in force ("1a2b3c4d/5e6f7a" or a run id),
  // set here or by a click on a reference in an error message (App).
  let { selectedInstance = "", reference = $bindable("") } = $props();

  // The field's text, and whether it is not a reference. While a reference
  // is set it alone picks the lines: "Since" and "Only lines of" are shown
  // disabled and are not sent. They are not cleared, so clearing the
  // reference brings the earlier view back.
  let refText = $state(reference);
  let refInvalid = $state(false);
  const referenceSet = $derived(!!reference);

  let limit = $state("500");
  let since = $state("");
  let onlyInstance = $state(false);
  let entries = $state(null); // null until read
  let truncated = $state(false);
  let failure = $state("");
  let reading = $state(false);

  // the newest read: an older answer arriving late is dropped
  let run = 0;

  async function fetchLog() {
    const mine = ++run;
    reading = true;
    failure = "";
    const params = logQuery({
      limit,
      since,
      instance: onlyInstance ? selectedInstance : "",
      reference: parseReference(reference)
    });
    try {
      const res = await apiFetch(`/api/system/log?${params}`);
      const data = await readJSON(res);
      if (mine !== run) return;
      if (res.ok) {
        entries = data.entries || [];
        truncated = !!data.truncated;
      } else {
        failure = errorText(data, `The request failed (HTTP ${res.status}).`);
      }
    } catch (e) {
      if (mine === run) failure = e.message;
    } finally {
      if (mine === run) reading = false;
    }
  }

  // with "Only lines of" on, lines of the former instance are not the new one's
  let seenInstance = untrack(() => selectedInstance);
  $effect(() => {
    const current = selectedInstance;
    untrack(() => {
      if (current === seenInstance) return;
      seenInstance = current;
      if (onlyInstance) fetchLog();
    });
  });

  // reads on mount and whenever the reference in force changes
  $effect(() => {
    const current = reference;
    untrack(() => {
      refText = current;
      refInvalid = false;
      fetchLog();
    });
  });

  // the field was left or Enter was pressed
  function commitReference() {
    if (!refText.trim()) return clearReference();
    const parsed = parseReference(refText);
    refInvalid = !parsed;
    if (parsed) {
      reference = referenceText(parsed);
      refText = reference;
    }
  }
  function clearReference() {
    refInvalid = false;
    reference = "";
    refText = "";
  }

  // the entry as the CLI prints it; an older server sends no line
  const text = (e) => e.line || [e.time, e.level, e.message].filter(Boolean).join(" ");
</script>

<div class="panel chemorc-log" data-testid="chemorc-log">
  <div class="panel-header log-head">
    <h3>chemOrc's own log</h3>
  </div>
  <p class="log-intro">
    What chemOrc itself did and decided, from <code>logs/chem_orc.log</code> and its older files: the same lines as
    <code>chemOrc system check log</code>, newest last.
  </p>

  <div class="log-filters">
    <div class="log-field ref-field">
      <label for="chemorc-log-ref">Error reference</label>
      <div class="ref-input">
        <input
          id="chemorc-log-ref"
          type="text"
          placeholder="1a2b3c4d/5e6f7a"
          autocomplete="off"
          spellcheck="false"
          aria-invalid={refInvalid}
          aria-describedby={refInvalid ? "chemorc-log-ref-hint" : undefined}
          bind:value={refText}
          onchange={commitReference}
        />
        <button class="btn btn-neutral" disabled={!refText && !reference} onclick={clearReference}>Clear</button>
      </div>
    </div>
    <div class="log-field">
      <label for="chemorc-log-limit">Lines</label>
      <select id="chemorc-log-limit" bind:value={limit} onchange={fetchLog}>
        <option value="100">100 lines</option>
        <option value="500">500 lines</option>
        <option value="2000">2000 lines</option>
      </select>
    </div>
    <div class="log-field">
      <label for="chemorc-log-since">Since</label>
      <input id="chemorc-log-since" type="text" placeholder="e.g. 3d, 2h or 2026-12-01" disabled={referenceSet} bind:value={since} onchange={fetchLog} />
    </div>
    <label class="check log-check">
      <input type="checkbox" bind:checked={onlyInstance} disabled={!selectedInstance || referenceSet} onchange={fetchLog} />
      Only lines of
      {#if selectedInstance}<span class="instance-name">{selectedInstance}</span>{:else}the selected instance{/if}
    </label>
    <div class="log-actions">
      <button class="btn btn-neutral" disabled={reading} onclick={fetchLog}>{reading ? "Reading..." : "Refresh"}</button>
    </div>
  </div>

  {#if refInvalid}
    <div class="ref-hint" id="chemorc-log-ref-hint" role="alert" data-testid="chemorc-log-ref-hint">
      That is not an error reference. It looks like 1a2b3c4d or 1a2b3c4d/5e6f7a, as in "(reference 1a2b3c4d/5e6f7a)".
    </div>
  {/if}
  {#if referenceSet}
    <div class="log-intro" data-testid="chemorc-log-ref-note">
      Showing the lines of reference <code>{reference}</code> only. "Since" and "Only lines of" are not applied while it is set.
    </div>
  {/if}

  <div class="terminal-logs log-lines">
    <DataState
      loading={reading || (entries === null && !failure)}
      error={failure}
      empty={!entries || entries.length === 0}
      emptyText={referenceSet
        ? "No lines for this reference in chemOrc's log. Older log files may have been removed."
        : "No log lines match."}
      failedText="The log could not be read."
      onRetry={fetchLog}
    >
      {#if truncated}
        <div class="log-note">Older lines are left out; ask for more lines or a later "since".</div>
      {/if}
      {#each entries as e, i (i)}
        <div class="log-line" class:warn={e.level === "warn"} class:error={e.level === "error" || e.level === "fatal" || e.level === "panic"}>{text(e)}</div>
      {/each}
    </DataState>
  </div>
</div>

<style>
  .chemorc-log {
    padding: 20px;
    display: flex;
    flex-direction: column;
    gap: 12px;
  }
  .log-head {
    border-bottom: 1px solid var(--border-color);
    padding-bottom: 10px;
  }
  .log-head h3 {
    margin: 0;
    font-size: 18px;
    font-weight: 600;
  }
  .log-intro {
    margin: 0;
    font-size: 14px;
    color: var(--text-muted);
  }
  .log-filters {
    display: flex;
    align-items: flex-end;
    flex-wrap: wrap;
    gap: 12px;
  }
  .log-field {
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .log-field label {
    font-size: 12px;
    font-weight: 600;
    color: var(--text-secondary);
  }
  .log-field select,
  .log-field input {
    padding: 6px 12px;
    border-radius: var(--radius-sm);
    background: var(--bg-tertiary);
    border: 1px solid var(--border-color);
    color: var(--text-color);
    font-size: 13px;
    margin: 0;
  }
  .ref-field {
    flex: 1 1 260px;
  }
  .ref-input {
    display: flex;
    gap: 8px;
  }
  .ref-input input {
    flex: 1;
    min-width: 0;
    font-family: monospace;
  }
  .ref-input .btn {
    padding: 6px 14px;
    font-size: 13px;
  }
  .ref-hint {
    font-size: 13px;
    color: var(--color-danger, #f08a80);
  }
  .log-check {
    padding-bottom: 8px;
  }
  .log-actions {
    margin-left: auto;
  }
  .log-actions .btn {
    padding: 8px 14px;
    font-size: 13px;
  }
  .log-lines {
    background: #121214;
    color: #a9b1d6;
    font-family: monospace;
    font-size: 12px;
    padding: 14px;
    border-radius: var(--radius-md);
    border: 1px solid var(--border-color);
    height: 420px;
    overflow: auto;
    box-shadow: inset 0 2px 8px rgba(0, 0, 0, 0.5);
  }
  .log-line {
    white-space: pre;
    line-height: 1.5;
  }
  .log-line.warn {
    color: #e6c07b;
  }
  .log-line.error {
    color: #f08a80;
  }
  .log-note {
    color: #8fa3b8;
    font-style: italic;
    white-space: normal;
  }
</style>
