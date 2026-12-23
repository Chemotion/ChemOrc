<script>
  // The selected instance's service logs (`instance check logs`), one
  // service or all of them, with live follow and the log dump
  // (`instance check log-dump`). Shown on the Logs page; following stops
  // when the page is left.
  import { onDestroy } from "svelte";
  import DataState from "./DataState.svelte";
  import { errorText, readJSON } from "../util/http-error.js";
  import { loggedOut } from "../state/app-state.js";

  export let selectedInstance = "";
  export let BACKEND_URL = "";
  export let services = [];

  export let service = "all";
  let tail = "100";
  let since = "";
  let until = "";
  let timestamps = false;
  let logsLoading = false;
  let logsError = "";
  let content = "";
  // which instance the content belongs to, and the newest request: an answer
  // for another instance, or an older request, is dropped
  let contentFor = "";
  let run = 0;
  let retry = () => fetchLogs();
  let terminal;

  // live follow state: streamed chunked response, aborted on stop/leave
  let following = false;
  let followController = null;

  function logQuery(extra = {}) {
    const params = new URLSearchParams({ service, tail, ...extra });
    if (since) params.set("since", since);
    if (until) params.set("until", until);
    if (timestamps) params.set("timestamps", "true");
    return params.toString();
  }

  // a failed answer's message: the server's JSON error, or its text
  async function failure(res) {
    const text = await res.text();
    try {
      return errorText(JSON.parse(text), `The request failed (HTTP ${res.status}).`);
    } catch (e) {
      return text || `The request failed (HTTP ${res.status}).`;
    }
  }

  async function fetchLogs() {
    if (!selectedInstance) return;
    stopFollow();
    const mine = ++run;
    const name = selectedInstance;
    // another instance's lines never stay up as this one's
    if (contentFor !== name) content = "";
    contentFor = name;
    retry = fetchLogs;
    logsLoading = true;
    logsError = "";
    try {
      const res = await fetch(`${BACKEND_URL}/api/instances/${name}/logs?${logQuery()}`);
      if (mine !== run) return;
      if (res.ok) {
        const data = await readJSON(res);
        if (mine !== run) return;
        content = data.logs || "";
      } else {
        const message = await failure(res);
        if (mine === run) logsError = message;
      }
    } catch (e) {
      if (mine === run) logsError = e.message;
    } finally {
      if (mine === run) logsLoading = false;
    }
  }

  async function startFollow() {
    if (!selectedInstance || service === "all") return;
    stopFollow();
    const mine = ++run;
    const name = selectedInstance;
    if (contentFor !== name) contentFor = name;
    retry = startFollow;
    logsLoading = false;
    logsError = "";
    following = true;
    content = "";
    followController = new AbortController();
    try {
      const res = await fetch(`${BACKEND_URL}/api/instances/${name}/logs?${logQuery({ follow: "true" })}`, {
        signal: followController.signal
      });
      if (!res.ok || !res.body) {
        const message = res.ok ? "The stream could not be opened." : await failure(res);
        if (mine === run) logsError = message;
        following = false;
        return;
      }
      const reader = res.body.getReader();
      const decoder = new TextDecoder();
      for (;;) {
        const { value, done } = await reader.read();
        if (done) break;
        if (mine !== run) return;
        content += decoder.decode(value, { stream: true });
        scrollToEnd();
      }
    } catch (e) {
      if (e.name !== "AbortError" && mine === run) {
        content += "\nFollow interrupted: " + e.message;
      }
    } finally {
      if (mine === run) following = false;
    }
  }

  function stopFollow() {
    if (followController) {
      followController.abort();
      followController = null;
    }
    following = false;
  }

  function toggleFollow() {
    if (following) {
      stopFollow();
    } else {
      startFollow();
    }
  }

  function scrollToEnd() {
    setTimeout(() => {
      if (terminal) terminal.scrollTop = terminal.scrollHeight;
    }, 10);
  }

  function downloadLogsDump() {
    if (!selectedInstance) return;
    window.open(`${BACKEND_URL}/api/instances/${selectedInstance}/logs/dump`, "_blank", "noopener,noreferrer");
  }

  onDestroy(stopFollow);

  // read the logs when the page opens and whenever the instance changes
  // and whenever the service is chosen, also by a link on the page it is open on
  $: logsKey = selectedInstance ? `${selectedInstance}:${service}` : "";
  $: if (logsKey) fetchLogs();
  // the stream ends with the session
  $: if ($loggedOut) stopFollow();
  // follow needs one concrete service; drop out of follow when switching to "all"
  $: if (service === "all" && following) stopFollow();
</script>

<div class="panel logs-panel" data-testid="service-logs">
  <div class="panel-header logs-head">
    <h3>Service logs of <span class="instance-name">{selectedInstance}</span></h3>
  </div>

  <div class="logs-filters">
    <div class="logs-field">
      <label for="logs-service-select">Service</label>
      <select id="logs-service-select" bind:value={service}>
        <option value="all">All Services</option>
        {#each services as svc}
          <option value={svc.name}>{svc.name}</option>
        {/each}
      </select>
    </div>

    <div class="logs-field">
      <label for="logs-tail-select">Tail Lines</label>
      <select id="logs-tail-select" bind:value={tail} on:change={fetchLogs}>
        <option value="50">50 lines</option>
        <option value="100">100 lines</option>
        <option value="500">500 lines</option>
        <option value="1000">1000 lines</option>
        <option value="all">All lines</option>
      </select>
    </div>

    <div class="logs-field">
      <label for="logs-since">Since</label>
      <input
        id="logs-since"
        type="text"
        placeholder="e.g. 2h or 2026-07-13T10:00"
        bind:value={since}
        on:change={fetchLogs}
        style="width: 150px;"
      />
    </div>

    <div class="logs-field">
      <label for="logs-until">Until</label>
      <input id="logs-until" type="text" placeholder="e.g. 30m" bind:value={until} on:change={fetchLogs} style="width: 110px;" />
    </div>

    <label class="check logs-check">
      <input type="checkbox" bind:checked={timestamps} on:change={fetchLogs} />
      Timestamps
    </label>

    <div class="logs-actions">
      <button
        class="btn btn-neutral"
        disabled={service === "all"}
        title={service === "all" ? "Select a specific service to follow its logs live" : ""}
        on:click={toggleFollow}
      >
        {following ? "Stop Following" : "Follow Live"}
      </button>
      <button class="btn btn-neutral" disabled={logsLoading || following} on:click={fetchLogs}>
        {logsLoading ? "Refreshing..." : "Refresh"}
      </button>
      <button
        class="btn btn-neutral"
        title="Download every service's full log as one archive"
        on:click={downloadLogsDump}>Dump Logs</button
      >
    </div>
  </div>

  <div class="terminal-logs logs-terminal" bind:this={terminal}>
    <DataState
      loading={logsLoading}
      error={logsError}
      empty={!content && !following}
      emptyText="There are no log lines."
      failedText="The logs could not be loaded."
      onRetry={() => retry()}
    >
      {content}
      {#if following}
        <div class="logs-note">Following live... new lines appear as they are produced.</div>
      {/if}
    </DataState>
  </div>
</div>

<style>
  .logs-panel {
    padding: 20px;
    display: flex;
    flex-direction: column;
    gap: 14px;
  }
  .logs-head {
    border-bottom: 1px solid var(--border-color);
    padding-bottom: 10px;
  }
  .logs-head h3 {
    margin: 0;
    font-size: 18px;
    font-weight: 600;
  }
  .logs-filters {
    display: flex;
    align-items: flex-end;
    flex-wrap: wrap;
    gap: 12px;
  }
  .logs-field {
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .logs-field label {
    font-size: 12px;
    font-weight: 600;
    color: var(--text-secondary);
  }
  .logs-field select,
  .logs-field input {
    padding: 6px 12px;
    border-radius: var(--radius-sm);
    background: var(--bg-tertiary);
    border: 1px solid var(--border-color);
    color: var(--text-color);
    font-size: 13px;
    margin: 0;
  }
  .logs-check {
    padding-bottom: 8px;
  }
  .logs-actions {
    margin-left: auto;
    display: flex;
    gap: 8px;
    flex-wrap: wrap;
  }
  .logs-actions .btn {
    padding: 8px 14px;
    font-size: 13px;
  }
  .logs-terminal {
    background: #121214;
    color: #a9b1d6;
    font-family: monospace;
    font-size: 12px;
    padding: 14px;
    border-radius: var(--radius-md);
    border: 1px solid var(--border-color);
    height: 420px;
    overflow-y: auto;
    white-space: pre-wrap;
    box-shadow: inset 0 2px 8px rgba(0, 0, 0, 0.5);
  }
  .logs-note {
    color: #8fa3b8;
    font-style: italic;
  }
</style>
