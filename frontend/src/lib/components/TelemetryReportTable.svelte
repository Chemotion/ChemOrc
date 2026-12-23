<script>
  // The telemetry report as a table: each field, its value and what it
  // means. The exact JSON that would be sent is behind a toggle. A body that
  // is not a JSON object is shown as it is.
  let { body } = $props();

  const MEANING = {
    install_id: "The installation's identity: a short id made from its public key. It is the same in every report, so the receiver can tell reports of one installation apart without knowing who runs it.",
    public_key: "The installation's public key. The receiver checks each report's signature with it, to know the report is from this installation and was not changed on the way. The matching private key never leaves this machine.",
    chemorc_version: "The version of chemOrc that made the report.",
    os: "The operating system of this machine.",
    arch: "The processor architecture of this machine.",
    reported_at: "When the report was made.",
    nonce: "A random number made fresh for every report. It stops a report from being sent twice: the receiver refuses a nonce it has seen (a replay).",
    instances: "The instances chemOrc manages. Their names are never sent.",
    test_install: "Marks a test installation, so that the receiver keeps its reports out of its statistics."
  };
  const INSTANCE_MEANING = {
    eln_version: "The ELN version the instance runs.",
    active_users: "How many users signed in within the last six months; empty for an instance that is not running.",
    total_users: "How many users the instance has (people and admins, deleted users not counted); empty for an instance that is not running.",
    address: "The address the instance is reached at, as configured: scheme, host and port, with no path, query or credentials."
  };

  const parsed = $derived.by(() => {
    try {
      const v = JSON.parse(body);
      return v && typeof v === "object" && !Array.isArray(v) ? v : null;
    } catch {
      return null;
    }
  });
  const shown = (v) => (v === null || v === undefined || v === "" ? "–" : String(v));
  let exact = $state(false);
</script>

{#if parsed}
  <table class="report-table" data-testid="telemetry-table" aria-label="The telemetry report">
    <thead><tr><th>Field</th><th>Value</th><th>What it means</th></tr></thead>
    <tbody>
      {#each Object.entries(parsed) as [field, value] (field)}
        {#if field === "instances" && Array.isArray(value)}
          <tr>
            <td><code>{field}</code></td>
            <td>{value.length === 0 ? "none" : `${value.length}`}</td>
            <td>{MEANING.instances}</td>
          </tr>
          {#each value as inst, i (i)}
            {#each Object.entries(inst || {}) as [key, v] (key)}
              <tr class="instance-row">
                <td><code>instances[{i}].{key}</code></td>
                <td>{shown(v)}</td>
                <td>{INSTANCE_MEANING[key] || ""}</td>
              </tr>
            {/each}
          {/each}
        {:else}
          <tr>
            <td><code>{field}</code></td>
            <td class="value">{shown(value)}</td>
            <td>{MEANING[field] || ""}</td>
          </tr>
        {/if}
      {/each}
    </tbody>
  </table>
  <button type="button" class="btn btn-neutral btn-sm" aria-expanded={exact} onclick={() => (exact = !exact)}>
    {exact ? "Hide the exact report" : "Show the exact report"}
  </button>
{/if}
{#if !parsed || exact}
  <pre data-testid="telemetry-preview" style="font-size: 12px; overflow-x: auto; white-space: pre-wrap; word-break: break-all;">{body}</pre>
{/if}

<style>
  .report-table {
    width: 100%;
    border-collapse: collapse;
    font-size: 12px;
    margin-bottom: 8px;
  }
  .report-table th,
  .report-table td {
    text-align: left;
    vertical-align: top;
    padding: 4px 8px;
    border-bottom: 1px solid var(--dc-line, #2d3748);
  }
  .report-table .value {
    word-break: break-all;
  }
  .instance-row td:first-child {
    padding-left: 18px;
  }
</style>
