<script>
  // The guided Shibboleth setup: a checklist of steps for the Apache (which
  // one, then, depending on the choice, its proxy, your IdP, and the files
  // for an Apache of your institution) and three for each instance (register
  // it with the IdP, switch the sign-in on, try it). The steps are numbered
  // from the list, which is not always as long. The titles and texts of the
  // steps are the server's; the state is worked out from facts, so the list is
  // right after days of waiting for the IdP's people. See
  // shibboleth-guide.svelte.js.
  import DataState from "./DataState.svelte";
  import Lede from "./Lede.svelte";
  import FileField from "./FileField.svelte";
  import { STATE_SIGNS, STATE_WORDS, describeChange, isOwnApache, mailtoLink } from "../state/shibboleth-guide.svelte.js";

  // guide: the state of shibboleth-guide.svelte.js; settings: the proxy form's
  // state, for the instances the proxy's change leaves to restart
  let { guide, settings, onClose } = $props();

  const dateOnly = (time) => (time || "").slice(0, 10);

  const APACHES = [
    { value: "chemorc", title: "chemOrc's own Apache", text: "chemOrc does everything by itself." },
    { value: "own", title: "Your institution's Apache, without Shibboleth", text: "chemOrc makes the files for it." },
    { value: "own-shibboleth", title: "Your institution's Apache, with Shibboleth already", text: "Its Shibboleth is yours; chemOrc only checks it." }
  ];

  // the proxy form is on the same page: close the guide and go to it, with
  // Apache chosen
  function toProxyForm() {
    // a Traefik proxy is not turned into an Apache: leave the choice as it is
    if (!guide.proxy.type || guide.proxy.type === "nginx" || guide.proxy.type === "apache") settings.proxyType = "apache";
    onClose();
    queueMicrotask(() => document.getElementById("proxy-type")?.focus());
  }

  let heading = $state();
  $effect(() => {
    heading?.focus();
  });

  function stepOpen(event, scope, key) {
    const now = event.currentTarget.open;
    if (now !== guide.isOpen(scope, scope === "setup" ? guide.guide.steps : guide.guide.instances.find((i) => i.name === scope)?.steps, key)) guide.setOpen(scope, key, now);
  }
</script>

{#snippet stepCard(number, step, scope, steps, body, subject)}
  <details class="step" open={guide.isOpen(scope, steps, step.key)} ontoggle={(e) => stepOpen(e, scope, step.key)}>
    <summary>
      <span class="number" aria-hidden="true">{number}</span>
      <span class="step-title"><span class="visually-hidden">Step {number}: </span>{step.title}</span>
      <span class="state state-{step.state}"><span aria-hidden="true">{STATE_SIGNS[step.state]}</span> {STATE_WORDS[step.state]}</span>
    </summary>
    <div class="step-body">
      <p class="step-text">{step.text}</p>
      {@render body(subject)}
    </div>
  </details>
{/snippet}

{#snippet problem(text)}
  {#if text}<div class="alert alert-danger" role="alert">{text}</div>{/if}
{/snippet}

{#snippet apacheStep(step)}
  <fieldset class="choice stack" aria-describedby="apache-help">
    <legend>Which Apache do the browsers reach?</legend>
    {#each APACHES as a (a.value)}
      <label class="check">
        <input type="radio" name="apache" value={a.value} checked={guide.apache === a.value} onchange={() => guide.chooseApache(a.value)} />
        <span><strong>{a.title}</strong><br /><span class="hint">{a.text}</span></span>
      </label>
    {/each}
  </fieldset>
  <span id="apache-help" class="visually-hidden">Only Apache can do Shibboleth.</span>
  {#if isOwnApache(guide.apache)}
    <label class="check">
      <input id="apache-elsewhere" type="checkbox" checked={guide.elsewhere} onchange={(e) => guide.setElsewhere(e.currentTarget.checked)} aria-describedby={guide.elsewhere ? "apache-elsewhere-warning" : undefined} />
      It runs on another machine, or in a container
    </label>
    {#if guide.elsewhere}
      <div id="apache-elsewhere-warning" class="alert alert-warning" role="alert">Only that Apache may reach the port of the ELN. Limit it in your firewall: whoever else reaches the port can sign in as any user.</div>
    {/if}
  {/if}
  <div class="actions">
    <button type="button" class="btn btn-apply" disabled={guide.busy !== "" || (step.state === "done" && !guide.apacheChanged)} onclick={() => guide.useApache()}>{guide.busy === "apache" ? "Working…" : "Use this Apache"}</button>
  </div>
  {@render problem(guide.apacheProblem)}
  {#if guide.restartWhy === "port" && settings.restartInstances.length > 0}
    {@render restartNotice()}
  {/if}
{/snippet}

{#snippet installStep(step)}
  {@const own = guide.guide.own}
  {#if own.commands.length > 0 || own.files.length > 0}
    <p class="step-text">chemOrc changes nothing in your Apache. Put the files in place with these commands.</p>
    {#if own.commands.length > 0}
      {@const redHat = guide.family.startsWith("Red Hat")}
      {@const commands = own.commands.find((c) => c.for === guide.family) ?? own.commands[0]}
      <fieldset class="choice">
        <legend>Your distribution</legend>
        {#each own.commands as c (c.for)}
          <label class="check"><input type="radio" name="family" value={c.for} checked={guide.family === c.for} onchange={() => (guide.family = c.for)} />{c.for}</label>
        {/each}
      </fieldset>
      <div class="code-block">
        <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
        <pre tabindex="0" aria-label="The commands"><code>{commands.lines}</code></pre>
        <button type="button" class="btn btn-sm btn-neutral" aria-label="Copy the commands" onclick={() => guide.copy(commands.lines, "the commands")}>Copy</button>
      </div>
      {#each own.hosts as h (h.host)}
        {@const include = redHat ? h.include.replace("/etc/apache2/chemorc", "/etc/httpd/chemorc") : h.include}
        <div class="host">
          <strong>{h.host}</strong>
          <div class="copy-row">
            <code>{include}</code>
            <button type="button" class="btn btn-sm btn-neutral" aria-label={"Copy the include line of " + h.host} onclick={() => guide.copy(include, "the include line")}>Copy</button>
          </div>
          {#if redHat}<p class="hint">For Red Hat the include folder is /etc/httpd/chemorc, not /etc/apache2/chemorc.</p>{/if}
          <p class="hint">Put it into the HTTPS virtual host, after its &lt;Location "/"&gt;.</p>
          <details class="advanced">
            <summary>A whole virtual host, for an Apache without one</summary>
            <div class="code-block">
              <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
              <pre tabindex="0" aria-label={"The virtual host of " + h.host}><code>{h.example}</code></pre>
              <button type="button" class="btn btn-sm btn-neutral" aria-label={"Copy the virtual host of " + h.host} onclick={() => guide.copy(h.example, "the virtual host")}>Copy</button>
            </div>
          </details>
        </div>
      {/each}
    {/if}
    {#if own.files.length > 0}
      <p class="step-text">The files are in <code>{own.folder}</code>.</p>
      {#each own.files as f (f.name)}
        <details class="advanced">
          <summary>{f.name}</summary>
          <div class="code-block">
            <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
            <pre tabindex="0" aria-label={"Text of " + f.name}><code>{f.text}</code></pre>
          </div>
          <div class="actions">
            <button type="button" class="btn btn-sm btn-neutral" aria-label={"Copy " + f.name} onclick={() => guide.copy(f.text, f.name)}>Copy</button>
            <button type="button" class="btn btn-sm btn-neutral" aria-label={"Download " + f.name} onclick={() => guide.download(f.name, f.text)}>Download</button>
          </div>
        </details>
      {/each}
    {/if}
  {/if}
  <div class="actions">
    <button type="button" class="btn btn-neutral" disabled={guide.loading} onclick={() => guide.refresh()}>Check again</button>
  </div>
{/snippet}

{#snippet offButton()}
  <div class="actions">
    <button type="button" class="btn btn-sm btn-neutral" disabled={guide.busy !== ""} onclick={() => guide.takeOff()}>{guide.busy === "off" ? "Working…" : "Take Shibboleth off"}</button>
  </div>
  {@render problem(guide.offProblem)}
{/snippet}

{#snippet proxyStep(step)}
  {@const g = guide.guide}
  <div class="actions">
    {#if step.state !== "done"}
      {#if g.configured && guide.proxy.status !== "Running" && step.state === "todo"}
        <button type="button" class="btn btn-start" disabled={guide.busy === "proxy"} onclick={() => guide.startProxy()}><span class="btn-glyph" aria-hidden="true">▶</span>Start the proxy</button>
      {/if}
      {#if !guide.proxy.airgapped}
        <button type="button" class="btn btn-neutral" onclick={toProxyForm}>Open the proxy form</button>
      {/if}
    {/if}
  </div>
  {@render problem(guide.problem)}
{/snippet}

{#snippet idpStep(step)}
  {@const g = guide.guide}
  {#if step.state === "done" && !guide.idpChanging}
    <dl class="values">
      <dt>Your IdP</dt>
      <dd>{g.idpEntityId}</dd>
      {#if g.idpMetadata}
        <dt>Its metadata</dt>
        <dd>{g.idpMetadata}</dd>
      {/if}
      {#if g.contact}
        <dt>Contact on the error pages</dt>
        <dd>{g.contact}</dd>
      {/if}
    </dl>
    <div class="actions"><button type="button" class="btn btn-neutral" onclick={() => guide.changeIdp()}>Change the IdP</button></div>
    {@render offButton()}
    {#if guide.restartWhy === "type" && settings.restartInstances.length > 0}
      {@render restartNotice()}
    {/if}
  {:else if !(guide.ownsProxy() && guide.proxy.airgapped)}
    <fieldset class="choice">
      <legend>Where is the metadata?</legend>
      <label class="check"><input type="radio" name="idp-mode" value="address" checked={guide.idpMode === "address"} onchange={() => (guide.idpMode = "address")} />An address (https)</label>
      <label class="check"><input type="radio" name="idp-mode" value="file" checked={guide.idpMode === "file"} onchange={() => (guide.idpMode = "file")} />A file</label>
    </fieldset>
    {#if guide.idpMode === "address"}
      <div class="form-group">
        <label for="idp-source">Address of the metadata</label>
        <input id="idp-source" type="text" value={guide.idpSource} oninput={(e) => (guide.idpSource = e.currentTarget.value)} placeholder="https://idp.example.org/metadata" />
      </div>
    {:else}
      <div class="form-group">
        <label for="idp-file">File with the metadata</label>
        <FileField id="idp-file" accept=".xml,text/xml,application/xml" chosen={guide.idpFile.name} onfiles={(files) => guide.chooseIdpFile(files[0])} />
      </div>
    {/if}
    <div class="actions">
      <button
        type="button"
        class="btn btn-neutral"
        disabled={guide.busy !== "" || (guide.idpMode === "address" ? !guide.idpSource.trim() : !guide.idpFile.content)}
        onclick={() => guide.checkIdp()}
      >{guide.busy === "idp-check" ? "Checking…" : "Check"}</button>
    </div>
    {@render problem(guide.idpProblem)}
    {#if guide.idpReport}
      {@const r = guide.idpReport}
      <div class="report" aria-label="What the metadata says">
        <strong>This is what the metadata says</strong>
        <dl class="values">
          <dt>Name</dt>
          <dd>{r.name || "none given"}</dd>
          <dt>Entity ID</dt>
          <dd>{r.entityId}</dd>
          <dt>Sign-in address</dt>
          <dd>{r.signInAddresses.join(", ")}</dd>
          {#each r.certificates as c, i (i)}
            <dt>Certificate</dt>
            <dd>{c.name}, valid until {dateOnly(c.until)} ({c.daysLeft} days)</dd>
          {/each}
        </dl>
        {#each r.warnings as w (w)}
          <div class="alert alert-warning" role="alert">{w}</div>
        {/each}
      </div>
      <div class="form-group">
        <label for="idp-contact">Contact address on the error pages</label>
        <input id="idp-contact" type="email" bind:value={guide.idpContact} placeholder="eln-support@example.org" aria-describedby="idp-contact-help" />
        <span id="idp-contact-help" class="hint">{g.contactHelp}</span>
      </div>
      {#if guide.ownsProxy() && g.keyBitsAllowed?.length}
        <div class="form-group">
          <label for="idp-key-bits">Size of the key of the service provider (RSA bits)</label>
          <select id="idp-key-bits" value={guide.idpKeyBits} onchange={(e) => (guide.idpKeyBits = e.currentTarget.value)} aria-describedby="idp-key-bits-help">
            {#each g.keyBitsAllowed as bits (bits)}
              <option value={bits}>{bits}</option>
            {/each}
          </select>
          <span id="idp-key-bits-help" class="hint">Applies to a new key only; an existing key is kept.</span>
        </div>
      {/if}
      {#if guide.ownsProxy()}
        <p class="hint">
          Using this IdP builds a new image of the proxy. This takes some minutes, and the proxy restarts.
          {#if guide.changesToApache()}The proxy is {guide.proxy.type} now: it becomes an Apache, because only Apache can do Shibboleth.
          {:else if guide.proxy.type && guide.proxy.type !== "apache"}The proxy is {guide.proxy.type} now, and only Apache can do Shibboleth. A {guide.proxy.type} proxy does not become an Apache: remove the proxy first (Plugins → Reverse Proxy Settings → Remove), then set it up as an Apache.{/if}
        </p>
      {:else}
        <p class="hint">This makes the files for your Apache. You put them in place in the next step.</p>
      {/if}
      <div class="actions">
        <button type="button" class="btn btn-apply" disabled={guide.busy !== ""} onclick={() => guide.useIdp()}>{guide.busy === "idp" ? "Working…" : "Use this IdP"}</button>
        {#if guide.idpChanging}
          <button type="button" class="btn btn-neutral" disabled={guide.busy !== ""} onclick={() => guide.cancelChangeIdp()}>Cancel</button>
        {/if}
      </div>
    {:else if guide.idpChanging}
      <div class="actions"><button type="button" class="btn btn-neutral" onclick={() => guide.cancelChangeIdp()}>Cancel</button></div>
    {/if}
  {/if}
{/snippet}

{#snippet restartNotice()}
  <div class="alert alert-warning" role="alert">
    {#if guide.restartWhy === "port"}
      {#each settings.restartInstances as name (name)}<span class="reason">The port of {name} opens differently after a restart.</span>{/each}
    {:else}
      The proxy can't reach {settings.restartInstances.join(", ")} until restarted.
    {/if}
    <button type="button" class="btn btn-apply restart-button" onclick={() => settings.restartRoutedInstances()}>Restart {settings.restartInstances.join(", ")}</button>
  </div>
{/snippet}

{#snippet copyRow(label, value, what)}
  <dt>{label}</dt>
  <dd class="copy-row">
    <code>{value}</code>
    <button type="button" class="btn btn-sm btn-neutral" aria-label={"Copy " + what} onclick={() => guide.copy(value, what)}>Copy</button>
  </dd>
{/snippet}

{#snippet registerStep(inst)}
  {@const mine = guide.instance(inst.name)}
  {@const reg = inst.registration}
  {#if guide.guide.configured && !inst.entityId}
    <p class="step-text">Shown once your Apache answers.</p>
  {:else if guide.guide.configured && (guide.guide.idpEntityId || guide.guide.apache === "own-shibboleth")}
    <dl class="values">
      {@render copyRow("Entity ID", inst.entityId, "the entity ID")}
      {@render copyRow("ACS address", inst.answersTo, "the ACS address")}
      {@render copyRow("Metadata address", inst.metadataUrl, "the metadata address")}
    </dl>
    <div class="actions">
      <a class="btn btn-neutral" href={guide.metadataHref(inst.name)} download>Download the metadata file</a>
    </div>
    <div class="mail">
      <strong>The e-mail for the people who run the IdP</strong>
      <p class="hint">Subject: {inst.mailSubject}</p>
      <label class="visually-hidden" for={"mail-" + inst.name}>Text of the e-mail</label>
      <textarea id={"mail-" + inst.name} class="mail-text" readonly rows="14" value={inst.mailBody}></textarea>
      <div class="actions">
        <button type="button" class="btn btn-neutral" onclick={() => guide.copy(inst.mailBody, "the e-mail text")}>Copy text</button>
        <a class="btn btn-neutral" href={mailtoLink(inst.mailSubject, inst.mailBody)}>Open in e-mail program</a>
      </div>
      <p class="hint">Attach the metadata file to it. The e-mail program can't attach it for you.</p>
    </div>
    <div class="actions">
      {#if !reg}
        <button type="button" class="btn btn-save" disabled={mine.busy !== ""} onclick={() => guide.markSent(inst.name)}>I have sent it</button>
      {/if}
      {#if !reg || reg.state === "sent"}
        <button type="button" class="btn btn-save" disabled={mine.busy !== ""} onclick={() => guide.markConfirmed(inst.name)}>They confirmed it</button>
      {/if}
      {#if reg}
        <button type="button" class="btn btn-neutral" disabled={mine.busy !== ""} onclick={() => guide.startOver(inst.name)}>Start over</button>
      {/if}
    </div>
    <details class="advanced">
      <summary>Advanced</summary>
      <div class="form-group">
        <label for={"app-id-" + inst.name}>applicationId</label>
        <input id={"app-id-" + inst.name} type="text" value={mine.appId} oninput={(e) => guide.setAppId(inst.name, e.currentTarget.value)} aria-describedby={"app-id-help-" + inst.name} />
        <span id={"app-id-help-" + inst.name} class="hint">
          This is only a name inside the proxy. It is not the one the IdP knows. Change it only when it has to match an existing set-up.
        </span>
      </div>
      <div class="actions">
        <button type="button" class="btn btn-save" disabled={mine.busy !== "" || !mine.appId.trim() || mine.appId.trim() === inst.appId} onclick={() => guide.saveAppId(inst.name)}>Save the applicationId</button>
      </div>
    </details>
  {/if}
  {@render problem(mine.problem)}
{/snippet}

{#snippet signInStep(inst)}
  {@const mine = guide.instance(inst.name)}
  {@const draft = mine.draft}
  {#if draft}
    {@const changes = describeChange(inst.signIn, draft)}
    <div class="form-group">
      <label class="check">
        <input type="checkbox" checked={draft.enable} onchange={(e) => guide.editSignIn(inst.name, "enable", e.currentTarget.checked)} />
        Show a Shibboleth button on the start page
      </label>
    </div>
    <div class="form-group">
      <label for={"label-" + inst.name}>Name on the button</label>
      <input id={"label-" + inst.name} type="text" value={draft.label} oninput={(e) => guide.editSignIn(inst.name, "label", e.currentTarget.value)} />
      <span class="login-preview" aria-label="The button will look like this">Login with {draft.label || "…"}</span>
    </div>
    <details class="advanced">
      <summary>Advanced: which attributes the ELN uses</summary>
      {#each [["uid", "ID of the user"], ["email", "E-mail address"], ["first_name", "First name"], ["last_name", "Last name"]] as [key, text] (key)}
        <div class="form-group">
          <label for={`attr-${key}-${inst.name}`}>{text}</label>
          {#if guide.guide.apache === "own-shibboleth"}
            <input id={`attr-${key}-${inst.name}`} type="text" value={draft[key]} oninput={(e) => guide.editSignIn(inst.name, key, e.currentTarget.value)} />
          {:else}
            <select id={`attr-${key}-${inst.name}`} value={draft[key]} onchange={(e) => guide.editSignIn(inst.name, key, e.currentTarget.value)}>
              {#each guide.guide.attributes as attribute (attribute)}
                <option value={attribute}>{attribute}</option>
              {/each}
            </select>
          {/if}
        </div>
      {/each}
    </details>
    {#if inst.otherSignIns.length > 0}
      <p class="hint">Other sign-in services, {inst.otherSignIns.join(", ")}, stay as they are.</p>
    {/if}
    {#if !inst.signInRead}
      <p class="hint">The sign-in of {inst.name} could not be read, so these are only the defaults. Turn the instance on, or wait until it answers, and check again.</p>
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
      <button type="button" class="btn btn-save" disabled={!inst.signInRead || mine.busy !== "" || changes.length === 0} onclick={() => guide.saveSignIn(inst.name)}>{mine.busy === "sign-in" ? "Saving…" : "Save"}</button>
      {#if changes.length > 0}
        <button type="button" class="btn btn-neutral" disabled={mine.busy !== ""} onclick={() => guide.resetSignIn(inst.name)}>Undo my changes</button>
      {/if}
      {#if inst.steps.find((s) => s.key === "sign-in")?.state === "waiting"}
        <button type="button" class="btn btn-apply" disabled={mine.busy !== ""} onclick={() => guide.restart(inst.name)}>Restart {inst.name}</button>
      {/if}
    </div>
  {/if}
  {@render problem(mine.problem)}
{/snippet}

{#snippet testStep(inst)}
  {@const mine = guide.instance(inst.name)}
  <div class="actions">
    <button type="button" class="btn btn-start" disabled={mine.busy !== ""} onclick={() => guide.runChecks(inst.name)}>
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
    <li>Choose the Shibboleth button and sign in with an account that already exists in the ELN.</li>
    <li>Sign out, and sign in again as somebody who has no account in the ELN. The ELN shows its registration page, filled in.</li>
  </ol>
  <p class="accounts">
    <strong>{inst.accounts}</strong>
    {inst.accounts === 1 ? "account has" : "accounts have"} signed in with Shibboleth so far.
  </p>
  {@render problem(mine.problem)}
{/snippet}

<section class="guide panel" aria-labelledby="shibboleth-guide-title">
  <div class="guide-head">
    <h5 id="shibboleth-guide-title" tabindex="-1" bind:this={heading}>Set up Shibboleth sign-in</h5>
    <button type="button" class="btn btn-neutral" onclick={() => onClose()}>Close</button>
  </div>
  <Lede
    short="Let users sign in with their institution's account. The list shows where you are."
    full="With Shibboleth your users sign in to the ELN with their account at your institution. The people who run your institution's sign-in service (the IdP) have to register each instance, and that can take days. This list shows where you are. You can close it and come back at any time."
    label="Shibboleth sign-in"
    style="margin: 0; color: var(--text-secondary); font-size: 14px; max-width: 70ch;"
  />
  <p class="live" role="status" aria-live="polite">{guide.announcement}</p>

  <DataState
    loading={guide.loading}
    error={guide.loadError}
    empty={!guide.guide}
    failedText="The list could not be read."
    onRetry={() => guide.refresh()}
  >
    {#if guide.guide}
      {@const g = guide.guide}
      <h6 class="group">The Apache</h6>
      {#each guide.stillOn as name (name)}
        <div class="alert alert-warning" role="alert">The ELN of {name} still shows the button, which leads nowhere now. Switch it off in its step.</div>
      {/each}
      <div class="steps">
        {#each g.steps as step, i (step.key)}
          {@render stepCard(i + 1, step, "setup", g.steps, step.key === "apache" ? apacheStep : step.key === "proxy" ? proxyStep : step.key === "install" ? installStep : idpStep, step)}
        {/each}
      </div>
      {#each g.instances as inst (inst.name)}
        <h6 class="group">Instance <span class="instance-name">{inst.name}</span> <span class="address">{inst.address}</span></h6>
        <div class="steps">
          {#each inst.steps as step, i (step.key)}
            {@render stepCard(g.steps.length + i + 1, step, inst.name, inst.steps, step.key === "register" ? registerStep : step.key === "sign-in" ? signInStep : testStep, inst)}
          {/each}
        </div>
      {:else}
        <p class="hint">No instance has a public address yet. Give one a public address, such as https://eln.example.org, in its settings.</p>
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
  .choice { border: 0; padding: 0; margin: 0; display: flex; gap: 18px; flex-wrap: wrap; }
  .choice.stack { flex-direction: column; gap: 10px; }
  .code-block { display: flex; flex-direction: column; gap: 6px; align-items: flex-start; }
  .code-block pre { margin: 0; align-self: stretch; overflow-x: auto; padding: 10px; border: 1px solid var(--border-color); border-radius: var(--radius-sm); background-color: var(--bg-secondary); font-family: var(--font-mono); font-size: 12px; }
  .host { display: flex; flex-direction: column; gap: 6px; }
  .reason { display: block; }
  .choice legend { font-size: 13px; color: var(--text-muted); padding: 0; margin-bottom: 6px; }
  .report { border: 1px solid var(--border-color); border-radius: var(--radius-sm); padding: 12px; display: flex; flex-direction: column; gap: 10px; font-size: 13px; }
  .mail { display: flex; flex-direction: column; gap: 8px; }
  .mail-text { font-family: var(--font-mono); font-size: 12px; resize: vertical; }
  .advanced { border-top: 1px solid var(--border-color); padding-top: 10px; display: flex; flex-direction: column; gap: 10px; }
  .advanced > summary { font-size: 13px; color: var(--text-secondary); }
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
  .restart-button { margin-top: 8px; display: block; }
  .visually-hidden { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
</style>
