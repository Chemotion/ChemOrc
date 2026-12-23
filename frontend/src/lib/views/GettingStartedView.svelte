<script>
  // The "Getting started" page, shown while there is no instance, and while
  // the onboarding that makes one goes on. The first step is the first
  // instance (the New Instance dialog opens): its images are downloaded in the
  // background from then on. Next come the onboarding's optional steps
  // (GET /api/system/onboarding), each with what it is, what it costs and how
  // to undo it; a plugin answered "yes" is set up in the background, after the
  // instance. The last part follows the instance's setup and the plugins'
  // until the instance runs. The reverse proxy is set up with the Plugins
  // page's own form (onSetUpProxy opens it with the type chosen).
  import { loading } from "../state/app-state.js";
  import OpenToolButton from "../components/OpenToolButton.svelte";
  import PluginBadge from "../components/PluginBadge.svelte";
  import DataState from "../components/DataState.svelte";
  import InstanceSetupNotice from "../components/InstanceSetupNotice.svelte";

  // settings: the plugins' states (a step named after a web tool opens it).
  // instanceName: the instance made here, "" before; setup: its setup
  // (instance-setup.svelte.js); onFinish leaves the page for the instance.
  let { onboarding, settings, instanceName = "", setup = null, onNewInstance, onSetUpProxy, onRecoverSite, onFinish = () => {} } = $props();

  const stateLabels = { done: "Done", skipped: "Skipped", unavailable: "Not available here" };

  let data = $derived(onboarding.onboarding);
  let steps = $derived(data ? data.steps : []);
  let answered = $derived(steps.filter((s) => s.state === "done" || s.state === "skipped").length);

  const jobBusy = (name) => ["waiting", "downloading"].includes(onboarding.toolJobs[name]?.state);
  const jobTitle = (name) => steps.find((s) => s.name === name)?.title.split(":")[0] || name;
  // the plugins' jobs that are not over, or failed, with what each is doing
  let jobs = $derived(Object.entries(onboarding.toolJobs).map(([name, job]) => ({ name, title: jobTitle(name), ...job })));
  const jobWords = {
    waiting: "waits until the instance is set up",
    downloading: "is being downloaded and started"
  };

  // what is agreed to in the telemetry step; nothing unless it is ticked
  let shareReport = $state(false);
  let email = $state("");
</script>

<section class="start" data-testid="getting-started" aria-labelledby="start-title">
  <header class="start-head">
    <h2 id="start-title" class="start-title">Getting started</h2>
    <p class="start-intro">{data?.welcome}</p>
    {#if instanceName}<span class="start-progress" data-testid="onboarding-progress">{answered} of {steps.length} answered</span>{/if}
  </header>

  <section class="first-instance" class:made={!!instanceName} data-testid="onboarding-step-instance" data-state={instanceName ? "done" : "pending"} aria-labelledby="first-instance-title">
    <div>
      <h3 id="first-instance-title" class="first-title"><span class="step-number" aria-hidden="true">1</span> {instanceName ? `Your first instance, ${instanceName}` : "Create your first instance"}</h3>
      {#if instanceName}
        <p class="step-text">✓ It is created. Its images are downloaded in the background while you answer the questions below.</p>
      {:else}
        <p class="step-text">{data?.firstInstance} Its images are downloaded in the background while you answer a few optional questions about plugins and sharing.</p>
      {/if}
    </div>
    {#if !instanceName}
      <button class="btn btn-start first-button" disabled={$loading} onclick={() => onNewInstance()}>Create your first instance</button>
    {/if}
  </section>

  <DataState
    loading={onboarding.reading}
    error={onboarding.readError}
    empty={!data}
    emptyText="The steps have not been read."
    failedText="The steps could not be loaded."
    onRetry={() => onboarding.fetchOnboarding()}
  />
  <ol class="start-steps" start="2">
    {#each instanceName ? steps : [] as step, i (step.name)}
      <li class="start-step" class:plugin={step.plugin} class:quiet={step.state !== "pending"} data-testid="onboarding-step-{step.name}" data-state={step.state}>
        <div class="step-head">
          <span class="step-name">
            <span class="step-number" aria-hidden="true">{i + 2}</span>
            <h3 class="step-title">{step.title}</h3>
          </span>
          {#if step.plugin}<PluginBadge />{/if}
          {#if step.state !== "pending"}
            <span class="step-state">{step.state === "done" ? "✓ " : ""}{stateLabels[step.state] || step.state}</span>
          {/if}
        </div>

        {#if step.state === "skipped"}
          <p class="step-text">Still possible any time: {step.place}.</p>
        {:else if step.state === "done"}
          <p class="step-text">{step.undoDashboard}</p>
        {:else}
          <p class="step-text">{step.text}</p>
          <p class="step-text"><strong>What it costs:</strong> {step.cost}</p>
          <p class="step-text">{step.undoDashboard}</p>
        {/if}

        {#if step.state === "unavailable"}
          <p class="step-text step-reason">{step.reason}</p>
        {:else if jobBusy(step.name)}
          <p class="step-busy" role="status" aria-live="polite" data-testid="onboarding-job-{step.name}">
            <span class="spinner" aria-hidden="true"></span>
            {onboarding.toolJobs[step.name].state === "waiting" ? "It starts when the instance is set up." : "Downloading and starting it…"}
          </p>
        {:else if step.state === "pending"}
          {#if onboarding.toolJobs[step.name]?.state === "failed"}
            <p class="step-text step-reason" role="alert" data-testid="onboarding-job-{step.name}">That did not work: {onboarding.toolJobs[step.name].error}</p>
          {/if}
          {#if onboarding.busyStep === step.name}
            <p class="step-busy" role="status" aria-live="polite">
              <span class="spinner" aria-hidden="true"></span>
              {step.plugin ? "Loading… (the first time, it is downloaded)" : "Loading…"}
            </p>
          {:else if step.name === "proxy"}
            <ul class="proxy-choices">
              {#each step.choices || [] as choice (choice.value)}
                <li>
                  <button class="btn btn-start" disabled={$loading} onclick={() => onSetUpProxy(choice.value)}>Set up {choice.label}</button>
                  <span class="choice-text">{choice.text}</span>
                </li>
              {/each}
            </ul>
            <p class="step-text">This opens its settings on the Plugins page. Save them there, then come back here.</p>
            <div class="step-actions">
              <button class="btn btn-neutral" disabled={$loading} onclick={() => onboarding.skipStep(step.name)}>Later</button>
            </div>
          {:else if step.sharing}
            <form
              class="sharing"
              onsubmit={(e) => {
                e.preventDefault();
                onboarding.share(shareReport, email);
              }}
            >
              {#if step.sharing.telemetryOn}
                <p class="step-text">✓ The monthly report is on.</p>
              {:else}
                <label class="check top">
                  <input type="checkbox" bind:checked={shareReport} disabled={$loading} />
                  <span><strong>Send the monthly report.</strong> {step.sharing.telemetry}</span>
                </label>
              {/if}
              {#if step.sharing.registered}
                <p class="step-text">✓ An address is registered for the mailing list.</p>
              {:else}
                <div>
                  <label for="start-email"><strong>E-mail address for the mailing list</strong> (leave empty for none)</label>
                  <p class="step-text">{step.sharing.mailingList}</p>
                  <input id="start-email" type="email" autocomplete="email" placeholder="you@example.org" bind:value={email} disabled={$loading} />
                </div>
              {/if}
              <a href={step.sharing.privacyUrl} target="_blank" rel="noopener noreferrer">Privacy notice</a>
              <div class="step-actions">
                <button type="submit" class="btn btn-start" disabled={$loading || (!shareReport && !email.trim())}>Agree and send</button>
                <button type="button" class="btn btn-neutral" disabled={$loading} onclick={() => onboarding.skipStep(step.name)}>No, thank you</button>
              </div>
            </form>
          {:else}
            <div class="step-actions">
              <button class="btn btn-start" disabled={$loading} onclick={() => onboarding.doStep(step.name, { background: step.plugin })}>{onboarding.toolJobs[step.name]?.state === "failed" ? "Try again" : step.action}</button>
              <button class="btn btn-neutral" disabled={$loading} onclick={() => onboarding.skipStep(step.name)}>Skip</button>
            </div>
          {/if}
        {:else if step.state === "done" && settings?.[step.name]?.url}
          {@const tool = settings[step.name]}
          <div class="step-actions">
            <OpenToolButton href={tool.url} label="Open {tool.title}" running={tool.running} reason="{tool.title} is not running. Start it on the Plugins page." />
          </div>
        {/if}
      </li>
    {/each}
  </ol>

  {#if instanceName}
    <section class="first-instance finish" data-testid="onboarding-finish" aria-labelledby="finish-title">
      <div>
        <h3 id="finish-title" class="first-title">{setup && (setup.active || setup.state === "failed") ? "Setting up your instance" : "Your instance is ready"}</h3>
        {#if setup && (setup.active || setup.state === "failed")}
          <InstanceSetupNotice {setup} />
        {:else}
          <p class="step-text" data-testid="finish-done">{instanceName} {setup && setup.start === false ? "is set up and stays off until you turn it on." : "is set up and running."}</p>
        {/if}
        {#each jobs as job (job.name)}
          <p class="step-text" data-testid="finish-job-{job.name}">
            {job.title}:
            {job.state === "failed" ? `did not work (${job.error}); try again in its step above.` : jobWords[job.state] || ""}
          </p>
        {/each}
      </div>
      <button class="btn btn-start first-button" disabled={$loading} onclick={() => onFinish()}>Open the instance</button>
    </section>
  {/if}

  {#if onRecoverSite && !instanceName}
    <section class="first-instance" data-testid="recover-site-start" aria-labelledby="recover-title">
      <div>
        <h3 id="recover-title" class="first-title">Moving from another machine, or recovering?</h3>
        <p class="step-text">Rebuild your instances from backups: all of them in one go, each under its own name and address.</p>
      </div>
      <button class="btn btn-start first-button" disabled={$loading} onclick={() => onRecoverSite()}>Recover Instances</button>
    </section>
  {/if}
</section>

<style>
  .start {
    display: flex;
    flex-direction: column;
    gap: 18px;
    font-family: var(--font-body);
  }
  .start-head {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .start-title {
    margin: 0;
    font: 600 24px var(--font-body);
    color: var(--dc-ink);
  }
  .start-intro {
    margin: 0;
    max-width: 760px;
    font: 400 14px/1.5 var(--font-body);
    color: var(--dc-ink);
  }
  .start-progress,
  .step-state {
    font: 400 12px var(--font-body);
    color: var(--dc-ink2);
  }
  .start-steps {
    margin: 0;
    padding: 0;
    list-style: none;
    display: flex;
    flex-direction: column;
    gap: 12px;
  }
  .start-step {
    display: flex;
    flex-direction: column;
    gap: 8px;
    padding: 16px 18px;
    background: var(--dc-panel);
    border: 1px solid var(--dc-line);
    border-radius: 10px;
  }
  .start-step.plugin {
    border-left: 4px solid var(--dc-accent);
  }
  .step-head {
    display: flex;
    flex-wrap: wrap;
    gap: 6px 10px;
    align-items: center;
  }
  .step-state {
    margin-left: auto;
  }
  .step-name {
    display: flex;
    gap: 10px;
    align-items: center;
  }
  .step-number {
    flex: none;
    width: 22px;
    height: 22px;
    border: 1px solid var(--dc-line);
    border-radius: 50%;
    font: 600 12px/20px var(--font-body);
    text-align: center;
    color: var(--dc-ink2);
  }
  .step-title {
    margin: 0;
    font: 600 15px var(--font-body);
    color: var(--dc-ink);
  }
  .step-text {
    margin: 0;
    max-width: 760px;
    font: 400 13px/1.5 var(--font-body);
    color: var(--dc-ink2);
  }
  .step-reason {
    color: var(--dc-ink);
  }
  .quiet .step-title {
    color: var(--dc-ink2);
  }
  .step-actions {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
  }
  .proxy-choices {
    margin: 0;
    padding: 0;
    list-style: none;
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .proxy-choices li {
    display: flex;
    flex-wrap: wrap;
    gap: 6px 10px;
    align-items: center;
  }
  .choice-text {
    flex: 1 1 260px;
    font: 400 13px var(--font-body);
    color: var(--dc-ink2);
  }
  .sharing {
    display: flex;
    flex-direction: column;
    gap: 12px;
    max-width: 760px;
    font: 400 13px/1.5 var(--font-body);
    color: var(--dc-ink);
  }
  .sharing input[type="email"] {
    margin-top: 6px;
    width: min(100%, 360px);
    padding: 8px;
    border: 1px solid var(--dc-line);
    border-radius: 4px;
    background: transparent;
    color: var(--dc-ink);
    font: 400 13px var(--font-body);
  }
  .step-busy {
    margin: 0;
    display: flex;
    gap: 8px;
    align-items: center;
    font: 400 13px var(--font-body);
    color: var(--dc-ink);
  }
  .spinner {
    width: 12px;
    height: 12px;
    border: 2px solid var(--dc-line);
    border-top-color: var(--dc-ink);
    border-radius: 50%;
    animation: spin 0.8s linear infinite;
  }
  @keyframes spin {
    to {
      transform: rotate(360deg);
    }
  }
  .first-instance {
    display: flex;
    flex-wrap: wrap;
    justify-content: space-between;
    align-items: center;
    gap: 14px 24px;
    padding: 22px;
    background: var(--dc-panel);
    border: 2px solid var(--dc-accent);
    border-radius: 10px;
  }
  .first-instance.made {
    border-width: 1px;
    border-color: var(--dc-line);
  }
  .first-title {
    display: flex;
    gap: 10px;
    align-items: center;
    margin: 0 0 4px;
    font: 600 18px var(--font-body);
    color: var(--dc-ink);
  }
  .first-button {
    padding: 12px 24px;
    font-size: 16px;
  }
</style>
