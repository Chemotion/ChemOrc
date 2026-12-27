// A 409 with {"status": "busy"} means another operation is running. The API
// client (state/api.js) is the one place that shows that message (it names the
// operation), so every handler of a non-OK response goes through here and
// stays silent on it. Other 409s (unsupported, no index, several matches) are
// real answers and are shown, and so are a retired instance and a change that
// needs the admin's agreement ("confirm") unless the caller asks about them.

// isBusyAnswer: the body of the single-operation gate's refusal.
export function isBusyAnswer(data) {
  return !!data && data.status === "busy";
}

// isQuiet409: the 409 the page shows itself, that another operation runs. Any
// other one, a question the caller doesn't ask included, is an answer to show.
export function isQuiet409(res, data) {
  return res.status === 409 && isBusyAnswer(data);
}

// readJSON: the parsed body of an answer. A body that is not JSON (a proxy's
// error page, an empty answer) is an Error with words a user can read, not a
// parse exception.
export async function readJSON(res) {
  try {
    return await res.json();
  } catch (e) {
    if (e instanceof SyntaxError) {
      throw new Error(`The server's answer could not be read (HTTP ${res.status}). Try again; if it stays, look at logs/chem_orc.log.`);
    }
    throw e;
  }
}

// readAnswer: the parsed body of an answer a handler shows the result of. An
// error answer may have no JSON body (the status and the fallback text are
// then what is shown): null. A successful answer without one is not a result
// to carry on with: the error says so, and the handler's own catch shows it.
export async function readAnswer(res) {
  try {
    return await readJSON(res);
  } catch (e) {
    if (res.ok) throw e;
    return null;
  }
}

// errorText: the server's error from a parsed JSON body, or the fallback, with
// the request's reference (`ref`, "<run>/<req>") after it. The reference finds
// the request's lines in chem_orc.log; it is what a user quotes in a ticket.
// A download the user stopped is no failure: it has words of its own.
export const CANCELLED_TEXT = "Cancelled. The download was stopped.";

export function errorText(data, fallback) {
  if (data && data.cancelled) return CANCELLED_TEXT;
  const text = (data && data.error) || fallback;
  return data && data.ref ? `${text} (reference ${data.ref})` : text;
}

// reportError: for a handler that already parsed the body into `data`.
export function reportError(res, data, setError, fallback, prefix = "") {
  if (isQuiet409(res, data)) return;
  setError(prefix + errorText(data, fallback));
}

// reportHttpError: for a handler that has not read the body yet; the body may
// be JSON ({"error": ..., "ref": ...}) or plain text.
export async function reportHttpError(res, setError, fallback) {
  const text = await res.text();
  try {
    const data = JSON.parse(text);
    if (isQuiet409(res, data)) return;
    setError(errorText(data, fallback));
  } catch (e) {
    if (res.status === 409 && !text) return;
    setError(text || fallback);
  }
}

// streamResult: the closing {"status": ..., "message": ...} line of a streamed
// operation's text (the lines before it are the operation's output); null when
// the stream ended without one.
export function streamResult(text) {
  const last = (text || "").trim().split("\n").pop();
  try {
    const result = JSON.parse(last);
    if (result && typeof result === "object" && "status" in result) return result;
  } catch {
    // not a status line
  }
  return null;
}
