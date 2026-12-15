<script module>
  let next = 0;
</script>

<script>
  // An (i) button whose tooltip explains a control in full. The tooltip
  // shows on hover and on keyboard focus, is tied to the button by
  // aria-describedby (screen readers read it with the button), and Escape
  // hides it until the pointer or focus leaves.
  let { text, label } = $props();

  const id = `infotip-${++next}`;
  let dismissed = $state(false);
</script>

<span
  class="infotip"
  class:dismissed
  role="presentation"
  onmouseleave={() => (dismissed = false)}
>
  <button
    type="button"
    class="infotip-btn"
    aria-label={`About ${label}`}
    aria-describedby={id}
    onkeydown={(e) => {
      if (e.key === "Escape" && !dismissed) {
        dismissed = true;
        e.stopPropagation();
      }
    }}
    onblur={() => (dismissed = false)}>i</button
  >
  <span class="infotip-text" role="tooltip" {id}>{text}</span>
</span>

<style>
  .infotip {
    position: relative;
    display: inline-flex;
    align-items: center;
  }
  .infotip-btn {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 17px;
    height: 17px;
    padding: 0;
    border-radius: 50%;
    border: 1px solid var(--dc-mut);
    background: transparent;
    color: var(--dc-ink2);
    font: italic 700 10.5px/1 Georgia, "Times New Roman", serif;
    cursor: help;
  }
  .infotip-btn:hover,
  .infotip-btn:focus-visible {
    border-color: var(--dc-accent);
    color: var(--dc-accent);
  }
  .infotip-btn:focus-visible {
    outline: 2px solid var(--dc-accent);
    outline-offset: 2px;
  }
  .infotip-text {
    position: absolute;
    z-index: 50;
    left: -6px;
    top: calc(100% + 8px);
    width: max-content;
    max-width: min(360px, 80vw);
    padding: 10px 12px;
    border-radius: 8px;
    border: 1px solid var(--dc-line);
    background: var(--dc-rail);
    color: var(--dc-ink);
    box-shadow: var(--shadow-lg);
    font: 400 12.5px/1.5 var(--font-body);
    font-style: normal;
    text-align: left;
    white-space: normal;
    visibility: hidden;
    opacity: 0;
    transition: opacity var(--transition-fast);
    pointer-events: none;
  }
  .infotip:hover .infotip-text,
  .infotip-btn:focus-visible + .infotip-text {
    visibility: visible;
    opacity: 1;
  }
  .infotip.dismissed .infotip-text {
    visibility: hidden;
    opacity: 0;
  }
</style>
