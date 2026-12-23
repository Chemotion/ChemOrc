// The user's own HTTPS certificate in the reverse proxy's form: the files
// chosen, what the server says about them, and the one the proxy has. The key
// is kept only until the form is saved or cleared.
import { errorText, readJSON } from "../util/http-error.js";

export const CERTIFICATE_FILES = [
  { field: "certificate", label: "Certificate", hint: "" },
  { field: "key", label: "Private key", hint: "Not needed if it is in the certificate's file." },
  { field: "chain", label: "Intermediate certificates (chain)", hint: "Not needed if they are in the certificate's file." }
];

// No certificate or key file is larger (corebase.CertFileMaxBytes).
const MAX_BYTES = 256 * 1024;

export function createProxyCertificate(backendUrl) {
  let current = $state(null); // what the proxy has, from the status
  let files = $state({}); // field -> {name, text}
  let report = $state(null); // the server's description of the files
  let problem = $state("");
  let checking = $state(false);
  let run = 0; // the newest check; an older answer is dropped

  const body = () => Object.fromEntries(CERTIFICATE_FILES.map(({ field }) => [field, files[field]?.text ?? ""]));
  const chosen = () => Object.keys(files).length > 0;

  async function check() {
    const mine = ++run;
    report = null;
    problem = "";
    if (!chosen()) return;
    if (!files.certificate) {
      problem = "Choose the certificate's file too.";
      return;
    }
    checking = true;
    try {
      const res = await fetch(`${backendUrl}/api/system/proxy/certificate/check`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(body())
      });
      const data = await readJSON(res);
      if (mine !== run) return;
      if (res.ok) report = data;
      else problem = errorText(data, "The certificate could not be checked.");
    } catch (e) {
      if (mine === run) problem = e.message;
    } finally {
      if (mine === run) checking = false;
    }
  }

  return {
    get current() { return current; },
    set current(v) { current = v; },
    get files() { return files; },
    get report() { return report; },
    get problem() { return problem; },
    get checking() { return checking; },
    get chosen() { return chosen(); },
    // ready: the files can be saved
    get ready() { return !!report && !checking; },
    body,
    async choose(field, file) {
      if (!file) return;
      if (file.size > MAX_BYTES) {
        run++;
        report = null;
        checking = false;
        problem = `${file.name} is too large to be a certificate or a key.`;
        return;
      }
      files = { ...files, [field]: { name: file.name, text: await file.text() } };
      await check();
    },
    clear() {
      run++;
      files = {};
      report = null;
      problem = "";
      checking = false;
    }
  };
}
