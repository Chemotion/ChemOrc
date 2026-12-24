// restartInstance restarts one instance through the restart operation of the
// API and waits for its end. It resolves to "" when the instance came back and
// to the reason when it did not; the caller says it.
import { errorText, streamResult } from "./http-error.js";
import { apiFetch, instancePath } from "../state/api.js";

export async function restartInstance(name) {
  const res = await apiFetch(instancePath(name, "restart"), { method: "POST" });
  if (!res.ok) {
    const text = await res.text();
    try {
      return errorText(JSON.parse(text), `Failed to restart ${name}`);
    } catch {
      return text || `Failed to restart ${name}`;
    }
  }
  const result = streamResult(await res.text());
  if (result?.status !== "success") {
    return `${name} was not restarted: ` + errorText({ cancelled: result?.cancelled, error: result?.message }, "the operation ended without a result; check the log.");
  }
  return "";
}
