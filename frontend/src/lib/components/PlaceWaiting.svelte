<script>
  // Shown while a try or a save of a remote place is in flight: the check can
  // take up to `seconds` (the API's limit), so the user sees they are waiting.
  let { working = false, seconds = 0 } = $props();

  let elapsed = $state(0);

  $effect(() => {
    if (!working) return;
    elapsed = 0;
    const timer = setInterval(() => (elapsed += 1), 1000);
    return () => clearInterval(timer);
  });

  const shown = $derived(seconds > 0 ? Math.min(elapsed, seconds) : 0);
</script>

{#if working}
  <p role="status" class="place-waiting" style="margin: 0; font-size: 13px; color: var(--text-muted, #a0aec0);">
    {seconds > 0 ? `Checking the place… ${shown} s of up to ${seconds} s` : "Checking the place…"}
  </p>
{/if}
