<script>
  // The square button beside the rail's title. With fewer than two instances
  // it makes a new one; from the second on it opens the list of them, to
  // switch to another or make one more. A single instance that is not selected
  // (its selection failed) is listed too, or nothing could select it.
  let { instances = [], selectedInstance = "", onSelect, onNew } = $props();

  let open = $state(false);
  let root = $state(null);
  let button = $state(null);
  const many = $derived(instances.length > 1 || (instances.length === 1 && !selectedInstance));
  const label = $derived(many ? "Switch instance" : "New instance");

  function press() {
    if (many) open = !open;
    else onNew();
  }
  function close() {
    open = false;
  }
  function choose(name) {
    close();
    button.focus();
    if (name !== selectedInstance) onSelect(name);
  }
  function makeNew() {
    close();
    button.focus();
    onNew();
  }
  function onKeydown(event) {
    if (event.key !== "Escape" || !open) return;
    close();
    button.focus();
  }
  // a press or a Tab that leaves the list closes it
  function leave(event) {
    if (open && !root.contains(event.target)) close();
  }
</script>

<svelte:window onkeydown={onKeydown} onpointerdown={leave} onfocusin={leave} />

<div class="switcher" bind:this={root}>
  <button
    type="button"
    class="switcher-button"
    bind:this={button}
    aria-label={label}
    title={label}
    aria-expanded={many ? open : undefined}
    onclick={press}><span aria-hidden="true">{many ? "🔃" : "➕"}</span></button
  >
  {#if open && many}
    <div class="switcher-list" role="group" aria-label="Instances">
      {#each instances as name (name)}
        <button type="button" class="switcher-item instance-name" aria-current={name === selectedInstance ? "true" : undefined} onclick={() => choose(name)}
          >{name}</button
        >
      {/each}
      <button type="button" class="switcher-item switcher-new" onclick={makeNew}>New instance</button>
    </div>
  {/if}
</div>

<style>
  .switcher {
    margin-left: auto;
    flex: none;
  }
  .switcher-button {
    display: flex;
    align-items: center;
    justify-content: center;
    width: 28px;
    height: 28px;
    padding: 0;
    font-size: 13px;
    background: var(--dc-panel);
    border: 1px solid var(--dc-line);
    border-radius: 7px;
    cursor: pointer;
  }
  .switcher-button:hover {
    background: var(--dc-panel2);
  }
  /* placed against the brand row (app.css), over the navigation below it */
  .switcher-list {
    position: absolute;
    left: 12px;
    right: 12px;
    top: 36px;
    z-index: 30;
    display: flex;
    flex-direction: column;
    max-height: 60vh;
    overflow-y: auto;
    padding: 4px;
    background: var(--dc-panel);
    border: 1px solid var(--dc-line);
    border-radius: 8px;
    box-shadow: var(--shadow-md);
  }
  .switcher-item {
    flex: none;
    padding: 8px 10px;
    text-align: left;
    overflow-wrap: anywhere;
    font-size: 12.5px;
    background: transparent;
    border: none;
    border-radius: 5px;
    cursor: pointer;
  }
  .switcher-item:hover,
  .switcher-item[aria-current] {
    background: var(--dc-panel2);
  }
  .switcher-new {
    border-top: 1px solid var(--dc-line);
    border-radius: 0;
    color: var(--text-main);
    font-weight: 600;
  }
</style>
