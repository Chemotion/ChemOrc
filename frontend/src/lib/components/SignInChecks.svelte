<script>
  // The results of the checks of a sign-in guide's last step.
  let { checks } = $props();
</script>

<ul class="checks" aria-label="Results of the checks">
  {#each checks as check (check.title)}
    <li>
      <span class="state {check.ok ? 'state-done' : 'state-problem'}"><span aria-hidden="true">{check.ok ? "✓" : "!"}</span> {check.ok ? "OK" : "Failed"}</span>
      <strong>{check.title}</strong>
      <span class="check-text">{check.text}</span>
    </li>
  {/each}
</ul>

<style>
  .checks { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 8px; }
  .checks li { display: flex; flex-wrap: wrap; gap: 4px 10px; align-items: baseline; font-size: 13px; }
  .check-text { flex-basis: 100%; color: var(--text-secondary); }
</style>
