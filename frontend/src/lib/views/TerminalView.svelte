<script>
  import TerminalConsole from "../components/TerminalConsole.svelte";
  import NoInstance from "../components/NoInstance.svelte";
  import { selectedInstance, selectedInstanceStatus, apiToken, loading, instances } from "../state/app-state.js";

  // Props. The buttons switch the console embedded below (bound back to
  // App, which starts with the shell).
  export let activeConsoleType = "shell";
  export let BACKEND_URL = "";
  // App keeps this view mounted while other pages are shown, so the consoles
  // keep running; visible is whether the Console page is the one shown.
  export let visible = true;
  // the empty state's "+ New Instance"
  export let onNewInstance = undefined;
  // logged out: every console is closed (its connection with it)
  export let loggedOut = false;

  // The consoles started so far, one per instance and type. A console starts
  // the first time it is shown and runs until it is exited (and replaced by
  // a fresh one), its instance stops, or chemOrc shuts down.
  let sessions = [];
  const keyOf = (instance, type) => `${instance}\n${type}`;
  $: if (loggedOut && sessions.length > 0) sessions = [];
  $: if (!loggedOut && visible && $selectedInstance && $instances.includes($selectedInstance) && $selectedInstanceStatus === "Up" &&
         !sessions.some((s) => s.key === keyOf($selectedInstance, activeConsoleType))) {
    sessions = [...sessions, { key: keyOf($selectedInstance, activeConsoleType), instance: $selectedInstance, type: activeConsoleType }];
  }
  // a removed instance takes its consoles with it
  $: if (sessions.some((s) => !$instances.includes(s.instance))) {
    sessions = sessions.filter((s) => $instances.includes(s.instance));
  }
  // a stopped instance takes its consoles with it; "Unknown" is only the
  // moment of a switch or refresh, when nothing is known yet
  $: if ($selectedInstance && $selectedInstanceStatus !== "Up" && $selectedInstanceStatus !== "Unknown" && sessions.some((s) => s.instance === $selectedInstance)) {
    sessions = sessions.filter((s) => s.instance !== $selectedInstance);
  }
</script>

{#if visible && !$selectedInstance}
  <div style="display: flex; flex-direction: column; gap: 24px;">
    <h2 style="margin: 0; font-size: 24px; font-weight: 600;">Consoles</h2>
    <NoInstance purpose="to open a console in it" {onNewInstance} />
  </div>
{/if}
<div class="terminal-tab-layout" style:display={visible && $selectedInstance ? "flex" : "none"} style="flex-direction: column; gap: 16px; flex: 1 1 0; min-height: 360px;">
  <!-- hidden, the page is only its running consoles -->
  {#if visible && $selectedInstance}
  <div style="display: flex; justify-content: space-between; align-items: center; gap: 12px; flex-wrap: wrap;">
    <h2 style="margin: 0; font-size: 24px; font-weight: 600;">Consoles of <span class="instance-name">{$selectedInstance}</span></h2>
    <div style="display: flex; gap: 8px;" role="group" aria-label="Console">
      <button
        class="btn btn-neutral"
        aria-pressed={activeConsoleType === "shell"}
        disabled={$loading || $selectedInstanceStatus !== "Up"}
        on:click={() => (activeConsoleType = "shell")}
      >
        Shell
      </button>
      <button
        class="btn btn-neutral"
        aria-pressed={activeConsoleType === "railsc"}
        disabled={$loading || $selectedInstanceStatus !== "Up"}
        on:click={() => (activeConsoleType = "railsc")}
      >
        Rails Console
      </button>
      <button
        class="btn btn-neutral"
        aria-pressed={activeConsoleType === "psql"}
        disabled={$loading || $selectedInstanceStatus !== "Up"}
        on:click={() => (activeConsoleType = "psql")}
      >
        PostgreSQL
      </button>
    </div>
  </div>

  {#if $selectedInstanceStatus !== "Up"}
    <div class="empty-state" style="flex-grow: 1;">
      <div class="alert alert-warning" style="max-width: 500px; margin: 0 auto; text-align: center;">
        <strong>Instance must be running:</strong> Interactive console requires instance <strong class="instance-name">{$selectedInstance}</strong> to be started.
      </div>
    </div>
  {/if}
  {/if}
  <div style:display={$selectedInstanceStatus === "Up" ? null : "none"} style="flex-grow: 1; background-color: #1a202c; border-radius: 6px; padding: 12px; overflow: hidden; position: relative; border: 1px solid var(--border-color, #2d3748);">
    {#each sessions as s (s.key)}
      <TerminalConsole
        selectedInstance={s.instance}
        activeConsoleType={s.type}
        apiToken={$apiToken}
        {BACKEND_URL}
        visible={visible && s.instance === $selectedInstance && s.type === activeConsoleType}
      />
    {/each}
  </div>
</div>
