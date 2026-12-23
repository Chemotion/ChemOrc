<script>
  // The Plugins page's card of one web tool (createWebTool): its status, the
  // button that opens it, its port, its own settings (children), and start
  // and stop. blockedReason: why it can't be set up now (the card stays, its
  // buttons wait).
  import { loading } from "../state/app-state.js";
  import OpenToolButton from "./OpenToolButton.svelte";
  import PluginBadge from "./PluginBadge.svelte";
  import DataState from "./DataState.svelte";

  let { tool, id, heading, about = "", note = "", blockedReason = "", children } = $props();
</script>

<section class="panel" style="padding: 20px;" aria-labelledby="{id}-title" data-testid="plugin-{id}">
  <div class="panel-header wrap-row" style="margin-bottom: 16px; border-bottom: 1px solid var(--border-color, #2d3748); padding-bottom: 10px; display: flex; justify-content: space-between; align-items: center;">
    <h4 id="{id}-title" style="margin: 0; font-size: 16px; font-weight: 600;">{heading} <PluginBadge /></h4>
    <span style="display: flex; align-items: center; gap: 10px;">
      <OpenToolButton href={tool.url} label="Open {tool.title}" running={tool.running} reason="{tool.title} is not running. Start it first." />
      <span class="badge" style="font-size: 12px; padding: 4px 10px; border-radius: 12px; background-color: {tool.running ? 'var(--color-success, #48bb78)' : 'var(--color-danger, #e53e3e)'}; color: white;">
        {tool.status === "Unknown" && tool.statusLoading ? "Loading…" : tool.status}
      </span>
    </span>
  </div>
  <DataState error={tool.statusError} failedText="The status could not be read." onRetry={() => tool.fetchStatus()} />

  <div style="display: flex; flex-direction: column; gap: 16px;">
    {#if about}<p style="font-size: 13px; margin: 0; color: var(--text-secondary, #a0aec0);">{about}</p>{/if}
    <div class="form-group">
      <label for="{id}-port" style="font-size: 14px;">{tool.title} Port</label>
      <input
        id="{id}-port"
        type="number"
        bind:value={tool.port}
        style="width: 100%; padding: 8px; border-radius: 4px; background: var(--bg-tertiary, #2d3748); border: 1px solid var(--border-color, #4a5568); color: var(--text-color, #fff);"
        disabled={$loading}
      />
    </div>

    {#if children}
      <div style="border-top: 1px solid var(--border-color, #2d3748); padding-top: 12px;">{@render children()}</div>
    {/if}
    {#if note}<p style="font-size: 13px; margin: 0; color: var(--text-secondary, #a0aec0);">{note}</p>{/if}
    {#if blockedReason}<p class="blocked-reason" style="font-size: 13px; margin: 0;" data-testid="{id}-blocked">{blockedReason}</p>{/if}

    <div style="display: flex; gap: 12px; margin-top: 12px;">
      <button class="btn btn-save" style="flex: 1;" disabled={$loading || !!blockedReason} title={blockedReason || undefined} onclick={() => tool.save()}>Save Configuration</button>
      {#if tool.running}
        <button class="btn btn-stop" style="flex: 1;" disabled={$loading} onclick={() => tool.stop()}
          ><span class="btn-glyph" aria-hidden="true">■</span>Stop {tool.title}
        </button>
      {:else}
        <button
          class="btn btn-start"
          style="flex: 1;"
          disabled={$loading || !tool.configured || !!blockedReason}
          title={blockedReason || (tool.configured ? undefined : "Save the configuration first")}
          onclick={() => tool.start()}
          ><span class="btn-glyph" aria-hidden="true">▶</span>Start {tool.title}
        </button>
      {/if}
    </div>
  </div>
</section>
