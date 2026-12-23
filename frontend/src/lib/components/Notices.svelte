<script>
  // The messages above the page: the result of the last action, and the notices
  // of the host.
  import ErrorText from "./ErrorText.svelte";

  // feedback, host, credentials: lib/state/feedback.svelte.js,
  // host-info.svelte.js and credentials-notice.svelte.js
  let { feedback, host, credentials, onOpenReference } = $props();
</script>

<div class="floating-toasts">
  {#if feedback.success}
    <div class="alert alert-success floating-alert">
      <span class="alert-icon">✓</span>
      <div class="alert-content">{feedback.success}</div>
      <button class="alert-close" aria-label="Dismiss" on:click={() => (feedback.success = "")}
        >&times;</button
      >
    </div>
  {/if}

  {#if host.info?.criticalPatches?.length && !host.dismissed.patches}
    <div class="alert alert-danger critical-patches" role="alert">
      <span class="alert-icon">⚠</span>
      <div class="alert-content">
        {#each host.info.criticalPatches as c (c.instance + c.id)}
          <div>
            <strong>CRITICAL patch {c.id} for <span class="instance-name">{c.instance}</span>:</strong> {c.subject}. Apply it under the instance's Patches.
          </div>
        {/each}
      </div>
      <button class="alert-close" aria-label="Dismiss" on:click={host.dismiss.patches}>&times;</button>
    </div>
  {/if}

  {#if host.info?.certificateWarnings?.length && !host.dismissed.certificates}
    <div
      class="alert certificate-warnings {host.info.certificateWarnings.some((w) => w.expired) ? 'alert-danger' : 'alert-warning'}"
      role="alert"
    >
      <span class="alert-icon">⚠</span>
      <div class="alert-content">
        {#each host.info.certificateWarnings as w (w.message)}
          <div>{w.message}</div>
        {/each}
      </div>
      <button class="alert-close" aria-label="Dismiss" on:click={host.dismiss.certificates}>&times;</button>
    </div>
  {/if}

  {#if host.info?.credentials?.unsaved}
    <div class="alert alert-warning floating-alert" data-testid="notice-credentials" role="alert">
      <span class="alert-icon">⚠</span>
      <div class="alert-content">
        <div>{host.info.credentials.filename} changed (version {host.info.credentials.version}). {host.info.credentials.warning}</div>
        <div style="margin-top: 8px; display: flex; gap: 8px; flex-wrap: wrap;">
          <button class="btn btn-neutral" disabled={credentials.busy} on:click={() => credentials.keep(true)}>Download a copy</button>
          <button class="btn btn-neutral" disabled={credentials.busy} on:click={() => credentials.keep(false)}>I keep a copy already</button>
        </div>
      </div>
    </div>
  {/if}

  {#if host.info?.cronFailures?.length}
    <div class="alert alert-danger floating-alert" data-testid="notice-cron">
      <span class="alert-icon">⚠</span>
      <div class="alert-content"><ErrorText text={host.info.cronFailures.join(" ")} {onOpenReference} /></div>
      <button class="alert-close" aria-label="Dismiss" on:click={host.dismiss.cron}>&times;</button>
    </div>
  {/if}

  {#if host.info?.githubNotice && host.info.githubNotice !== host.dismissed.github}
    <div class="alert alert-danger floating-alert" data-testid="notice-github">
      <span class="alert-icon">⚠</span>
      <div class="alert-content">{host.info.githubNotice}</div>
      <button class="alert-close" aria-label="Dismiss" on:click={host.dismiss.github}>&times;</button>
    </div>
  {/if}

  {#if host.info?.knownBadImages?.length}
    <div class="alert alert-danger floating-alert" data-testid="notice-images">
      <span class="alert-icon">⚠</span>
      <div class="alert-content">{host.info.knownBadImages.join(" ")}</div>
      <button class="alert-close" aria-label="Dismiss" on:click={host.dismiss.images}>&times;</button>
    </div>
  {/if}

  {#if feedback.error}
    <div class="alert alert-danger floating-alert">
      <span class="alert-icon">⚠</span>
      <div class="alert-content"><ErrorText text={feedback.error} {onOpenReference} /></div>
      <button class="alert-close" aria-label="Dismiss" on:click={() => (feedback.error = "")}
        >&times;</button
      >
    </div>
  {/if}
</div>
