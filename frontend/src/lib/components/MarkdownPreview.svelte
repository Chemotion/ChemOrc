<script>
  // Shows a Markdown text (util/markdown.js reads it). Pictures are named, not
  // loaded: the page asks no other server for anything.
  import { parseMarkdown } from "../util/markdown.js";

  let { text = "" } = $props();
  const blocks = $derived(parseMarkdown(text));
</script>

{#snippet inline(nodes)}
  {#each nodes as node}{#if node.type === "text"}{node.text}{:else if node.type === "code"}<code>{node.text}</code
      >{:else if node.type === "strong"}<strong>{@render inline(node.inline)}</strong
      >{:else if node.type === "em"}<em>{@render inline(node.inline)}</em
      >{:else if node.type === "link" && node.href}<a href={node.href} target="_blank" rel="noopener noreferrer">{@render inline(node.inline)}</a
      >{:else if node.type === "link"}<u>{@render inline(node.inline)}</u
      >{:else if node.type === "image"}<span class="empty-hint">[Picture{node.text ? `: ${node.text}` : ""}]</span
      >{:else if node.type === "break"}<br />{/if}{/each}
{/snippet}

{#snippet show(list)}
  {#each list as block}
    {#if block.type === "heading"}
      <svelte:element this={`h${block.level}`}>{@render inline(block.inline)}</svelte:element>
    {:else if block.type === "paragraph"}
      <p>{@render inline(block.inline)}</p>
    {:else if block.type === "list"}
      <svelte:element this={block.ordered ? "ol" : "ul"} start={block.ordered && block.start !== 1 ? block.start : undefined}>
        {#each block.items as item}
          <li>
            {#if item.length === 1 && item[0].type === "paragraph"}{@render inline(item[0].inline)}{:else}{@render show(item)}{/if}
          </li>
        {/each}
      </svelte:element>
    {:else if block.type === "quote"}
      <blockquote>{@render show(block.blocks)}</blockquote>
    {:else if block.type === "code"}
      <pre>{block.text}</pre>
    {:else if block.type === "rule"}
      <hr />
    {/if}
  {/each}
{/snippet}

<div class="markdown-preview">{@render show(blocks)}</div>

<style>
  .markdown-preview {
    overflow-wrap: anywhere;
  }
  .markdown-preview :global(ul),
  .markdown-preview :global(ol) {
    padding-left: 24px;
  }
  .markdown-preview :global(blockquote) {
    margin-left: 0;
    padding-left: 12px;
    border-left: 3px solid var(--border-color);
  }
  .markdown-preview :global(pre) {
    white-space: pre-wrap;
  }
</style>
