<script>
  // The fields for the user's own HTTPS certificate: the one the proxy has,
  // the files for a new one, and what is wrong with them before they are saved.
  import FileField from "./FileField.svelte";
  import { CERTIFICATE_FILES } from "../state/proxy-certificate.svelte.js";

  let { certificate, help = "", disabled = false } = $props();

  const day = (time) => (time || "").slice(0, 10);

</script>

{#snippet describe(title, r, id)}
  <div {id} class="certificate">
    <strong>{title}</strong>
    <dl>
      <dt>Name</dt><dd>{r.name}</dd>
      <dt>Valid for</dt><dd>{r.hosts.join(", ") || "no host name"}</dd>
      <dt>Issued by</dt><dd>{r.issuer}</dd>
      <dt>Valid until</dt><dd>{day(r.until)} ({r.daysLeft} days)</dd>
    </dl>
    {#each r.warnings as w (w)}
      <div class="alert alert-warning" role="alert" style="font-size: 13px; margin: 8px 0 0;">{w}</div>
    {/each}
  </div>
{/snippet}

<div class="certificate-fields">
  {#if certificate.current && !certificate.chosen}
    {@render describe("The proxy's certificate", certificate.current, "proxy-certificate-current")}
  {/if}
  <p class="hint">{certificate.current ? "To replace it, choose the new files. " : ""}{help}</p>
  {#each CERTIFICATE_FILES as f (f.field)}
    <div class="form-group">
      <label for={"proxy-certificate-" + f.field} style="font-size: 14px;">{f.label}</label>
      <FileField
        id={"proxy-certificate-" + f.field}
        accept=".pem,.crt,.cer,.key,.txt,.ca-bundle"
        chosen={certificate.files[f.field]?.name}
        onfiles={(files) => certificate.choose(f.field, files[0])}
        {disabled}
      />
      {#if f.hint}<span class="hint">{f.hint}</span>{/if}
    </div>
  {/each}
  {#if certificate.checking}
    <p class="hint" role="status">Checking…</p>
  {:else if certificate.problem}
    <div class="alert alert-danger" role="alert" style="font-size: 13px;">{certificate.problem}</div>
  {:else if certificate.report}
    {@render describe("The new certificate can be used", certificate.report, "proxy-certificate-new")}
  {/if}
  {#if certificate.chosen}
    <div><button type="button" class="btn btn-neutral" {disabled} onclick={() => certificate.clear()}>Discard the files</button></div>
  {/if}
</div>

<style>
  .certificate-fields { display: flex; flex-direction: column; gap: 12px; }
  .certificate { border: 1px solid var(--border-color, #2d3748); border-radius: 4px; padding: 12px; font-size: 13px; }
  dl { display: grid; grid-template-columns: max-content 1fr; gap: 4px 12px; margin: 8px 0 0; }
  dt { color: var(--text-secondary, #a0aec0); }
  dd { margin: 0; overflow-wrap: anywhere; }
  .hint { font-size: 12px; margin: 0; color: var(--text-secondary, #a0aec0); }
</style>
