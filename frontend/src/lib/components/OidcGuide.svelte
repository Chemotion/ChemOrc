<script>
  // The guided OpenID Connect sign-in: four steps for each instance (an https
  // address, register the ELN with the provider, switch the sign-in on in the
  // ELN, try it). The titles and texts of the steps are the server's; the
  // state is worked out from facts, so the list is right after days of
  // waiting for the provider's people. See oidc-guide.svelte.js.
  import CopyRow from "./CopyRow.svelte";
  import SignInChecks from "./SignInChecks.svelte";
  import SignInGuide from "./SignInGuide.svelte";
  import SignInStep from "./SignInStep.svelte";
  import { mailtoLink } from "../state/sign-in-guide.svelte.js";
  import { canSave, describeChange } from "../state/oidc-guide.svelte.js";

  // guide: the state of oidc-guide.svelte.js
  let { guide, onClose } = $props();
</script>

{#snippet problem(text)}
  {#if text}<div class="alert alert-danger" role="alert">{text}</div>{/if}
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
    <CopyRow label="Redirect URI" value={inst.redirectUri} what="the redirect URI" copy={guide.copy} />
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
    <SignInChecks checks={mine.checks} />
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

<SignInGuide
  {guide}
  {onClose}
  id="oidc-guide-title"
  title="Set up OpenID Connect sign-in"
  about={{
    short: "Let users sign in with an account elsewhere. The list shows where you are.",
    full: "With OpenID Connect your users sign in to the ELN with an account at another service, such as your institution's login service. The people who run that service (the provider) have to register the ELN first, and that can take days. This list shows where you are. You can close it and come back at any time.",
    label: "OpenID Connect sign-in"
  }}
  data-testid="oidc-guide"
>
  {#each guide.guide.instances as inst (inst.name)}
    <h6 class="group">Instance <span class="instance-name">{inst.name}</span> <span class="address">{inst.address}</span></h6>
    <div class="steps">
      {#each inst.steps as step, i (step.key)}
        <SignInStep {guide} number={i + 1} {step} scope={inst.name} steps={inst.steps}>
          {#if step.key === "address"}
            {@render addressStep(inst)}
          {:else if step.key === "register"}
            {@render registerStep(inst)}
          {:else if step.key === "sign-in"}
            {@render signInStep(inst)}
          {:else}
            {@render testStep(inst)}
          {/if}
        </SignInStep>
      {/each}
    </div>
  {:else}
    <p class="hint">There is no instance yet.</p>
  {/each}
</SignInGuide>
