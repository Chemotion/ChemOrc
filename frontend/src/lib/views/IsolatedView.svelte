<script>
  // Isolated Installations (Beta): the path of a parcel between an isolated
  // computer and a networked one, from top to bottom in the order a user
  // takes it: on the isolated computer, mark it as air-gapped (1) and write
  // the parcel request (2); on the networked one, build the parcel (3); back
  // on the isolated one, use it (4). Each change of computer begins a new
  // part, headed "This Computer" (live actions) or "Remote computer" (the
  // commands to run there; its dashboard has the same page). Which is which
  // follows whether this installation is marked as air-gapped.
  import ParcelPanel from "../components/ParcelPanel.svelte";
  import ParcelRequestCard from "../components/ParcelRequestCard.svelte";
  import BetaBadge from "../components/BetaBadge.svelte";
  import InfoTip from "../components/InfoTip.svelte";
  import StepNumber from "../components/StepNumber.svelte";

  let { settings, tools } = $props();

  const isolated = $derived(!!settings.airgapped);
  const REQUEST = "<instance>.parcel-request.yml";
  const PARCEL = "<instance>.parcel.tar.gz";
  const CMD = "chemOrc system maintain parcel";

  // the hand-over after a step: which file goes to which computer
  const carryRequest = $derived(`Carry ${REQUEST} to the networked computer${isolated ? "" : " (this one)"}.`);
  // built here, the browser downloads the parcel; built there with the command
  // line, it comes with its checksum file
  const carryParcel = $derived(
    isolated ? `Carry ${PARCEL} and ${PARCEL}.sha256 to the isolated computer (this one).` : "Carry the downloaded parcel to the isolated computer."
  );
</script>

{#snippet handover(text)}
  <p class="handover" data-testid="airgap-handover"><span aria-hidden="true">&#8594;</span> {text}</p>
{/snippet}

{#snippet guide(n, title, text, commands, carry)}
  <div data-testid="airgap-step" data-step={n}>
    <div class="panel guide">
      <div class="guide-head">
        <StepNumber {n} />
        <h4>{title}</h4>
      </div>
      <p class="guide-text">{text}</p>
      <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
      <pre tabindex="0" aria-label={`The commands of step ${n}`}><code>{commands.join("\n")}</code></pre>
    </div>
    {#if carry}{@render handover(carry)}{/if}
  </div>
{/snippet}

{#snippet part(n, onIsolated, steps)}
  {@const here = onIsolated === isolated}
  <section class="airgap-part" data-testid={here ? "airgap-this" : "airgap-remote"} aria-labelledby={`airgap-part-${n}`}>
    <h3 id={`airgap-part-${n}`}>{here ? "This Computer" : "Remote computer"} ({onIsolated ? "isolated" : "networked"})</h3>
    {#if !here && n < 3}
      <p class="part-text">
        Run these commands in chemOrc's folder there, with the same chemOrc version. Its dashboard has this page too, with
        the same steps as buttons.
      </p>
    {/if}
    {@render steps()}
  </section>
{/snippet}

{#snippet isolatedStart()}
  {#if isolated}
    <div data-testid="airgap-step" data-step="1">
      <div class="panel guide">
        <div class="guide-head">
          <StepNumber n={1} />
          <h4>Marked as air-gapped</h4>
        </div>
        <p class="guide-text">chemOrc contacts no internet address here and pulls no image. <code>--airgap=false</code> on any command takes the mark back.</p>
      </div>
    </div>
    <div data-testid="airgap-step" data-step="2">
      <ParcelRequestCard step={2} />
      {@render handover(carryRequest)}
    </div>
  {:else}
    {@render guide(1, "Mark it as air-gapped", "Once, with any command, even the very first one: chemOrc remembers it.", ["chemOrc --airgap system check info"])}
    {@render guide(
      2,
      "Write the parcel request",
      "A small file that names the images the instance needs, for that computer's platform. It holds no secrets.",
      [`${CMD} request --name <instance> --out ${REQUEST}`],
      carryRequest
    )}
  {/if}
{/snippet}

{#snippet networkedBuild()}
  {#if isolated}
    {@render guide(
      3,
      "Build the parcel",
      "From the parcel request this computer wrote; or every image of this release, or one image, for this computer's platform.",
      [
        `${CMD} export --request ${REQUEST} --out ${PARCEL}`,
        `${CMD} export --use embedded --platform linux/amd64 --out eln.parcel.tar.gz`,
        `${CMD} image <image> --platform linux/amd64 --out image.parcel.tar.gz`
      ],
      carryParcel
    )}
  {:else if tools}
    <div data-testid="airgap-step" data-step="3">
      <ParcelPanel {tools} part="build" step={3} />
      {@render handover(carryParcel)}
    </div>
  {/if}
{/snippet}

{#snippet isolatedUse()}
  {#if !isolated}
    {@render guide(
      4,
      "Use the parcel",
      "Upgrade the instance from it, create a new instance from it, or only load its images. Each checks the parcel first.",
      [
        `${CMD} upgrade ${PARCEL} --name <instance>`,
        `${CMD} import ${PARCEL} --name <new instance> --address <address>`,
        `${CMD} load ${PARCEL}`
      ]
    )}
  {:else if tools}
    <div data-testid="airgap-step" data-step="4">
      <ParcelPanel {tools} part="use" step={4} />
    </div>
  {/if}
{/snippet}

<div class="page-layout airgap-page">
  <div class="airgap-head">
    <h2>Isolated Installations <BetaBadge /></h2>
    <span class="airgap-state" data-testid="airgap-state">
      {#if isolated}
        <span class="badge badge-muted" data-testid="airgap-on">Air-gapped</span>
      {:else}
        <span class="badge badge-success" data-testid="airgap-off">Networked</span>
      {/if}
      <InfoTip
        label="isolated installations"
        text="An installation is marked air-gapped with the --airgap option of chemOrc, once: it is remembered. chemOrc then contacts no internet address (no self-update, no update check, no telemetry, no Let's Encrypt), never pulls an image and works only with images already on its computer, which parcels bring. Updates come as parcels built on a networked computer by the same chemOrc version."
      />
    </span>
  </div>
  <p class="intro">
    An isolated installation runs on a computer without internet access. Its Docker images come in a parcel, built on a
    networked computer by the same chemOrc version. Use this page on either computer to take a parcel across.
  </p>

  {@render part(1, true, isolatedStart)}
  {@render part(2, false, networkedBuild)}
  {@render part(3, true, isolatedUse)}
</div>

<style>
  .airgap-page { display: flex; flex-direction: column; gap: 20px; }
  .airgap-head { display: flex; align-items: center; justify-content: space-between; gap: 12px; flex-wrap: wrap; }
  .airgap-head h2 { margin: 0; font-size: 24px; font-weight: 600; display: flex; align-items: center; gap: 12px; flex-wrap: wrap; }
  .airgap-state { display: inline-flex; align-items: center; gap: 8px; }
  .airgap-state .badge { padding: 3px 10px; font-size: 12px; }
  .intro { margin: 0; font-size: 14px; color: var(--text-secondary); max-width: 75ch; }
  .airgap-part { display: flex; flex-direction: column; gap: 12px; }
  .airgap-part + .airgap-part { padding-top: 8px; border-top: 1px solid var(--border-color); }
  .airgap-part h3 { margin: 0; font-size: 20px; font-weight: 600; }
  .part-text { margin: 0; font-size: 13px; color: var(--text-secondary); max-width: 75ch; }
  .guide { padding: 16px 20px; gap: 10px; }
  .guide-head { display: flex; align-items: center; gap: 10px; }
  .guide-head h4 { margin: 0; font-size: 16px; font-weight: 600; }
  .guide-text { margin: 0; font-size: 14px; max-width: 75ch; }
  .guide pre {
    margin: 0;
    overflow-x: auto;
    padding: 10px;
    border: 1px solid var(--border-color);
    border-radius: var(--radius-sm);
    background-color: var(--bg-primary);
    font-family: var(--font-mono);
    font-size: 12px;
  }
  .guide code { font-family: var(--font-mono); font-size: 12px; }
  .handover { margin: 8px 0 0 12px; font-size: 13px; color: var(--text-secondary); overflow-wrap: anywhere; }
</style>
