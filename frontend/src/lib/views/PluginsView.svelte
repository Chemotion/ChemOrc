<script>
  // The Plugins page: the reverse proxy, the web tools and the air-gap
  // parcels (`system plugins proxy`, `dozzle`, `goaccess` and `glances`, `system maintain
  // parcel`).
  import { loading } from "../state/app-state.js";
  import OpenToolButton from "../components/OpenToolButton.svelte";
  import PluginBadge from "../components/PluginBadge.svelte";
  import ParcelPanel from "../components/ParcelPanel.svelte";
  import WebToolCard from "../components/WebToolCard.svelte";
  import DataState from "../components/DataState.svelte";
  import ProxyCertificate from "../components/ProxyCertificate.svelte";
  import ShibbolethGuide from "../components/ShibbolethGuide.svelte";
  import OidcGuide from "../components/OidcGuide.svelte";
  import ProxyOtherContainersModal from "../components/modals/ProxyOtherContainersModal.svelte";

  // certificateWarnings: [{message, expired}] of the proxy (system info)
  let { settings, tools, certificateWarnings = [] } = $props();
</script>

<div class="page-layout" style="display: flex; flex-direction: column; gap: 24px;">
  <h2 style="margin: 0; font-size: 24px; font-weight: 600;">Plugins</h2>

  <section class="panel" style="padding: 20px; display: flex; flex-direction: column; gap: 12px;" aria-labelledby="sign-in-title" data-testid="sign-in">
    <h3 id="sign-in-title" style="margin: 0; font-size: 18px; font-weight: 600;">Sign-in</h3>
    <p style="margin: 0; font-size: 14px; color: var(--text-secondary); max-width: 70ch;">
      Let users sign in to the ELN with an account elsewhere, such as your institution's login service. OpenID Connect works with any reverse proxy, or none; Shibboleth needs Apache.
    </p>
    <div style="display: flex; flex-wrap: wrap; gap: 10px;">
      <button type="button" class="btn btn-neutral" id="shibboleth-guide-open" aria-expanded={settings.shibbolethGuide.open} disabled={$loading} onclick={() => settings.shibbolethGuide.show()}>Set up Shibboleth sign-in</button>
      <button type="button" class="btn btn-neutral" id="oidc-guide-open" aria-expanded={settings.oidcGuide.open} disabled={$loading} onclick={() => settings.oidcGuide.show()}>Set up OpenID Connect sign-in</button>
    </div>
    {#if settings.shibbolethGuide.open}
      <ShibbolethGuide guide={settings.shibbolethGuide} {settings} onClose={() => settings.shibbolethGuide.hide()} />
    {/if}
    {#if settings.oidcGuide.open}
      <OidcGuide guide={settings.oidcGuide} onClose={() => settings.oidcGuide.hide()} />
    {/if}
  </section>

  <div style="display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 420px), 1fr)); gap: 24px; align-items: start;">
    <!-- Left Column: Nginx/Traefik Proxy Config -->
    <div class="panel" style="padding: 20px;">
      <div class="panel-header" style="margin-bottom: 16px; border-bottom: 1px solid var(--border-color, #2d3748); padding-bottom: 10px; display: flex; justify-content: space-between; align-items: center;">
        <h3 style="margin: 0; font-size: 18px; font-weight: 600;">Reverse Proxy Settings <PluginBadge /></h3>
        <span style="display: flex; align-items: center; gap: 10px;">
          {#if settings.traefikDashboardUrl}
            <OpenToolButton href={settings.traefikDashboardUrl} label="Open Traefik Dashboard" running={settings.proxyStatus === "Running"} reason="Traefik is not running. Start the proxy first." />
          {/if}
          <span class="badge" style="font-size: 12px; padding: 4px 10px; border-radius: 12px; background-color: {settings.proxyStatus === 'Running' ? 'var(--color-success, #48bb78)' : 'var(--color-danger, #e53e3e)'}; color: white;">
            {settings.proxyStatus === "Unknown" && settings.proxyLoading ? "Loading…" : settings.proxyStatus}
          </span>
        </span>
      </div>
      <DataState error={settings.proxyError} failedText="The status could not be read." onRetry={() => settings.fetchProxyStatus()} />
      {#each certificateWarnings as w (w.message)}
        <div class="alert {w.expired ? 'alert-danger' : 'alert-warning'}" role="alert" style="font-size: 13px; margin-bottom: 12px;">{w.message}</div>
      {/each}

      <div style="display: flex; flex-direction: column; gap: 16px;">
        <div class="form-group">
          <label for="proxy-type" style="font-size: 14px; font-weight: 600;">Proxy Type</label>
          <select
            id="proxy-type"
            bind:value={settings.proxyType}
            aria-describedby="proxy-type-help"
            style="width: 100%;"
            disabled={$loading || settings.proxyTypeChoices.length === 1}
          >
            {#if settings.proxyTypeChoices.includes("nginx")}<option value="nginx">Nginx</option>{/if}
            {#if settings.proxyTypeChoices.includes("traefik")}<option value="traefik">Traefik</option>{/if}
            {#if settings.proxyTypeChoices.includes("apache")}<option value="apache">Apache</option>{/if}
          </select>
          <p id="proxy-type-help" style="font-size: 12px; color: var(--text-secondary, #a0aec0); margin: 4px 0 0;">
            {#if settings.proxyTypeChoices.length === 1}
              To change to another type, remove the proxy first (Remove, below), then set up the new one.
            {:else}
              Choose Apache if you plan to use the Shibboleth sign-in.
            {/if}
          </p>
        </div>

        <div style="display: grid; grid-template-columns: 1fr 1fr; gap: 12px;">
          <div class="form-group">
            <label for="proxy-http" style="font-size: 14px;">HTTP Port</label>
            <input
              id="proxy-http"
              type="number"
              bind:value={settings.proxyHttpPort}
              style="width: 100%; padding: 8px; border-radius: 4px; background: var(--bg-tertiary, #2d3748); border: 1px solid var(--border-color, #4a5568); color: var(--text-color, #fff);"
              disabled={$loading}
            />
          </div>
          <div class="form-group">
            <label for="proxy-https" style="font-size: 14px;">HTTPS Port</label>
            <input
              id="proxy-https"
              type="number"
              bind:value={settings.proxyHttpsPort}
              style="width: 100%; padding: 8px; border-radius: 4px; background: var(--bg-tertiary, #2d3748); border: 1px solid var(--border-color, #4a5568); color: var(--text-color, #fff);"
              disabled={$loading}
            />
          </div>
        </div>

        {#if settings.proxyType === "traefik"}
          <div class="form-group">
            <label for="proxy-dashboard" style="font-size: 14px;">Traefik dashboard port (this machine only)</label>
            <input
              id="proxy-dashboard"
              type="number"
              bind:value={settings.proxyDashboardPort}
              placeholder={settings.proxyDashboardDefaultPort ? `default ${settings.proxyDashboardDefaultPort}` : ""}
              style="width: 100%; padding: 8px; border-radius: 4px; background: var(--bg-tertiary, #2d3748); border: 1px solid var(--border-color, #4a5568); color: var(--text-color, #fff);"
              disabled={$loading}
            />
          </div>
        {/if}

        <div class="form-group" style="border-top: 1px solid var(--border-color, #2d3748); padding-top: 12px;">
          <label for="proxy-ssl-type" style="font-size: 14px; font-weight: 600;">SSL Setup Mode</label>
          <select
            id="proxy-ssl-type"
            bind:value={settings.proxySSLType}
            style="width: 100%;"
            disabled={$loading}
          >
            <option value="none">None (HTTP only)</option>
            <option value="self-signed">Self-signed Certificate (Auto-generated)</option>
            {#if !settings.airgapped}
              <option value="letsencrypt">Let's Encrypt (renews automatically)</option>
            {/if}
            <option value="custom">User-provided Certificate (Custom)</option>
          </select>
        </div>

        {#if settings.proxySSLType === "custom"}
          <ProxyCertificate certificate={settings.proxyCertificate} help={settings.customCertificateHelp} disabled={$loading} />
        {/if}

        {#if settings.proxySSLType === "letsencrypt"}
          <div class="form-group" style="margin-top: 4px;">
            <p style="font-size: 13px; margin: 0 0 10px; color: var(--text-secondary, #a0aec0);">{settings.letsEncryptHostHelp}</p>
            <label for="proxy-ssl-email" style="font-size: 14px;">Email address for Let's Encrypt</label>
            <input
              id="proxy-ssl-email"
              type="email"
              bind:value={settings.proxySSLEmail}
              style="width: 100%; padding: 8px; border-radius: 4px; background: var(--bg-tertiary, #2d3748); border: 1px solid var(--border-color, #4a5568); color: var(--text-color, #fff);"
              disabled={$loading}
              required
              aria-describedby="proxy-ssl-email-help"
            />
            <p id="proxy-ssl-email-help" style="font-size: 13px; margin: 6px 0 0; color: var(--text-secondary, #a0aec0);">{settings.letsEncryptEmailHelp}</p>
          </div>
        {/if}

        <div style="display: flex; gap: 12px; margin-top: 12px;">
          <button
            class="btn btn-save"
            style="flex: 1;"
            disabled={$loading || (settings.proxySSLType === "custom" && settings.proxyCertificate.chosen && !settings.proxyCertificate.ready)}
            onclick={() => settings.saveProxyConfig()}
          >
            Save Configuration
          </button>
          {#if settings.proxyStatus === "Running"}
            <button
              class="btn btn-stop"
              style="flex: 1;"
              disabled={$loading}
              onclick={() => settings.stopProxy()}
            ><span class="btn-glyph" aria-hidden="true">■</span>Stop Proxy
            </button>
          {:else}
            <button
              class="btn btn-start"
              style="flex: 1;"
              disabled={$loading}
              onclick={() => settings.startProxy()}
            ><span class="btn-glyph" aria-hidden="true">▶</span>Start Proxy
            </button>
          {/if}
        </div>
        {#if settings.proxyConfigured}
          <button class="btn btn-delete" id="proxy-remove" style="align-self: flex-start;" disabled={$loading} onclick={() => settings.removeProxy()}>Remove Proxy</button>
        {/if}
        {#if settings.traefikShared}
          <section style="border-top: 1px solid var(--border-color, #2d3748); padding-top: 12px; display: flex; flex-direction: column; gap: 6px;" aria-labelledby="proxy-own-title" data-testid="proxy-own-containers">
            <h4 id="proxy-own-title" style="margin: 0; font-size: 14px; font-weight: 600;">Containers of your own</h4>
            <p style="font-size: 13px; margin: 0; color: var(--text-secondary, #a0aec0);">
              A container of your own is reached through this Traefik when it joins the network below and carries these labels:
            </p>
            <p style="font-size: 13px; margin: 0;">Network: <code>{settings.traefikShared.network}</code></p>
            <p style="font-size: 13px; margin: 0;">Label: <code>{settings.traefikShared.label}</code></p>
            <p style="font-size: 13px; margin: 0;"><code>traefik.enable=true</code></p>
            <p style="font-size: 13px; margin: 0;"><code>traefik.docker.network={settings.traefikShared.network}</code></p>
            {#if settings.traefikShared.otherContainers.length > 0}
              <p style="font-size: 13px; margin: 0;">Used now by: {settings.traefikShared.otherContainers.join(", ")}</p>
            {/if}
          </section>
        {/if}
        {#if settings.proxiedInstances.length > 0}
          <p style="font-size: 13px; margin: 0; color: var(--text-secondary, #a0aec0);">
            The public address (PUBLIC_URL) of {settings.proxiedInstances.join(", ")} now is the proxy's;
            restart the running ones to apply it.
          </p>
        {/if}
        {#if settings.restartInstances.length > 0 && settings.shibbolethGuide.restartWhy === "type" && !settings.proxyRemovedRestart}
          <div class="alert alert-warning" role="alert" style="font-size: 13px; margin: 0;">
            The proxy's type changed: {settings.restartInstances.join(", ")} answer(s) 404 until restarted.
            <button class="btn btn-apply" style="margin-top: 8px; display: block;" disabled={$loading} onclick={() => settings.restartRoutedInstances()}>
              Restart {settings.restartInstances.join(", ")}
            </button>
          </div>
        {/if}
        {#if settings.restartInstances.length > 0 && settings.proxyRemovedRestart}
          <div class="alert alert-warning" role="alert" style="font-size: 13px; margin: 0;">
            The proxy is gone: {settings.restartInstances.join(", ")} keep(s) the proxy's address until restarted.
            <button class="btn btn-apply" style="margin-top: 8px; display: block;" disabled={$loading} onclick={() => settings.restartRoutedInstances()}>
              Restart {settings.restartInstances.join(", ")}
            </button>
          </div>
        {/if}
        {#each settings.proxyWarnings as w (w)}
          <div class="alert alert-warning" role="alert" style="font-size: 13px; margin: 0;">{w}.</div>
        {/each}
      </div>
    </div>

    <!-- Right Column: the web tools -->
    <div style="display: flex; flex-direction: column; gap: 24px;">
      <WebToolCard tool={settings.dozzle} id="dozzle" heading="Dozzle Log Viewer" about="The live messages (logs) of every part of the ELN, and of chemOrc.">
        <label class="check">
          <input id="dozzle-scope" type="checkbox" bind:checked={settings.dozzle.settings.scopeChemOrc} disabled={$loading} />
          Scope only to chemOrc containers
        </label>
      </WebToolCard>

      <WebToolCard
        tool={settings.goaccess}
        id="goaccess"
        heading="Network Dashboard (GoAccess)"
        about="Who visits your instances, when, and which pages they open."
        note={settings.proxyStatus === "Not Configured" ? "There is no reverse proxy yet. You can set this up already: the visits appear once a proxy runs." : ""}
      >
        <label class="check">
          <input id="goaccess-anonymize" type="checkbox" bind:checked={settings.goaccess.settings.anonymize} disabled={$loading} />
          Leave out the last part of each visitor's address (IP)
        </label>
      </WebToolCard>

      <WebToolCard
        tool={settings.glances}
        id="glances"
        heading="System Dashboard (Glances)"
        about="How busy this machine is: processor, memory, disks, network, processes and containers. Everyone who can sign in here sees them."
        note={settings.glances.info.limited ? "With Docker Desktop, the figures are those of the virtual machine Docker runs in, without the network." : ""}
      />
    </div>
  </div>

  {#if tools}<ParcelPanel {tools} />{/if}
</div>

<ProxyOtherContainersModal pending={settings.otherContainersAsk} onConfirm={() => settings.confirmOtherContainers()} onCancel={() => settings.cancelOtherContainers()} />
