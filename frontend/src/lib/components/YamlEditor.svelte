<script>
  export let value = "";
  export let readonly = false;
  export let placeholder = "Enter YAML configuration...";

  let textarea;
  let highlightPre;

  function syncScroll() {
    if (textarea && highlightPre) {
      highlightPre.scrollTop = textarea.scrollTop;
      highlightPre.scrollLeft = textarea.scrollLeft;
    }
  }

  function handleKeyDown(e) {
    if (readonly) return;
    if (e.key === "Tab") {
      e.preventDefault();
      const start = textarea.selectionStart;
      const end = textarea.selectionEnd;
      // Insert 2 spaces
      value = value.substring(0, start) + "  " + value.substring(end);
      // Wait for Svelte to update DOM, then position caret
      setTimeout(() => {
        if (textarea) textarea.selectionStart = textarea.selectionEnd = start + 2; // gone if closed meanwhile
      }, 0);
    }
  }

  function escapeHTML(str) {
    return str
      .replace(/&/g, "&amp;")
      .replace(/</g, "&lt;")
      .replace(/>/g, "&gt;");
  }

  function highlightYaml(code) {
    if (!code) return "";
    const lines = code.split("\n");
    const highlightedLines = lines.map(line => {
      // 1. Comment check
      if (line.trim().startsWith("#")) {
        return `<span class="yaml-comment">${escapeHTML(line)}</span>`;
      }

      let escaped = escapeHTML(line);
      let commentIndex = -1;
      let commentText = "";
      
      // Look for standard inline comment preceded by whitespace
      const commentMatch = escaped.match(/(?:\s|^)#(.*)/);
      if (commentMatch) {
        commentIndex = commentMatch.index;
        commentText = escaped.substring(commentIndex);
        escaped = escaped.substring(0, commentIndex);
      }

      // 2. Key-value pair check
      const keyMatch = escaped.match(/^(\s*-?\s*)([a-zA-Z0-9_\-\./\+]+)(\s*:)/);
      if (keyMatch) {
        const prefix = keyMatch[1];
        const key = keyMatch[2];
        const colon = keyMatch[3];
        const remainder = escaped.substring(keyMatch[0].length);

        const highlightedKey = `${prefix}<span class="yaml-key">${key}</span>${colon}`;
        let highlightedValue = remainder;
        const trimmedVal = remainder.trim();
        if (trimmedVal) {
          if ((trimmedVal.startsWith('"') && trimmedVal.endsWith('"')) ||
              (trimmedVal.startsWith("'") && trimmedVal.endsWith("'"))) {
            highlightedValue = remainder.replace(trimmedVal, () => `<span class="yaml-string">${trimmedVal}</span>`);
          } else if (trimmedVal === "true" || trimmedVal === "false" || trimmedVal === "null" || !isNaN(Number(trimmedVal))) {
            highlightedValue = remainder.replace(trimmedVal, () => `<span class="yaml-constant">${trimmedVal}</span>`);
          } else {
            highlightedValue = remainder.replace(trimmedVal, () => `<span class="yaml-value">${trimmedVal}</span>`);
          }
        }
        escaped = highlightedKey + highlightedValue;
      } else {
        // 3. Bullet list item check
        const listMatch = escaped.match(/^(\s*-\s+)(.*)/);
        if (listMatch) {
          const prefix = listMatch[1];
          const val = listMatch[2];
          let highlightedValue = val;
          const trimmedVal = val.trim();
          if (trimmedVal) {
            if ((trimmedVal.startsWith('"') && trimmedVal.endsWith('"')) ||
                (trimmedVal.startsWith("'") && trimmedVal.endsWith("'"))) {
              highlightedValue = val.replace(trimmedVal, () => `<span class="yaml-string">${trimmedVal}</span>`);
            } else if (trimmedVal === "true" || trimmedVal === "false" || trimmedVal === "null" || !isNaN(Number(trimmedVal))) {
              highlightedValue = val.replace(trimmedVal, () => `<span class="yaml-constant">${trimmedVal}</span>`);
            } else {
              highlightedValue = val.replace(trimmedVal, () => `<span class="yaml-value">${trimmedVal}</span>`);
            }
          }
          escaped = `<span class="yaml-bullet">${prefix}</span>` + highlightedValue;
        }
      }

      if (commentText) {
        escaped += `<span class="yaml-comment">${commentText}</span>`;
      }
      return escaped;
    });

    return highlightedLines.join("\n");
  }

  $: highlightedCode = highlightYaml(value);
</script>

<div class="yaml-editor-container">
  <pre bind:this={highlightPre} class="yaml-highlight-pre" aria-hidden="true"><code class="yaml-highlight-code">{@html highlightedCode}</code></pre>
  <textarea
    bind:this={textarea}
    class="yaml-textarea"
    bind:value={value}
    {readonly}
    {placeholder}
    on:scroll={syncScroll}
    on:keydown={handleKeyDown}
    spellcheck="false"
  ></textarea>
</div>

<style>
  .yaml-editor-container {
    position: relative;
    width: 100%;
    height: 100%;
    min-height: 250px;
    font-family: Consolas, Monaco, "Andale Mono", "Ubuntu Mono", monospace;
    font-size: 13px;
    line-height: 1.5;
    background-color: #121214;
    border: 1px solid var(--border-color, #2d3748);
    border-radius: 6px;
    overflow: hidden;
  }

  .yaml-highlight-pre,
  .yaml-textarea {
    position: absolute;
    top: 0;
    left: 0;
    width: 100%;
    height: 100%;
    margin: 0;
    padding: 16px;
    border: none;
    background: transparent;
    font-family: inherit;
    font-size: inherit;
    line-height: inherit;
    tab-size: 2;
    white-space: pre;
    word-wrap: normal;
    overflow: auto;
    box-sizing: border-box;
  }

  /* Make textarea transparent but keep caret visible */
  .yaml-textarea {
    color: transparent;
    caret-color: #f8fafc;
    resize: none;
    outline: none;
    z-index: 2;
  }

  .yaml-textarea:focus {
    border: none;
    outline: none;
  }

  /* Pre block stays underneath */
  .yaml-highlight-pre {
    color: #a9b1d6;
    z-index: 1;
    pointer-events: none;
  }

  .yaml-highlight-code {
    font-family: inherit;
    font-size: inherit;
    line-height: inherit;
  }
</style>
