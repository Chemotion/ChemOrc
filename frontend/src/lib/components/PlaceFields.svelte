<script>
  // The fields of a remote place for backups (a bucket or a server): the
  // storage, its location, its settings, a key file and the password of the
  // archives. Shared by the places of an instance's snapshots and archives
  // (BackupPlace) and the recovery of a whole site (RecoverSiteModal); the state is the plain
  // object of backup-place.js (newPlaceState), which the caller keeps;
  // `place` has the storages (and, for an instance, what is stored).
  import FileField from "./FileField.svelte";
  import InfoTip from "./InfoTip.svelte";
  import PlaceWaiting from "./PlaceWaiting.svelte";
  import { backendOf, keyFileHint, variableFields } from "../util/backup-place.js";

  let {
    where,
    place,
    idPrefix = "archive",
    onselectscheme,
    onkeyfile,
    passwordLabel = "Password of the archives there",
    passwordNote = "Only if the location already holds archives.",
    neededNote = "There are archives there already. Give their password."
  } = $props();

  const backend = $derived(backendOf(place, where.scheme));
  const fields = $derived(variableFields(place, where.scheme));

  // No key file is larger than this (as for a certificate or key: core.CertFileMaxBytes).
  const KEY_FILE_MAX_BYTES = 256 * 1024;
  let keyFileName = $state("");
  let keyFileProblem = $state("");
  async function chooseKeyFile([file]) {
    if (!file) return;
    if (file.size > KEY_FILE_MAX_BYTES) {
      keyFileProblem = `${file.name} is too large to be a key file.`;
      return;
    }
    keyFileProblem = "";
    onkeyfile(await file.text());
    keyFileName = file.name;
  }
</script>

<div class="form-group">
  <label for="{idPrefix}-storage">Storage</label>
  <select id="{idPrefix}-storage" value={where.scheme} disabled={where.working} onchange={(e) => onselectscheme(e.target.value)}>
    {#each place.backends as b (b.scheme)}
      <option value={b.scheme}>{b.title}</option>
    {/each}
  </select>
</div>
{#if backend}
  <div class="form-group">
    <label for="{idPrefix}-location-input">Location</label>
    <input id="{idPrefix}-location-input" type="text" bind:value={where.location} placeholder={backend.example} autocomplete="off" spellcheck="false" disabled={where.working} />
  </div>
  {#each fields as f (f.name)}
    <div class="form-group">
      <div style="display: flex; align-items: center; gap: 8px;">
        <label for={idPrefix + "-var-" + f.name}>{f.label}{f.required ? " *" : ""}</label>
        {#if f.tip}<InfoTip text={f.tip} label={f.label} />{/if}
      </div>
      <input
        id={idPrefix + "-var-" + f.name}
        type={f.secret ? "password" : "text"}
        bind:value={where.variables[f.name]}
        placeholder={f.placeholder}
        autocomplete={f.secret ? "new-password" : "off"}
        spellcheck="false"
        disabled={where.working}
      />
    </div>
  {/each}
  {#if backend.keyFile}
    <div class="form-group">
      <label for="{idPrefix}-key-file">{backend.keyFile}</label>
      <textarea id="{idPrefix}-key-file" rows="5" bind:value={where.keyFile} placeholder={keyFileHint(place, where.scheme)} autocomplete="off" spellcheck="false" style="font-family: monospace;" disabled={where.working}></textarea>
      <FileField label="Choose a key file" chosen={where.keyFile ? keyFileName : ""} onfiles={chooseKeyFile} disabled={where.working} />
      {#if keyFileProblem}<p class="danger-text" role="alert">{keyFileProblem}</p>{/if}
    </div>
  {/if}
  <div class="form-group">
    <label for="{idPrefix}-password">{passwordLabel}</label>
    <input id="{idPrefix}-password" type="password" bind:value={where.password} autocomplete="new-password" disabled={where.working} />
    {#if where.needsPassword}
      <span class="danger-text" id="{idPrefix}-password-needed" style="font-size: 12px;">{neededNote}</span>
    {:else}
      <span style="font-size: 12px; color: var(--text-muted, #a0aec0);">{passwordNote}</span>
    {/if}
  </div>
{/if}
<PlaceWaiting working={where.working} seconds={place.reachSeconds} />
