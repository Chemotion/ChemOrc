<script>
  // One short sentence under a heading, with an (i) before it that holds the
  // full explanation (before, so that its tooltip opens inside the panel). `label` names what the (i) is about.
  import InfoTip from "./InfoTip.svelte";

  let { short, full, label, class: className = "", style = "" } = $props();
</script>

<p class="lede {className}" {style}>
  {#if full}<InfoTip text={full} {label} />{/if}
  <span>{short}</span>
</p>

<style>
  .lede {
    display: flex;
    align-items: center;
    gap: 8px;
    flex-wrap: wrap;
  }
</style>
