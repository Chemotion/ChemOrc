// How long the address of a saved file stays valid after the click: a browser
// may read it only after click() has returned.
export const REVOKE_AFTER_MS = 30000;

// saveFile saves blob as a file called name on this computer.
export function saveFile(name, blob) {
  const url = URL.createObjectURL(blob);
  const link = document.createElement("a");
  link.href = url;
  link.download = name;
  document.body.appendChild(link);
  link.click();
  link.remove();
  setTimeout(() => URL.revokeObjectURL(url), REVOKE_AFTER_MS);
}
