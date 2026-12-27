<script module>
  let next = 0;

  // The list GET /api/system/compose-sources gives (engine.ComposeSources),
  // reduced to what the picker shows. When it can't be read, the built-in
  // file and the own file are still offered.
  export const fallbackSources = {
    default: "embedded",
    sources: [
      { kind: "built-in", value: "embedded", label: "Built into this chemOrc (no download)", selectable: true },
      { kind: "own", label: "A compose file of your own (path or URL)", selectable: true }
    ]
  };

  // the <option> value of a source: the own file has no value of its own
  export const optionValue = (source) => (source.kind === "own" ? "own" : source.value);
</script>

<script>
  import { readJSON } from "../util/http-error.js";
  import { apiFetch } from "../state/api.js";

  // Which compose file to create or upgrade an instance with: the list the
  // CLI menu offers too. The built-in file (the default) needs no network;
  // other ELN versions this chemOrc supports come by their pinned URLs; a
  // newer ELN than this chemOrc ships is a note, not a choice (update
  // chemOrc first); "your own" reveals a field for a path or URL. value is
  // what goes into the request's "use".
  let { purpose = "new", instance = "", value = $bindable("embedded") } = $props();

  const id = `compose-source-${++next}`;
  let list = $state(fallbackSources);
  let choice = $state("embedded");
  let own = $state("");
  let failed = $state("");
  let run = 0;

  // The list can't be read: the built-in file and the own file stay offered,
  // and the failure is said.
  async function load() {
    const mine = ++run;
    const params = new URLSearchParams({ for: purpose });
    if (instance) params.set("instance", instance);
    failed = "";
    try {
      const res = await apiFetch(`/api/system/compose-sources?${params}`);
      const data = await readJSON(res);
      if (mine !== run) return;
      if (!res.ok) {
        failed = (data && data.error) || `The request failed (HTTP ${res.status}).`;
      } else if (data && Array.isArray(data.sources)) {
        list = data;
        choice = data.default || "embedded";
      }
    } catch (e) {
      if (mine === run) failed = e.message;
    }
  }

  const selectable = $derived((list.sources || []).filter((s) => s.selectable));
  const newer = $derived((list.sources || []).find((s) => s.kind === "newer"));

  $effect(() => {
    value = choice === "own" ? own.trim() : choice;
  });

  $effect(() => {
    purpose;
    instance;
    load();
    return () => run++;
  });
</script>

<div class="form-group">
  <label for={id}>Compose file</label>
  <select id={id} bind:value={choice} class="compose-source-select">
    {#each selectable as source (optionValue(source))}
      <option value={optionValue(source)}>{source.label}</option>
    {/each}
  </select>
  <small class="compose-source-help">
    The file built into this chemOrc needs no network. Your own file is a path on the machine chemOrc runs on, or a URL.
  </small>
  {#if failed}
    <small class="compose-source-note" role="alert">
      The other ELN versions could not be listed: {failed}
      <button type="button" class="btn btn-neutral btn-sm" onclick={load}>Try again</button>
    </small>
  {/if}
  {#if newer}
    <small class="compose-source-note" data-testid="compose-source-newer">{newer.label}</small>
  {/if}
</div>
{#if choice === "own"}
  <div class="form-group">
    <label for={`${id}-own`}>Path or URL of your compose file</label>
    <input id={`${id}-own`} type="text" bind:value={own} placeholder="e.g. /srv/compose.yml or https://example.org/compose.yml" required />
  </div>
{/if}

<style>
  .compose-source-select {
    width: 100%;
    padding: 8px;
    border-radius: var(--radius-md);
    background: var(--bg-tertiary);
    border: 1px solid var(--border-color);
    color: var(--text-color);
  }
  .compose-source-help,
  .compose-source-note {
    display: block;
    margin-top: 4px;
    color: var(--text-muted);
  }
  .compose-source-note {
    color: var(--color-warning, var(--text-muted));
  }
</style>
