// What every action of the page does around its request: it counts as running
// (the buttons are off) until it ends, and the messages of the action before
// it go.

export function beginRequest(notify) {
  notify.setLoading(true);
  notify.setError("");
  notify.setSuccess("");
}

// runRequest runs `work` as one action and resolves with what it returns. When
// it throws, the error is shown after `prefix`, and the result is null. For an
// action that keeps the messages, or that does more after a failure, use
// beginRequest or notify itself.
export async function runRequest(notify, work, prefix = "") {
  beginRequest(notify);
  try {
    return await work();
  } catch (e) {
    notify.setError(prefix + e.message);
    return null;
  } finally {
    notify.setLoading(false);
  }
}
