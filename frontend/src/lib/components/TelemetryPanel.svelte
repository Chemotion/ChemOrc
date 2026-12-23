<script>
  // Telemetry (`system telemetry`): the monthly report, off unless the user
  // agrees, and the optional mailing-list registration.
  import { loading } from "../state/app-state.js";
  import DataState from "./DataState.svelte";
  import Lede from "./Lede.svelte";
  import TelemetryReportTable from "./TelemetryReportTable.svelte";

  let { settings } = $props();

  // read when the card is shown, if nothing has asked for it yet
  $effect(() => {
    if (settings.ready !== false && !settings.telemetryLoaded && !settings.loadingTelemetry && !settings.telemetryError) settings.fetchTelemetry();
  });
</script>

<!-- Telemetry: the monthly report, off unless the user agrees -->
<div class="panel" style="padding: 20px;" data-testid="telemetry-card">
  <div class="panel-header" style="margin-bottom: 16px; border-bottom: 1px solid var(--border-color, #2d3748); padding-bottom: 10px; display: flex; justify-content: space-between; align-items: center;">
    <h3 style="margin: 0; font-size: 18px; font-weight: 600;">Telemetry</h3>
    {#if settings.telemetry}
      <span class="badge" style="font-size: 12px; padding: 4px 10px; border-radius: 12px; background-color: {settings.telemetry.enabled ? 'var(--color-success, #48bb78)' : 'var(--bg-tertiary, #4a5568)'}; color: white;">
        {settings.telemetry.enabled ? "On" : "Off"}
      </span>
    {/if}
  </div>

  <Lede short="Off unless you agree: a monthly report of counts, versions and addresses, no names or e-mail addresses." full="With your consent, chemOrc reports once a month how many instances it manages, their ELN versions, each instance's address and, for each running instance, how many users it has and how many were active in the last six months. No instance names, computer names, user names or e-mail addresses are sent." label="What is reported" style="font-size: 14px; margin-top: 0; color: var(--text-muted, #a0aec0);" />
  {#if settings.telemetryPrivacyUrl}
    <p style="font-size: 13px; margin-top: 0;"><a href={settings.telemetryPrivacyUrl} target="_blank" rel="noreferrer">Privacy notice</a></p>
  {/if}

  {#if !settings.telemetryLoaded}
    <DataState
      loading={settings.loadingTelemetry || !settings.telemetryError}
      error={settings.telemetryError}
      empty
      failedText="The telemetry state could not be loaded."
      onRetry={() => settings.fetchTelemetry()}
    />
  {/if}

  {#if settings.telemetry}
    {#if settings.telemetry.airgapped}
      <p style="font-size: 14px;" data-testid="telemetry-airgapped">This installation is air-gapped: telemetry is never sent.</p>
    {:else if !settings.telemetry.endpointSet}
      <p style="font-size: 14px;" data-testid="telemetry-no-endpoint">This build has no telemetry address: nothing is sent.</p>
    {:else if settings.telemetry.receiverSilent}
      <p style="font-size: 14px;" data-testid="telemetry-receiver-silent">The telemetry receiver does not answer yet: reports wait until it does.</p>
    {/if}
    {#if settings.telemetry.enabled}
      <p style="font-size: 14px; margin: 4px 0;">
        Last report: {settings.telemetry.lastSent || "none yet"}
        {#if settings.telemetry.failures > 0}
          <span data-testid="telemetry-failures"> · {settings.telemetry.failures} failed in a row</span>
        {/if}
      </p>
    {/if}
    {#if settings.telemetry.testInstall}
      <p data-testid="telemetry-test-install" style="font-size: 12px; margin: 4px 0; color: var(--text-muted, #a0aec0);">Test installation: reports are marked so the receiver keeps them out of its statistics.</p>
    {/if}
    {#if settings.telemetry.installId}
      <p style="font-size: 12px; margin: 4px 0; color: var(--text-muted, #a0aec0);">Install id: <code>{settings.telemetry.installId}</code></p>
    {/if}
    {#if settings.telemetry.keyAlg}
      <p data-testid="telemetry-key-alg" style="font-size: 12px; margin: 4px 0; color: var(--text-muted, #a0aec0);">
        Signature: <code>{settings.telemetry.keyAlg}</code>
      </p>
    {/if}
  {/if}

  {#if settings.telemetryPreview}
    <details style="margin: 12px 0;">
      <summary style="cursor: pointer; font-size: 14px; font-weight: 600;">What would be sent now</summary>
      {#if settings.telemetryPreview.example}
        <p style="font-size: 12px; color: var(--text-muted, #a0aec0);">Telemetry is not enabled yet: the install id and key are an example, made now.</p>
      {/if}
      <TelemetryReportTable body={settings.telemetryPreview.body} />
      {#if settings.telemetryPreview.note}
        <p data-testid="telemetry-preview-note" style="font-size: 12px;">{settings.telemetryPreview.note}</p>
      {/if}
    </details>
  {/if}

  <div style="display: flex; gap: 12px; margin-top: 12px;">
    {#if settings.telemetry && settings.telemetry.enabled}
      <button class="btn btn-apply" style="flex: 1;" disabled={$loading} onclick={() => settings.disableTelemetry()}>
        Disable telemetry
      </button>
    {:else}
      <button
        class="btn btn-apply"
        style="flex: 1;"
        disabled={$loading || (settings.telemetry && settings.telemetry.airgapped)}
        onclick={() => settings.enableTelemetry()}
      >
        Enable telemetry
      </button>
    {/if}
    <button class="btn btn-neutral" disabled={settings.loadingTelemetry || $loading} onclick={() => settings.fetchTelemetry()}>
      Refresh preview
    </button>
  </div>

  {#if settings.registerAvailable}
    <!-- The mailing list: the address alone is sent, not linked to telemetry -->
    <form
      data-testid="register-form"
      style="margin-top: 16px; padding-top: 12px; border-top: 1px solid var(--border-color, #2d3748);"
      onsubmit={(e) => {
        e.preventDefault();
        settings.registerForMailingList();
      }}
    >
      <label for="register-email" style="font-size: 14px; font-weight: 600;">Chemotion ELN mailing list</label>
      <p style="font-size: 12px; margin: 4px 0 8px; color: var(--text-muted, #a0aec0);">
        Optional. Only the address is sent, not linked to this installation or to telemetry. It is added to the list and not stored anywhere else; unsubscribe through the list itself.
      </p>
      <div style="display: flex; gap: 12px;">
        <input
          id="register-email"
          type="email"
          autocomplete="email"
          placeholder="you@example.org"
          bind:value={settings.registerEmail}
          style="flex: 1; padding: 8px; border-radius: 4px; background: var(--bg-tertiary, #2d3748); border: 1px solid var(--border-color, #4a5568); color: var(--text-color, #fff);"
          disabled={$loading}
        />
        <button type="submit" class="btn btn-save" disabled={$loading || !settings.registerEmail.trim()}>Register</button>
      </div>
    </form>
  {/if}
</div>
