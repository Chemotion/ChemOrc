// Backup freshness: the dashboard's side of the "Backups:" line
// of `instance check status` and of the CLI's overdue warning. The backend
// computes everything (GET /api/instances/:name, backupFreshness: the ages,
// the limit and the warning); this only words it.

// describeFreshness turns the backend's backupFreshness into
// { snapshot, archive, limit, stale, warning }, or null without one.
export function describeFreshness(f) {
  if (!f) return null;
  const age = (at, words) => (at ? `${words} old` : "none");
  let limit = `overdue after ${f.limit}`;
  if (!f.scheduled) limit += ", no schedule";
  if (f.retired) limit = "retired: no schedule";
  return {
    snapshot: age(f.snapshot, f.snapshotAge),
    archive: age(f.archive, f.archiveAge),
    limit,
    stale: !!f.stale,
    warning: f.stale ? `Backups are overdue: ${f.warning}.` : ""
  };
}
