<script>
  // What one service runs: its image, the other images the service matrix
  // allows (with `takesAny` any other), and the way back to the image before.
  // `choice` ({image, from}) is what is picked for it and for the services
  // that change together with it.
  import { otherOptions, optionLabel, pinText } from "../util/service-versions.js";

  let { service: s, choice, takesAny = false, together, disabled = false, onpick, onchange, onrollback } = $props();

  const here = $derived(s.source === "here");
  const picked = $derived(choice?.image || "");
  const others = $derived(otherOptions(s));
</script>

{#if !here}<div class="svc-muted">On this computer it would run:</div>{/if}
{#if s.movable && !takesAny && others.length}
  <select class="svc-image" aria-label={`Image of ${s.name}`} value={picked || s.image} {disabled} onchange={(e) => onpick(e.currentTarget.value)}>
    <option value={s.image}>{s.image}{here ? " (runs now)" : ""}</option>
    {#each others as o (o.image)}
      <option value={o.image}>{optionLabel(o)}</option>
    {/each}
  </select>
{:else}
  <code>{s.image}</code>
{/if}
{#if takesAny}
  <input
    class="svc-image"
    type="text"
    aria-label={`Image of ${s.name}`}
    placeholder="another image"
    list={`svc-images-${s.name}`}
    value={picked}
    {disabled}
    oninput={(e) => onpick(e.currentTarget.value)}
  />
  <datalist id={`svc-images-${s.name}`}>
    {#each others as o (o.image)}
      <option value={o.image}>{optionLabel(o)}</option>
    {/each}
  </datalist>
{/if}
{#if s.movable && picked.trim() && picked.trim() !== s.image}
  {#if choice.from === s.name}
    <div class="svc-row">
      <button type="button" class="btn btn-apply btn-sm" {disabled} onclick={onchange}>Change {together}</button>
      <button type="button" class="btn btn-neutral btn-sm" {disabled} onclick={() => onpick("")}>Cancel</button>
    </div>
  {:else}
    <div class="svc-muted">changes together with {choice.from}</div>
  {/if}
{/if}
{#if s.product}<div class="svc-muted">{s.product}</div>{/if}
{#if pinText(s)}<div class="svc-muted">{pinText(s)}</div>{/if}
{#if s.default_image && s.default_image !== s.image}
  <div class="svc-muted">this ELN release comes with: <code>{s.default_image}</code></div>
{/if}
{#if !s.movable}<div class="svc-muted">changes only with a full ELN upgrade</div>{/if}
{#if s.previous_image}
  <div class="svc-muted">
    previous: <code>{s.previous_image}</code>
    {#if s.movable}
      <button type="button" class="btn btn-neutral btn-sm" aria-label={`Roll back ${s.name}`} {disabled} onclick={onrollback}>Roll back</button>
    {/if}
  </div>
{/if}

<style>
  .svc-image {
    display: block;
    width: 100%;
    max-width: 520px;
    padding: 6px 8px;
    font-family: var(--font-mono);
    font-size: 12.5px;
  }
  code + .svc-image {
    margin-top: 6px;
  }
  .svc-row {
    display: flex;
    gap: 8px;
    margin-top: 6px;
  }
</style>
