// ask: the dashboard's questions before something is done. They are shown by
// AskDialog.svelte (once, in App.svelte) in the dashboard's own look, instead
// of the browser's confirm() and prompt().
//
//   if (!(await ask("Remove x?", { action: "Remove", role: "delete" }))) return;
//   const path = await askText("Path of the key file", { action: "Use This Key" });
//
// `action` is the label of the button that agrees and `role` its colour (the
// button roles of design-tokens.css).

export const asking = $state({ current: null });

function open(question) {
  // a question nobody answered counts as declined when the next one comes
  if (asking.current) asking.current.answer(undefined);
  return new Promise((resolve) => {
    asking.current = {
      ...question,
      answer(value) {
        asking.current = null;
        resolve(value);
      }
    };
  });
}

// ask resolves to true when the user agrees, and to false when they cancel.
export async function ask(text, { action = "Continue", role = "apply", title = "Please Confirm" } = {}) {
  return (await open({ text, action, role, title, label: "" })) === true;
}

// askChoice offers several ways on ({value, label, role} each) beside the
// button that leaves everything as it is (`cancel`). It resolves to the value
// chosen, and to "" when there is none.
export async function askChoice(text, { choices, cancel = "Cancel", title = "Please Confirm" }) {
  return (await open({ text, choices, cancel, title, label: "" })) ?? "";
}

// askText resolves to what the user typed, without the spaces around it, and
// to "" when they cancel.
export async function askText(text, { label, action = "Continue", role = "apply", title = "Please Enter" }) {
  const value = await open({ text, action, role, title, label });
  return typeof value === "string" ? value.trim() : "";
}
