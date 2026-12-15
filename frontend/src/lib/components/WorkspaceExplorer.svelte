<script>
  import { createEventDispatcher } from "svelte";
  import { errorText } from "../util/http-error.js";
  import { workspaceFilesError, workspaceFilesLoaded } from "../state/app-state.js";
  import DataState from "./DataState.svelte";

  const dispatch = createEventDispatcher();

  export let workspaceFiles = [];
  export let workspaceFilesLoading = false;
  export let BACKEND_URL = "";
  export let loading = false;

  let expandedFolders = {};
  let fileInput;
  let uploadTargetInstance = "";
  let uploadTargetFolder = "";

  function toggleFolder(path) {
    expandedFolders[path] = !expandedFolders[path];
    expandedFolders = { ...expandedFolders };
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

    dispatch("uploadStart");

    const destPath = uploadTargetFolder ? `${uploadTargetFolder}/${file.name}` : file.name;
    const formData = new FormData();
    formData.append("file", file);
    formData.append("destPath", destPath);

    try {
      const res = await fetch(`${BACKEND_URL}/api/instances/${uploadTargetInstance}/copy/in`, {
        method: "POST",
        body: formData
      });
      const data = await res.json();
      if (res.ok) {
        dispatch("uploadSuccess", { message: data.message || "File uploaded successfully." });
      } else {
        // on a 409 the fetch wrapper shows the busy message: no text here, but the
        // event still ends the upload
        dispatch("uploadError", { error: res.status === 409 ? "" : errorText(data, "Failed to upload file.") });
      }
    } catch (e) {
      dispatch("uploadError", { error: "Upload failed: " + e.message });
    } finally {
      event.target.value = "";
    }
  }

  function triggerDownload(instanceName, fileRelPath) {
    const url = `${BACKEND_URL}/api/instances/${instanceName}/copy/out?srcPath=${encodeURIComponent(fileRelPath)}`;
    window.open(url, "_blank", "noopener,noreferrer");
  }

  function openFile(path) {
    dispatch("openFile", { path });
  }
</script>

<div class="page-layout" style="display: flex; flex-direction: column; gap: 16px;">
  <h2 style="margin: 0; font-size: 24px; font-weight: 600;">Workspace File Explorer</h2>
  <p style="margin: 0; font-size: 14px; color: var(--text-muted);">
    chemOrc's working folder: its configuration, its log and each instance's folder. Open a file to view or edit it;
    upload into or download from an instance's folder with the arrows.
  </p>
  <input
    type="file"
    bind:this={fileInput}
    on:change={handleFileUpload}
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
      onRetry={() => dispatch("retry")}
    >
      <div style="font-family: var(--font-body); font-size: 13px; display: flex; flex-direction: column; gap: 4px;">
        {#each workspaceFiles as file}
          {#if isPathVisible(file.path, expandedFolders)}
            {@const parts = file.path.split("/")}
            {@const depth = parts.length - 1}
            {@const name = parts[parts.length - 1]}
            <div
              class="explorer-item"
              role="button"
              tabindex="0"
              style="padding-left: {12 + depth * 16}px; display: flex; align-items: center; gap: 8px; width: 100%; color: inherit; text-align: left; cursor: pointer; padding-top: 4px; padding-bottom: 4px; border-radius: 4px;"
              on:click={() => file.isDir ? toggleFolder(file.path) : openFile(file.path)}
              on:keydown={(e) => {
                if (e.key === "Enter" || e.key === " ") {
                  e.preventDefault();
                  if (file.isDir) {
                    toggleFolder(file.path);
                  } else {
                    openFile(file.path);
                  }
                }
              }}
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
              {#if file.instance}
                <div style="{file.isDir ? 'margin-left: auto;' : ''} display: flex; align-items: center; gap: 6px;" class="explorer-actions">
                  {#if file.isDir}
                    <button
                      type="button"
                      class="btn-action"
                      title="Upload file to this folder"
                      disabled={loading}
                      on:click|stopPropagation={() => triggerUpload(file.instance, parts.slice(2).join("/"))}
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
                      on:click|stopPropagation={() => triggerDownload(file.instance, parts.slice(2).join("/"))}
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
