<script>
  // The internet addresses that the ELN, its services, the users' browsers,
  // chemOrc and Docker contact (`system check addresses`), and a test of them.
  import { onMount } from "svelte";
  import { loading, selectedInstance } from "../state/app-state.js";
  import DataState from "./DataState.svelte";
  import Lede from "./Lede.svelte";
  import { createLoad } from "../state/load-state.svelte.js";
  import { errorText, isBusyAnswer, readJSON } from "../util/http-error.js";
  import { groupAddresses, target, statusWord, statusClass } from "../util/addresses.js";
  import { getJSON, sendJSON } from "../state/api.js";

  const read = createLoad();
  let table = $state(null); // {addresses, airgapped}
  let tested = $state(null); // {addresses, summary}
  let testing = $state(false);
  let testError = $state("");

  const refresh = () =>
    read.load(
      () => getJSON("/api/system/addresses"),
      (data) => {
        table = data;
        tested = null; // a test's answer is about the addresses of before
        testError = "";
      }
    );
  onMount(refresh);

  const rows = $derived(tested ? tested.addresses : table?.addresses || []);
  const groups = $derived(groupAddresses(rows));
  // the addresses of a group a test found blocked or with a wrong certificate
  const problems = (group) => group.rows.filter((r) => r.status === "blocked" || r.status === "certificate").length;
  const reason = $derived(
    table?.airgapped
      ? "This installation is air-gapped: it contacts none of these addresses, so there is nothing to test."
      : !$selectedInstance
        ? "Select an instance to test from."
        : ""
  );

  async function test() {
    testing = true;
    testError = "";
    try {
      const res = await sendJSON("/api/system/addresses/test", "POST", { instance: $selectedInstance });
      let data = null;
      try {
        data = await readJSON(res);
      } catch (e) {
        data = null;
      }
      if (res.status === 409 && isBusyAnswer(data)) return; // another operation runs: the page says so
      if (!res.ok) throw new Error(errorText(data, `The test failed (HTTP ${res.status}).`));
      tested = data;
    } catch (e) {
      testError = (e && e.message) || String(e);
    } finally {
      testing = false;
    }
  }
</script>

<!-- Outgoing addresses (system check addresses) -->
<div class="panel" style="padding: 20px;" data-testid="addresses-panel">
  <div class="panel-header" style="margin-bottom: 16px; border-bottom: 1px solid var(--border-color, #2d3748); padding-bottom: 10px; display: flex; justify-content: space-between; align-items: center;">
    <h3 style="margin: 0; font-size: 18px; font-weight: 600;">Outgoing addresses</h3>
    <button class="btn btn-neutral btn-sm" disabled={read.loading || testing || $loading} onclick={refresh}>Refresh</button>
  </div>
  <Lede short="The internet addresses chemOrc and the ELN contact." full="The internet addresses that the ELN, its services, the users' browsers, chemOrc and Docker contact. A site with a strict firewall allows these. What an administrator sets up (a mail server, an archive, an identity provider, data collectors) is not in the list." label="The internet addresses" style="font-size: 14px; margin-top: 0; color: var(--text-muted, #a0aec0);" />

  <DataState
    loading={read.loading}
    error={read.error}
    empty={table === null}
    emptyText="The addresses have not been read."
    failedText="The addresses could not be read."
    onRetry={refresh}
  >
    {#if rows.length === 0}
      <div class="empty-state-sm">There are none.</div>
    {/if}
    {#each groups as group (group.who)}
      <!-- each list collapsed: the heading says how many and, after a test, how many failed -->
      <details class="address-group" data-testid="address-group">
      <summary>
        <h4 style="display: inline; margin: 0; font-size: 14px; font-weight: 600;">{group.title}</h4>
        <span class="group-count">({group.rows.length}{#if tested && problems(group)}{" · "}<span class="danger-text">{problems(group)} not reached</span>{/if})</span>
      </summary>
      <div style="border: 1px solid var(--border-color, #2d3748); border-radius: 6px; overflow: auto;">
        <table style="width: 100%; border-collapse: collapse; text-align: left; font-size: 13px;">
          <thead>
            <tr style="border-bottom: 1px solid var(--border-color, #2d3748);">
              <th style="padding: 8px;">Address</th>
              <th style="padding: 8px;">For</th>
              <th style="padding: 8px;">Without it</th>
              {#if tested}<th style="padding: 8px;">Result</th>{/if}
            </tr>
          </thead>
          <tbody>
            {#each group.rows as row (row.host + row.port)}
              <tr style="border-bottom: 1px solid var(--border-color, #2d3748);" data-testid="address-row">
                <td style="padding: 8px; font-family: monospace; overflow-wrap: anywhere;">{target(row)}</td>
                <td style="padding: 8px;">
                  {row.for}
                  {#if row.when}<div style="color: var(--text-muted, #a0aec0);">{row.when}</div>{/if}
                  {#if row.off}<div style="color: var(--text-muted, #a0aec0);">Not contacted here: {row.off}</div>{/if}
                </td>
                <td style="padding: 8px;">{row.without}</td>
                {#if tested}
                  <td style="padding: 8px;" data-testid="address-result">
                    {#if row.status}
                      <span class="badge {statusClass(row.status)}">{statusWord(row.status)}</span>
                      <div>{row.text}{row.from ? ` (from ${row.from})` : ""}</div>
                    {/if}
                  </td>
                {/if}
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
      </details>
    {/each}

    <Lede short="Try each address once." full="Test now contacts the listed addresses once, with a plain request: the ELN's from inside its containers, chemOrc's and Docker's from this machine. An address of a user's browser can't be tried from here." label="Test now" style="font-size: 13px; margin: 16px 0 8px; color: var(--text-muted, #a0aec0);" />
    {#if reason}
      <p style="font-size: 13px; margin: 0 0 8px;" data-testid="addresses-reason">{reason}</p>
    {/if}
    <div style="display: flex; gap: 8px; align-items: center; flex-wrap: wrap;">
      <button class="btn btn-apply" disabled={!!reason || testing || $loading} onclick={test}>
        {testing ? "Testing…" : "Test now"}
      </button>
      {#if tested}<span style="font-size: 13px;" data-testid="addresses-summary">{tested.summary}.</span>{/if}
    </div>
    {#if testError}
      <p class="danger-text" role="alert" style="font-size: 13px;" data-testid="addresses-test-error">The test failed. {testError}</p>
    {/if}
  </DataState>
</div>

<style>
  .address-group {
    margin: 12px 0 0;
  }
  .address-group summary {
    cursor: pointer;
    margin-bottom: 6px;
  }
  .group-count {
    font-size: 13px;
    color: var(--text-muted, #a0aec0);
  }
</style>
