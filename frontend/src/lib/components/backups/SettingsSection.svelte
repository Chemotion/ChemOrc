<script>
  // One folded setting of the Backups page. Its summary says the present
  // value in one line, and whether changes in it are not saved.
  let { id, title, present, unsaved = false, open = $bindable(false), children } = $props();
</script>

<details class="card" {id} bind:open>
  <summary>
    <h3 class="section-title">{title}</h3>
    <span class="present">{present}</span>
    {#if unsaved}<span class="badge pill unsaved">unsaved changes</span>{/if}
  </summary>
  <div class="body">
    {@render children?.()}
  </div>
</details>

<style>
  summary h3 {
    display: inline;
  }
  .present {
    display: block;
    margin: 4px 0 0 20px;
    color: var(--dc-ink2);
    font-size: 13px;
    overflow-wrap: anywhere;
  }
  .unsaved {
    margin-left: 10px;
    border: 1px solid var(--dc-warn-line);
    background: var(--dc-warn-bg);
    color: var(--dc-warn);
  }
  .body {
    display: flex;
    flex-direction: column;
    gap: 14px;
    margin-top: 14px;
    padding-top: 14px;
    border-top: 1px solid var(--dc-line);
  }
</style>
