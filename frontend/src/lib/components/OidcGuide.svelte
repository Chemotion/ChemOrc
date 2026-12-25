<script>
  // The guided OpenID Connect sign-in: four steps for each instance (an https
  // address, register the ELN with the provider, switch the sign-in on in the
  // ELN, try it). The titles and texts of the steps are the server's; the
  // state is worked out from facts, so the list is right after days of
  // waiting for the provider's people. See oidc-guide.svelte.js.
  import DataState from "./DataState.svelte";
  import Lede from "./Lede.svelte";
  import { STATE_SIGNS, STATE_WORDS, mailtoLink } from "../state/shibboleth-guide.svelte.js";
  import { canSave, describeChange } from "../state/oidc-guide.svelte.js";

  // guide: the state of oidc-guide.svelte.js
  let { guide, onClose } = $props();

  let heading = $state();
  $effect(() => {
    heading?.focus();
  });

  function stepOpen(event, inst, key) {
    const now = event.currentTarget.open;
    if (now !== guide.isOpen(inst.name, inst.steps, key)) guide.setOpen(inst.name, key, now);
  }
</script>

{#snippet problem(text)}
  {#if text}<div class="alert alert-danger" role="alert">{text}</div>{/if}
{/snippet}

{#snippet copyRow(label, value, what)}
  <dt>{label}</dt>
  <dd class="copy-row">
    <code>{value}</code>
    <button type="button" class="btn btn-sm btn-neutral" aria-label={"Copy " + what} onclick={() => guide.copy(value, what)}>Copy</button>
  </dd>
{/snippet}

{#snippet addressStep(inst)}
  <p class="hint">
    The provider sends the user's browser back to the ELN, so the address has to be https. Only <code>localhost</code> may use http, for trying things out. Change the address in the
    instance's settings; it works with any reverse proxy.
  </p>
{/snippet}

{#snippet registerStep(inst)}
  {@const mine = guide.instance(inst.name)}
  <dl class="values">
    {@render copyRow("Redirect URI", inst.redirectUri, "the redirect URI")}
    <dt>Scopes</dt>
    <dd><code>{guide.guide.scopes}</code></dd>
    <dt>Client type</dt>
    <dd>confidential: a client ID and a client secret</dd>
  </dl>
  <div class="mail">
    <strong>The message for the people who run the provider</strong>
    <p class="hint">Subject: {inst.mailSubject}</p>
    <label class="visually-hidden" for={"mail-" + inst.name}>Text of the message</label>
    <textarea id={"mail-" + inst.name} class="mail-text" readonly rows="12" value={inst.mailBody}></textarea>
    <div class="actions">
      <button type="button" class="btn btn-neutral" onclick={() => guide.copy(inst.mailBody, "the message")}>Copy text</button>
      <a class="btn btn-neutral" href={mailtoLink(inst.mailSubject, inst.mailBody)}>Open in e-mail program</a>
    </div>
  </div>
  {@render problem(mine.problem)}
{/snippet}

{#snippet signInStep(inst)}
  {@const mine = guide.instance(inst.name)}
  {@const draft = mine.draft}
  {#if draft}
    {@const changes = describeChange(inst.signIn, draft, inst.redirectUri)}
    <div class="form-group">
      <label for={"issuer-" + inst.name}>Issuer</label>
      <input id={"issuer-" + inst.name} type="text" value={draft.issuer} oninput={(e) => guide.edit(inst.name, "issuer", e.currentTarget.value)} placeholder="https://login.example.org/realms/main" aria-describedby={"issuer-help-" + inst.name} />
      <span id={"issuer-help-" + inst.name} class="hint">The https address the provider gives as its issuer.</span>
    </div>
    <div class="form-group">
      <label for={"client-id-" + inst.name}>Client ID</label>
      <input id={"client-id-" + inst.name} type="text" value={draft.clientId} oninput={(e) => guide.edit(inst.name, "clientId", e.currentTarget.value)} autocomplete="off" />
    </div>
    <div class="form-group">
      <label for={"secret-" + inst.name}>Client secret</label>
      <input
        id={"secret-" + inst.name}
        data-testid="oidc-secret"
        type="password"
        value={draft.secret}
        oninput={(e) => guide.edit(inst.name, "secret", e.currentTarget.value)}
        autocomplete="off"
        aria-describedby={"secret-help-" + inst.name}
      />
      <span id={"secret-help-" + inst.name} class="hint">
        {inst.signIn.hasSecret ? "A secret is stored; leave empty to keep it." : "The provider gives it when the ELN is registered. It is never shown again."}
      </span>
    </div>
    <div class="form-group">
      <label for={"label-" + inst.name}>Name on the button</label>
      <input id={"label-" + inst.name} type="text" value={draft.label} oninput={(e) => guide.edit(inst.name, "label", e.currentTarget.value)} />
      <span class="login-preview" aria-label="The button will look like this">Login with {draft.label || "…"}</span>
    </div>
    {#if inst.otherSignIns.length > 0}
      <p class="hint">Other sign-in services, {inst.otherSignIns.join(", ")}, stay as they are.</p>
    {/if}
    {#if !inst.up}
      <p class="hint">The instance is off. Turn it on to change its sign-in.</p>
    {/if}
    <div class="change" role="status">
      {#if changes.length === 0}
        <strong>Nothing to change.</strong>
      {:else}
        <strong>Saving will change</strong>
        <ul>
          {#each changes as change (change)}<li>{change}</li>{/each}
        </ul>
        <p class="hint">The ELN reads its sign-in only when it starts. After saving you are asked whether to restart {inst.name}.</p>
      {/if}
    </div>
    <div class="actions">
      <button type="button" class="btn btn-save" disabled={!inst.up || mine.busy !== "" || changes.length === 0 || !canSave(inst.signIn, draft)} onclick={() => guide.save(inst.name)}>{mine.busy === "sign-in" ? "Saving…" : "Save"}</button>
      {#if changes.length > 0}
        <button type="button" class="btn btn-neutral" disabled={mine.busy !== ""} onclick={() => guide.reset(inst.name)}>Undo my changes</button>
      {/if}
      {#if inst.steps.find((s) => s.key === "sign-in")?.state === "waiting"}
        <button type="button" class="btn btn-apply" disabled={mine.busy !== ""} onclick={() => guide.restart(inst.name)}>Restart {inst.name}</button>
      {/if}
      {#if inst.signIn.enable && inst.up}
        <button type="button" class="btn btn-apply" disabled={mine.busy !== ""} onclick={() => guide.disable(inst.name)}>Switch the sign-in off</button>
      {/if}
    </div>
  {/if}
  {@render problem(mine.problem)}
{/snippet}

{#snippet testStep(inst)}
  {@const mine = guide.instance(inst.name)}
  <div class="actions">
    <button type="button" class="btn btn-start" disabled={!inst.up || mine.busy !== ""} onclick={() => guide.runChecks(inst.name)}>
      <span class="btn-glyph" aria-hidden="true">▶</span>{mine.busy === "check" ? "Checking…" : "Run the checks"}
    </button>
  </div>
  {#if mine.checks}
    <ul class="checks" aria-label="Results of the checks">
      {#each mine.checks as check (check.title)}
        <li>
          <span class="state {check.ok ? 'state-done' : 'state-problem'}"><span aria-hidden="true">{check.ok ? "✓" : "!"}</span> {check.ok ? "OK" : "Failed"}</span>
          <strong>{check.title}</strong>
          <span class="check-text">{check.text}</span>
        </li>
      {/each}
    </ul>
  {/if}
  <p class="hint">The checks can't sign in for you. Do this yourself:</p>
  <ol class="manual">
    <li>Open a private (incognito) window of your browser and go to {inst.address}.</li>
    <li>Choose the OpenID Connect button and sign in with an account at the provider.</li>
    <li>Somebody whose e-mail address has an account in the ELN is signed in to it. Somebody new gets the ELN's sign-up form.</li>
  </ol>
  <p class="accounts">
    <strong>{inst.accounts}</strong>
    {inst.accounts === 1 ? "account has" : "accounts have"} signed in with OpenID Connect so far.
  </p>
  {@render problem(mine.problem)}
{/snippet}

<section class="guide panel" aria-labelledby="oidc-guide-title" data-testid="oidc-guide">
  <div class="guide-head">
    <h5 id="oidc-guide-title" tabindex="-1" bind:this={heading}>Set up OpenID Connect sign-in</h5>
    <button type="button" class="btn btn-neutral" onclick={() => onClose()}>Close</button>
  </div>
  <Lede
    short="Let users sign in with an account elsewhere. The list shows where you are."
    full="With OpenID Connect your users sign in to the ELN with an account at another service, such as your institution's login service. The people who run that service (the provider) have to register the ELN first, and that can take days. This list shows where you are. You can close it and come back at any time."
    label="OpenID Connect sign-in"
    style="margin: 0; color: var(--text-secondary); font-size: 14px; max-width: 70ch;"
  />
  <p class="live" role="status" aria-live="polite">{guide.announcement}</p>

  <DataState loading={guide.loading} error={guide.loadError} empty={!guide.guide} failedText="The list could not be read." onRetry={() => guide.refresh()}>
    {#if guide.guide}
      {#each guide.guide.instances as inst (inst.name)}
        <h6 class="group">Instance <span class="instance-name">{inst.name}</span> <span class="address">{inst.address}</span></h6>
        <div class="steps">
          {#each inst.steps as step, i (step.key)}
            <details class="step" open={guide.isOpen(inst.name, inst.steps, step.key)} ontoggle={(e) => stepOpen(e, inst, step.key)}>
              <summary>
                <span class="number" aria-hidden="true">{i + 1}</span>
                <span class="step-title"><span class="visually-hidden">Step {i + 1}: </span>{step.title}</span>
                <span class="state state-{step.state}"><span aria-hidden="true">{STATE_SIGNS[step.state]}</span> {STATE_WORDS[step.state]}</span>
              </summary>
              <div class="step-body">
                <p class="step-text">{step.text}</p>
                {#if step.key === "address"}
                  {@render addressStep(inst)}
                {:else if step.key === "register"}
                  {@render registerStep(inst)}
                {:else if step.key === "sign-in"}
                  {@render signInStep(inst)}
                {:else}
                  {@render testStep(inst)}
                {/if}
              </div>
            </details>
          {/each}
        </div>
      {:else}
        <p class="hint">There is no instance yet.</p>
      {/each}
    {/if}
  </DataState>
</section>

<style>
  .guide { padding: 20px; display: flex; flex-direction: column; gap: 12px; }
  .guide-head { display: flex; justify-content: space-between; align-items: center; gap: 12px; }
  .guide-head h5 { margin: 0; font-size: 20px; font-weight: 600; }
  .intro { margin: 0; color: var(--text-secondary); font-size: 14px; max-width: 70ch; }
  .live { margin: 0; min-height: 1.4em; font-size: 13px; color: var(--text-secondary); }
  .group { margin: 12px 0 0; font-size: 15px; font-weight: 600; }
  .address { font-weight: 400; color: var(--text-muted); font-size: 13px; }
  .steps { display: flex; flex-direction: column; gap: 8px; }
  .step { border: 1px solid var(--border-color); border-radius: var(--radius-md); background-color: var(--bg-primary); }
  .step > summary { display: flex; align-items: center; gap: 10px; padding: 12px 14px; }
  .step > summary::before { flex: none; margin-bottom: 0; }
  .number {
    flex: none;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 24px;
    height: 24px;
    border-radius: 50%;
    border: 1px solid var(--border-color);
    font-size: 13px;
    font-weight: 600;
  }
  .step-title { flex: 1; font-weight: 600; font-size: 14px; }
  .state {
    flex: none;
    display: inline-flex;
    align-items: center;
    gap: 6px;
    padding: 2px 10px;
    border-radius: 20px;
    border: 1px solid var(--border-color);
    font-size: 12px;
    font-weight: 600;
  }
  .state-done { color: var(--color-success); border-color: var(--color-success); }
  .state-problem { color: var(--color-danger); border-color: var(--color-danger); }
  .state-waiting { color: var(--color-warning); border-color: var(--color-warning); }
  .state-todo { color: var(--text-secondary); }
  .step-body { padding: 0 14px 14px 48px; display: flex; flex-direction: column; gap: 12px; }
  @media (max-width: 600px) {
    .step-body { padding-left: 14px; }
  }
  .step-text { margin: 0; font-size: 14px; max-width: 70ch; }
  .hint { margin: 0; font-size: 12px; color: var(--text-secondary); max-width: 70ch; }
  .actions { display: flex; flex-wrap: wrap; gap: 10px; align-items: center; }
  .actions:empty { display: none; }
  .values { display: grid; grid-template-columns: max-content 1fr; gap: 6px 14px; margin: 0; font-size: 13px; align-items: center; }
  .values dt { color: var(--text-secondary); }
  .values dd { margin: 0; overflow-wrap: anywhere; }
  .copy-row { display: flex; gap: 10px; align-items: center; flex-wrap: wrap; }
  .copy-row code { font-family: var(--font-mono); font-size: 12px; overflow-wrap: anywhere; }
  .mail { display: flex; flex-direction: column; gap: 8px; }
  .mail-text { font-family: var(--font-mono); font-size: 12px; resize: vertical; }
  .login-preview {
    align-self: flex-start;
    padding: 6px 14px;
    border: 1px solid var(--border-color);
    border-radius: var(--radius-sm);
    background-color: var(--bg-secondary);
    font-size: 13px;
  }
  .change { border-left: 3px solid var(--color-primary); padding: 4px 12px; font-size: 13px; }
  .change ul { margin: 6px 0; padding-left: 18px; }
  .checks { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 8px; }
  .checks li { display: flex; flex-wrap: wrap; gap: 4px 10px; align-items: baseline; font-size: 13px; }
  .check-text { flex-basis: 100%; color: var(--text-secondary); }
  .manual { margin: 0; padding-left: 20px; font-size: 13px; display: flex; flex-direction: column; gap: 4px; }
  .accounts { margin: 0; font-size: 13px; }
  .visually-hidden { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
</style>
