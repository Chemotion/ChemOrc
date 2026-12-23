<script>
  // Where each kind is kept: its folder on this computer and its remote
  // place.
  import BackupFolder from "../BackupFolder.svelte";
  import BackupPlace from "../BackupPlace.svelte";
  import { selectedInstanceUpgradeRequired } from "../../state/app-state.js";
  import { placeInfo } from "../../util/backup-status.js";
  import LockedNote from "./LockedNote.svelte";

  let { backups } = $props();
  const locked = $derived(!!$selectedInstanceUpgradeRequired);
  const places = $derived({ snapshot: placeInfo(backups, "snapshot", locked), archive: placeInfo(backups, "archive", locked) });
</script>

<div class="kinds">
  {#each [["snapshot", "Snapshots"], ["archive", "Archives"]] as [kind, title] (kind)}
    <div class="kind">
      <h4>{title}</h4>
      <h5>On this computer</h5>
      <div id={kind + "-folder-section"}>
        {#if locked}<LockedNote />{:else}<BackupFolder folder={backups.folders[kind]} idPrefix={kind + "-folder"} />{/if}
      </div>
      <h5>At a remote place</h5>
      <div id={kind + "-location-section"} class="kind">
        {#if locked}<LockedNote />{:else}<BackupPlace location={backups.locations[kind]} idPrefix={kind + "-location"} />{/if}
        {#if kind === "snapshot" && places.snapshot.remote}
          <p class="note-text" id="snapshot-run-note">
            Each snapshot run sends the set it takes there{places.snapshot.local ? "" : " and removes it here"}, with any full set an earlier run could not send.
          </p>
        {:else if kind === "archive" && places.archive.remote && places.archive.local}
          <p class="note-text" id="archive-run-note">Each archive run copies the archives here that are not there yet.</p>
        {/if}
      </div>
    </div>
  {/each}
</div>

<style>
  .kinds {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(300px, 1fr));
    gap: 24px;
    align-items: start;
  }
  .kind {
    display: flex;
    flex-direction: column;
    gap: 8px;
    min-width: 0;
    overflow-wrap: anywhere;
  }
  h4 {
    margin: 0;
    font-size: 15px;
  }
  h5 {
    margin: 4px 0 0;
    font-size: 13px;
  }
</style>
