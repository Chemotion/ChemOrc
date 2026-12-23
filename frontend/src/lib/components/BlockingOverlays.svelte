<script>
  // The screens that cover the whole page while it can't be used: chemOrc is
  // being updated, the server does not answer, or an operation runs.
  import OperationProgress from "./OperationProgress.svelte";
  import { placeWait } from "../state/place-wait.svelte.js";

  let {
    updating, // the version of chemOrc being installed, "" when none is
    connectionState,
    operations, // lib/state/operation-watch.svelte.js
    progress, // what the running operation is doing (operation-progress.svelte.js)
    commandLogOpen, // an own operation that streams its output shows there
    logsWhileWaiting // the Logs page stays readable during a long start
  } = $props();
</script>

{#if updating}
  <div class="offline-overlay" role="alert" aria-busy="true" data-testid="chemorc-updating">
    <div class="offline-card">
      <h2>Updating chemOrc…</h2>
      <p>
        chemOrc {updating} is installed and the dashboard restarts on it. This page
        reloads when it is back.
      </p>
      <div class="reconnect-spinner"></div>
    </div>
  </div>
{:else if connectionState === "reconnecting"}
  <div class="offline-overlay">
    <div class="offline-card">
      <div class="offline-icon">
        <svg
          viewBox="0 0 24 24"
          width="48"
          height="48"
          fill="none"
          stroke="currentColor"
          stroke-width="2.5"
        >
          <!-- broken plug/cable: chemOrc talks to a local backend over a wired
               connection, not wifi, so "no signal" would be a misleading icon here -->
          <path d="M9 2v4"></path>
          <path d="M15 2v4"></path>
          <path d="M6 8h12v4a6 6 0 0 1-6 6 6 6 0 0 1-6-6V8Z"></path>
          <path d="M12 18v4"></path>
          <line x1="1" y1="1" x2="23" y2="23"></line>
        </svg>
      </div>
      <h2>Connection Failed</h2>
      <p>
        Waiting on backend. Make sure it is turned on i.e. run <code
          >./chemOrc gui</code
        >. Reconnecting...
      </p>
      <div class="reconnect-spinner"></div>
    </div>
  </div>
{/if}

<!-- Single-operation blocking overlay: shown while a mutating operation runs
     without its own modal (streaming operations show the execution-log modal
     instead), or when another tab/session holds the operation gate. -->
{#if connectionState !== "logged-out" && !logsWhileWaiting && ((operations.own && !commandLogOpen) || operations.remote)}
  <div class="offline-overlay" role="alert" aria-busy="true">
    <div class="offline-card" class:operation-card={progress.lines.length > 0}>
      <h2>{(!operations.remote && progress.title) || "Operation in progress"}</h2>
      <p>
        {#if operations.remote}
          Another session is running: <code>{operations.remote}</code>
        {:else}
          Please wait — the interface is blocked until this is finished.
        {/if}
      </p>
      <OperationProgress {progress} limit={placeWait.seconds} />
      <div class="reconnect-spinner"></div>
    </div>
  </div>
{/if}

<style>
  .offline-overlay {
    position: fixed;
    top: 0;
    left: 0;
    width: 100vw;
    height: 100vh;
    background-color: rgba(15, 23, 42, 0.65);
    backdrop-filter: blur(6px);
    z-index: 999999;
    display: flex;
    align-items: center;
    justify-content: center;
    animation: fadeInOverlay 0.3s ease-out forwards;
  }

  .offline-card {
    background-color: var(--bg-secondary);
    border: 1px solid var(--border-color);
    border-radius: var(--radius-lg, 12px);
    padding: 32px 40px;
    text-align: center;
    box-shadow: 0 25px 50px -12px rgba(0, 0, 0, 0.5);
    max-width: 420px;
    width: 90%;
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 20px;
    color: var(--text-primary, #f8fafc);
  }

  .offline-icon {
    color: var(--color-danger);
    animation: pulseIcon 2s infinite;
  }

  .operation-card {
    max-width: 720px;
  }

  .offline-card h2 {
    margin: 0;
    font-size: 22px;
    font-weight: 600;
    color: var(--text-primary);
  }

  .offline-card p {
    margin: 0;
    font-size: 14px;
    line-height: 1.5;
    color: var(--text-muted);
  }

  .offline-card p code {
    background-color: var(--bg-primary, rgba(0, 0, 0, 0.2));
    padding: 2px 6px;
    border-radius: 4px;
    font-family: monospace;
    font-size: 13px;
    color: var(--color-warning, #f59e0b);
  }

  .reconnect-spinner {
    width: 24px;
    height: 24px;
    border: 3px solid rgba(255, 255, 255, 0.1);
    border-top: 3px solid var(--color-primary);
    border-radius: 50%;
    animation: spin 1s linear infinite;
    margin-top: 8px;
  }

  @keyframes fadeInOverlay {
    from {
      opacity: 0;
    }
    to {
      opacity: 1;
    }
  }

  @keyframes pulseIcon {
    0%,
    100% {
      transform: scale(1);
      opacity: 1;
    }
    50% {
      transform: scale(1.1);
      opacity: 0.8;
    }
  }

  @keyframes spin {
    0% {
      transform: rotate(0deg);
    }
    100% {
      transform: rotate(360deg);
    }
  }
</style>
