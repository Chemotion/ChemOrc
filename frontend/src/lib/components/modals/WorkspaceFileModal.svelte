<script>
  import { modal } from "../../util/modal.js";
  import YamlEditor from "../YamlEditor.svelte";
  import DataState from "../DataState.svelte";

  let { workspace, loading = false } = $props();

  let isYaml = $derived(
    workspace.selectedWorkspaceFilePath.endsWith(".yml") || workspace.selectedWorkspaceFilePath.endsWith(".yaml")
  );
</script>

{#if workspace.showWorkspaceFileModal}
  <div class="modal-backdrop">
    <div
      class="modal-card" use:modal
      style="max-width: 850px; width: 90%; height: 80vh; display: flex; flex-direction: column;"
    >
      <div class="modal-header">
        <h2>View (and Edit) Workspace File: {workspace.selectedWorkspaceFilePath}</h2>
        <button
          class="modal-close" aria-label="Close dialog"
          disabled={workspace.workspaceFileEditing}
          onclick={() => workspace.closeWorkspaceFileModal()}
        >&times;</button>
      </div>
      <div
        class="modal-body"
        style="flex-grow: 1; display: flex; flex-direction: column; min-height: 0; padding: 20px;"
      >
        <DataState
          loading={workspace.fileLoading}
          error={workspace.fileError}
          empty={!workspace.fileLoaded}
          emptyText="The file has not been read."
          failedText="The file could not be read."
          onRetry={() => workspace.openWorkspaceFile(workspace.selectedWorkspaceFilePath)}
        >
          {#if workspace.readOnlyReason}
            <div class="alert alert-warning" role="note" data-testid="readonly-file-note" style="font-size: 14px;">
              {workspace.readOnlyReason}
            </div>
          {/if}
          {#if workspace.secretInstruction}
            <div class="alert alert-warning" role="note" data-testid="secret-file-note" style="font-size: 14px;">
              {workspace.secretInstruction}
            </div>
          {:else if isYaml}
            <div style="flex-grow: 1; min-height: 0; display: flex; flex-direction: column; height: 100%;">
              <YamlEditor
                bind:value={workspace.selectedWorkspaceFileContent}
                readonly={!workspace.workspaceFileEditing}
                placeholder="File content..."
              />
            </div>
          {:else}
            <textarea
              bind:value={workspace.selectedWorkspaceFileContent}
              readonly={!workspace.workspaceFileEditing}
              style="width: 100%; flex-grow: 1; font-family: monospace; font-size: 13px; background-color: var(--bg-primary); color: var(--text-main); border: 1px solid var(--border-color); border-radius: var(--radius-md); padding: 12px; resize: none;"
              placeholder="File content..."
            ></textarea>
          {/if}
        </DataState>
      </div>
      <div
        class="modal-footer"
        style="display: flex; justify-content: space-between; align-items: center; width: 100%;"
      >
        {#if !workspace.workspaceFileEditing}
          <button
            type="button"
            class="btn btn-neutral"
            id="btn-edit-workspace-file"
            disabled={!workspace.fileLoaded || !!workspace.secretInstruction || !!workspace.readOnlyReason}
            onclick={() => (workspace.workspaceFileEditing = true)}>Edit</button
          >
          <button
            type="button"
            class="btn btn-neutral"
            disabled={!workspace.fileLoaded || !!workspace.secretInstruction || workspace.fileIsBinary}
            onclick={() => workspace.downloadWorkspaceFile()}>Download File</button
          >
        {:else}
          <button
            type="button"
            class="btn btn-neutral"
            onclick={() => workspace.discardWorkspaceFileChanges()}>Discard Changes</button
          >
          <button
            type="button"
            class="btn btn-save"
            disabled={loading}
            onclick={() => workspace.saveWorkspaceFile()}>Save Changes</button
          >
        {/if}
      </div>
    </div>
  </div>
{/if}
