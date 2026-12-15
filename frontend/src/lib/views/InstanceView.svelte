<script>
  // The Instance page: a header with the instance's state and backup
  // freshness, its services and configuration files, one list of every
  // operation on it, its backups, and — apart, at the bottom — what applies
  // to the whole installation (telemetry, the support bundle).
  import { createEventDispatcher } from "svelte";
  import OpEntry from "../components/OpEntry.svelte";
  import BackupsView from "./BackupsView.svelte";
  import TelemetryPanel from "../components/TelemetryPanel.svelte";
  import SupportBundlePanel from "../components/SupportBundlePanel.svelte";
  import NoInstance from "../components/NoInstance.svelte";
  import DataState from "../components/DataState.svelte";
  import { describePrivileges, PRIVILEGES_MINIMAL, PRIVILEGES_STANDARD } from "../state/privileges.js";
  import { describeNetworks, NETWORKS_PER_LINK, NETWORKS_SHARED } from "../state/networks.js";
  import { describeFreshness } from "../util/backup-freshness.js";
  import { describePatchFeed } from "../util/patch-feed.js";
  import { describeHealth } from "../util/health.js";
  import { readUpgradeAvailability } from "../state/upgrade-available.js";
  import {
    selectedInstance,
    selectedInstanceStatus,
    selectedInstanceUpgradeRequired,
    selectedInstanceRetired,
    selectedInstanceBackupFreshness,
    selectedInstancePatchFeed,
    loading
  } from "../state/app-state.js";

  const dispatch = createEventDispatcher();

  export let mergedItems = [];
  // the fetch state ({loading, error}) per area: services, configs,
  // privileges, networks, address, status
  export let fetches = {};
  const retry = (area) => dispatch("retry", { area });
  $: servicesFetch = fetches.services || { loading: false, error: "" };
  $: configsFetch = fetches.configs || { loading: false, error: "" };
  // the services block shows the first failure of its two fetches
  $: listError = servicesFetch.error || configsFetch.error;
  $: listFailedArea = servicesFetch.error ? "services" : "configs";
  $: listLoading = servicesFetch.loading || configsFetch.loading;
  // while they are read again, the former count stays
  $: countUnknown = !!listError || (listLoading && !(mergedItems && mergedItems.length));
  // the instance's privileges (GET .../privileges), null until read
  export let privileges = null;
  // its services, background jobs and disk (GET .../health), null until read
  export let health = null;
  // the instance's networks (GET .../networks), null until read
  export let networks = null;
  // the address the instance is reached at (GET .../address), "" until read
  export let address = "";
  // the Backups block (lib/state/backups.svelte.js) and its two restore dialogs
  export let backups = null;
  export let onOpenRestoreBackupModal = () => {};
  export let onOpenRecoverSite = undefined;
  export let onExecuteRestoreArchive = () => {};
  // the installation-wide blocks: telemetry (lib/state/system-settings.svelte.js) and
  // the support bundle (lib/state/system-tools.svelte.js)
  export let settings = null;
  export let tools = null;

  let addressDraft = "";
  let addressFor = "";
  // the field follows the instance's address until the user types in it
  $: if (address !== addressFor) {
    addressFor = address;
    addressDraft = address;
  }

  // Is there an ELN newer than the instance's among those this chemOrc ships?
  // Unknown (a failed read) keeps the Upgrade button as it was.
  let upgradeKnown = false;
  let upgradeVersion = "";
  let upgradeRun = 0;
  async function loadUpgradeAvailability(instance) {
    const mine = ++upgradeRun;
    if (!instance) {
      upgradeKnown = false;
      upgradeVersion = "";
      return;
    }
    const got = await readUpgradeAvailability(instance);
    if (mine !== upgradeRun) return;
    upgradeKnown = got.known;
    upgradeVersion = got.version;
  }
  // read again for another instance and after every operation (an upgrade
  // changes the answer)
  $: if (!$loading) loadUpgradeAvailability($selectedInstance);
  $: upToDate = upgradeKnown && !upgradeVersion;

  $: serviceItems = (mergedItems || []).filter((i) => i.serviceName && i.enabled !== null);
  $: onlineCount = serviceItems.filter((i) => i.enabled).length;
  $: totalServices = serviceItems.length;
  $: isUp = $selectedInstanceStatus === "Up";
  // An instance below ELN 4 may only be upgraded, stopped, backed up or
  // removed; the backend refuses the rest and says why in the instance
  // status (upgradeRequired).
  $: locked = !!$selectedInstanceUpgradeRequired;
  // a retired instance (one a restore replaced) is shown greyed, with the
  // suggestion to remove it; turning it on asks first (the backend's 409)
  $: retired = $selectedInstanceRetired;
  // the ages of the newest full snapshot and archive, as `instance check
  // status` says them, and the overdue warning
  $: freshness = describeFreshness($selectedInstanceBackupFreshness);
  $: healthShown = describeHealth(health);
  // what the last patch feed check offered, as `instance check status` says it
  $: patchFeed = describePatchFeed($selectedInstancePatchFeed);
</script>

<div class="dash" class:retired-instance={!!retired}>
  {#if $selectedInstance}
    <!-- ============ header: the instance at a glance ============ -->
    <header class="inst-header" data-testid="instance-header">
      <div class="inst-head-row">
        <div class="inst-head-name">
          <span class="eyebrow">Instance</span>
          <h2 class="inst-title"><span class="instance-name">{$selectedInstance}</span></h2>
        </div>
        <dl class="inst-facts">
          <div class="fact">
            <dt>status</dt>
            {#if isUp}
              <dd class="up">● UP</dd>
            {:else if $selectedInstanceStatus === "Exited"}
              <dd class="warn">● DOWN</dd>
            {:else if $selectedInstanceStatus === "Unknown" && fetches.status?.error}
              <dd class="muted" role="alert">
                ● could not be read
                <button class="btn btn-sm btn-neutral" on:click={() => retry("status")}>Try again</button>
              </dd>
            {:else}
              <dd class="muted">● {$selectedInstanceStatus}</dd>
            {/if}
          </div>
          <div class="fact">
            <dt>services online</dt>
            <dd>{countUnknown ? "–" : `${onlineCount}/${totalServices}`}</dd>
          </div>
        </dl>
      </div>
      {#if healthShown || fetches.health?.error}
        <div class="instance-health" data-testid="instance-health">
          <span class="eyebrow">Health</span>
          {#if fetches.health?.error}
            <span role="alert">Could not be read: {fetches.health.error}</span>
          {:else}
            {#each healthShown.facts as fact}<span>{fact}</span>{/each}
            {#if healthShown.problems.length === 0}<span>no problems found</span>{/if}
          {/if}
          <button class="btn btn-sm btn-neutral" disabled={fetches.health?.loading} on:click={() => retry("health")}>Check again</button>
          {#if !fetches.health?.error}
            {#each healthShown.problems as problem}
              <div class="health-problem" role="alert">{problem}</div>
            {/each}
          {/if}
        </div>
      {/if}
      {#if freshness}
        <div class="backup-freshness" class:stale={freshness.stale}>
          <span class="eyebrow">Backups</span>
          <span>Newest full snapshot: {freshness.snapshot}</span>
          <span>Newest archive: {freshness.archive}</span>
          <span class="limit">({freshness.limit})</span>
          {#if freshness.stale}
            <div class="freshness-warning" role="alert">{freshness.warning}</div>
          {/if}
        </div>
      {/if}
      {#if patchFeed}
        <div class="patch-feed">
          <span class="eyebrow">Patches</span>
          {#if patchFeed.offers.length === 0}
            <span>None offered by the feed</span>
          {/if}
          {#each patchFeed.offers as o (o.id)}
            <span class="feed-offer" class:critical={o.critical} title={o.subject}>
              {o.id} v{o.version}
              <span class="sev">{o.severity}</span>
              ({o.label})
            </span>
          {/each}
          {#if patchFeed.localPatches > 0}
            <div class="local-patch-warning" role="status">{patchFeed.localWarning}</div>
          {/if}
        </div>
      {/if}
    </header>

    {#if retired}
      <div class="retired-note" role="status">
        <strong>Retired.</strong>
        <span class="instance-name">{retired.replacedBy}</span> replaced this instance on {retired.since} and has its
        address and port. It is kept, off, untouched; turn it on only to look at it. When it is no longer needed,
        remove it (its backups are kept), or let Advanced › Cleanup suggest it.
        <button class="btn btn-sm btn-delete" disabled={$loading} on:click={() => dispatch("removeInstanceConfirm")}>Remove it</button>
      </div>
    {/if}
    {#if locked}
      <div class="upgrade-required" role="alert">
        <strong>Upgrade required.</strong>
        {$selectedInstanceUpgradeRequired}
      </div>
    {/if}

    <div class="inst-body">
      <!-- ============ Services and Configurations ============ -->
      <section class="block" aria-labelledby="block-services">
        <div class="block-head">
          <h2 id="block-services" class="block-title">Services and Configurations</h2>
          <span class="count">{countUnknown ? "" : `${onlineCount}/${totalServices} online`}</span>
        </div>
        <div class="inset">
          <DataState
            loading={listLoading}
            error={listError}
            empty={!mergedItems || mergedItems.length === 0}
            emptyText="No services or configurations configured or retrieved"
            failedText="The services and configurations could not be listed."
            onRetry={() => retry(listFailedArea)}
          >
            {#each mergedItems as item}
              <div class="svc-row">
                <div class="svc-id">
                  {#if item.serviceName && item.enabled !== null}
                    <span class="dot" class:on={item.enabled} class:off={!item.enabled}></span>
                  {/if}
                  <div class="svc-name-wrap">
                    <span class="svc-name" title={item.tooltip || undefined}>{item.displayName}</span>
                    {#if item.configName && item.configName !== item.displayName}
                      <span class="svc-sub">{item.configName}</span>
                    {/if}
                  </div>
                </div>

                <div class="svc-actions">
                  <!-- config edit / back to the image's file -->
                  {#if item.configName}
                    <span
                      class="status-tag"
                      title={item.configExists
                        ? "The instance has its own copy, which replaces the image's file"
                        : "The instance uses the eln image's own file"}
                    >
                      {item.configExists ? "Own copy" : "Image's file"}
                    </span>
                    <button
                      class="btn btn-sm btn-neutral"
                      disabled={locked || $loading}
                      on:click={() => dispatch("openConfigEditor", { name: item.configName, kind: item.configKind })}
                    >
                      Edit
                    </button>
                    {#if item.configExists}
                      <button
                        class="btn btn-sm btn-delete"
                        disabled={locked || $loading}
                        title="Give the instance the eln image's own file back"
                        on:click={() => dispatch("confirmDeleteConfig", { name: item.configName })}
                      >
                        Restore
                      </button>
                    {/if}
                  {/if}

                  <!-- service logs + toggle -->
                  {#if item.serviceName && item.enabled !== null}
                    {#if item.enabled}
                      <button
                        class="btn btn-sm btn-neutral"
                        title="Open this service's log on the Logs page"
                        on:click|stopPropagation={() => dispatch("openLogsViewer", { service: item.serviceName })}
                      >
                        Logs
                      </button>
                    {/if}
                    <span class="status-tag" class:warn={!item.enabled}>
                      {item.enabled ? "Enabled" : "Disabled"}
                    </span>
                    {#if item.goesWith}
                      <span
                        class="status-tag"
                        title={`${item.serviceName} is switched on and off together with ${item.goesWith}`}
                        data-testid="goes-with-tag"
                      >
                        With {item.goesWith}
                      </span>
                    {:else}
                    <label class="switch">
                      <input
                        type="checkbox"
                        aria-label={`Service ${item.serviceName}`}
                        checked={item.enabled}
                        disabled={locked || $loading}
                        on:change={(e) => {
                          // the switch shows what is true until the change is made
                          e.currentTarget.checked = item.enabled;
                          dispatch("toggleService", { service: item.serviceName });
                        }}
                      />
                      <span class="slider"></span>
                    </label>
                    {/if}
                  {/if}
                </div>
              </div>
            {/each}
          </DataState>
        </div>
      </section>

      <!-- ============ Operations: everything one can do to the instance ============ -->
      <section class="block" aria-labelledby="block-operations" data-testid="operations">
        <div class="block-head">
          <h2 id="block-operations" class="block-title">Operations</h2>
        </div>
        <ul class="ops-list">
          <OpEntry
            title="Power"
            description="Turn the instance on or off, or restart it."
            info="Start brings up all of the instance's containers. Stop shuts them down: data, settings and backups stay, users just can't reach the ELN until it is started again. Restart does both in one go, for example so that a changed setting or address takes effect. Stop is always allowed, also for an instance that needs an upgrade."
          >
            <button
              class="btn btn-sm btn-start"
              disabled={locked || $loading || isUp}
              on:click={() => dispatch("performAction", { action: "start" })}><span class="btn-glyph" aria-hidden="true">▶</span>Start</button
            >
            <button
              class="btn btn-sm btn-stop"
              disabled={$loading || !isUp}
              on:click={() => dispatch("performAction", { action: "stop" })}><span class="btn-glyph" aria-hidden="true">■</span>Stop</button
            >
            <button
              class="btn btn-sm btn-start"
              disabled={locked || $loading}
              on:click={() => dispatch("performAction", { action: "restart" })}>Restart</button
            >
          </OpEntry>

          <OpEntry
            title="Ping"
            description="Check that the ELN answers."
            info="Asks the running ELN for an answer and shows it. Use it after a start, a restart or an address change to see that the ELN is up and replying. It changes nothing."
          >
            <button class="btn btn-sm btn-neutral" disabled={locked || $loading} on:click={() => dispatch("pingInstance")}>Ping</button>
          </OpEntry>

          <OpEntry
            title="Upgrade"
            description={upToDate
              ? "Up to date: no newer ELN version comes with this chemOrc. A compose file of your own can still be used."
              : upgradeKnown
                ? `Move the instance to a newer ELN release. ELN ${upgradeVersion} is available.`
                : "Move the instance to a newer ELN release."}
            info="Pulls the new images, takes a full snapshot and upgrades the database, in one go or in stages (prepare now, upgrade later in a maintenance window). The instance's data, settings and backups are kept. If the new version misbehaves, Restore from Backup brings back the snapshot taken before the upgrade."
          >
            <button class="btn btn-sm {upToDate ? 'btn-neutral' : 'btn-start'}" disabled={$loading} on:click={() => dispatch("openUpgradeModal")}>Upgrade</button>
          </OpEntry>

          <OpEntry
            title="Patches"
            description="Add, revert or reset fixes to the ELN's code."
            info="Shows the patches the feed offers for this ELN version and the ones the instance has, and adds, reverts or resets them. Use it when Chemotion announces a fix (a critical one also shows as a red line at the top of the page). A patch changes only the ELN's code in this instance, not its data; reverting a patch or resetting all of them takes the changes out again."
          >
            <button class="btn btn-sm btn-neutral" disabled={locked || $loading} on:click={() => dispatch("openPatchModal")}>Patch</button>
          </OpEntry>

          <OpEntry
            title="Service versions"
            description="Change or roll back the image of a single service."
            info="Shows each service's image and version; pins a service to another version or rolls it back to the one before, and downloads the parcel request an air-gapped host needs. Use it when one service (the converter, say) needs a different release than the rest. Only that service's container changes, and Roll back undoes it."
          >
            <button
              class="btn btn-sm btn-neutral"
              disabled={locked || $loading}
              title="Versions, pins and rollback of each service"
              on:click={() => dispatch("openServicesPanel")}>Services</button
            >
          </OpEntry>

          <OpEntry
            title="Address"
            description="The address users reach the instance at."
            info="Change it when the instance moves to another host name or behind a proxy, for example to https://eln.example.org. It is saved in chem_orc.yml and as PUBLIC_URL in the instance's compose file; a running instance reads it when it restarts (a restart is offered). Data is untouched; change it back the same way."
          >
            <input
              class="addr-input"
              type="text"
              aria-label="Access address"
              placeholder="https://eln.example.org"
              bind:value={addressDraft}
              disabled={locked || $loading || !address}
            />
            {#if fetches.address?.loading && !address}<span class="empty-hint" role="status" aria-live="polite">Loading…</span>{/if}
            {#if fetches.address?.error}
              <span class="empty-hint" role="alert">Could not be read: {fetches.address.error}</span>
              <button class="btn btn-sm btn-neutral" on:click={() => retry("address")}>Try again</button>
            {/if}
            <button
              class="btn btn-sm btn-apply"
              disabled={locked || $loading || !address || !addressDraft.trim() || addressDraft.trim() === address}
              on:click={() => dispatch("setAddress", { address: addressDraft.trim() })}>Change</button
            >
          </OpEntry>

          <OpEntry
            title="Minimal privileges"
            description="Run the services with only the Linux capabilities they need."
            info="Every service drops the Linux capabilities it doesn't need and may not gain new ones (chemOrc writes this into compose.orc.yml). Turn it on for example after a vulnerability in an image is disclosed. Standard is the images' own settings. Your compose.override.yml has the final say: Compose adds its cap_add, cap_drop and security_opt entries to chemOrc's, and a list tagged !override or !reset [] replaces or empties them. A running instance takes the change when it restarts (a restart is offered); switch it off to undo."
          >
            {#if fetches.privileges?.error}
              <span class="empty-hint" role="alert">Could not be read: {fetches.privileges.error}</span>
              <button class="btn btn-sm btn-neutral" on:click={() => retry("privileges")}>Try again</button>
            {:else if !privileges && fetches.privileges?.loading}
              <span class="empty-hint" role="status" aria-live="polite">Loading…</span>
            {:else}
              <span class="status-tag" class:warn={privileges?.warnings?.length > 0}>{describePrivileges(privileges)}</span>
            {/if}
            <label class="switch">
              <input
                type="checkbox"
                aria-label="Minimal privileges"
                checked={!!privileges && privileges.level === PRIVILEGES_MINIMAL}
                disabled={locked || $loading || !privileges}
                on:change={(e) => {
                  const wanted = e.currentTarget.checked;
                  // the switch shows what is true until the change is made
                  e.currentTarget.checked = !!privileges && privileges.level === PRIVILEGES_MINIMAL;
                  dispatch("setPrivileges", { level: wanted ? PRIVILEGES_MINIMAL : PRIVILEGES_STANDARD });
                }}
              />
              <span class="slider"></span>
            </label>
          </OpEntry>
          {#if privileges && privileges.warnings && privileges.warnings.length > 0}
            {#each privileges.warnings as warning}
              <li class="op-warning"><span class="empty-hint" role="alert">{warning}</span></li>
            {/each}
          {/if}

          <OpEntry
            title="Per-link networks"
            description="Let a service reach only the services it needs."
            info="Each pair of services that talk gets a network of its own, and only the services that need it reach the internet. Shared (the default) puts all services on one network, as the ELN release does. A running instance takes the change when it restarts (a restart is offered); switch it off to go back to shared."
          >
            {#if fetches.networks?.error}
              <span class="empty-hint" role="alert">Could not be read: {fetches.networks.error}</span>
              <button class="btn btn-sm btn-neutral" on:click={() => retry("networks")}>Try again</button>
            {:else if !networks && fetches.networks?.loading}
              <span class="empty-hint" role="status" aria-live="polite">Loading…</span>
            {:else}
              <span class="status-tag">{describeNetworks(networks)}</span>
            {/if}
            <label class="switch">
              <input
                type="checkbox"
                aria-label="Per-link networks"
                checked={!!networks && networks.mode === NETWORKS_PER_LINK}
                disabled={locked || $loading || !networks}
                on:change={(e) => {
                  const wanted = e.currentTarget.checked;
                  // the switch shows what is true until the change is made
                  e.currentTarget.checked = !!networks && networks.mode === NETWORKS_PER_LINK;
                  dispatch("setNetworks", { mode: wanted ? NETWORKS_PER_LINK : NETWORKS_SHARED });
                }}
              />
              <span class="slider"></span>
            </label>
          </OpEntry>

          <OpEntry
            title="Duplicate"
            description="Make a copy of the instance on this host."
            info="Creates a new instance, under a name you choose, from this instance's data and settings: for example to try an upgrade or a setting on the copy first. This instance stays as it is. Remove the copy when it is no longer needed."
          >
            <button class="btn btn-sm btn-start" disabled={locked || $loading} on:click={() => dispatch("openDuplicateModal")}
              >Duplicate</button
            >
          </OpEntry>

          <OpEntry
            title="Restore from Backup"
            description="Replace the instance with one of its snapshots or archives."
            info="Use it after lost or damaged data, or to roll back an upgrade. A restore never overwrites this instance: it is turned off and retired, and a new instance made from the snapshot takes over its address and port; any failure puts everything back. The retired instance stays until you remove it (Advanced › Cleanup), so you can still go back to it."
          >
            <button
              class="btn btn-sm btn-start"
              title="Restore from a full snapshot or an archive (also the rollback of an upgrade): a new instance replaces this one, which is retired"
              disabled={locked || !!retired || $loading}
              on:click={() => dispatch("openRollbackModal")}>Restore from Backup</button
            >
          </OpEntry>
        </ul>

        <div class="ops-danger" role="group" aria-labelledby="ops-danger-title" data-testid="ops-danger">
          <h3 id="ops-danger-title" class="danger-title">
            <span aria-hidden="true">⚠</span> Danger zone — destructive, data is deleted
          </h3>
          <ul class="ops-list">
            <OpEntry
              danger
              title="Reset ELN's code (reset app volume)"
              description="Re-create the ELN's code (the app volume) from its image; its data stays."
              info="Use it when the ELN's code is damaged or you want to drop the patches added to it. The instance must be off (this stops nothing itself). Removes the app volume (the ELN's code) and any patches added to it. The database, attachments, spectra, settings and backups are kept. The ELN's code comes back from the image the next time the instance starts. You type the instance's name to confirm, and can preview what happens first."
            >
              <button class="btn btn-sm btn-delete" disabled={locked} on:click={() => dispatch("resetVolumeConfirm")}
                >Reset ELN's code</button
              >
            </OpEntry>
            <OpEntry
              danger
              title="Remove instance"
              description="Delete the instance completely."
              info="Removes the instance's containers, volumes, files and settings for good: for example a retired or test instance that is no longer needed. Its backups are kept. It can't be undone, except by making a new instance from a backup. You type the instance's name to confirm, and can preview what happens first."
            >
              <button class="btn btn-sm btn-delete" on:click={() => dispatch("removeInstanceConfirm")}>Remove Instance</button>
            </OpEntry>
          </ul>
        </div>
      </section>

      <!-- ============ Backups ============ -->
      {#if backups}
        <section class="block" aria-labelledby="block-backups" data-testid="backups-block">
          <div class="block-head">
            <h2 id="block-backups" class="block-title">Backups</h2>
          </div>
          <BackupsView
            {backups}
            {onOpenRestoreBackupModal}
            {onOpenRecoverSite}
            {onExecuteRestoreArchive}
            onTriggerPortionBackup={(type) => dispatch("triggerPortionBackup", { type })}
          />
        </section>
      {/if}
    </div>
  {:else}
    <NoInstance purpose="to see and manage it" onNewInstance={() => dispatch("newInstance")} />
  {/if}

  <!-- ============ Installation: applies to all instances ============ -->
  {#if settings || tools}
    <section class="block installation" aria-labelledby="block-installation" data-testid="installation">
      <div class="block-head">
        <h2 id="block-installation" class="block-title">Installation — applies to all instances</h2>
      </div>
      <p class="installation-note">
        These cover chemOrc and every instance it manages, not only the one selected above.
      </p>
      <div class="installation-grid">
        {#if settings}<TelemetryPanel {settings} />{/if}
        {#if tools}<SupportBundlePanel {tools} />{/if}
      </div>
    </section>
  {/if}
</div>

<style>
  .upgrade-required {
    padding: 12px 16px;
    border: 1px solid var(--dc-warn-line);
    border-radius: 8px;
    background: var(--dc-warn-bg);
    color: var(--dc-warn);
    font-size: 13px;
  }
  .dash {
    display: flex;
    flex-direction: column;
    gap: 22px;
    font-family: var(--font-body);
  }
  .inst-body {
    display: flex;
    flex-direction: column;
    gap: 22px;
  }
  .eyebrow {
    font: 600 11px var(--font-mono);
    color: var(--dc-mut);
    text-transform: uppercase;
    letter-spacing: 0.12em;
  }

  /* header */
  .inst-header {
    background: var(--dc-panel);
    border: 1px solid var(--dc-line);
    border-radius: 10px;
    padding: 16px 18px;
    display: flex;
    flex-direction: column;
    gap: 12px;
  }
  .inst-head-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 16px;
    flex-wrap: wrap;
  }
  .inst-head-name {
    display: flex;
    flex-direction: column;
    gap: 2px;
    min-width: 0;
  }
  .inst-title {
    margin: 0;
    font-size: 22px;
    font-weight: 600;
    overflow-wrap: anywhere;
  }
  .inst-facts {
    display: flex;
    gap: 10px;
    margin: 0;
    flex-wrap: wrap;
  }
  .fact {
    display: flex;
    flex-direction: column;
    gap: 2px;
    padding: 8px 14px;
    background: var(--dc-panel2);
    border: 1px solid var(--dc-line);
    border-radius: 8px;
    min-width: 120px;
  }
  .fact dt {
    font: 500 10.5px var(--font-mono);
    color: var(--dc-mut);
    text-transform: uppercase;
    letter-spacing: 0.08em;
  }
  .fact dd {
    margin: 0;
    font: 600 14px var(--font-mono);
    color: var(--dc-ink);
  }
  .fact dd.up {
    color: var(--dc-up);
  }
  .fact dd.warn {
    color: var(--dc-warn);
  }
  .fact dd.muted {
    color: var(--dc-mut);
  }

  /* blocks */
  .block {
    display: flex;
    flex-direction: column;
    gap: 10px;
  }
  .block-head {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    gap: 12px;
  }
  .block-title {
    margin: 0;
    font-size: 18px;
    font-weight: 600;
    color: var(--dc-ink);
  }
  .count {
    font: 500 11px var(--font-mono);
    color: var(--dc-mut);
  }
  .inset {
    background: var(--dc-panel2);
    border: 1px solid var(--dc-line);
    border-radius: 10px;
    padding: 12px;
    display: flex;
    flex-direction: column;
    gap: 8px;
  }

  /* service rows */
  .svc-row {
    min-width: 0;
    background: var(--dc-panel);
    border: 1px solid var(--dc-line);
    border-radius: 8px;
    padding: 10px 13px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    flex-wrap: wrap;
  }
  .svc-id {
    display: flex;
    align-items: center;
    gap: 10px;
    min-width: 0;
  }
  .dot {
    flex: none;
    width: 8px;
    height: 8px;
    border-radius: 50%;
  }
  .dot.on {
    background: var(--dc-up);
  }
  .dot.off {
    background: var(--dc-faint);
  }
  .svc-name-wrap {
    display: flex;
    flex-direction: column;
    gap: 2px;
    min-width: 0;
  }
  .svc-name {
    font: 600 13px var(--font-mono);
    color: var(--dc-ink);
  }
  .svc-sub {
    font: 400 10.5px var(--font-mono);
    color: var(--dc-mut);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .svc-actions {
    flex: none;
    display: flex;
    align-items: center;
    gap: 8px;
    flex-wrap: wrap;
    justify-content: flex-end;
  }
  .status-tag {
    font: 600 9.5px var(--font-mono);
    text-transform: uppercase;
    letter-spacing: 0.05em;
    color: var(--dc-mut);
  }
  .status-tag.warn {
    color: var(--dc-warn);
  }

  /* operations */
  .ops-list {
    list-style: none;
    margin: 0;
    padding: 12px;
    display: flex;
    flex-direction: column;
    gap: 8px;
    background: var(--dc-panel2);
    border: 1px solid var(--dc-line);
    border-radius: 10px;
  }
  .op-warning {
    list-style: none;
    padding: 0 13px;
  }
  .addr-input {
    margin: 0;
    padding: 6px 10px;
    font: 500 12px var(--font-mono);
    min-width: 240px;
    background: var(--dc-panel2);
  }
  .ops-danger {
    margin-top: 6px;
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .ops-danger .ops-list {
    border-color: var(--dc-danger-line);
    background: var(--dc-danger-bg);
  }
  .danger-title {
    margin: 0;
    font: 600 13px var(--font-body);
    color: var(--dc-danger);
    text-transform: none;
  }

  .empty-hint {
    font: 400 12px var(--font-body);
    color: var(--dc-warn);
  }

  /* switch (kept as checkbox for a11y + test stability, styled as pill) */
  .switch {
    position: relative;
    display: inline-block;
    width: 34px;
    height: 19px;
    flex: none;
  }
  .switch input {
    opacity: 0;
    width: 0;
    height: 0;
  }
  .slider {
    position: absolute;
    inset: 0;
    background: var(--dc-toff);
    border-radius: 20px;
    transition: background var(--transition-fast);
  }
  .slider::before {
    content: "";
    position: absolute;
    top: 2px;
    left: 2px;
    width: 15px;
    height: 15px;
    border-radius: 50%;
    background: var(--dc-toff-knob);
    transition: transform var(--transition-fast);
  }
  .switch input:checked + .slider {
    background: var(--dc-accent);
  }
  .switch input:checked + .slider::before {
    transform: translateX(15px);
    background: var(--dc-kon);
  }
  .switch input:focus-visible + .slider {
    outline: 2px solid var(--dc-accent);
    outline-offset: 2px;
  }
  .switch input:disabled + .slider {
    opacity: 0.5;
    cursor: not-allowed;
  }

  /* header lines: backup freshness, patch feed */
  .retired-instance .inst-body,
  .retired-instance .inst-header {
    opacity: 0.6;
  }
  .instance-health,
  .backup-freshness,
  .patch-feed {
    display: flex;
    flex-wrap: wrap;
    gap: 4px 14px;
    align-items: baseline;
    padding-top: 10px;
    border-top: 1px solid var(--dc-line);
    font-size: 13px;
    color: var(--dc-ink2);
  }
  .backup-freshness .limit {
    color: var(--dc-mut);
  }
  .instance-health .health-problem,
  .backup-freshness.stale .freshness-warning,
  .patch-feed .local-patch-warning {
    flex-basis: 100%;
    padding: 8px 12px;
    border: 1px solid var(--dc-warn-line);
    border-radius: 8px;
    background: var(--dc-warn-bg);
    color: var(--dc-warn);
  }
  .patch-feed .feed-offer.critical {
    color: var(--dc-danger);
    font-weight: 600;
  }
  .retired-note {
    padding: 10px 12px;
    border: 1px dashed var(--dc-mut);
    border-radius: 8px;
    font-size: 13px;
  }

  /* installation */
  .installation {
    margin-top: 10px;
    padding-top: 18px;
    border-top: 2px dashed var(--dc-line);
  }
  .installation-note {
    margin: 0;
    font-size: 13px;
    color: var(--dc-ink2);
  }
  .installation-grid {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(340px, 1fr));
    gap: 18px;
    align-items: start;
  }
</style>
