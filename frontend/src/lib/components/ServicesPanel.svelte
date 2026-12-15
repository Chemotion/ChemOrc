<script>
  import { modal } from "../util/modal.js";
  // Services of an instance: what each runs (image, product, why), the other
  // images the service matrix allows (newer/older), the pin and the image
  // before the last change, the container's state and health; on/off, a
  // version change and a rollback per service. Through
  // /api/instances/:name/services. A change recreates only that service and
  // goes back on its own when it doesn't get healthy (not eln and worker); the server decides
  // what may move (eln with worker; db and dbupgrade never alone). Runes
  // component with callback props, like PatchModal. Below the table: the
  // parcel request of the instance, a file for an air-gapped host to carry
  // to a connected machine (`system maintain parcel request`).
  import { untrack } from "svelte";
  import DataState from "./DataState.svelte";
  import { errorText } from "../util/http-error.js";
  import {
    stateText,
    stateClass,
    pinText,
    otherOptions,
    optionLabel,
    changeOutcome,
    parcelRequestUrl,
    parcelTargetLabel
  } from "../util/service-versions.js";

  let { show = false, instanceName = "", onclose, onchanged } = $props();

  let loading = $state(false);
  let loadError = $state(""); // the list could not be read
  let loaded = $state(false);
  let listRun = 0; // an older or other-instance answer is dropped
  let busy = $state(""); // the service a request runs for
  let error = $state("");
  let outcome = $state(null); // {ok, text}
  let services = $state([]);
  let chosen = $state({}); // service -> image picked
  let unsupported = $state({}); // service -> pin outside the matrix allowed
  let custom = $state({}); // service -> image typed
  let parcelTargets = $state([]); // [{version, upgrade}], the default first
  let parcelTarget = $state("");

  $effect(() => {
    if (show && instanceName) {
      error = "";
      outcome = null;
      untrack(() => {
        // what was read for another instance is not this one's
        services = [];
        loaded = false;
        load();
        loadParcelTargets();
      });
    }
  });

  // loadParcelTargets reads the ELN versions a parcel request can name; the
  // section stays hidden when they can't be read.
  async function loadParcelTargets() {
    try {
      const res = await fetch(`/api/instances/${instanceName}/parcel-request/targets`);
      const data = await res.json();
      parcelTargets = res.ok ? data.targets || [] : [];
      parcelTarget = parcelTargets[0]?.version || "";
    } catch {
      parcelTargets = [];
    }
  }

  async function load() {
    const mine = ++listRun;
    const name = instanceName;
    loading = true;
    loadError = "";
    try {
      const res = await fetch(`/api/instances/${name}/services`);
      const data = await res.json();
      if (mine !== listRun) return;
      if (res.ok) {
        services = data || [];
        loaded = true;
      } else {
        loadError = errorText(data, "The request failed.");
      }
    } catch (e) {
      if (mine === listRun) loadError = e.message;
    } finally {
      if (mine === listRun) loading = false;
    }
  }

  async function post(service, path, body) {
    busy = service;
    error = "";
    outcome = null;
    try {
      const res = await fetch(`/api/instances/${instanceName}/services/${service}/${path}`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(body || {})
      });
      const data = await res.json();
      if (res.status === 409) return;
      outcome = res.ok ? changeOutcome(true, data) : { ok: false, text: errorText(data, `Failed to ${path} ${service}`) };
      onchanged?.();
      await load();
    } catch (e) {
      error = e.message;
    } finally {
      busy = "";
    }
  }

  function changeVersion(s) {
    const target = (unsupported[s.name] ? custom[s.name] : chosen[s.name]) || "";
    if (!target.trim()) {
      error = `Choose an image for ${s.name}.`;
      return;
    }
    return post(s.name, "version", { target: target.trim(), unsupported: !!unsupported[s.name] });
  }
</script>

{#if show}
  <div class="modal-backdrop">
    <div class="modal-card" use:modal style="max-width: 900px; width: 94%;">
      <div class="modal-header">
        <h2>Services of <span class="instance-name">{instanceName}</span></h2>
        <button class="modal-close" aria-label="Close dialog" onclick={() => onclose?.()}>&times;</button>
      </div>
      <div class="modal-body">
        <p class="svc-muted">
          A version change pulls the image (air-gapped: it must be on the host, from a parcel), recreates only that
          service and goes back to the image before if it doesn't get healthy. eln and worker move together and don't go
          back on their own, since a new image may change the database; db changes only with a full ELN upgrade. A snapshot is
          taken before eln and worker change; the other services hold no data and get none.
        </p>
        <DataState
          loading={loading || (!loaded && !loadError)}
          error={loadError}
          empty={services.length === 0}
          emptyText="There are no services."
          failedText="The services could not be listed."
          onRetry={load}
        >
        <table class="svc-table">
          <thead>
            <tr><th>Service</th><th>Runs</th><th>State</th><th>Change</th></tr>
          </thead>
          <tbody>
            {#each services as s (s.name)}
              <tr>
                <td>
                  <strong>{s.name}</strong>
                  <div>
                    <label class="switch" title={s.enabled ? "On" : "Off"}>
                      <input
                        type="checkbox"
                        aria-label={`Service ${s.name} on`}
                        checked={s.enabled}
                        disabled={!!busy || ["eln", "worker", "db"].includes(s.name)}
                        onchange={(e) => {
                          // the switch shows what is true until the change is made
                          e.currentTarget.checked = s.enabled;
                          post(s.name, "toggle");
                        }}
                      />
                      <span class="slider"></span>
                    </label>
                  </div>
                </td>
                <td>
                  <code>{s.image}</code>
                  {#if s.product}<div class="svc-muted">{s.product}</div>{/if}
                  <div class="svc-muted">{pinText(s)}</div>
                  {#if s.default_image && s.default_image !== s.image}
                    <div class="svc-muted">matrix default: <code>{s.default_image}</code></div>
                  {/if}
                  {#if s.previous_image}<div class="svc-muted">previous: <code>{s.previous_image}</code></div>{/if}
                  {#if s.stops}<div class="svc-muted">without it: {s.stops}</div>{/if}
                </td>
                <td><span class="svc-state svc-{stateClass(s.runtime)}">{stateText(s.runtime)}</span></td>
                <td>
                  {#if !s.movable}
                    <span class="svc-muted">only with a full ELN upgrade</span>
                  {:else}
                    {#if unsupported[s.name]}
                      <input
                        type="text"
                        aria-label={`Image for ${s.name}`}
                        placeholder="image outside the matrix"
                        bind:value={custom[s.name]}
                      />
                    {:else}
                      <select class="fit-select" aria-label={`Version of ${s.name}`} bind:value={chosen[s.name]}>
                        <option value="">-- allowed images --</option>
                        {#each otherOptions(s) as o (o.image)}
                          <option value={o.image}>{optionLabel(o)}</option>
                        {/each}
                      </select>
                    {/if}
                    <label class="check" title="Pin an image the service matrix doesn't list (logged)">
                      <input type="checkbox" bind:checked={unsupported[s.name]} /> unsupported
                    </label>
                    <div class="svc-row">
                      <button
                        type="button"
                        class="btn btn-apply"
                        disabled={!!busy}
                        onclick={() => changeVersion(s)}>Change{s.moves_with ? ` ${s.moves_with.join(" + ")}` : ""}</button
                      >
                      {#if s.previous_image}
                        <button
                          type="button"
                          class="btn btn-apply"
                          disabled={!!busy}
                          onclick={() => post(s.name, "rollback", {})}>Roll back</button
                        >
                      {/if}
                    </div>
                  {/if}
                  {#if busy === s.name}<div class="svc-muted">working… (pull, recreate, health check)</div>{/if}
                </td>
              </tr>
            {/each}
          </tbody>
        </table>
        </DataState>
        {#if error}<p class="svc-error">{error}</p>{/if}
        {#if outcome}<p class={outcome.ok ? "svc-ok" : "svc-error"}>{outcome.text}</p>{/if}
        {#if parcelTargets.length}
          <div class="svc-parcel">
            <strong>Parcel request</strong>
            <p class="svc-muted">
              For an air-gapped host: a file naming the images these services need, for this host's platform. Carry it
              to a network-connected machine and build the parcel there with
              <code>system maintain parcel export --request &lt;file&gt;</code> (same chemOrc version).
            </p>
            <div class="svc-row">
              <select class="fit-select" aria-label="ELN version of the parcel request" bind:value={parcelTarget}>
                {#each parcelTargets as t (t.version)}
                  <option value={t.version}>{parcelTargetLabel(t)}</option>
                {/each}
              </select>
              <a class="btn btn-neutral" href={parcelRequestUrl(instanceName, parcelTarget)} download
                >Download parcel request</a
              >
            </div>
          </div>
        {/if}
      </div>
      <div class="modal-footer">
        <button type="button" class="btn btn-neutral" onclick={() => load()} disabled={!!busy}>Refresh</button>
        <button type="button" class="btn btn-neutral" onclick={() => onclose?.()}>Close</button>
      </div>
    </div>
  </div>
{/if}

<style>
  .svc-muted {
    color: var(--text-muted);
    font-size: 12px;
  }
  .svc-error {
    color: var(--danger-color, #e53e3e);
  }
  .svc-ok {
    color: var(--success-color, #2f855a);
  }
  .svc-table {
    width: 100%;
    border-collapse: collapse;
    font-size: 13px;
  }
  .svc-table th,
  .svc-table td {
    text-align: left;
    padding: 6px;
    border-bottom: 1px solid var(--border-color);
    vertical-align: top;
  }
  .svc-row {
    display: flex;
    gap: 8px;
    margin-top: 4px;
  }
  .svc-parcel {
    margin-top: 16px;
    padding-top: 8px;
    border-top: 1px solid var(--border-color);
  }
  .svc-state {
    font-size: 12px;
  }
  .svc-ok,
  .svc-state.svc-ok {
    color: var(--success-color, #2f855a);
  }
  .svc-state.svc-warn {
    color: var(--warning-color, #b7791f);
  }
  .svc-state.svc-bad {
    color: var(--danger-color, #e53e3e);
  }
</style>
