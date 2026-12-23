<script>
  // The entries of the credentials file that belong to no instance
  // (`system maintain credentials forget`): what was kept of remote places no
  // longer in use, with a button to drop each. Shown only when there are any;
  // the page loads the list (fetchKeptLogins) when it opens and after a place
  // changes.
  import { loading } from "../state/app-state.js";

  let { tools } = $props();

  const holds = (k) => {
    const parts = k.places.map((p) => `${p.kind} place ${p.location}`);
    if (k.hasPassword) parts.push("archive password");
    if (k.backupKeys > 0) parts.push(`${k.backupKeys} backup key${k.backupKeys === 1 ? "" : "s"}`);
    return parts.join(", ");
  };
</script>

{#if tools.keptLogins?.length}
  <div class="panel" style="padding: 20px;" data-testid="kept-logins-panel">
    <div class="panel-header" style="margin-bottom: 16px; border-bottom: 1px solid var(--border-color, #2d3748); padding-bottom: 10px;">
      <h3 style="margin: 0; font-size: 18px; font-weight: 600;">Kept Logins</h3>
    </div>
    <p style="font-size: 14px; margin-top: 0; color: var(--text-muted, #a0aec0);">
      Removing an instance with its backups, or keeping the backups in its folder again, keeps the logins of the
      remote places in the credentials file, because chemOrc deletes nothing there. Forget them once that data is gone. Entries whose backups are kept in a folder
      here are listed, but cannot be forgotten until that folder is deleted.
    </p>
    <ul style="list-style: none; padding: 0; margin: 0;">
      {#each tools.keptLogins as k (k.key)}
        <li data-testid="kept-login" style="display: flex; justify-content: space-between; gap: 12px; align-items: center; padding: 8px 0; border-bottom: 1px solid var(--border-color, #2d3748);">
          <div style="min-width: 0; overflow-wrap: anywhere; font-size: 13px;">
            <strong style="font-family: monospace;">{k.key}</strong>
            <div>{holds(k)}{k.stamp ? ` (removed ${k.stamp})` : ""}</div>
            {#if k.backupsKept}
              <div style="color: var(--text-muted, #a0aec0);">Its backups are kept in a folder here: they need this entry.</div>
            {/if}
          </div>
          <button class="btn btn-delete btn-sm" disabled={$loading || k.backupsKept} onclick={() => tools.forgetKeptLogin(k.key)}>Forget</button>
        </li>
      {/each}
    </ul>
  </div>
{/if}
