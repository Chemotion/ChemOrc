<script>
  // Air-gap parcels on the Settings page (`system maintain parcel`): use a
  // parcel on this machine (load its images, create an instance from it,
  // upgrade an instance from it) or build one on a network-connected
  // machine. The files are paths on the machine chemOrc runs on: a parcel is
  // several gigabytes, too big to upload through the browser.
  import { loading, instances, selectedInstance, selectedInstanceStatus } from "../state/app-state.js";

  let { tools } = $props();

  let parcelPath = $state("");
  let newName = $state("");
  let newAddress = $state("");
  let upgradeName = $state("");
  let startAfter = $state(false);

  let buildKind = $state("request"); // request | compose | image
  let buildSource = $state("");
  let buildPlatform = $state("");
  let buildOut = $state("");
  // the file name last offered for buildOut: the field is refilled only
  // while it is empty or still holds this, never over what the user typed
  let suggestedOut = "";

  const instanceNames = $derived($instances || []);
  const usable = $derived(parcelPath.trim() !== "");
  const buildable = $derived(buildOut.trim() !== "" && (buildKind === "compose" || buildSource.trim() !== ""));

  const use = (route, body, failure) => tools.runParcel(route, { path: parcelPath.trim(), ...body }, failure);

  // offer the parcel file to write once the request file is named: the
  // request's own folder and <instance>-<target>-<platform>-<time>.parcel.tar.gz,
  // as core names it (an unreadable request offers nothing)
  async function suggestOut() {
    const request = buildSource.trim();
    if (buildKind !== "request" || request === "") return;
    const suggestion = await tools.suggestParcel({ request });
    if (!suggestion || !suggestion.path) return;
    if (buildOut.trim() === "" || buildOut === suggestedOut) {
      buildOut = suggestion.path;
      suggestedOut = suggestion.path;
    }
  }

  function build() {
    const out = buildOut.trim();
    const platform = buildPlatform.trim();
    if (buildKind === "image") {
      return tools.runParcel("/api/system/parcel/image", { image: buildSource.trim(), platform, out }, "Failed to build the parcel");
    }
    const body = buildKind === "request" ? { request: buildSource.trim(), out } : { use: buildSource.trim(), platform, out };
    return tools.runParcel("/api/system/parcel/export", body, "Failed to build the parcel");
  }

  const muted = "font-size: 14px; margin-top: 0; color: var(--text-muted, #a0aec0);";
</script>

<div class="panel" style="padding: 20px;" data-testid="parcel-panel">
  <div class="panel-header" style="margin-bottom: 16px; border-bottom: 1px solid var(--border-color, #2d3748); padding-bottom: 10px;">
    <h3 style="margin: 0; font-size: 18px; font-weight: 600;">Air-gap Parcels</h3>
  </div>
  <p style={muted}>
    A parcel carries the Docker images an air-gapped host needs. Build it on a network-connected machine, carry it to
    the air-gapped host and use it there. Both run the same chemOrc version. Files are paths on the machine chemOrc runs
    on. Large parcels take minutes. A parcel is compressed, unless the name of its file ends with .tar. (An instance's parcel request is downloaded from its
    Services panel.)
  </p>

  <h4 style="margin: 12px 0 6px; font-size: 14px; font-weight: 600;">Use a parcel on this machine</h4>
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

  <h4 style="margin: 16px 0 6px; font-size: 14px; font-weight: 600;">Build a parcel (network-connected machine)</h4>
  <div class="wrap-row" style="margin-bottom: 8px;">
    <select class="fit-select" aria-label="What to build from" bind:value={buildKind}>
      <option value="request">the images of a parcel request</option>
      <option value="compose">every image of a compose file or version</option>
      <option value="image">one image</option>
    </select>
    <input
      type="text"
      aria-label="Source of the parcel"
      placeholder={buildKind === "request" ? "path of the parcel request file" : buildKind === "image" ? "image, e.g. complat/chemotion:spectra-4.0.1" : "compose file or URL (default: this release's)"}
      class="fit-select" style="flex: 1 1 260px;"
      bind:value={buildSource}
      onchange={suggestOut}
    />
  </div>
  <div class="wrap-row" style="margin-bottom: 8px;">
    {#if buildKind !== "request"}
      <input class="fit-select" type="text" aria-label="Platform" placeholder="platform (default: this machine's engine)" bind:value={buildPlatform} />
    {/if}
    <input type="text" aria-label="Parcel file to write" placeholder="path of the parcel file to write" class="fit-select" style="flex: 1 1 260px;" bind:value={buildOut} />
    <button class="btn btn-start" disabled={$loading || !buildable} onclick={build}>Build Parcel</button>
  </div>
</div>
