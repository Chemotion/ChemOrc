// The notice that the credentials file changed and no copy of this version is
// kept. It stays until a copy is downloaded or the user says one is kept. Both
// end in the same call, which the server answers with the file's new state;
// the notice goes only when that call has succeeded.
import { saveFile } from "../util/download.js";
import { readAnswer, reportError, reportHttpError } from "../util/http-error.js";

export function createCredentialsNotice({ backendUrl, host, notify, isLoggedOut }) {
  let busy = $state(false);

  async function acknowledge(version) {
    const res = await fetch(`${backendUrl}/api/system/credentials/acknowledge`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ version })
    });
    const data = await readAnswer(res);
    if (res.ok) {
      host.patch({ credentials: data });
      return;
    }
    // a changed file: the notice shows the new version
    if (data?.credentials) host.patch({ credentials: data.credentials });
    reportError(res, data, notify.setError, "The credentials file could not be marked as kept.");
  }

  // The download is a request of the page, so it carries the session: a link
  // would send only the cookie, which some browsers do not keep for a local
  // http address, and would save the refusal as the file.
  async function download() {
    const res = await fetch(`${backendUrl}/api/system/credentials/download`, { method: "POST" });
    if (!res.ok) {
      await reportHttpError(res, notify.setError, "The credentials file could not be downloaded.");
      throw new Error("");
    }
    saveFile(host.info?.credentials?.filename || "chem_orc.credentials", await res.blob());
  }

  return {
    get busy() {
      return busy;
    },
    // keep: the user has a copy, or (withDownload) gets one first
    async keep(withDownload) {
      // the version of the notice the click was made on: the file may change
      // while its copy is on the way
      const version = host.info?.credentials?.version;
      if (busy || !version) return;
      busy = true;
      try {
        if (withDownload) await download();
        if (isLoggedOut()) return;
        await acknowledge(version);
      } catch (e) {
        // a refused download has told its error already
        if (e.message) notify.setError(e.message);
      } finally {
        busy = false;
      }
    }
  };
}
