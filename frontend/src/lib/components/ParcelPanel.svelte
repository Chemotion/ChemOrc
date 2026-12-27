<script>
  // Air-gap parcels (`system maintain parcel`), one part at a time: "use"
  // loads a parcel on the isolated machine (its images, a new instance from
  // it, an upgrade from it); "build" makes one on a network-connected
  // machine, which the browser downloads. A parcel to use is a path on the
  // machine chemOrc runs on: it is several gigabytes, too big to upload
  // through the browser.
  import { loading, instances, selectedInstance, selectedInstanceStatus } from "../state/app-state.js";
  import FileField from "./FileField.svelte";
  import Lede from "./Lede.svelte";
  import StepNumber from "./StepNumber.svelte";

  // part: "use" | "build"; step: the number of this part on its page
  let { tools, part, step } = $props();

  let parcelPath = $state("");
  let newName = $state("");
  let newAddress = $state("");
  let upgradeName = $state("");
  let startAfter = $state(false);

  let buildKind = $state("request"); // request | compose | image
  let buildSource = $state("");
  let buildPlatform = $state("");
  let requestFile = $state(null);
  // the parcel of the last build, {id, name, keptMinutes}, null for none
  let download = $state(null);

  const instanceNames = $derived($instances || []);
  const usable = $derived(parcelPath.trim() !== "");
  const buildable = $derived(
    buildKind === "request" ? requestFile !== null : buildKind === "compose" || buildSource.trim() !== ""
  );
  const kept = $derived(
    download?.keptMinutes === 60 ? "one hour" : `${download?.keptMinutes} minutes`
  );

  const use = (route, body, failure) => tools.runParcel(route, { path: parcelPath.trim(), ...body }, failure);

  function startDownload(id) {
    const link = document.createElement("a");
    link.href = tools.parcelDownloadHref(id);
    link.download = "";
    document.body.appendChild(link);
    link.click();
    link.remove();
  }

  async function downloadAgain(event) {
    event.preventDefault();
    const { id } = download;
    const there = await tools.checkParcelDownload(id);
    if (download?.id !== id) return;
    if (there) startDownload(id);
    else if (there === null) download = null;
  }

  // run asks for the parcel of what is chosen.
  async function run() {
    const failure = "Failed to build the parcel";
    const platform = buildPlatform.trim();
    if (buildKind === "image") {
      return tools.runParcel("/api/system/parcel/image", { image: buildSource.trim(), platform }, failure);
    }
    if (buildKind === "compose") {
      return tools.runParcel("/api/system/parcel/export", { use: buildSource.trim(), platform }, failure);
    }
    let requestContent;
    try {
      requestContent = await requestFile.text();
    } catch (e) {
      tools.reportParcelError(`The parcel request file can't be read, pick it again: ${e.message}`);
      return null;
    }
    return tools.runParcel("/api/system/parcel/export", { requestContent }, failure);
  }

  async function build() {
    download = null;
    const result = await run();
    if (result?.download) {
      download = result.download;
      startDownload(download.id);
    }
  }

  const muted = "font-size: 14px; margin-top: 0; color: var(--text-muted, #a0aec0);";
</script>

<div class="panel" style="padding: 20px;" data-testid="parcel-panel">
  <div class="panel-header" style="margin-bottom: 12px; border-bottom: 1px solid var(--border-color, #2d3748); padding-bottom: 10px; justify-content: flex-start; gap: 10px;">
    {#if step}<StepNumber n={step} />{/if}
    <h3 style="margin: 0; font-size: 18px; font-weight: 600;">{part === "use" ? "Use the parcel" : "Build the parcel"}</h3>
  </div>
  {#if part === "use"}
  <Lede short="Load the images of a parcel, create an instance from it, or upgrade one." full="The parcel was built on a network-connected computer by the same chemOrc version, best from this computer's parcel request. Each action checks it first (version, checksums, platform, every image needed) and changes nothing when a check fails. Files are paths on the computer chemOrc runs on. Large parcels take minutes." label="Using a parcel" style={muted} />
  <div class="wrap-row" style="margin-bottom: 8px;">
    <input type="text" aria-label="Parcel file" placeholder="path of the parcel file" class="fit-select" style="flex: 1 1 260px;" bind:value={parcelPath} />
    <button class="btn btn-start" disabled={$loading || !usable} onclick={() => use("/api/system/parcel/load", {}, "Failed to load the parcel")}>
      Load Images
    </button>
  </div>
  <div class="wrap-row" style="margin-bottom: 8px;">
    <input class="fit-select" type="text" aria-label="Name of the new instance" placeholder="name of the new instance" bind:value={newName} />
    <input class="fit-select" type="text" aria-label="Address of the new instance" placeholder="address (default: localhost)" bind:value={newAddress} />
    <button
      class="btn btn-start"
      disabled={$loading || !usable || !newName.trim()}
      onclick={() => use("/api/system/parcel/import", { name: newName.trim(), address: newAddress.trim() }, "Failed to create the instance from the parcel")}
    >
      Create Instance
    </button>
  </div>
  <div class="wrap-row" style="margin-bottom: 8px;">
    <select class="fit-select" aria-label="Instance to upgrade" bind:value={upgradeName}>
      <option value="">instance to upgrade</option>
      {#each instanceNames as name (name)}<option value={name}>{name}{name === $selectedInstance && $selectedInstanceStatus === "Up" ? " (will be turned off)" : ""}</option>{/each}
    </select>
    <label class="check"><input type="checkbox" bind:checked={startAfter} /> start it afterwards</label>
    <button
      class="btn btn-start"
      disabled={$loading || !usable || !upgradeName}
      onclick={() => use(`/api/instances/${encodeURIComponent(upgradeName)}/parcel/upgrade`, { startAfter }, "Failed to upgrade from the parcel")}
    >
      Upgrade Instance
    </button>
  </div>
  {:else}
  <Lede short="Build the parcel the isolated computer asked for." full="A parcel carries the Docker images an isolated computer needs. Build it from its parcel request, from every image of a compose file or version, or from one image. Both computers run the same chemOrc version. Large parcels take minutes. Your browser then downloads the parcel; it is not stored on the computer chemOrc runs on. A parcel is compressed, unless its parcel request asks for a plain tar." label="Building a parcel" style={muted} />
  <div class="wrap-row" style="margin-bottom: 8px;">
    <select class="fit-select" aria-label="What to build from" bind:value={buildKind} onchange={() => (requestFile = null)}>
      <option value="request">the images of a parcel request</option>
      <option value="compose">every image of a compose file or version</option>
      <option value="image">one image</option>
    </select>
    {#if buildKind === "request"}
      <div class="request-file">
        <span aria-hidden="true">Parcel request file</span>
        <FileField label="Parcel request file" accept=".yml,.yaml" chosen={requestFile?.name ?? ""} onfiles={(files) => (requestFile = files[0])} />
      </div>
    {:else}
      <input
        type="text"
        aria-label="Source of the parcel"
        placeholder={buildKind === "image" ? "image, e.g. complat/chemotion:spectra-4.0.1" : "compose file or URL (default: this release's)"}
        class="fit-select" style="flex: 1 1 260px;"
        bind:value={buildSource}
      />
    {/if}
  </div>
  <div class="wrap-row" style="margin-bottom: 8px;">
    {#if buildKind !== "request"}
      <input class="fit-select" type="text" aria-label="Platform" placeholder="platform (default: this machine's engine)" bind:value={buildPlatform} />
    {/if}
    <button class="btn btn-start" disabled={$loading || !buildable} onclick={build}>Build and Download Parcel</button>
  </div>
  {#if download}
    <p class="download" data-testid="parcel-download" role="status">
      <strong>{download.name}</strong>: the download has started.
      <a href={tools.parcelDownloadHref(download.id)} download onclick={downloadAgain}>Download again</a>
      if it breaks off; this works for {kept}.
    </p>
  {/if}
  {/if}
</div>

<style>
  .request-file { flex: 1 1 260px; min-width: 0; display: flex; align-items: center; gap: 8px; flex-wrap: wrap; font-size: 14px; }
  .request-file :global(.file-field) { flex: 1 1 220px; }
  .download { margin: 0; font-size: 14px; overflow-wrap: anywhere; }
</style>
