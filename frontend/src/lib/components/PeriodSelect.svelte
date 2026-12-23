<script>
  // One backup job's periodicity: a single select (disabled, the periods of
  // the job with their times, or a custom cron expression). The job's key
  // in the periodicity table the API sends is `job`.
  let { id, cronId = id + "-cron", label = "Periodicity:", job, value, cron = $bindable(), placeholder = "", disabled = false, backups, onchange } = $props();
</script>

<div style="display: flex; flex-direction: column; gap: 8px;">
  <label for={id} style="font-size: 13px; color: var(--text-muted, #a0aec0);">{label}</label>
  <select {id} {value} style="width: 100%;" {disabled} onchange={(e) => onchange(e.target.value)}>
    <option value="disabled">Disabled</option>
    {#each backups.periodNames(job) as period}
      <option value={period}>{backups.periodLabel(job, period)}</option>
    {/each}
    <option value="custom">Custom (Cron Expression)</option>
  </select>
  {#if value === "custom"}
    <div style="display: flex; flex-direction: column; gap: 4px;">
      <label for={cronId} style="font-size: 12px; color: var(--text-muted, #a0aec0);">Cron Expression:</label>
      <input
        id={cronId}
        type="text"
        bind:value={cron}
        placeholder={placeholder || "e.g. " + backups.dailyCron(job)}
        style="padding: 8px; border-radius: 4px; background: var(--bg-tertiary, #2d3748); border: 1px solid var(--border-color, #4a5568); color: var(--text-color, #fff); font-family: monospace;"
        {disabled}
      />
    </div>
  {/if}
</div>
