<script>
  // The Logs page: the selected instance's service logs, then chemOrc's
  // own log (which needs no instance).
  import ServiceLogs from "../components/ServiceLogs.svelte";
  import ChemOrcLog from "../components/ChemOrcLog.svelte";
  import NoInstance from "../components/NoInstance.svelte";

  let { selectedInstance = "", services = [], service = $bindable("all"), reference = $bindable(""), BACKEND_URL = "", onNewInstance } = $props();
</script>

<div class="page-layout" style="display: flex; flex-direction: column; gap: 24px;">
  <h2 style="margin: 0; font-size: 24px; font-weight: 600;">Logs</h2>

  {#if selectedInstance}
    <ServiceLogs {selectedInstance} {services} {BACKEND_URL} bind:service />
  {:else}
    <NoInstance purpose="to read its service logs" {onNewInstance} />
  {/if}

  <ChemOrcLog {BACKEND_URL} {selectedInstance} bind:reference />
</div>
