// What is wrong with a field, said below it in the dashboard's own words and
// look. The browser's own bubble is drawn by the browser and speaks its
// language, not the dashboard's. One listener on the document serves every form.

const CLASS = "field-problem";
let count = 0;

export function problemOf(field) {
  const v = field.validity;
  if (v.valueMissing) return field.tagName === "SELECT" ? "Please choose one." : "Please fill this in.";
  if (v.badInput) return "Please enter a number.";
  if (v.typeMismatch) return field.type === "email" ? "This is not a complete email address." : "This is not a complete address.";
  if (v.rangeUnderflow || v.rangeOverflow) {
    if (field.min !== "" && field.max !== "") return `Please enter a number from ${field.min} to ${field.max}.`;
    return field.min !== "" ? `Please enter ${field.min} or more.` : `Please enter ${field.max} or less.`;
  }
  if (v.stepMismatch) return "Please enter a whole number.";
  if (v.tooShort) return `Please enter at least ${field.minLength} characters.`;
  return field.title || "This value cannot be used.";
}

function clear(field) {
  const id = field.dataset.problem;
  if (!id) return;
  document.getElementById(id)?.remove();
  delete field.dataset.problem;
  field.removeAttribute("aria-invalid");
  field.removeAttribute("aria-errormessage");
}

function show(event) {
  const field = event.target;
  event.preventDefault(); // no bubble
  clear(field);
  const note = document.createElement("small");
  note.className = CLASS;
  note.id = `field-problem-${++count}`;
  note.setAttribute("role", "alert");
  note.textContent = problemOf(field);
  field.after(note);
  field.dataset.problem = note.id;
  field.setAttribute("aria-invalid", "true");
  field.setAttribute("aria-errormessage", note.id);
  // the browser focuses nothing once its bubble is refused
  if (field.form?.querySelector(":invalid:not(fieldset)") === field) field.focus();
}

const changed = (event) => event.target.dataset?.problem && clear(event.target);

// Starts listening; returns what stops it.
export function fieldMessages(root = document) {
  root.addEventListener("invalid", show, true);
  root.addEventListener("input", changed, true);
  root.addEventListener("change", changed, true);
  return () => {
    root.removeEventListener("invalid", show, true);
    root.removeEventListener("input", changed, true);
    root.removeEventListener("change", changed, true);
  };
}
