<script>
  // Where the ELN gets one service: the container on this computer, or another
  // server, whose address is asked before the ELN is given it. `use` is what
  // is chosen; onuse gets another choice ({source, address}).
  import { ask } from "../state/ask.svelte.js";
  import { errorText, readJSON } from "../util/http-error.js";

  let { instanceName, service, use, disabled = false, onuse } = $props();

  // the choice of another server is open until it has an address
  let choosing = $state(false);
  let typed = $state(null); // null until the user types
  let checking = $state(false);
  let check = $state(null); // {state, text} or {error}

  const elsewhere = $derived(choosing || use.source === "elsewhere");
  const address = $derived(typed ?? (use.address || service.address || ""));
  const isNew = $derived(use.source !== "elsewhere" || address.trim() !== use.address);
  const example = $derived(`https://${service.name.replaceAll("_", "-")}.example.org`);
  const CHECK_CLASS = { works: "svc-ok", answers: "svc-warn", fails: "svc-error" };

  function here() {
    choosing = false;
    typed = check = null;
    if (use.source !== "here") onuse({ source: "here", address: "" });
  }

  // askServer asks the server at the address whether it is the service; null
  // when the address can't be one.
  async function askServer() {
    checking = true;
    check = null;
    try {
      const res = await fetch(`/api/instances/${instanceName}/services/${service.name}/check`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ address: address.trim() })
      });
      const data = await readJSON(res);
      check = res.ok ? data : { error: errorText(data, "The server could not be checked.") };
    } catch (e) {
      check = { error: e.message };
    } finally {
      checking = false;
    }
    return check.error ? null : check;
  }

  async function useServer() {
    const got = await askServer();
    if (!got) return;
    if (got.state !== "works" && !(await ask(`${got.address}: ${got.text}. Use it for ${service.name} all the same?`, { action: "Use It", title: "Not Checked" }))) return;
    choosing = false;
    typed = null;
    onuse({ source: "elsewhere", address: got.address });
  }
</script>

<fieldset class="svc-source" disabled={disabled || checking}>
  <legend>Comes from</legend>
  <label><input type="radio" name={`source-${service.name}`} checked={use.source === "here" && !elsewhere} onchange={here} /> This computer</label>
  <label><input type="radio" name={`source-${service.name}`} checked={elsewhere} onchange={() => (choosing = true)} /> Another server</label>
  {#if elsewhere}
    <div class="svc-address">
      <input
        type="text"
        aria-label={`Address of ${service.name}`}
        placeholder={example}
        value={address}
        oninput={(e) => {
          typed = e.currentTarget.value;
          check = null;
        }}
      />
      {#if isNew}
        <button type="button" class="btn btn-apply btn-sm" disabled={!address.trim()} onclick={useServer}>Use This Server</button>
      {:else}
        <button type="button" class="btn btn-neutral btn-sm" onclick={askServer}>Check</button>
      {/if}
    </div>
  {/if}
</fieldset>
{#if checking}
  <div class="svc-muted" role="status">Asking the server…</div>
{:else if check}
  <div class={check.error ? "svc-error" : CHECK_CLASS[check.state] || "svc-muted"} role="status">{check.error || `${check.address}: ${check.text}`}</div>
{/if}

<style>
  .svc-source {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px 16px;
    margin: 0;
    padding: 0;
    border: 0;
  }
  legend {
    float: left; /* in the line of the choices */
    padding: 0;
    color: var(--text-muted);
  }
  label {
    display: inline-flex;
    align-items: center;
    gap: 6px;
  }
  .svc-address {
    display: flex;
    flex-basis: 100%;
    flex-wrap: wrap;
    gap: 8px;
  }
  .svc-address input {
    flex: 1 1 260px;
    max-width: 520px;
    padding: 6px 8px;
    font-family: var(--font-mono);
    font-size: 12.5px;
  }
</style>
