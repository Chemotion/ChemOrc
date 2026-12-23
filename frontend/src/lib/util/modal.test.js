import { describe, it, expect, beforeEach } from "vitest";
import { modal } from "./modal.js";

// a card as the dashboard builds them: a header with the title and the close
// button, a body, a footer
function card() {
  const opener = document.createElement("button");
  opener.textContent = "open";
  document.body.append(opener);
  opener.focus();
  const node = document.createElement("div");
  node.innerHTML = `<div class="modal-header"><h2>Confirm Reset</h2><button class="modal-close">x</button></div>
    <div class="modal-body"><input id="in"></div>
    <div class="modal-footer"><button id="cancel">Cancel</button><button id="go">Go</button></div>`;
  document.body.append(node);
  // jsdom has no layout: make every control count as shown
  node.querySelectorAll("*").forEach((el) => (el.getClientRects = () => [1]));
  return { opener, node };
}

describe("the modal action", () => {
  beforeEach(() => (document.body.innerHTML = ""));

  it("makes the card a dialog named by its heading, and moves the focus in", () => {
    const { node } = card();
    modal(node);
    expect(node.getAttribute("role")).toBe("dialog");
    expect(node.getAttribute("aria-modal")).toBe("true");
    const heading = node.querySelector("h2");
    expect(node.getAttribute("aria-labelledby")).toBe(heading.id);
    expect(document.activeElement.id).toBe("in");
  });

  it("does not start the focus on an (i), whose Escape only hides its tooltip", () => {
    const { node } = card();
    node.querySelector(".modal-body").insertAdjacentHTML("afterbegin", '<button class="infotip-btn">i</button>');
    node.querySelectorAll("*").forEach((el) => (el.getClientRects = () => [1]));
    modal(node);
    expect(document.activeElement.id).toBe("in");
  });

  it("keeps Tab inside, both ways round", () => {
    const { node } = card();
    modal(node);
    const go = node.querySelector("#go");
    go.focus();
    const tab = new KeyboardEvent("keydown", { key: "Tab", bubbles: true, cancelable: true });
    go.dispatchEvent(tab);
    expect(tab.defaultPrevented).toBe(true);
    expect(document.activeElement).toBe(node.querySelector(".modal-close"));
    const back = new KeyboardEvent("keydown", { key: "Tab", shiftKey: true, bubbles: true, cancelable: true });
    node.querySelector(".modal-close").dispatchEvent(back);
    expect(document.activeElement).toBe(go);
    // in the middle, the browser moves the focus
    node.querySelector("#in").focus();
    const middle = new KeyboardEvent("keydown", { key: "Tab", bubbles: true, cancelable: true });
    node.querySelector("#in").dispatchEvent(middle);
    expect(middle.defaultPrevented).toBe(false);
  });

  it("gives the focus back to what opened it when it closes", () => {
    const { opener, node } = card();
    const action = modal(node);
    expect(document.activeElement).not.toBe(opener);
    action.destroy();
    expect(document.activeElement).toBe(opener);
  });
});
