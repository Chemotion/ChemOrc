<script>
  import { modal } from "../../util/modal.js";
  import { untrack } from "svelte";
  import DataState from "../DataState.svelte";
  import EnvSettingsForm from "../EnvSettingsForm.svelte";
  import { configKindForFilename } from "../../state/services-configs.js";

  let {
    show = false,
    selectedInstance = "",
    selectedConfigName = "",
    configs = [],
    loading = false,
    // the fetch of what the editor shows: {loading, error}
    fetchState = { loading: false, error: "" },
    // What the ELN reads from the file, as a (possibly nested) map: fetched by
    // services-configs.js's openConfigEditor and refreshed after each change.
    structuredConfigData = {},
    // The file's two sections, {shared, production}, each a map (null for a
    // file without sections: .env).
    structuredSections = null,
    // The dotted keys the image's own file has (null while unknown): only those
    // can be reset to something; any other key can only be cleared.
    structuredImageKeys = null,
    // The same per section, {shared: [...], production: [...]} (null while
    // unknown).
    structuredImageSections = null,
    onretry,
    onclose,
    onSaveStructuredKey,
    onDeleteStructuredKey,
    onEnvSaved
  } = $props();

  // The file's structured kind comes from the API's config list (`kind`).
  let structuredKind = $derived(configKindForFilename(configs, selectedConfigName));

  // Flattens a (possibly nested) config map into dotted-key rows for display,
  // e.g. {chemspectra: {url: "x"}} -> [["chemspectra.url", "x"]]. A dot
  // inside a key is written \. (as the API takes it back); a list stays one
  // row.
  function flattenEntries(obj, prefix = "") {
    const rows = [];
    for (const key of Object.keys(obj || {})) {
      const escaped = key.replace(/\\/g, "\\\\").replace(/\./g, "\\.");
      const dottedKey = prefix ? `${prefix}.${escaped}` : escaped;
      const value = obj[key];
      if (value && typeof value === "object" && !Array.isArray(value)) {
        rows.push(...flattenEntries(value, dottedKey));
      } else {
        rows.push([dottedKey, value]);
      }
    }
    return rows;
  }

  // The ELN's .env has a form for the settings it knows; the list below it
  // then holds only the other variables. formNames are those of the form
  // (null while it isn't there: the list holds every variable).
  let isEnv = $derived(structuredKind === "env");
  let formNames = $state.raw(null);
  $effect.pre(() => {
    if (!show || !isEnv) formNames = null;
  });
  let otherOnly = $derived(isEnv && formNames !== null);

  const hasKeys = (m) => !!m && Object.keys(m).length > 0;

  // With keys in both sections the editor shows two groups, each row edited
  // in its own section; with keys in one only, one list, and a change goes
  // to the section the ELN reads the key from (chosen by the server).
  let twoGroups = $derived(!!structuredSections && hasKeys(structuredSections.shared) && hasKeys(structuredSections.production));

  const GROUPS = [
    { section: "shared", title: "Shared settings", hint: "Used unless production has its own value." },
    { section: "production", title: "Production settings", hint: "These are the values the ELN uses." }
  ];

  // The groups to show: each has its rows {id, key, value, section}. A row's
  // id is unique across groups, since the same key can be in both.
  let groups = $derived(
    twoGroups
      ? GROUPS.map((g) => ({
          ...g,
          rows: flattenEntries(structuredSections[g.section]).map(([key, value]) => ({ id: `${g.section}:${key}`, key, value, section: g.section }))
        }))
      : [{ section: null, title: "", hint: "", rows: flattenEntries(structuredConfigData).filter(([key]) => !otherOnly || !formNames.has(key)).map(([key, value]) => ({ id: key, key, value, section: null })) }]
  );

  let allRows = $derived(groups.flatMap((g) => g.rows));
  let productionKeys = $derived(new Set(twoGroups ? groups[1].rows.map((r) => r.key) : []));

  // Lists of plain strings and numbers are edited as text, one entry per
  // line; a list holding anything else stays JSON text, like a mapping.
  const isPlain = (v) => typeof v === "string" || typeof v === "number";
  const isPlainList = (v) => Array.isArray(v) && v.every(isPlain);

  // The form only ever shows/edits values as text, but the file holds typed
  // scalars (e.g. database.yml's `pool: 5` is a YAML integer, not a string):
  // re-saving every edit as a plain string would quietly turn `pool: 5` into
  // `pool: "5"`. originalValueById remembers each existing row's real
  // (pre-edit) value so coerceValue can convert the edited text back to its
  // type before it is saved.
  let originalValueById = $derived(Object.fromEntries(allRows.map((r) => [r.id, r.value])));

  // Converts a text-input value back to the type `original` had (number,
  // boolean, or string). For a brand-new key (original === undefined, i.e.
  // the "Add key" row, which has no prior type to preserve) this instead
  // auto-detects "true"/"false"/numeric-looking text for convenience.
  function coerceValue(rawText, original) {
    if (isPlainList(original)) {
      const entries = rawText.split("\n").map((l) => l.trim()).filter((l) => l !== "");
      const numbers = original.length > 0 && original.every((v) => typeof v === "number");
      if (numbers && entries.every((e) => Number.isFinite(Number(e)))) return entries.map(Number);
      return entries;
    }
    if (original !== null && typeof original === "object") {
      return rawText; // a list or mapping of anything else: its JSON text, which the API reads as YAML
    }
    if (typeof original === "boolean") {
      if (rawText === "true") return true;
      if (rawText === "false") return false;
      return rawText;
    }
    if (typeof original === "number") {
      const n = Number(rawText);
      return rawText.trim() !== "" && Number.isFinite(n) ? n : rawText; // "Infinity" stays text: JSON has no such number
    }
    if (original === undefined) {
      if (rawText === "true") return true;
      if (rawText === "false") return false;
      if (rawText.trim() !== "" && Number.isFinite(Number(rawText))) return Number(rawText);
    }
    return rawText;
  }

  const textOf = (value) =>
    value == null ? "" : isPlainList(value) ? value.join("\n") : typeof value === "object" ? JSON.stringify(value) : String(value);

  // Per-row edit buffer, keyed by row id. It starts again from the data when
  // that changes (modal (re)opened, or a save/delete round-trip refreshed
  // it), but a row the user is editing keeps its text as long as the value
  // under it is the same: saving one row must not wipe the others' edits.
  let editedValues = $state({});
  let baseTexts = {};
  function resetEdits(rows, shown) {
    if (!shown) editedValues = {}; // closed: the next opening starts from the data
    const next = {};
    const base = {};
    for (const r of rows) {
      base[r.id] = textOf(r.value);
      next[r.id] = r.id in editedValues && baseTexts[r.id] === base[r.id] ? editedValues[r.id] : base[r.id];
    }
    baseTexts = base;
    editedValues = next;
  }
  // before the DOM update, so a new row has its text when its field appears;
  // what resetEdits reads and writes is not a dependency
  $effect.pre(() => {
    const rows = allRows;
    const shown = show;
    untrack(() => resetEdits(rows, shown));
  });

  let newKeyName = $state("");
  let newKeyValue = $state("");
  let newKeySection = $state("production");
  // closed: what was typed for one file is not there for the next
  $effect.pre(() => {
    if (show) return;
    newKeyName = "";
    newKeyValue = "";
    newKeySection = "production";
  });

  function saveStructuredKey(row, text) {
    onSaveStructuredKey?.({ kind: structuredKind, key: row.key, section: row.section, value: coerceValue(text, originalValueById[row.id]) });
  }

  function deleteStructuredKey(row) {
    onDeleteStructuredKey?.({ kind: structuredKind, key: row.key, section: row.section });
  }

  function addStructuredKey() {
    const key = newKeyName.trim();
    if (!key) return;
    onSaveStructuredKey?.({
      kind: structuredKind,
      key,
      section: twoGroups ? newKeySection : null,
      value: coerceValue(newKeyValue, undefined)
    });
    newKeyName = "";
    newKeyValue = "";
  }

  // Reset when the image's own file has the key (in this row's section, when
  // the rows are grouped), else Clear.
  function imageHas(row) {
    const keys = row.section && structuredImageSections ? structuredImageSections[row.section] : structuredImageKeys;
    return keys == null || keys.includes(row.key);
  }

  // A name for a row's controls: unique even when the key is in both groups.
  const where = (row) => (row.section ? ` (${row.section})` : "");

  function handleClose() {
    onclose?.();
  }
</script>

{#if show}
  <div class="modal-backdrop">
    <div class="modal-card" use:modal style="max-width: 750px; width: 90%;">
      <div class="modal-header">
        <h2>Edit Configuration: {selectedConfigName}</h2>
        <button class="modal-close" aria-label="Close dialog" onclick={handleClose}>&times;</button>
      </div>
      <div class="modal-body" style="padding: 16px;">
        <div style="display: flex; justify-content: space-between; align-items: center; margin-bottom: 8px;">
          <span style="font-size: 13px; color: var(--text-muted);">
            Instance: <strong class="instance-name">{selectedInstance}</strong>
          </span>

        </div>

        <DataState
          loading={fetchState.loading}
          error={fetchState.error}
          empty={fetchState.loading}
          failedText="The file could not be read."
          onRetry={() => onretry?.()}
        >
          <div class="structured-config-form">
            {#if isEnv}
              <EnvSettingsForm
                instance={selectedInstance}
                onnames={(names) => (formNames = names)}
                onsaved={(res) => onEnvSaved?.({ kind: structuredKind, ...res })}
              />
            {/if}
            {#if otherOnly}
              <h3 style="font-size: 14px; margin: 12px 0 0;">Other variables</h3>
              <p style="color: var(--text-muted); font-size: 12px; margin: 0 0 6px;">For variables that are not listed above</p>
            {/if}
            {#if allRows.length === 0}
              <p style="color: var(--text-muted); font-size: 13px;">{otherOnly ? "No other variables are set." : "The file has no settings yet."}</p>
            {/if}
            {#each groups as group (group.section)}
              <div class="structured-config-group" style={group.section ? "margin-bottom: 12px;" : ""}>
              {#if group.section}
                <h3 style="font-size: 14px; margin: 8px 0 0;">{group.title}</h3>
                <p style="color: var(--text-muted); font-size: 12px; margin: 0 0 6px;">{group.hint}</p>
              {/if}
              {#each group.rows as row (row.id)}
                <div class="structured-config-item">
                  <div class="structured-config-row" style="display: flex; gap: 8px; align-items: center; margin-bottom: 6px;">
                    <label for={`structured-key-${row.id}`} style="flex: 0 0 220px; font-size: 12px; word-break: break-all;">
                      {row.key}
                    </label>
                    {#if isPlainList(row.value)}
                      <textarea
                        id={`structured-key-${row.id}`}
                        aria-label={row.section ? `${row.key}${where(row)}` : undefined}
                        rows={Math.min(Math.max(row.value.length, 2), 8)}
                        style="flex: 1;"
                        bind:value={editedValues[row.id]}
                        disabled={loading}
                      ></textarea>
                    {:else}
                      <input
                        id={`structured-key-${row.id}`}
                        aria-label={row.section ? `${row.key}${where(row)}` : undefined}
                        type="text"
                        style="flex: 1;"
                        bind:value={editedValues[row.id]}
                        disabled={loading}
                      />
                    {/if}
                    <button
                      type="button"
                      class="btn btn-sm btn-save"
                      aria-label={row.section ? `Save ${row.key}${where(row)}` : undefined}
                      disabled={loading}
                      onclick={() => saveStructuredKey(row, editedValues[row.id])}
                    >
                      Save
                    </button>
                    <button
                      type="button"
                      class="btn btn-sm btn-delete"
                      aria-label={row.section ? `${imageHas(row) ? "Reset" : "Clear"} ${row.key}${where(row)}` : undefined}
                      disabled={loading}
                      title={imageHas(row)
                        ? "Give this key the value the image's own file has"
                        : "The image's own file doesn't have this key: this removes the key"}
                      onclick={() => deleteStructuredKey(row)}
                    >
                      {imageHas(row) ? "Reset" : "Clear"}
                    </button>
                  </div>
                  {#if row.section === "shared" && productionKeys.has(row.key)}
                    <div class="structured-config-note" style="color: var(--text-muted); font-size: 12px; margin: -2px 0 6px 228px;">
                      Not in effect: production has its own value.
                    </div>
                  {/if}
                </div>
              {/each}
              </div>
            {/each}

            <div
              class="structured-config-add-row"
              style="display: flex; gap: 8px; align-items: center; margin-top: 12px; border-top: 1px solid var(--border-color, #ddd); padding-top: 12px;"
            >
              <input
                type="text"
                placeholder="new.key.name"
                aria-label="New configuration key name"
                style="flex: 0 0 220px;"
                bind:value={newKeyName}
                disabled={loading}
              />
              <input
                type="text"
                placeholder="value"
                aria-label="New configuration key value"
                style="flex: 1;"
                bind:value={newKeyValue}
                disabled={loading}
              />
              {#if twoGroups}
                <select aria-label="Section of the new key" bind:value={newKeySection} disabled={loading}>
                  <option value="production">Production</option>
                  <option value="shared">Shared</option>
                </select>
              {/if}
              <button
                type="button"
                class="btn btn-sm btn-save"
                disabled={loading || !newKeyName.trim()}
                onclick={addStructuredKey}
              >
                Add key
              </button>
            </div>
          </div>
        </DataState>
      </div>
      <div class="modal-footer">
        <button
          type="button"
          class="btn btn-neutral"
          onclick={handleClose}
        >
          Close
        </button>
      </div>
    </div>
  </div>
{/if}
