<script>
  // Alerts about failed scheduled jobs (`system plugins alerts`): by e-mail,
  // through a webhook, or both.
  import { loading } from "../state/app-state.js";
  import DataState from "./DataState.svelte";
  import Lede from "./Lede.svelte";
  import PluginBadge from "./PluginBadge.svelte";

  let { alerts } = $props();

  // read when the card is shown, if nothing has asked for it yet
  $effect(() => {
    if (!alerts.status && !alerts.loading && !alerts.error) alerts.fetchStatus();
  });

  let chosen = $state("");
  const source = $derived(alerts.sources.some((s) => s.instance === chosen) ? chosen : alerts.sources[0]?.instance);

  const on = $derived(!!(alerts.status?.mail || alerts.status?.webhook));
  const submit = (action) => (event) => {
    event.preventDefault();
    if (!$loading) action();
  };
</script>

<section class="panel" style="padding: 20px;" aria-labelledby="alerts-title" data-testid="alerts-card">
  <div class="panel-header" style="margin-bottom: 16px; border-bottom: 1px solid var(--border-color, #2d3748); padding-bottom: 10px; display: flex; justify-content: space-between; align-items: center;">
    <h3 id="alerts-title" style="margin: 0; font-size: 18px; font-weight: 600;">Alerts <PluginBadge /></h3>
    {#if alerts.status}
      <span class="badge" style="font-size: 12px; padding: 4px 10px; border-radius: 12px; background-color: {on ? 'var(--color-success, #48bb78)' : 'var(--bg-tertiary, #4a5568)'}; color: white;">{on ? "On" : "Off"}</span>
    {/if}
  </div>
  <Lede
    short="A message when a scheduled job fails, such as a backup."
    full="A message when a scheduled job of chemOrc fails (a backup, its clean-up, the daily check), by e-mail, through a webhook, or both. A job that keeps failing is told about once a day, and when it works again that is told too. The message names the job, the instance, the time, the reason, and this computer and its folder. A computer that is off can't send one."
    label="Alerts"
    style="font-size: 14px; margin-top: 0; color: var(--text-muted, #a0aec0);"
  />

  {#if !alerts.status}
    <DataState loading={alerts.loading || !alerts.error} error={alerts.error} empty failedText="The alerts could not be read." onRetry={() => alerts.fetchStatus()} />
  {:else}
    {#if alerts.status.airgapped}
      <p style="font-size: 14px;" data-testid="alerts-airgapped">This installation is air-gapped: no alert is sent.</p>
    {/if}
    {#if alerts.status.problem}
      <div class="alert alert-warning" role="alert" style="font-size: 13px; margin-bottom: 12px;">{alerts.status.problem}</div>
    {/if}

    <form class="alerts-form" aria-label="Alerts by e-mail" onsubmit={submit(alerts.saveMail)}>
      <h4>By e-mail</h4>
      {#if alerts.sources.length}
        <div class="alerts-buttons" style="align-items: center;">
          {#if alerts.sources.length > 1}
            <select aria-label="ELN whose e-mail settings to use" style="width: auto;" value={source} onchange={(e) => (chosen = e.currentTarget.value)} disabled={$loading}>
              {#each alerts.sources as s (s.instance)}<option value={s.instance}>{s.instance}</option>{/each}
            </select>
          {/if}
          <button type="button" class="btn btn-neutral" disabled={$loading} onclick={() => alerts.fillFrom(source)}>Use the E-mail Settings of {source}</button>
        </div>
        <p>Fills in the mail server that ELN uses. Change what you like, then save.</p>
      {/if}
      <div class="form-row">
        <div class="form-group">
          <label for="alert-to">Send to (commas between several)</label>
          <input id="alert-to" type="text" autocomplete="off" placeholder="admin@example.org" bind:value={alerts.mail.to} disabled={$loading} required />
        </div>
        <div class="form-group">
          <label for="alert-from">Sender</label>
          <input id="alert-from" type="email" autocomplete="off" placeholder="chemorc@example.org" bind:value={alerts.mail.from} disabled={$loading} required />
        </div>
      </div>
      <div class="form-group">
        <label for="alert-host">Mail server</label>
        <input id="alert-host" type="text" autocomplete="off" placeholder="smtp.example.org" bind:value={alerts.mail.host} disabled={$loading} required />
      </div>
      <div class="form-row">
        <div class="form-group">
          <label for="alert-security">Encryption</label>
          <select id="alert-security" value={alerts.mail.security} onchange={(e) => alerts.setSecurity(e.currentTarget.value)} disabled={$loading}>
            <option value="starttls">STARTTLS</option>
            <option value="tls">TLS from the start</option>
            <option value="none">None (own network, no sign-in)</option>
          </select>
        </div>
        <div class="form-group">
          <label for="alert-port">Port</label>
          <input id="alert-port" type="number" min="1" max="65535" bind:value={alerts.mail.port} disabled={$loading} required />
        </div>
      </div>
      {#if alerts.mail.security !== "none"}
        <div class="form-row">
          <div class="form-group">
            <label for="alert-username">User name (empty: no sign-in)</label>
            <input id="alert-username" type="text" autocomplete="off" bind:value={alerts.mail.username} disabled={$loading} />
          </div>
          <div class="form-group">
            <label for="alert-password">Password</label>
            <input id="alert-password" type="password" autocomplete="new-password" placeholder={alerts.passwordOf ? `Leave empty to use the one of ${alerts.passwordOf}` : alerts.status.hasPassword ? "Stored; leave empty to keep it" : ""} bind:value={alerts.mail.password} disabled={$loading} />
          </div>
        </div>
      {/if}
      <div class="alerts-buttons">
        <button type="submit" class="btn btn-save" disabled={$loading}>Save E-mail Settings</button>
        {#if alerts.status.mail}
          <button type="button" class="btn btn-delete" disabled={$loading} onclick={() => alerts.remove("mail")}>Stop E-mail Alerts</button>
        {/if}
      </div>
    </form>

    <form class="alerts-form" aria-label="Alerts through a webhook" onsubmit={submit(alerts.saveWebhook)}>
      <h4>Through a webhook</h4>
      <p>
        For a chat (an incoming webhook of Slack, Mattermost or Rocket.Chat) or a program of your own.
        {#if alerts.status.webhook}Alerts go to <strong>{alerts.status.webhookHost || "an unknown address"}</strong>.{/if}
      </p>
      <div class="form-group">
        <label for="alert-webhook">{alerts.status.webhook ? "New address" : "Address"} (whoever knows it can post there: it is kept secret)</label>
        <input id="alert-webhook" type="password" autocomplete="off" placeholder="https://…" bind:value={alerts.webhookUrl} disabled={$loading} required />
      </div>
      <div class="alerts-buttons">
        <button type="submit" class="btn btn-save" disabled={$loading || !alerts.webhookUrl.trim()}>Save Webhook</button>
        {#if alerts.status.webhook}
          <button type="button" class="btn btn-delete" disabled={$loading} onclick={() => alerts.remove("webhook")}>Stop Webhook Alerts</button>
        {/if}
      </div>
    </form>

    {#if on}
      <div class="alerts-form">
        <button class="btn btn-neutral" disabled={$loading || alerts.status.airgapped} onclick={() => alerts.test()}>Send a Test Alert</button>
      </div>
    {/if}
  {/if}
</section>

<style>
  .alerts-form {
    display: flex;
    flex-direction: column;
    gap: 12px;
    margin-top: 12px;
    padding-top: 12px;
    border-top: 1px solid var(--border-color, #2d3748);
  }
  .alerts-form h4 {
    margin: 0;
    font-size: 16px;
    font-weight: 600;
  }
  .alerts-form p {
    margin: 0;
    font-size: 13px;
    color: var(--text-secondary, #a0aec0);
  }
  .alerts-buttons {
    display: flex;
    flex-wrap: wrap;
    gap: 12px;
  }
</style>
