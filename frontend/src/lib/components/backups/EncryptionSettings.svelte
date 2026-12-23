<script>
  // The encryption of new snapshot sets and its key, and the password of the
  // archive.
  import DataState from "../DataState.svelte";
  import { loading, selectedInstanceUpgradeRequired } from "../../state/app-state.js";
  import LockedNote from "./LockedNote.svelte";

  let { backups } = $props();
  const locked = $derived(!!$selectedInstanceUpgradeRequired);
</script>

<div id="backup-encryption-section" class="part">
  <h4>Snapshot Encryption</h4>
  <p class="note-text">Encrypts new snapshot sets with age. Restic archives are always encrypted by restic.</p>
  {#if locked}
    <LockedNote />
  {:else}
    <DataState
      loading={backups.encryptionLoading}
      error={backups.encryptionError}
      empty={!backups.encryption}
      emptyText="Not available."
      failedText="The encryption could not be loaded."
      onRetry={() => backups.fetchBackupEncryption()}
    >
      <div class="part">
        <div>
          Status:
          {#if backups.encryption.enabled}
            <span class="badge badge-success pill">ON</span>
          {:else}
            <span class="badge pill">OFF</span>
          {/if}
        </div>
        {#if backups.encryption.keyId}
          <div>
            Key: <code>{backups.encryption.keyId}</code>
            {#if backups.encryption.keyStored}
              (stored in <code>{backups.encryption.keyFile}</code>)
            {:else}
              <span class="danger-text">(not on this machine)</span>
            {/if}
          </div>
        {/if}
        <p class:warn-text={backups.encryption.enabled || backups.encryptionSwitchingOn} id="backup-key-loss-warning">{backups.encryption.warning}</p>
        <p class="note-text">Copy the key with <code>chemorc instance backup encryption key export</code>; it is never sent to the browser.</p>
        <div class="buttons">
          {#if backups.encryption.enabled}
            <button class="btn btn-apply" disabled={$loading} onclick={() => backups.setBackupEncryption(false)}>Turn off</button>
            <button class="btn btn-apply" disabled={$loading} onclick={() => backups.setBackupEncryption(true, true)}>New key</button>
          {:else}
            <button class="btn btn-apply" disabled={$loading} onclick={() => backups.setBackupEncryption(true)}>Turn on</button>
          {/if}
        </div>
      </div>
    </DataState>
  {/if}
</div>
<div class="part">
  <h4>Archive password</h4>
  <p class="note-text" id="archive-password-note">
    The archive is locked with a password kept only in this installation's credentials file. Keep a copy of that file apart from the backups, also with any copy of the
    archive you take off this machine: without it the archive can't be read.
  </p>
</div>

<style>
  .part {
    display: flex;
    flex-direction: column;
    gap: 8px;
    font-size: 13px;
    overflow-wrap: anywhere;
  }
  h4 {
    margin: 0;
    font-size: 15px;
  }
  p {
    margin: 0;
  }
  .buttons {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
  }
</style>
