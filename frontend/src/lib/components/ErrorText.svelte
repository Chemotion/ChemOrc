<script>
  // An error message with each "(reference <run>/<op>)" in it as a button that
  // opens chemOrc's own log on that reference. Plain text nodes only, never HTML.
  import { splitReferences } from "../util/log-reference.js";

  let { text = "", onOpenReference } = $props();
  const parts = $derived(splitReferences(text));
</script>

{#each parts as part, i (i)}{#if part.ref && onOpenReference}(<button
        type="button"
        class="ref-link"
        title="Show the lines of this reference in chemOrc's log"
        onclick={() => onOpenReference(part.ref)}>reference {part.ref}</button
      >){:else if part.ref}(reference {part.ref}){:else}{part.text}{/if}{/each}

<style>
  .ref-link {
    background: none;
    border: none;
    padding: 0;
    margin: 0;
    font: inherit;
    color: inherit;
    text-decoration: underline;
    cursor: pointer;
  }
  .ref-link:focus-visible {
    outline: 2px solid currentColor;
    outline-offset: 2px;
    border-radius: 2px;
  }
</style>
