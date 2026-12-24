<script>
  import { readJSON } from "../util/http-error.js";
  // The parcel request of the selected instance (`system maintain parcel
  // request`): the file an air-gapped machine carries to a connected one to say
  // which images it needs. The ELN versions it can name are read from the
  // instance; the section says so when they can't be read.
  import { selectedInstance } from "../state/app-state.js";
  import InfoTip from "./InfoTip.svelte";
  import StepNumber from "./StepNumber.svelte";
  import { parcelRequestUrl, parcelTargetLabel } from "../util/service-versions.js";
  import { apiFetch, instancePath } from "../state/api.js";

  let { step } = $props(); // the number of this part on its page

  let targets = $state([]); // [{version, upgrade}], the default first
  let target = $state("");
  let failed = $state(false);
  let run = 0;

  $effect(() => {
    const name = $selectedInstance;
    const mine = ++run;
    targets = [];
    target = "";
    failed = false;
    if (!name) return;
    (async () => {
      try {
        const res = await apiFetch(instancePath(name, "parcel-request", "targets"));
        const data = await readJSON(res);
        if (mine !== run) return;
        targets = res.ok ? data.targets || [] : [];
        failed = !res.ok;
        target = targets[0]?.version || "";
      } catch {
        if (mine === run) failed = true;
      }
    })();
  });
</script>

<div class="panel" style="padding: 20px;" data-testid="parcel-request-card">
  <div class="panel-header" style="margin-bottom: 12px; border-bottom: 1px solid var(--border-color, #2d3748); padding-bottom: 10px; display: flex; align-items: center; gap: 8px; justify-content: flex-start;">
    {#if step}<StepNumber n={step} />{/if}
    <h3 style="margin: 0; font-size: 18px; font-weight: 600;">Parcel request</h3>
    <InfoTip
      label="Parcel request"
      text="A file made on the computer without internet that names the images it needs, for its platform. Carry it to a networked computer and build the parcel there from it, with the same chemOrc version. The same file can be downloaded from the instance's Services page."
    />
  </div>
  <p style="font-size: 14px; margin-top: 0; color: var(--text-muted, #a0aec0);">Download what this computer needs a parcel for.</p>
  {#if !$selectedInstance}
    <p style="font-size: 13px; margin: 0;">No instance is selected.</p>
  {:else if failed}
    <p class="danger-text" style="font-size: 13px; margin: 0;" role="alert">The ELN versions of <span class="instance-name">{$selectedInstance}</span> could not be read.</p>
  {:else if targets.length}
    <div class="wrap-row">
      <select class="fit-select" aria-label="ELN version of the parcel request" bind:value={target}>
        {#each targets as t (t.version)}
          <option value={t.version}>{parcelTargetLabel(t)}</option>
        {/each}
      </select>
      <a class="btn btn-neutral" href={parcelRequestUrl($selectedInstance, target)} download>Download parcel request</a>
    </div>
  {/if}
</div>
