<script>
  import Lede from "./Lede.svelte";
  import { errorText, isBusyAnswer, readJSON } from "../util/http-error.js";
  import { workspaceFilesError, workspaceFilesLoaded } from "../state/app-state.js";
  import DataState from "./DataState.svelte";
  import { apiFetch, instancePath, serverUrl } from "../state/api.js";

  let {
    workspaceFiles = [],
    workspaceFilesLoading = false,
    loading = false,
    onUploadStart,
    onUploadSuccess,
    onUploadError,
    onOpenFile,
    onretry
  } = $props();

  let expandedFolders = $state({});
  let fileInput;
  let uploadTargetInstance = "";
  let uploadTargetFolder = "";

  function toggleFolder(path) {
    expandedFolders[path] = !expandedFolders[path];
  }

  function isPathVisible(path, expanded) {
    const parts = path.split("/");
    if (parts.length === 1) return true;
    let currentPath = "";
    for (let i = 0; i < parts.length - 1; i++) {
      currentPath = currentPath ? `${currentPath}/${parts[i]}` : parts[i];
      if (!expanded[currentPath]) {
        return false;
      }
    }
    return true;
  }

  function triggerUpload(instanceName, folderRelPath) {
    uploadTargetInstance = instanceName;
    uploadTargetFolder = folderRelPath;
    if (fileInput) {
      fileInput.click();
    }
  }

  async function handleFileUpload(event) {
    const file = event.target.files[0];
    if (!file) return;

    onUploadStart?.();

    const destPath = uploadTargetFolder ? `${uploadTargetFolder}/${file.name}` : file.name;
    const formData = new FormData();
    formData.append("file", file);
    formData.append("destPath", destPath);

    try {
      const res = await apiFetch(instancePath(uploadTargetInstance, "copy", "in"), {
        method: "POST",
        body: formData
      });
      const data = await readJSON(res);
      if (res.ok) {
        onUploadSuccess?.(data.message || "File uploaded successfully.");
      } else {
        // on a 409 the API client shows the busy message: no text here, but the
        // callback still ends the upload
        onUploadError?.(res.status === 409 && isBusyAnswer(data) ? "" : errorText(data, "Failed to upload file."));
      }
    } catch (e) {
      onUploadError?.("Upload failed: " + e.message);
    } finally {
      event.target.value = "";
    }
  }

  function triggerDownload(instanceName, fileRelPath) {
    const url = serverUrl(`${instancePath(instanceName, "copy", "out")}?srcPath=${encodeURIComponent(fileRelPath)}`);
    window.open(url, "_blank", "noopener,noreferrer");
  }

  function openFile(path) {
    onOpenFile?.(path);
  }
</script>

<div class="page-layout" style="display: flex; flex-direction: column; gap: 16px;">
  <h2 style="margin: 0; font-size: 24px; font-weight: 600;">Workspace File Explorer</h2>
  <Lede short="chemOrc's working folder." full="chemOrc's working folder: its configuration, its log and each instance's folder. Open a file to view or edit it; upload into or download from an instance's folder with the arrows." label="The working folder" style="margin: 0; font-size: 14px; color: var(--text-muted);" />
  <input
    type="file"
    bind:this={fileInput}
    onchange={handleFileUpload}
    style="display: none;"
  />
  <div
    class="workspace-explorer-card"
    style="background-color: var(--bg-secondary); border: 1px solid var(--border-color); border-radius: var(--radius-md); padding: 16px; max-height: calc(100vh - 260px); min-height: 240px; overflow-y: auto;"
  >
    <DataState
      loading={workspaceFilesLoading || (!$workspaceFilesLoaded && !$workspaceFilesError)}
      error={$workspaceFilesError}
      empty={workspaceFiles.length === 0}
      emptyText="No files found."
      failedText="The files could not be listed."
      onRetry={() => onretry?.()}
    >
      <div style="font-family: var(--font-body); font-size: 13px; display: flex; flex-direction: column; gap: 4px;">
        {#each workspaceFiles as file}
          {#if isPathVisible(file.path, expandedFolders)}
            {@const parts = file.path.split("/")}
            {@const depth = parts.length - 1}
            {@const name = parts[parts.length - 1]}
            <div class="explorer-row" style="padding-left: {12 + depth * 16}px; display: flex; align-items: center; gap: 8px; width: 100%; padding-top: 4px; padding-bottom: 4px; border-radius: 4px;">
            <button
              type="button"
              class="explorer-item"
              style="display: flex; align-items: center; gap: 8px; flex: 1; min-width: 0; background: none; border: none; padding: 0; font: inherit; color: inherit; text-align: left; cursor: pointer;"
              onclick={() => file.isDir ? toggleFolder(file.path) : openFile(file.path)}
            >
              {#if file.isDir}
                <span style="font-size: 14px; line-height: 1; user-select: none;">
                  {expandedFolders[file.path] ? "📂" : "📁"}
                </span>
              {:else if file.secret}
                <span style="font-size: 14px; line-height: 1; user-select: none;" title="Holds a backup credential: open it to see how to read it in a terminal">🔒</span>
              {:else}
                <span style="font-size: 14px; line-height: 1; user-select: none;">📄</span>
              {/if}
              <span style="font-family: monospace; {file.isDir ? 'font-weight: 600;' : ''}">{name}</span>
              {#if !file.isDir}
                <span style="font-size: 10px; color: var(--text-muted); opacity: 0.6; margin-left: auto;">
                  {(file.size / 1024).toFixed(1)} KB
                </span>
              {/if}
            </button>
              {#if file.instance}
                <div style="{file.isDir ? 'margin-left: auto;' : ''} display: flex; align-items: center; gap: 6px;" class="explorer-actions">
                  {#if file.isDir}
                    <button
                      type="button"
                      class="btn-action"
                      title="Upload file to this folder"
                      disabled={loading}
                      onclick={(e) => {
                        e.stopPropagation();
                        triggerUpload(file.instance, parts.slice(2).join("/"));
                      }}
                      style="background: none; border: none; color: var(--text-dark); cursor: pointer; padding: 2px; display: flex; align-items: center; justify-content: center; border-radius: 3px;"
                    >
                      <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
                        <path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"></path>
                        <polyline points="17 8 12 3 7 8"></polyline>
                        <line x1="12" y1="3" x2="12" y2="15"></line>
                      </svg>
                    </button>
                  {:else if !file.secret}
                    <button
                      type="button"
                      class="btn-action"
                      title="Download file"
                      onclick={(e) => {
                        e.stopPropagation();
                        triggerDownload(file.instance, parts.slice(2).join("/"));
                      }}
                      style="background: none; border: none; color: var(--text-dark); cursor: pointer; padding: 2px; display: flex; align-items: center; justify-content: center; border-radius: 3px; margin-left: 6px;"
                    >
                      <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
                        <path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"></path>
                        <polyline points="7 10 12 15 17 10"></polyline>
                        <line x1="12" y1="15" x2="12" y2="3"></line>
                      </svg>
                    </button>
                  {/if}
                </div>
              {/if}
            </div>
          {/if}
        {/each}
      </div>
    </DataState>
  </div>
</div>
