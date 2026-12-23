<script>
  // The left rail: brand, the page navigation, the web tools, and the footer with
  // host details, the colour theme and the log-out button.
  import RailTools from "./RailTools.svelte";
  import InstanceSwitcher from "./InstanceSwitcher.svelte";
  import ChemOrcUpdate from "./ChemOrcUpdate.svelte";

  let {
    currentPage,
    showGettingStarted,
    selectedInstance,
    instances = [],
    onSelectInstance,
    onNewInstance,
    settingsState,
    systemInfo,
    systemInfoError,
    chemOrcUpdate,
    uiTheme = $bindable(),
    navigateTo,
    fetchSystemInfo,
    onLogout,
  } = $props();
</script>

<aside class="rail">
  <div class="rail-brand">
    <img class="rail-logo" src="/favicon.svg" alt="" width="28" height="28" />
    <div class="rail-title">
      <span class="rail-name">Chemotion</span>
      <span class="rail-sub">Orchestrator</span>
    </div>
    <InstanceSwitcher {instances} {selectedInstance} onSelect={onSelectInstance} onNew={onNewInstance} />
  </div>
  <nav class="rail-nav" aria-label="Main">
    <!-- the pages of the selected instance, under its name -->
    <div class="rail-group" role="group" aria-labelledby="rail-instance">
      <span id="rail-instance" class="rail-group-title" class:instance-name={!!selectedInstance} title={selectedInstance ? "Currently selected instance" : undefined}
        >{selectedInstance || "No instance yet"}</span
      >
      <button
        class="rail-item"
        class:active={currentPage === 'instance'}
        aria-current={currentPage === 'instance' ? 'page' : undefined}
        on:click={() => navigateTo('instance')}>Instance</button
      >
      <button
        class="rail-item"
        class:active={currentPage === 'backups'}
        aria-current={currentPage === 'backups' ? 'page' : undefined}
        on:click={() => navigateTo('backups')}>Backups</button
      >
      <button
        class="rail-item"
        class:active={currentPage === 'services'}
        aria-current={currentPage === 'services' ? 'page' : undefined}
        on:click={() => navigateTo('services')}>Services</button
      >
      <button
        class="rail-item"
        class:active={currentPage === 'users'}
        aria-current={currentPage === 'users' ? 'page' : undefined}
        on:click={() => navigateTo('users')}>Users</button
      >
      <button
        class="rail-item"
        class:active={currentPage === 'logs'}
        aria-current={currentPage === 'logs' ? 'page' : undefined}
        on:click={() => navigateTo('logs')}>Logs</button
      >
      <button
        class="rail-item"
        class:active={currentPage === 'terminal'}
        aria-current={currentPage === 'terminal' ? 'page' : undefined}
        on:click={() => navigateTo('terminal')}>Consoles</button
      >
      <button
        class="rail-item"
        class:active={currentPage === 'help'}
        aria-current={currentPage === 'help' ? 'page' : undefined}
        on:click={() => navigateTo('help')}>Help</button
      >
    </div>
    <hr class="rail-divider" />
    <div class="rail-group">
      {#if showGettingStarted}
        <button
          class="rail-item"
          class:active={currentPage === 'start'}
          aria-current={currentPage === 'start' ? 'page' : undefined}
          on:click={() => navigateTo('start')}>Getting started</button
        >
      {/if}
      <button
        class="rail-item"
        class:active={currentPage === 'workspace'}
        aria-current={currentPage === 'workspace' ? 'page' : undefined}
        on:click={() => navigateTo('workspace')}>Workspace File Explorer</button
      >
      <button
        class="rail-item"
        class:active={currentPage === 'plugins'}
        aria-current={currentPage === 'plugins' ? 'page' : undefined}
        on:click={() => navigateTo('plugins')}>Plugins</button
      >
      <button
        class="rail-item"
        class:active={currentPage === 'airgap'}
        aria-current={currentPage === 'airgap' ? 'page' : undefined}
        on:click={() => navigateTo('airgap')}>Isolated Installations (Beta)</button
      >
      <button
        class="rail-item"
        class:active={currentPage === 'advanced'}
        aria-current={currentPage === 'advanced' ? 'page' : undefined}
        on:click={() => navigateTo('advanced')}>Advanced</button
      >
    </div>
  </nav>
  <RailTools settings={settingsState} />
  <div class="rail-foot">
    {#if !systemInfo}
      <div class="rail-diag" data-testid="host-info-state">
        {#if systemInfoError}
          <div class="rail-diag-row failed" role="alert">
            <span class="k">Host details could not be read.</span>
            <button class="btn btn-neutral btn-sm" on:click={fetchSystemInfo}>Try again</button>
          </div>
        {:else}
          <div class="rail-diag-row" role="status" aria-live="polite"><span class="k">Loading…</span></div>
        {/if}
      </div>
    {/if}
    {#if systemInfo}
      <div class="rail-diag">
        <div class="rail-diag-row">
          <span class="k">OS</span>
          <span class="v">{systemInfo.os} ({systemInfo.arch})</span>
        </div>
        <div class="rail-diag-row">
          <span class="k">CPU Cores</span>
          <span class="v">{systemInfo.cpuCores}</span>
        </div>
        <div class="rail-diag-row">
          <span class="k">Docker Version</span>
          <span class="v">{systemInfo.dockerVersion}</span>
        </div>
        {#if systemInfo.dockerMode}
          <div class="rail-diag-row">
            <span class="k">Docker Mode</span>
            <span class="v">{systemInfo.dockerMode}</span>
          </div>
        {/if}
        <div class="rail-diag-row">
          <span class="k">Memory</span>
          <span class="v">{systemInfo.memory?.free} / {systemInfo.memory?.total}</span>
        </div>
        <div class="rail-diag-row">
          <span class="k">Disk</span>
          <span class="v">{systemInfo.disk?.free} / {systemInfo.disk?.total}</span>
        </div>
      </div>
    {/if}
    {#if systemInfo}
      <span class="rail-meta">v{systemInfo.cliVersion}</span>
    {/if}
    <ChemOrcUpdate update={chemOrcUpdate} />
    <div class="rail-bottom-row">
      <div class="theme-seg" role="group" aria-label="Color theme">
        <button
          class:active={uiTheme === 'dark'}
          aria-label="dark"
          title="Dark theme"
          on:click={() => (uiTheme = 'dark')}
        >
          <svg viewBox="0 0 24 24" width="14" height="14" fill="currentColor" aria-hidden="true">
            <path d="M20.742 13.045a8.088 8.088 0 0 1-2.077.273c-4.508 0-8.16-3.653-8.16-8.16 0-1.312.311-2.552.865-3.652A9.936 9.936 0 0 0 8.167 2C3.256 2 0 6.03 0 11.833 0 17.635 4.365 22 10.167 22c4.203 0 7.469-2.24 8.947-5.564a8.06 8.06 0 0 1-2.372 3.354z"/>
          </svg>
        </button>
        <button
          class:active={uiTheme === 'light'}
          aria-label="light"
          title="Light theme"
          on:click={() => (uiTheme = 'light')}
        >
          <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true">
            <circle cx="12" cy="12" r="4"/>
            <path d="M12 2v2M12 20v2M4.93 4.93l1.41 1.41M17.66 17.66l1.41 1.41M2 12h2M20 12h2M4.93 19.07l1.41-1.41M17.66 6.34l1.41-1.41"/>
          </svg>
        </button>
      </div>
      <button
        class="rail-logout"
        aria-label="Log Out"
        title="Log Out"
        on:click={() => onLogout()}
      >
        <svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
          <path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4"/>
          <polyline points="16 17 21 12 16 7"/>
          <line x1="21" y1="12" x2="9" y2="12"/>
        </svg>
      </button>
    </div>
  </div>
</aside>
