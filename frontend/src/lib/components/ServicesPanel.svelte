<script>
  // The services of an instance, a line each (ServiceLine): the optional ones
  // with their switch, then the ones that are always on. A version change
  // recreates only that service and goes back on its own when it doesn't get
  // healthy (not eln and worker); the server decides what may move (eln with
  // worker; db and dbupgrade never alone). The content of the Services page,
  // whose Refresh calls refresh() and waits while it is `working`. While the
  // instance runs, on, off and another server are only noted (`switches`,
  // service-switches.svelte.js) until the page's buttons apply or discard it.
  import { untrack } from "svelte";
  import DataState from "./DataState.svelte";
  import Lede from "./Lede.svelte";
  import ServiceLine from "./ServiceLine.svelte";
  import ServiceVersion from "./ServiceVersion.svelte";
  import { flipped, useOf } from "../state/service-switches.svelte.js";
  import { selectedInstanceStatus } from "../state/app-state.js";
  import { errorText, isBusyAnswer, readJSON } from "../util/http-error.js";
  import { changeOutcome } from "../util/service-versions.js";

  // configs: the editable files (GET .../configs); fileRevision counts their
  // changes, which may change where a service comes from
  let {
    instanceName = "",
    switches,
    configs = [],
    fileRevision = 0,
    onchanged,
    onopenlogs,
    oneditconfig,
    onrestoreconfig,
    working = $bindable(false)
  } = $props();

  const UNSUPPORTED_WARNING =
    "An image outside the list of allowed ones is not tested with this ELN: the service may stop working. The change is logged, and the next full ELN upgrade drops it. eln and worker take only allowed images.";

  let loading = $state(false);
  let loadError = $state(""); // the list could not be read
  let loaded = $state(false);
  let listRun = 0; // an older or other-instance answer is dropped
  let busy = $state(""); // the service a request runs for
  let outcome = $state(null); // {service, ok, text}
  let services = $state([]);
  // what moves together (moveKey) -> {image, from}: the image picked or typed,
  // and the service it was picked at, where the Change button shows
  let chosen = $state({});
  // images outside the matrix may be typed; off again on every visit
  let unsupported = $state(false);

  const shownInstance = $derived(instanceName); // another prop's change is no other instance
  $effect(() => {
    if (shownInstance) {
      outcome = null;
      untrack(() => {
        // what was read for another instance is not this one's
        services = [];
        loaded = false;
        chosen = {};
        unsupported = false;
        busy = "";
        load();
      });
    }
  });

  async function load() {
    const mine = ++listRun;
    const name = instanceName;
    loading = true;
    loadError = "";
    try {
      const res = await fetch(`/api/instances/${name}/services`);
      const data = await readJSON(res);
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

  export function refresh() {
    return load();
  }
  $effect(() => {
    working = loading || !!busy || switches.working;
  });
  // the noted changes were made or dropped, or a settings file was changed:
  // what is true is read again
  const revision = $derived(`${switches.revision}/${fileRevision}`);
  let seen = untrack(() => revision);
  $effect(() => {
    if (revision === seen) return;
    seen = revision;
    untrack(() => {
      onchanged?.();
      load();
    });
  });

  const running = $derived($selectedInstanceStatus === "Up" || services.some((s) => s.name === "eln" && s.runtime?.state === "running"));
  // a service that goes with another has no decision of its own
  const notedFor = (s) => switches.noted(s.goes_with || s.name);
  const useNow = (s) => notedFor(s) ?? useOf(s);
  const lineUse = (s) => (s.goes_with && useNow(s).source === "elsewhere" ? { source: "off", address: "" } : useNow(s));

  function setUse(s, use) {
    if (running || switches.pending) switches.note(s, use);
    else post(s.name, "source", use);
  }

  const groups = $derived([
    { title: "Optional", lines: services.filter((s) => s.optional) },
    { title: "Always on", lines: services.filter((s) => !s.optional) }
  ]);

  // post sends a change of one service; true when it worked.
  async function post(service, path, body) {
    busy = service;
    outcome = null;
    try {
      const res = await fetch(`/api/instances/${instanceName}/services/${service}/${path}`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(body || {})
      });
      const data = await readJSON(res);
      if (res.status === 409 && isBusyAnswer(data)) return false;
      if (res.ok && path === "source") data.message = `${service} is changed.`;
      outcome = { service, ...(res.ok ? changeOutcome(true, data) : { ok: false, text: errorText(data, `Failed to change ${service}`) }) };
      onchanged?.();
      await load();
      return res.ok;
    } catch (e) {
      outcome = { service, ok: false, text: e.message };
      return false;
    } finally {
      busy = "";
    }
  }

  // moveKey names the services that change together: eln and worker have one
  // choice between them.
  const moveKey = (s) => [...new Set([s.name, ...(s.moves_with || [])])].sort().join("+");

  // services that move together never take an image outside the matrix
  const takesAny = (s) => unsupported && s.movable && !(s.moves_with || []).length;

  function pick(s, image) {
    chosen[moveKey(s)] = { image, from: s.name };
  }

  function allowUnsupported(allowed) {
    unsupported = allowed;
    chosen = {};
  }

  async function changeVersion(s) {
    const image = chosen[moveKey(s)].image.trim();
    const known = (s.options || []).some((o) => o.image === image);
    if (await post(s.name, "version", { target: image, unsupported: takesAny(s) && !known })) chosen[moveKey(s)] = undefined;
  }
</script>

<div class="svc-panel">
  <div class="svc-head">
    <Lede
      short="What the ELN uses beside itself, from this computer or from another server. A service opens for its version, settings and logs."
      full="A version change pulls the image (air-gapped: it must be on the host, from a parcel), recreates only that service and goes back to the image before if it doesn't get healthy. eln and worker move together and don't go back on their own, since a new image may change the database; db changes only with a full ELN upgrade. A snapshot is taken before eln and worker change; the other services hold no data and get none."
      label="Changing a service version"
      class="svc-muted"
      style="margin: 0;"
    />
    <button
      type="button"
      class="btn btn-neutral btn-sm"
      aria-pressed={unsupported}
      title={UNSUPPORTED_WARNING}
      disabled={!!busy || services.length === 0}
      onclick={() => allowUnsupported(!unsupported)}>{unsupported ? "Only supported images" : "Enable unsupported images"}</button
    >
  </div>
  {#if unsupported}<p class="svc-warning" role="status">{UNSUPPORTED_WARNING}</p>{/if}
  <DataState
    loading={loading || (!loaded && !loadError)}
    error={loadError}
    empty={services.length === 0}
    emptyText="There are no services."
    failedText="The services could not be listed."
    onRetry={load}
  >
    {#each groups as group (group.title)}
      {#if group.lines.length}
        <h3 class="svc-group">{group.title}</h3>
        <ul class="svc-list" aria-label={`${group.title} services`}>
          {#each group.lines as s (s.name)}
            {@const config = configs.find((c) => c.name === s.file)}
            <ServiceLine
              {instanceName}
              service={s}
              use={lineUse(s)}
              pending={notedFor(s) !== undefined}
              {config}
              disabled={!!busy || switches.working}
              working={busy === s.name}
              outcome={outcome?.service === s.name ? outcome : null}
              onflip={() => setUse(s, flipped(s, useNow(s)))}
              onuse={(use) => setUse(s, use)}
              onstop={() => post(s.goes_with || s.name, "source", useOf(s))}
              onopenlogs={() => onopenlogs(s.name)}
              oneditconfig={() => oneditconfig(config)}
              onrestoreconfig={() => onrestoreconfig(config)}
            >
              {#snippet version()}
                <ServiceVersion
                  service={s}
                  choice={chosen[moveKey(s)]}
                  takesAny={takesAny(s)}
                  together={moveKey(s).split("+").join(" + ")}
                  disabled={!!busy}
                  onpick={(image) => pick(s, image)}
                  onchange={() => changeVersion(s)}
                  onrollback={() => post(s.name, "rollback", {})}
                />
              {/snippet}
            </ServiceLine>
          {/each}
        </ul>
      {/if}
    {/each}
  </DataState>
</div>

<style>
  .svc-panel {
    display: flex;
    flex-direction: column;
    gap: 8px;
    padding: 16px 18px;
    background: var(--dc-panel2);
    border: 1px solid var(--dc-line);
    border-radius: 10px;
  }
  .svc-head {
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    gap: 8px 16px;
  }
  .svc-head > button {
    flex: none;
  }
  .svc-head > :global(.lede) {
    flex-wrap: nowrap;
  }
  .svc-warning {
    margin: 0;
    padding: 8px 12px;
    border: 1px solid var(--dc-warn-line);
    border-radius: 8px;
    background: var(--dc-warn-bg);
    color: var(--dc-warn);
    font-size: 13px;
  }
  .svc-group {
    margin: 8px 0 0;
    font-size: 14px;
    font-weight: 600;
  }
  .svc-list {
    display: flex;
    flex-direction: column;
    gap: 6px;
    margin: 0;
    padding: 0;
  }
  /* the words of a service's line and of what it opens */
  .svc-panel :global(.svc-muted) {
    color: var(--text-muted);
    font-size: 12px;
  }
  .svc-panel :global(.svc-ok) {
    color: var(--success-color, #2f855a);
  }
  .svc-panel :global(.svc-warn) {
    color: var(--dc-warn);
  }
  .svc-panel :global(:is(.svc-error, .svc-bad)) {
    color: var(--danger-color, #e53e3e);
  }
</style>
