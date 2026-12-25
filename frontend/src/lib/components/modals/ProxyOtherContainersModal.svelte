<script>
  // Stop Proxy or Remove Proxy while containers that are not chemOrc's use
  // Traefik: the user types the word before the request is repeated with force.
  import { modal } from "../../util/modal.js";
  import { loggedOut } from "../../state/app-state.js";

  const WORD = "traefik";
  // pending: {action: "stop"|"remove", names}, or null
  let { pending, onConfirm, onCancel } = $props();
  let typed = $state("");
  // every opening asks afresh: a word typed for Stop must not confirm Remove
  $effect(() => {
    pending;
    typed = "";
  });
  const verb = $derived(pending?.action === "remove" ? "is removed" : "stops");
  const ready = $derived(typed === WORD);

  function cancel() {
    typed = "";
    onCancel();
  }

  function onKeydown(event) {
    if (!pending || event.key !== "Escape" || $loggedOut) return;
    event.stopImmediatePropagation();
    cancel();
  }

  function submit(event) {
    event.preventDefault();
    if (!ready) return;
    typed = "";
    onConfirm();
  }
</script>

<svelte:window onkeydowncapture={onKeydown} />

{#if pending}
  {#key pending}
    <div class="modal-backdrop">
      <form class="modal-card modal-danger" use:modal data-testid="proxy-other-containers" onsubmit={submit}>
        <div class="modal-header">
          <h2>{pending.action === "remove" ? "Remove the Proxy" : "Stop the Proxy"}</h2>
          <button type="button" class="modal-close" aria-label="Close dialog" onclick={cancel}>&times;</button>
        </div>
        <div class="modal-body">
          <p>Other containers use the reverse proxy (Traefik): <strong>{pending.names.join(", ")}</strong>.</p>
          <p class="warning-text">They can't be reached through Traefik once it {verb}.</p>
          <div class="form-group">
            <label for="proxy-other-confirm">Type <strong>{WORD}</strong> to go on anyway</label>
            <input id="proxy-other-confirm" type="text" bind:value={typed} placeholder={WORD} autocomplete="off" spellcheck="false" />
          </div>
        </div>
        <div class="modal-footer">
          <button type="button" class="btn btn-neutral" onclick={cancel}>Cancel</button>
          <button type="submit" class="btn btn-delete" disabled={!ready}>{pending.action === "remove" ? "Remove Proxy" : "Stop Proxy"}</button>
        </div>
      </form>
    </div>
  {/key}
{/if}
