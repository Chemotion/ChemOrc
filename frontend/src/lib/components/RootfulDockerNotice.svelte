<script>
  import { readJSON } from "../util/http-error.js";
  // The system details' warning of a Docker engine that runs as root on this
  // machine: root in a container is root on the machine. It shows nothing
  // for rootless engines and Docker Desktop. Where the risk is accepted it
  // says so, with the link to Docker's rootless guide, and the box takes the
  // acceptance back; the CLI's --accept-rootful-docker is the same setting.
  let { backendUrl = "" } = $props();

  let state = $state(null);
  let error = $state("");

  async function read() {
    try {
      const res = await fetch(`${backendUrl}/api/system/rootful-docker`);
      if (res.ok) state = await readJSON(res);
    } catch (e) {
      console.error(e);
    }
  }

  async function accept(accepted) {
    error = "";
    try {
      const res = await fetch(`${backendUrl}/api/system/rootful-docker`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ accepted }),
      });
      if (!res.ok) {
        error = "The setting could not be saved.";
        return;
      }
      state = await readJSON(res);
    } catch (e) {
      console.error(e);
      error = "The setting could not be saved.";
    }
  }

  $effect(() => {
    read();
  });
</script>

{#if state?.rootful}
  <div class="rail-diag rootful-docker" data-testid="rootful-docker">
    <div class="rail-diag-row failed" role={state.accepted ? "status" : "alert"}>
      <span class="k">{state.accepted ? state.warning : state.risk}</span>
      <a href={state.guideUrl} target="_blank" rel="noopener noreferrer">Docker's rootless guide</a>
    </div>
    <label class="rail-diag-row">
      <input type="checkbox" checked={state.accepted} onchange={(e) => accept(e.currentTarget.checked)} />
      <span class="k">I understand the risk</span>
    </label>
    {#if error}
      <div class="rail-diag-row failed" role="alert"><span class="k">{error}</span></div>
    {/if}
  </div>
{/if}
