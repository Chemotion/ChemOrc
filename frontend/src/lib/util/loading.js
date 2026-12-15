// The dashboard's `loading` flag tracks in-flight work: setLoading(true) adds
// one, setLoading(false) takes one off, and the flag is on while any is
// outstanding. A quick request finishing no longer re-enables the buttons
// while a long one still runs. Every true must be paired with exactly one
// false (a try/finally around the request).
export function nextLoadingCount(count, on) {
  return Math.max(0, count + (on ? 1 : -1));
}
