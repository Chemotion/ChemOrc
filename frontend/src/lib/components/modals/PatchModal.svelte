<script>
  import { modal } from "../../util/modal.js";
  // Patches of an instance: the eln image's own `chemotion patch` (ELN 4.x),
  // through /api/instances/:name/patches. Lists the patches (a reverted one
  // reads "reverted"), adds them from uploaded `git format-patch` files, a
  // file or folder on the host, or commits of a repository (not when
  // air-gapped), reverts one, removes all, and after a change to a running
  // instance offers the restart of eln and worker that makes it take
  // effect. The patch feed's list (/patches/available) is a dependency
  // tree with an Apply button per offered patch (/patches/feed); what the
  // admin must agree to first (patches it requires, a private patch, local
  // patches next to feed patches) comes back as 409 with "confirm", is
  // asked here, and the request is sent again with the answers. Runes
  // component with callback props.
  import { untrack } from "svelte";
  import { errorText, isBusyAnswer, isQuiet409, readJSON } from "../../util/http-error.js";
  import FileField from "../FileField.svelte";
  import DataState from "../DataState.svelte";
  import { apiFetch, instancePath } from "../../state/api.js";

  let { show = false, instanceName = "", onclose, onchanged } = $props();

  let loading = $state(false); // the list is being fetched
  let loadError = $state(""); // the list could not be read
  let busy = $state(false); // a change or the restart runs
  let error = $state("");
  let info = $state(null); // GET /patches answer
  let output = $state(""); // the image's output of the last change
  let restartOffered = $state(false);
  let restartDone = $state("");
  let confirmReset = $state(false);

  let mode = $state("upload"); // upload | path | repo
  let files = $state([]);
  let hostPath = $state("");
  let repoUrl = $state("");
  let shas = $state("");

  let feed = $state(null); // GET /patches/available answer
  let feedError = $state("");
  let feedLoading = $state(false);
  // the newest list and feed requests: an answer for another instance, or an
  // older answer, is dropped
  let listRun = 0;
  let feedRun = 0;
  // pending: the confirmations the server asked for and how to resend
  // the request once the admin agrees ({ confirm, plan, resend })
  let pending = $state(null);

  let applied = $derived((info?.patches || []).filter((p) => !p.reverted).length);

  $effect(() => {
    if (show && instanceName) {
      output = "";
      error = "";
      restartOffered = false;
      restartDone = "";
      confirmReset = false;
      pending = null;
      untrack(() => {
        // what was read for another instance is not this one's
        info = null;
        feed = null;
        load();
        loadFeed();
      });
    }
  });

  async function load() {
    const mine = ++listRun;
    const name = instanceName;
    loading = true;
    loadError = "";
    try {
      const res = await apiFetch(instancePath(name, "patches"));
      const data = await readJSON(res);
      if (mine !== listRun) return;
      if (res.ok) {
        info = data;
        if (data.airgapped && mode === "repo") mode = "upload";
      } else {
        loadError = errorText(data, "The request failed.");
      }
    } catch (e) {
      if (mine === listRun) loadError = e.message;
    } finally {
      if (mine === listRun) loading = false;
    }
  }

  async function loadFeed() {
    const mine = ++feedRun;
    const name = instanceName;
    feedError = "";
    feedLoading = true;
    try {
      const res = await apiFetch(instancePath(name, "patches", "available"));
      const data = await readJSON(res);
      if (mine !== feedRun) return;
      if (res.ok) {
        feed = data;
      } else {
        feed = null;
        feedError = errorText(data, "The request failed.");
      }
    } catch (e) {
      if (mine === feedRun) feedError = e.message;
    } finally {
      if (mine === feedRun) feedLoading = false;
    }
  }

  // change runs one add/revert/reset/feed request and shows its outcome.
  // resend(answers) builds the request again with the confirmations the
  // admin gave; a 409 asking for them keeps it until they answer.
  async function change(path, init, resend) {
    busy = true;
    error = "";
    output = "";
    restartOffered = false;
    restartDone = "";
    try {
      const res = await apiFetch(instancePath(instanceName, "patches", path), { method: "POST", ...init });
      const data = await readJSON(res);
      if (res.ok) {
        output = data.output || data.message || "";
        restartOffered = !!data.running;
        onchanged?.();
        await load();
      } else if (res.status === 409 && data.confirm && resend) {
        pending = { confirm: data.confirm, plan: data.plan || [], resend };
      } else {
        if (!(res.status === 409 && isBusyAnswer(data))) error = errorText(data, `Failed to ${path} patches`);
        if (data.output) output = data.output;
        // some steps may be done: the list tells, and whether to restart
        const before = JSON.stringify(info?.patches || []);
        await load();
        if (JSON.stringify(info?.patches || []) !== before) {
          restartOffered = !!info?.running;
          onchanged?.();
        }
      }
    } catch (e) {
      error = e.message;
    } finally {
      busy = false;
      confirmReset = false;
      loadFeed();
    }
  }

  // agree sends the pending request again with every asked confirmation.
  function agree() {
    const { confirm, resend } = pending;
    pending = null;
    const answers = {};
    for (const c of confirm) answers[c.kind] = true;
    return resend(answers);
  }

  // applyFeed applies a feed patch with what it requires.
  function applyFeed(id, answers = {}) {
    const body = {
      id,
      withRequires: !!answers.requires,
      privateConfirmed: !!answers.private,
      localPatchesChecked: !!answers["local-patches"]
    };
    return change("feed", json(body), (more) => applyFeed(id, { ...answers, ...more }));
  }

  function json(body) {
    return { headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) };
  }

  function add(answers = {}) {
    // the server asks with either kind: what is to be checked differs
    const checked = !!(answers["local-patches"] || answers["feed-patches"]);
    const resend = (more) => add({ ...answers, ...more });
    if (mode === "upload") {
      if (files.length === 0) {
        error = "Choose one or more patch files.";
        return;
      }
      const form = new FormData();
      for (const f of files) form.append("files", f);
      if (checked) form.append("localPatchesChecked", "true");
      return change("add", { body: form }, resend);
    }
    if (mode === "path") {
      if (!hostPath.trim()) {
        error = "Give a file or folder on the host.";
        return;
      }
      const body = { path: hostPath.trim() };
      if (checked) body.localPatchesChecked = true;
      return change("add", json(body), resend);
    }
    const list = shas.split(/[\s,]+/).filter(Boolean);
    if (!repoUrl.trim() || list.length === 0) {
      error = "Give the repository URL and at least one full commit SHA.";
      return;
    }
    const body = { repoUrl: repoUrl.trim(), shas: list };
    if (checked) body.localPatchesChecked = true;
    return change("add", json(body), resend);
  }

  async function restart() {
    busy = true;
    error = "";
    try {
      const res = await apiFetch(instancePath(instanceName, "patches", "restart"), { method: "POST" });
      const data = await readJSON(res);
      if (res.ok) {
        restartOffered = false;
        restartDone = data.message || "Restarted.";
        onchanged?.();
      } else {
        if (!isQuiet409(res, data)) error = errorText(data, "Restart failed");
      }
    } catch (e) {
      error = e.message;
    } finally {
      busy = false;
    }
  }
</script>

{#if show}
  <div class="modal-backdrop">
    <div class="modal-card" use:modal style="max-width: 760px; width: 92%;">
      <div class="modal-header">
        <h2>Patches of <span class="instance-name">{instanceName}</span></h2>
        <button class="modal-close" aria-label="Close dialog" onclick={() => onclose?.()}>&times;</button>
      </div>
      <div class="modal-body">
        <DataState
          {loading}
          error={loadError}
          empty={!info}
          emptyText="The patches have not been listed."
          failedText="The patches could not be listed."
          onRetry={load}
        >
        {#if !info.supported}
          <p class="patch-error">{info.error}</p>
        {:else}
          <p class="patch-muted">
            Fixes to the ELN code, applied with the image's <code>chemotion patch</code> on top of
            {info.release}. Every change takes a snapshot first; it takes effect when eln and worker
            start again (migrations and an asset rebuild: several minutes).
          </p>

          {#if info.patches.length === 0}
            <p>No patches applied.</p>
          {:else}
            <table class="patch-table">
              <thead>
                <tr><th>SHA</th><th>Date</th><th>Patch</th><th>Status</th><th></th></tr>
              </thead>
              <tbody>
                {#each info.patches as p (p.sha)}
                  <tr class:patch-reverted={p.reverted}>
                    <td><code>{p.sha}</code></td>
                    <td>{p.date}</td>
                    <td>
                      {p.subject}
                      {#if info.feed?.[p.sha]}
                        <span class="patch-badge"
                          >feed {info.feed[p.sha].id} v{info.feed[p.sha].version}{info.feed[p.sha].severity
                            ? `, ${info.feed[p.sha].severity}`
                            : ""}</span
                        >
                      {:else if !p.reverted}
                        <span class="patch-badge">local</span>
                      {/if}
                      {#if p.source}<div class="patch-muted patch-source">from: {p.source}</div>{/if}
                    </td>
                    <td>{p.reverted ? `reverted (${p.revertedBy})` : "applied"}</td>
                    <td>
                      {#if !p.reverted}
                        <button
                          type="button"
                          class="btn btn-apply"
                          disabled={busy}
                          onclick={() => change("revert", json({ sha: p.sha }))}>Revert</button
                        >
                      {/if}
                    </td>
                  </tr>
                {/each}
              </tbody>
            </table>
            {#if confirmReset}
              <div class="patch-row">
                <span>Remove all patches? Migrations they ran stay in the database.</span>
                <button type="button" class="btn btn-delete" disabled={busy} onclick={() => change("reset")}
                  >Remove all</button
                >
                <button type="button" class="btn btn-neutral" onclick={() => (confirmReset = false)}>Cancel</button>
              </div>
            {:else}
              <button
                type="button"
                class="btn btn-delete"
                disabled={busy || info.patches.length === 0}
                onclick={() => (confirmReset = true)}>Remove all patches ({applied} applied)</button
              >
            {/if}
          {/if}

          <h3 class="patch-heading">Patch feed</h3>
          <DataState
            loading={feedLoading}
            error={feedError}
            empty={!feed}
            emptyText="The patch feed has not been read."
            failedText="The patch feed could not be read."
            onRetry={loadFeed}
          >
            <p class="patch-muted">
              Fixes the maintainers published for ELN {feed.eln}{feed.notPublished ? "" : ` (index of ${(feed.generated || "")
                .slice(0, 16)
                .replace("T", " ")})`}. A patch is indented under the patches it requires; applying it applies those
              first, after one snapshot.
            </p>
            {#if feed.notPublished || feed.lines.length === 0}
              <p>No patches available for ELN {feed.eln}.</p>
            {:else}
              <table class="patch-table" aria-label="Patch feed">
                <tbody>
                  {#each feed.lines as l, i (l.entry.id + "-" + l.depth + "-" + i)}
                    <tr>
                      <td style="padding-left: {6 + l.depth * 18}px">
                        <code>{l.entry.id} v{l.entry.version}</code>
                        <div>{l.entry.subject}</div>
                        {#if l.entry.advisory}<div class="patch-muted">{l.entry.advisory}</div>{/if}
                      </td>
                      <td class:patch-critical={l.chainSeverity === "critical"}>
                        {l.chainSeverity}{l.chainSeverity !== l.entry.severity ? " (via a patch that requires it)" : ""}
                      </td>
                      <td>
                        {l.status}{l.upgrade && l.offered ? ` (v${l.applied} applied)` : ""}{l.replaces?.length &&
                        l.offered
                          ? ` (replaces ${l.replaces.join(", ")})`
                          : ""}
                      </td>
                      <td>
                        {#if l.offered}
                          <button
                            type="button"
                            class="btn btn-apply"
                            disabled={busy}
                            aria-label={`Apply ${l.entry.id}`}
                            onclick={() => applyFeed(l.entry.id)}>{l.upgrade ? "Upgrade" : "Apply"}</button
                          >
                        {/if}
                      </td>
                    </tr>
                  {/each}
                </tbody>
              </table>
            {/if}
            {#if feed.localPatches?.length}
              <p class="patch-note">
                {feed.instance} has {feed.localPatches.length} local patch(es) — check compatibility yourself before
                applying feed patches.
              </p>
            {/if}
          </DataState>

          <h3 class="patch-heading">Add patches</h3>
          <div class="patch-row" role="radiogroup" aria-label="Add patches from">
            <label><input type="radio" bind:group={mode} value="upload" /> Upload files</label>
            <label><input type="radio" bind:group={mode} value="path" /> File or folder on the host</label>
            <label title={info.airgapped ? "Air-gapped: the container can't fetch from a repository" : ""}>
              <input type="radio" bind:group={mode} value="repo" disabled={info.airgapped} /> Commits of a repository
            </label>
          </div>
          {#if mode === "upload"}
            <div class="form-group">
              <label for="patch-files"><code>git format-patch</code> files (several: all *.patch, applied in name order)</label>
              <FileField id="patch-files" multiple accept=".patch,.diff" chosen={files.map((f) => f.name).join(", ")} onfiles={(chosen) => (files = chosen)} />
            </div>
          {:else if mode === "path"}
            <div class="form-group">
              <label for="patch-path">Path on the host (a file, or a folder whose *.patch files are applied)</label>
              <input id="patch-path" type="text" bind:value={hostPath} placeholder="/path/to/fixes" />
            </div>
          {:else}
            <div class="form-group">
              <label for="patch-repo">Repository URL</label>
              <input id="patch-repo" type="text" bind:value={repoUrl} placeholder="https://…/chemotion_ELN.git" />
              <label for="patch-shas">Full commit SHAs (40 characters, separated by spaces)</label>
              <input id="patch-shas" type="text" bind:value={shas} />
            </div>
          {/if}
          <button type="button" class="btn btn-apply" disabled={busy} onclick={() => add()}>Add</button>
        {/if}
        </DataState>

        {#if pending}
          <div class="patch-confirm" role="alertdialog" aria-label="Confirm the patch change">
            {#each pending.confirm as c (c.kind)}
              <p>{c.message}</p>
              {#if c.items?.length}
                <ul>
                  {#each c.items as item (item)}<li><code>{item}</code></li>{/each}
                </ul>
              {/if}
            {/each}
            {#if pending.plan.length}<pre class="patch-output">{pending.plan.join("\n")}</pre>{/if}
            <div class="patch-row">
              <button type="button" class="btn btn-apply" disabled={busy} onclick={agree}>Go on</button>
              <button type="button" class="btn btn-neutral" onclick={() => (pending = null)}>Cancel</button>
            </div>
          </div>
        {/if}
        {#if error}<p class="patch-error">{error}</p>{/if}
        {#if output}<pre class="patch-output">{output}</pre>{/if}
        {#if restartOffered}
          <div class="patch-row">
            <span>The change takes effect when eln and worker restart (several minutes).</span>
            <button type="button" class="btn btn-start" disabled={busy} onclick={restart}>Restart eln and worker now</button>
          </div>
        {:else if output && !error && info && !info.running}
          <p class="patch-muted">The instance is stopped: the change takes effect at its next start.</p>
        {/if}
        {#if restartDone}<p>{restartDone}</p>{/if}
      </div>
      <div class="modal-footer">
        <button type="button" class="btn btn-neutral" onclick={() => onclose?.()}>Close</button>
      </div>
    </div>
  </div>
{/if}

<style>
  .patch-muted {
    color: var(--text-muted);
    font-size: 13px;
  }
  .patch-source {
    font-size: 12px;
    word-break: break-all;
  }
  .patch-error {
    color: var(--danger-color, #e53e3e);
  }
  .patch-table {
    width: 100%;
    border-collapse: collapse;
    font-size: 13px;
  }
  .patch-table th,
  .patch-table td {
    text-align: left;
    padding: 6px;
    border-bottom: 1px solid var(--border-color);
    vertical-align: top;
  }
  .patch-reverted td {
    color: var(--text-muted);
  }
  .patch-row {
    display: flex;
    gap: 10px;
    align-items: center;
    flex-wrap: wrap;
    margin: 8px 0;
  }
  .patch-badge {
    display: inline-block;
    margin-left: 6px;
    padding: 0 6px;
    border: 1px solid var(--border-color);
    border-radius: 8px;
    font-size: 11px;
    color: var(--text-muted);
  }
  .patch-critical {
    color: var(--danger-color, #e53e3e);
    font-weight: bold;
  }
  .patch-note {
    font-size: 13px;
    color: var(--warning-color, #b7791f);
  }
  .patch-confirm {
    border: 1px solid var(--border-color);
    border-radius: 4px;
    padding: 8px 12px;
    margin: 10px 0;
    background: var(--bg-tertiary);
  }
  .patch-heading {
    margin: 16px 0 6px;
    font-size: 15px;
  }
  .patch-output {
    background: var(--bg-tertiary);
    border: 1px solid var(--border-color);
    border-radius: 4px;
    padding: 8px;
    font-size: 12px;
    white-space: pre-wrap;
    max-height: 220px;
    overflow: auto;
  }
</style>
