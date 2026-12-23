<script module>
  let next = 0;

  const EDGE = 8; // px kept free between a tooltip and the window's edge

  // tipPosition is where a tooltip of the size tip goes for a button at the
  // rectangle button: under it, or above it when there is no room below,
  // and always inside a window of the size view.
  export function tipPosition(button, tip, view) {
    const within = (at, size, room) => Math.max(EDGE, Math.min(at, room - size - EDGE));
    const below = button.bottom + 8;
    const above = button.top - 8 - tip.height;
    const top = below + tip.height > view.height - EDGE && above >= EDGE ? above : below;
    return { left: within(button.left - 6, tip.width, view.width), top: within(top, tip.height, view.height) };
  }
</script>

<script>
  // An (i) button whose tooltip explains a control in full. The tooltip
  // shows on hover and on keyboard focus, is tied to the button by
  // aria-describedby (screen readers read it with the button), and Escape
  // hides it until the pointer or focus leaves. As a popover it lies above
  // everything, so that no panel or dialog cuts it off.
  let { text, label } = $props();

  const id = `infotip-${++next}`;
  let dismissed = $state(false);
  let hovered = $state(false);
  let focused = $state(false);
  let button = $state();
  let tip = $state();
  let at = $state({ left: 0, top: 0 });
  const open = $derived((hovered || focused) && !dismissed);

  function place() {
    at = tipPosition(button.getBoundingClientRect(), tip.getBoundingClientRect(), {
      width: document.documentElement.clientWidth,
      height: window.innerHeight
    });
  }

  $effect(() => {
    if (!open) return;
    const shown = tip;
    shown.showPopover?.();
    place();
    window.addEventListener("scroll", place, true);
    window.addEventListener("resize", place);
    return () => {
      window.removeEventListener("scroll", place, true);
      window.removeEventListener("resize", place);
      if (shown.isConnected) shown.hidePopover?.();
    };
  });
</script>

<span
  class="infotip"
  role="presentation"
  onmouseenter={() => (hovered = true)}
  onmouseleave={() => {
    hovered = false;
    dismissed = false;
  }}
>
  <button
    type="button"
    bind:this={button}
    class="infotip-btn"
    aria-label={`About ${label}`}
    aria-describedby={id}
    onkeydown={(e) => {
      if (e.key === "Escape" && !dismissed) {
        dismissed = true;
        e.stopPropagation();
      }
    }}
    onfocus={(e) => (focused = e.currentTarget.matches(":focus-visible"))}
    onblur={() => {
      focused = false;
      dismissed = false;
    }}>i</button
  >
  <span
    bind:this={tip}
    class="infotip-text"
    class:open
    role="tooltip"
    popover="manual"
    {id}
    style:left={`${at.left}px`}
    style:top={`${at.top}px`}>{text}</span
  >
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
    position: fixed;
    inset: auto;
    z-index: 50;
    box-sizing: border-box;
    margin: 0;
    width: max-content;
    max-width: min(360px, calc(100vw - 16px));
    max-height: calc(100vh - 16px);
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
  .infotip-text.open {
    visibility: visible;
    opacity: 1;
  }
</style>
