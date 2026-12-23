<script>
  // Rebuild the instances of a site from their backups: after a move to
  // another machine, or after the work folder was lost. Step 1: where the
  // backups are (a folder on this machine, or a bucket or server); step 2:
  // the instances found and what to do with them; step 3: what became of
  // each. The running work is shown by the page's own operation overlay.
  // The state is recover-site.svelte.js; closing clears what was typed.
  import { modal } from "../../util/modal.js";
  import ArchiveLocationFields from "../ArchiveLocationFields.svelte";
  import ErrorText from "../ErrorText.svelte";
  import Lede from "../Lede.svelte";

  let { recover } = $props();
  const s = $derived(recover.state);

  const noun = (n) => (n === 1 ? "1 instance" : `${n} instances`);
  const chosenCount = $derived(s.sources.filter((x) => x.recoverable && s.chosen[x.givenName]).length);
  const showSchedules = $derived(s.sources.some((x) => x.recoverable && s.chosen[x.givenName] && x.hasSchedule));
  const showBackups = $derived(s.sources.some((x) => x.recoverable && s.chosen[x.givenName] && (x.hasBackupsToCopy || x.archiveLocation || x.snapshotLocation)));
  const anyAtLocation = $derived(s.sources.some((x) => x.recoverable && s.chosen[x.givenName] && (x.archiveLocation || x.snapshotLocation)));
  const missing = $derived(recover.missingKeys());
  const failedCount = $derived(s.result ? s.result.failed : 0);
</script>

{#if s.open}
  <div class="modal-backdrop">
    <div class="modal-card" use:modal style="max-width: 680px;" data-testid="recover-site">
      <div class="modal-header">
        <h2>Recover Instances from Backups</h2>
        {#if !s.working}
          <button class="modal-close" aria-label="Close dialog" onclick={() => recover.close()}>&times;</button>
        {/if}
      </div>

      {#if s.step === "where"}
        <form onsubmit={(e) => { e.preventDefault(); recover.scan(); }}>
          <div class="modal-body" style="display: flex; flex-direction: column; gap: 16px;">
            <Lede
              short="Rebuild instances from the backups you have."
              full="Rebuild every instance whose backups you have, each under its own name and address. Use this after moving to this machine, or when the work folder was lost. Nothing is changed until you choose the instances."
              label="Recovering a site"
              style="margin: 0; font-size: 13px;"
            />
            <div class="form-group">
              <label for="recover-mode">Where are the backups?</label>
              <select id="recover-mode" value={s.mode} disabled={s.working} onchange={(e) => recover.setMode(e.target.value)}>
                <option value="folder">In a folder on this machine</option>
                <option value="location">Archives at a bucket or server</option>
                <option value="snapshots">Snapshots at a bucket or server</option>
              </select>
            </div>
            {#if s.mode === "folder"}
              <div class="form-group">
                <label for="recover-folder">Folder (absolute path on the machine chemOrc runs on)</label>
                <input id="recover-folder" type="text" bind:value={s.folder} placeholder="e.g. /home/user/old-machine" autocomplete="off" spellcheck="false" disabled={s.working} />
                <span style="font-size: 12px; color: var(--text-muted, #a0aec0);">
                  The copy of the old work folder, or a folder with <code>instances/&lt;name&gt;/backup</code> and
                  <code>archive</code> in it.
                </span>
              </div>
            {:else if s.storagesError}
              <span class="danger-text" role="alert"><ErrorText text={s.storagesError} /></span>
            {:else if s.where.place}
              <ArchiveLocationFields
                where={s.where}
                place={s.where.place}
                idPrefix="recover"
                onselectscheme={(scheme) => recover.selectScheme(scheme)}
                onkeyfile={(text) => recover.readKeyFile(text)}
                passwordLabel={`Password of the ${recover.kinds()}`}
                passwordNote={`The password the ${recover.kinds()} were sent with (the archive password of the instance). It is used for this recovery only and not kept.`}
                neededNote={`The password does not open the ${recover.kinds()} there. Check it.`}
              />
            {/if}
            <div class="form-group">
              <label for="recover-credentials">Copy of the credentials file (optional, absolute path on the machine chemOrc runs on)</label>
              <input id="recover-credentials" type="text" bind:value={s.credentialsFile} placeholder="e.g. /home/user/old-machine-credentials" autocomplete="off" spellcheck="false" disabled={s.working} />
              <span style="font-size: 12px; color: var(--text-muted, #a0aec0);">
                The copy kept of the old installation's credentials file. It has the logins of the remote places, the archive passwords
                and the backup keys; with it nothing else needs to be typed. It is read for this recovery only.
              </span>
            </div>
            {#if s.error}
              <span class="danger-text" role="alert" id="recover-error"><ErrorText text={s.error} /></span>
            {/if}
          </div>
          <div class="modal-footer">
            <button type="button" class="btn btn-neutral" disabled={s.working} onclick={() => recover.close()}>Cancel</button>
            <button type="submit" class="btn btn-start" disabled={s.working || !recover.canScan()}>Look for Backups</button>
          </div>
        </form>
      {:else if s.step === "sources"}
        <form onsubmit={(e) => { e.preventDefault(); recover.run(); }}>
          <div class="modal-body" style="display: flex; flex-direction: column; gap: 14px;">
            <p style="margin: 0; font-size: 13px;">
              Found the backups of {noun(s.sources.length)}. Tick the ones to rebuild here; each is rebuilt under its own
              name and address, and started.
            </p>
            <ul id="recover-sources" style="list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 10px;">
              {#each s.sources as src (src.givenName)}
                <li data-testid="recover-source-{src.givenName}" style="border: 1px solid var(--border-color); border-radius: 6px; padding: 10px 12px;">
                  <div class="form-group" style="margin: 0;">
                    <label style="display: flex; align-items: center; gap: 8px;">
                      <input type="checkbox" bind:checked={s.chosen[src.givenName]} disabled={!src.recoverable || s.working} />
                      <span class="instance-name">{src.givenName}</span>
                      {#if src.retired}<span style="font-size: 12px; color: var(--text-muted, #a0aec0);">(retired)</span>{/if}
                    </label>
                  </div>
                  <div style="font-size: 12px; color: var(--text-muted, #a0aec0); margin-top: 4px;">{src.describe}</div>
                  {#if !src.recoverable}
                    <div class="danger-text" style="font-size: 12px; margin-top: 4px;">Can't be rebuilt: {src.reason}</div>
                  {:else if src.sets.length > 1}
                    <div class="form-group" style="margin: 8px 0 0 0;">
                      <label for="recover-stamp-{src.givenName}">Snapshot to rebuild from</label>
                      <select id="recover-stamp-{src.givenName}" bind:value={s.stamps[src.givenName]} disabled={s.working}>
                        {#each src.sets as set, i (set.stamp)}
                          <option value={set.stamp}>{set.stamp ? set.stamp + ", " : ""}{set.label}{i === 0 && set.stamp ? " (newest)" : ""}</option>
                        {/each}
                      </select>
                    </div>
                  {/if}
                  {#if src.recoverable && s.chosen[src.givenName] && (src.missingKeys || []).length}
                    <div style="font-size: 12px; margin-top: 6px;">
                      Its backups are locked with the key {src.missingKeys.join(", ")}, which is not on this machine.
                    </div>
                  {/if}
                </li>
              {/each}
            </ul>

            {#if missing.length}
              <div class="form-group" id="recover-keys">
                <label for="recover-key-{missing[0]}">Key file of the encrypted backups (path on the machine chemOrc runs on)</label>
                {#each missing as id (id)}
                  <input id="recover-key-{id}" type="text" bind:value={s.keyPaths[id]} placeholder="Path of the key file for key {id}" autocomplete="off" spellcheck="false" aria-label="Key file for key {id}" disabled={s.working} style="margin-bottom: 6px;" />
                {/each}
                <span style="font-size: 12px; color: var(--text-muted, #a0aec0);">
                  Without the key the encrypted backups can't be read. Export it on the old machine with
                  <code>instance backup encryption key export</code>.
                </span>
              </div>
            {/if}

            {#if showSchedules}
              <div class="setting-row">
                <label for="recover-schedules">Set up the backup schedules the backups record again</label>
                <label class="switch">
                  <input id="recover-schedules" type="checkbox" bind:checked={s.recreateSchedules} disabled={s.working} />
                  <span class="slider"></span>
                </label>
              </div>
            {/if}
            {#if showBackups}
              <div class="setting-row">
                <label for="recover-copy">
                  {#if anyAtLocation}
                    Keep using the backups at their remote place, and copy the backups found into the new instances
                  {:else}
                    Copy the backups found (snapshots, the archive and its password) into the new instances
                  {/if}
                </label>
                <label class="switch">
                  <input id="recover-copy" type="checkbox" bind:checked={s.copyBackups} disabled={s.working} />
                  <span class="slider"></span>
                </label>
              </div>
              <span style="font-size: 12px; color: var(--text-muted, #a0aec0); margin-top: -8px;">
                One continuous history of backups, as before. The folder scanned is left as it is.
                {#if anyAtLocation}Backups at a bucket or server stay there; the new instance adds to them and prunes them, so switch this on only if the old machine no longer sends or prunes there.{/if}
              </span>
            {/if}
            {#if s.canAdoptInstallation}
              <div class="setting-row">
                <label for="recover-adopt">Take over the identity of the installation that made the backups</label>
                <label class="switch">
                  <input id="recover-adopt" type="checkbox" bind:checked={s.adoptInstallation} disabled={s.working} />
                  <span class="slider"></span>
                </label>
              </div>
              <span style="font-size: 12px; color: var(--text-muted, #a0aec0); margin-top: -8px;">
                Use this to recover a site after a disaster: this installation then keeps the id, the proxy names and the
                telemetry history of the old one. Only possible while this machine has no instance yet.
              </span>
            {/if}

            {#if s.error}
              <span class="danger-text" role="alert" id="recover-error"><ErrorText text={s.error} /></span>
            {/if}
          </div>
          <div class="modal-footer">
            <button type="button" class="btn btn-neutral" disabled={s.working} onclick={() => recover.back()}>Back</button>
            <button type="submit" class="btn btn-start" disabled={!recover.canRun()}>
              {chosenCount ? `Rebuild ${noun(chosenCount)}` : "Rebuild"}
            </button>
          </div>
        </form>
      {:else}
        <div class="modal-body" style="display: flex; flex-direction: column; gap: 12px;">
          {#if failedCount === 0}
            <div class="alert alert-success" role="status">All {noun(s.result.outcomes.length)} rebuilt and started.</div>
          {:else}
            <div class="alert alert-warning" role="alert">
              {failedCount} of {noun(s.result.outcomes.length)} could not be rebuilt. The others are done. Details are in the
              log of chemOrc.
            </div>
          {/if}
          <ul id="recover-result" style="list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 8px;">
            {#each s.result.outcomes as o (o.name)}
              <li data-testid="recover-outcome-{o.name}" style="border: 1px solid var(--border-color); border-radius: 6px; padding: 8px 12px; font-size: 13px;">
                <span class="instance-name">{o.name}</span>
                {#if o.ok}
                  rebuilt from {o.from}, runs at {o.address}{o.backupsCopied ? "; its backups copied in" : ""}{o.scheduleRecreated ? "; its backup schedule set up again" : ""}.
                {:else}
                  <span class="danger-text">could not be rebuilt: <ErrorText text={o.error} /></span>
                {/if}
                {#each o.warnings as w}
                  <div style="font-size: 12px; color: var(--text-muted, #a0aec0);">{w}</div>
                {/each}
              </li>
            {/each}
          </ul>
        </div>
        <div class="modal-footer">
          <button type="button" class="btn btn-neutral" onclick={() => recover.close()}>Close</button>
        </div>
      {/if}
    </div>
  </div>
{/if}
