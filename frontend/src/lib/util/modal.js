// modal: a Svelte action for the card of every modal dialog. It makes the
// card a dialog for assistive technology (role, aria-modal, labelled by its
// first heading), moves the focus into it when it opens, keeps Tab inside it,
// and gives the focus back to what opened it when it closes. Escape and the
// close button stay with the modal's own code.
let titleCount = 0;

const FOCUSABLE = 'a[href], button, input, select, textarea, [tabindex]:not([tabindex="-1"])';

// focusables are the controls of the card that can take the focus now.
function focusables(node) {
  return [...node.querySelectorAll(FOCUSABLE)].filter(
    (el) => !el.disabled && el.getAttribute("tabindex") !== "-1" && el.getClientRects().length > 0
  );
}

export function modal(node) {
  const opener = document.activeElement;
  node.setAttribute("role", "dialog");
  node.setAttribute("aria-modal", "true");
  const title = node.querySelector("h1, h2, h3");
  if (title) {
    if (!title.id) title.id = `modal-title-${++titleCount}`;
    node.setAttribute("aria-labelledby", title.id);
  }
  if (!node.hasAttribute("tabindex")) node.setAttribute("tabindex", "-1");

  // the first control that is not the close button or an (i) (whose Escape
  // only hides its tooltip); the card itself when there is none
  const controls = focusables(node);
  (controls.find((el) => !el.classList.contains("modal-close") && !el.classList.contains("infotip-btn")) || controls[0] || node).focus();

  function onKeydown(event) {
    if (event.key !== "Tab") return;
    const items = focusables(node);
    if (items.length === 0) {
      event.preventDefault();
      node.focus();
      return;
    }
    const first = items[0];
    const last = items[items.length - 1];
    const active = document.activeElement;
    if (!node.contains(active) || active === node) {
      event.preventDefault();
      (event.shiftKey ? last : first).focus();
    } else if (event.shiftKey && active === first) {
      event.preventDefault();
      last.focus();
    } else if (!event.shiftKey && active === last) {
      event.preventDefault();
      first.focus();
    }
  }
  node.addEventListener("keydown", onKeydown);

  return {
    destroy() {
      node.removeEventListener("keydown", onKeydown);
      if (opener && opener !== document.body && document.contains(opener) && typeof opener.focus === "function") opener.focus();
    }
  };
}
