<script>
  // A file field in the dashboard's own look. The browser's field lies
  // invisibly over the drawn one, so clicking, dropping a file, the keyboard
  // and screen readers work as they always do.
  // `onfiles` gets the chosen files as an array; choosing the same file again
  // calls it again. `chosen` is the text shown for the choice.
  let { id = undefined, label = undefined, accept = undefined, multiple = false, disabled = false, chosen = "", onfiles } = $props();

  function change(event) {
    const files = [...(event.currentTarget.files || [])];
    if (files.length) onfiles(files);
  }
</script>

<div class="file-field" class:off={disabled}>
  <input {id} type="file" aria-label={label} {accept} {multiple} {disabled} title="" onclick={(e) => (e.currentTarget.value = "")} onchange={change} />
  <span class="btn btn-sm btn-neutral file-button" aria-hidden="true">{multiple ? "Choose Files" : "Choose File"}</span>
  <span class="file-name" class:none={!chosen} aria-live="polite">{chosen || (multiple ? "No files chosen" : "No file chosen")}</span>
</div>

<style>
  .file-field {
    position: relative;
    display: flex;
    align-items: center;
    gap: 12px;
    min-width: 0;
    padding: 6px;
    background-color: var(--bg-primary);
    border: 1px solid var(--border-color);
    border-radius: var(--radius-sm);
  }
  .file-field:focus-within {
    border-color: var(--color-primary);
    box-shadow: 0 0 0 3px var(--color-primary-glow);
  }
  .file-field:hover:not(.off) .file-button {
    color: var(--btn-neutral-hover-ink);
    background-color: var(--btn-neutral-hover-bg);
  }
  input {
    position: absolute;
    inset: 0;
    width: 100%;
    height: 100%;
    opacity: 0;
    cursor: pointer;
  }
  .off { opacity: 0.5; }
  .off input { cursor: not-allowed; }
  .file-button { flex: none; }
  .file-name { min-width: 0; font-size: 13px; overflow-wrap: anywhere; }
  .none { color: var(--text-muted); }
</style>
