<script>
  // The card of the question that waits for an answer (see ask.svelte.js).
  import { asking } from "../state/ask.svelte.js";
  import { modal } from "../util/modal.js";
  import { loggedOut } from "../state/app-state.js";

  const question = $derived(asking.current);
  let typed = $state("");
  // every question starts with an empty field, however the last one ended
  $effect(() => {
    question;
    typed = "";
  });
  const blocked = $derived(!!question?.label && typed.trim() === "");

  function agree() {
    if (blocked || question.choices) return;
    const value = question.label ? typed : true;
    typed = "";
    question.answer(value);
  }
  function cancel() {
    typed = "";
    question.answer(undefined);
  }
  // in front of every other modal, so Escape belongs to this one alone
  function onKeydown(event) {
    // logged out, only the login is on offer: nothing behind it is answered
    if (!question || event.key !== "Escape" || $loggedOut) return;
    event.stopImmediatePropagation();
    cancel();
  }
</script>

<svelte:window onkeydowncapture={onKeydown} />

{#if question}
  {#key question}
    <div class="modal-backdrop ask-backdrop">
      <form class="modal-card ask-card" class:wide={question.choices} use:modal data-testid="ask-dialog" onsubmit={(e) => { e.preventDefault(); agree(); }}>
        <div class="modal-header"><h2>{question.title}</h2></div>
        <div class="modal-body">
          <p class="ask-text">{question.text}</p>
          {#if question.label}
            <div class="form-group">
              <label for="ask-value">{question.label}</label>
              <input id="ask-value" type="text" bind:value={typed} autocomplete="off" spellcheck="false" />
            </div>
          {/if}
        </div>
        <div class="modal-footer">
          <button type="button" class="btn btn-neutral" onclick={cancel}>{question.cancel ?? "Cancel"}</button>
          {#if question.choices}
            {#each question.choices as choice (choice.value)}
              <button type="button" class="btn btn-{choice.role}" onclick={() => question.answer(choice.value)}>{choice.label}</button>
            {/each}
          {:else}
            <button type="submit" class="btn btn-{question.role}" disabled={blocked}>{question.action}</button>
          {/if}
        </div>
      </form>
    </div>
  {/key}
{/if}

<style>
  .ask-backdrop { z-index: 1200; }
  .wide { max-width: 640px; }
  .ask-text { white-space: pre-line; overflow-wrap: anywhere; font-size: 14px; color: var(--text-secondary); }
</style>
