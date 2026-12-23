<script>
  // One service of the Services page: a line with its name, what it is for,
  // where it runs and its switch, which opens for the rest.
  import ServiceSource from "./ServiceSource.svelte";
  import { describeUse, stateText, stateClass } from "../util/service-versions.js";

  let {
    instanceName,
    service: s,
    use, // where the ELN gets it, or will after the restart
    pending = false,
    config = null, // its settings file ({name, exists, kind})
    disabled = false,
    working = false,
    outcome = null, // {ok, text}: what the last change came to
    onflip,
    onuse,
    onstop,
    onopenlogs,
    oneditconfig,
    onrestoreconfig,
    version
  } = $props();

  let open = $state(false);
  const hasSwitch = $derived(s.optional && !s.goes_with);
</script>

<li class="svc-line" class:open data-testid={`service-${s.name}`}>
  <div class="svc-head">
    <button type="button" class="svc-open" aria-expanded={open} aria-label={`Details of ${s.name}`} onclick={() => (open = !open)}>
      <span class="svc-arrow" aria-hidden="true">▸</span>
      <span class="svc-title">
        <span class="svc-name">{s.name}</span>
        {#if s.purpose}<span class="svc-purpose">{s.purpose}</span>{/if}
      </span>
    </button>
    <span class="svc-where">
      {#if pending}
        <span class="svc-warn" role="status">{describeUse(use)} after the restart</span>
      {:else}
        <span>{describeUse(use)}</span>
      {/if}
      {#if s.source === "here"}
        <span class="svc-{stateClass(s.runtime)}">{stateText(s.runtime)}</span>
      {:else if s.unused}
        <span class="svc-warn">its container here is not used</span>
      {/if}
    </span>
    <span class="svc-switch">
      {#if hasSwitch}
        <label class="switch" class:pending title={pending ? "Changed: takes effect with the restart" : use.source === "off" ? "Off" : "On"}>
          <input
            type="checkbox"
            aria-label={`Service ${s.name} on`}
            checked={s.source !== "off"}
            indeterminate={pending}
            {disabled}
            onchange={(e) => {
              // the switch shows what is true until the change is made
              e.currentTarget.checked = s.source !== "off";
              onflip();
              e.currentTarget.indeterminate = pending;
            }}
          />
          <span class="slider"></span>
        </label>
      {:else if s.goes_with}
        <span class="svc-muted" title={`${s.name} is switched on and off together with ${s.goes_with}`}>With {s.goes_with}</span>
      {/if}
    </span>
  </div>

  {#if working}<div class="svc-note svc-muted" role="status">working… (pull, recreate, health check)</div>{/if}
  {#if outcome}<div class="svc-note {outcome.ok ? 'svc-ok' : 'svc-error'}" role="status">{outcome.text}</div>{/if}

  {#if open}
    <div class="svc-details">
      {#if hasSwitch}
        {#if use.source === "off"}
          <div class="svc-muted">
            {s.source === "off" && s.address ? `Switched on, it comes from ${s.address} again.` : "Switch it on to choose where it comes from."}
          </div>
        {:else}
          <ServiceSource {instanceName} service={s} {use} {disabled} {onuse} />
        {/if}
      {/if}
      {#if s.unused}
        <div class="svc-warn">
          Its container on this computer is on, but the ELN does not use it.
          <button type="button" class="btn btn-stop btn-sm" {disabled} onclick={onstop}>Stop the Container</button>
        </div>
      {/if}
      <div>{@render version()}</div>
      {#if s.stops}<div class="svc-muted">without it: {s.stops}</div>{/if}
      <div class="svc-tools">
        {#if s.runtime?.state}
          <button type="button" class="btn btn-neutral btn-sm" title="Open this service's log on the Logs page" onclick={onopenlogs}>Logs</button>
        {/if}
        {#if config}
          <button type="button" class="btn btn-neutral btn-sm" title={`Edit ${config.name}`} {disabled} onclick={oneditconfig}>Edit Settings File</button>
          {#if config.exists}
            <button type="button" class="btn btn-delete btn-sm" title="Give the instance the eln image's own file back" {disabled} onclick={onrestoreconfig}
              >Restore Settings File</button
            >
          {/if}
          <span class="svc-muted"><code>{config.name}</code>: {config.exists ? "the instance has its own copy" : "as it comes with the ELN"}</span>
        {/if}
      </div>
    </div>
  {/if}
</li>

<style>
  .svc-line {
    list-style: none;
    padding: 9px 13px;
    background: var(--dc-panel);
    border: 1px solid var(--dc-line);
    border-radius: 8px;
    font-size: 13px;
  }
  .svc-head {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px 16px;
  }
  .svc-open {
    display: flex;
    flex: 1 1 300px;
    align-items: center;
    gap: 10px;
    min-width: 0;
    padding: 0;
    border: 0;
    background: none;
    color: inherit;
    font: inherit;
    text-align: left;
    cursor: pointer;
  }
  .svc-arrow {
    flex: none;
    color: var(--dc-mut);
    transition: transform 0.12s;
  }
  .open .svc-arrow {
    transform: rotate(90deg);
  }
  .svc-title {
    display: flex;
    flex-direction: column;
    gap: 2px;
    min-width: 0;
  }
  .svc-name {
    font: 600 13px var(--font-mono);
    color: var(--dc-ink);
  }
  .svc-purpose {
    font-size: 11.5px;
    color: var(--dc-mut);
  }
  .svc-where {
    display: flex;
    flex: 0 1 auto;
    flex-direction: column;
    align-items: flex-end;
    gap: 2px;
    overflow-wrap: anywhere;
    font-size: 12px;
    text-align: right;
  }
  .svc-switch {
    display: flex;
    flex: 0 0 92px;
    justify-content: flex-end;
  }
  .svc-note {
    margin-top: 6px;
  }
  .svc-details {
    display: flex;
    flex-direction: column;
    gap: 10px;
    margin-top: 10px;
    padding-top: 10px;
    border-top: 1px solid var(--dc-line);
  }
  .svc-tools {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px;
  }
</style>
