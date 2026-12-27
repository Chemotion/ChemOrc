<script>
  import { untrack } from "svelte";
  import TerminalConsole from "../components/TerminalConsole.svelte";
  import NoInstance from "../components/NoInstance.svelte";
  import { selectedInstance, selectedInstanceStatus, apiToken, loading, instances } from "../state/app-state.js";

  let {
    // The buttons switch the console embedded below (bound back to App, which
    // starts with the shell).
    activeConsoleType = $bindable("shell"),
    BACKEND_URL = "",
    // App keeps this view mounted while other pages are shown, so the consoles
    // keep running; visible is whether the Consoles page is the one shown.
    visible = true,
    // the empty state's "+ New Instance"
    onNewInstance = undefined,
    // logged out: every console is closed (its connection with it)
    loggedOut = false
  } = $props();

  // The consoles started so far, one per instance and type. A console starts
  // the first time it is shown and runs until it is exited (and replaced by
  // a fresh one), its instance stops, or chemOrc shuts down.
  let sessions = $state.raw([]);
  const keyOf = (instance, type) => `${instance}\n${type}`;
  // Before the DOM update, so that a console that goes is gone before its
  // properties change. The list itself is not a dependency.
  $effect.pre(() => {
    const instance = $selectedInstance;
    const status = $selectedInstanceStatus;
    const known = $instances;
    const type = activeConsoleType;
    const out = loggedOut;
    const shown = visible;
    untrack(() => {
      let next = sessions;
      if (out && next.length > 0) next = [];
      if (!out && shown && instance && known.includes(instance) && status === "Up" && !next.some((s) => s.key === keyOf(instance, type))) {
        next = [...next, { key: keyOf(instance, type), instance, type }];
      }
      // a removed instance takes its consoles with it
      if (next.some((s) => !known.includes(s.instance))) {
        next = next.filter((s) => known.includes(s.instance));
      }
      // a stopped instance takes its consoles with it; "Unknown" is only the
      // moment of a switch or refresh, when nothing is known yet
      if (instance && status !== "Up" && status !== "Unknown" && next.some((s) => s.instance === instance)) {
        next = next.filter((s) => s.instance !== instance);
      }
      sessions = next;
    });
  });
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
        onclick={() => (activeConsoleType = "shell")}
      >
        Shell
      </button>
      <button
        class="btn btn-neutral"
        aria-pressed={activeConsoleType === "railsc"}
        disabled={$loading || $selectedInstanceStatus !== "Up"}
        onclick={() => (activeConsoleType = "railsc")}
      >
        Rails Console
      </button>
      <button
        class="btn btn-neutral"
        aria-pressed={activeConsoleType === "psql"}
        disabled={$loading || $selectedInstanceStatus !== "Up"}
        onclick={() => (activeConsoleType = "psql")}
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
