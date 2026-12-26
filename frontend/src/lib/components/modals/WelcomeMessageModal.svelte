<script>
  // The text on the ELN's start page: written on the left, previewed on the
  // right. It reads the text each time it opens.
  import { untrack } from "svelte";
  import { modal } from "../../util/modal.js";
  import { errorText, readJSON } from "../../util/http-error.js";
  import { ask } from "../../state/ask.svelte.js";
  import { apiFetch, getJSON, instancePath, sendJSON } from "../../state/api.js";
  import { WELCOME_FILE } from "../../state/services-configs.js";
  import DataState from "../DataState.svelte";
  import ErrorText from "../ErrorText.svelte";
  import MarkdownPreview from "../MarkdownPreview.svelte";

  let {
    show = false,
    instanceName = "",
    file = null, // the entry of GET .../configs: {exists, note}
    onclose,
    onhold, // (held): whether closing would lose what was typed
    onsaved, // (message): it was saved or removed
    onfailed // it failed, maybe after the file was written
  } = $props();

  let text = $state("");
  let saved = $state(null); // the text the instance has, null until read
  let loading = $state(false);
  let loadError = $state("");
  let working = $state(false);
  let error = $state("");
  const changed = $derived(saved !== null && text !== saved);

  let run = 0; // an answer for an earlier opening is dropped

  async function load() {
    const mine = ++run;
    saved = null;
    text = loadError = error = "";
    loading = true;
    try {
      const data = await getJSON(`${instancePath(instanceName, "configs", "file")}?filename=${encodeURIComponent(WELCOME_FILE)}`);
      if (mine === run) text = saved = (data.content || "").replace(/\r\n?/g, "\n"); // as a text field keeps it
    } catch (e) {
      if (mine === run) loadError = e.message;
    } finally {
      if (mine === run) loading = false;
    }
  }

  $effect(() => {
    if (show && instanceName) untrack(load);
    else run++;
  });
  $effect(() => onhold?.(show && (changed || working)));

  async function send(request, done) {
    working = true;
    error = "";
    try {
      const res = await request();
      const data = await readJSON(res);
      if (!res.ok) throw new Error(errorText(data, `The request failed (HTTP ${res.status}).`));
      onsaved?.(done);
      onclose?.();
    } catch (e) {
      error = e.message;
      onfailed?.();
    } finally {
      working = false;
    }
  }

  const save = () => send(() => sendJSON(`${instancePath(instanceName, "configs", "file")}?filename=${encodeURIComponent(WELCOME_FILE)}`, "POST", { content: text }), "The welcome message is saved.");

  async function remove() {
    if (!(await ask(`Remove the welcome message of ${instanceName}?`, { action: "Remove", role: "delete" }))) return;
    await send(() => apiFetch(`${instancePath(instanceName, "configs", "file")}?filename=${encodeURIComponent(WELCOME_FILE)}`, { method: "DELETE" }), "The welcome message is removed.");
  }
</script>

{#if show}
  <div class="modal-backdrop">
    <div class="modal-card welcome-card" use:modal>
      <div class="modal-header">
        <h2>Welcome Message of {instanceName}</h2>
        <button class="modal-close" aria-label="Close dialog" disabled={working || changed} onclick={() => onclose?.()}>&times;</button>
      </div>
      <div class="modal-body">
        <DataState {loading} error={loadError} empty={saved === null} emptyText="The message has not been read." failedText="The message could not be read." onRetry={load}>
          <p>{file?.note}</p>
          {#if error}
            <p class="danger-text" role="alert"><ErrorText text={error} /></p>
          {/if}
          <div class="welcome-panes">
            <label>
              <span>Text (Markdown)</span>
              <textarea bind:value={text} disabled={working} placeholder={"# Welcome\n\nWrite to **support@example.org** if you need help."}></textarea>
            </label>
            <section aria-label="Preview">
              <span>Preview</span>
              <div class="welcome-preview">
                {#if text.trim()}<MarkdownPreview {text} />{:else}<span class="empty-hint">No message.</span>{/if}
              </div>
            </section>
          </div>
        </DataState>
      </div>
      <div class="modal-footer">
        {#if file?.exists}
          <button type="button" class="btn btn-delete" disabled={working || saved === null} onclick={remove}>Remove</button>
        {/if}
        <button type="button" class="btn btn-neutral" disabled={working} onclick={() => onclose?.()}>{changed ? "Discard Changes" : "Close"}</button>
        <button type="button" class="btn btn-save" disabled={working || !changed || !text.trim()} onclick={save}>Save</button>
      </div>
    </div>
  </div>
{/if}

<style>
  .welcome-card {
    width: 90%;
    max-width: 1000px;
  }
  .welcome-panes {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(280px, 1fr));
    gap: 16px;
  }
  .welcome-panes label,
  .welcome-panes section {
    display: flex;
    flex-direction: column;
    gap: 6px;
    min-width: 0;
  }
  textarea,
  .welcome-preview {
    box-sizing: border-box;
    width: 100%;
    height: 45vh;
    padding: 12px;
    border: 1px solid var(--border-color);
    border-radius: var(--radius-md);
    background-color: var(--bg-primary);
    color: var(--text-main);
  }
  textarea {
    font-family: monospace;
    font-size: 13px;
    resize: none;
  }
  .welcome-preview {
    overflow: auto;
  }
</style>
