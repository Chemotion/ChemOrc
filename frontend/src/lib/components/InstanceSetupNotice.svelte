<script>
  // The download of the images of an instance that was just created (see
  // instance-setup.svelte.js): what it is doing while it runs, and the error
  // with Retry when it failed. Nothing shows for an instance that is set up.
  import OperationProgress from "./OperationProgress.svelte";

  let { setup } = $props();
</script>

{#if setup.active}
  <section class="setup-notice" data-testid="setup-notice" aria-live="polite">
    <h3>
      {setup.state === "starting" ? `Starting ${setup.name}` : `Downloading the images of ${setup.name}`}
    </h3>
    <p>
      {setup.start ? "It is turned on when they are there." : "It stays off when they are there."}
      Other changes wait until this is done.
    </p>
    {#if setup.state === "waiting"}
      <p>Waiting for the operation that is running now.</p>
    {:else}
      <OperationProgress progress={setup.progress} />
    {/if}
  </section>
{:else if setup.state === "failed"}
  <section class="setup-notice failed" data-testid="setup-failed" role="alert">
    <h3>The images of {setup.name} could not be downloaded</h3>
    <p>{setup.error}</p>
    {#if setup.retryError}<p>{setup.retryError}</p>{/if}
    <button type="button" class="btn btn-start" onclick={() => setup.retry()}>Retry</button>
  </section>
{/if}

<style>
  .setup-notice {
    margin: 0 0 16px;
    padding: 14px 16px;
    border: 1px solid var(--border-color);
    border-radius: var(--radius-md);
    background: var(--bg-card, transparent);
  }
  .setup-notice.failed {
    border-color: var(--color-danger);
  }
  .setup-notice h3 {
    margin: 0 0 6px;
    font-size: 15px;
  }
  .setup-notice p {
    margin: 0 0 8px;
    font-size: 13px;
    color: var(--text-secondary);
  }
</style>
