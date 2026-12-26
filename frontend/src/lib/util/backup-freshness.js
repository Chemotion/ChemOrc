// Backup freshness: the dashboard's side of the "Backups:" line
// of `instance check status` and of the CLI's overdue warning. The backend
// computes everything (GET /api/instances/:name, backupFreshness: the ages,
// the limit and the warning); this only words it.

// describeFreshness turns the backend's backupFreshness into
// { snapshot, archive, limit, stale, snapshotStale, archiveStale, warning }, or
// null without one. With a schedule each kind is overdue by itself; without
// one the newer of both is, so both are.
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
    snapshotStale: !!f.stale && (!f.scheduled || !!f.snapshotOverdue),
    archiveStale: !!f.stale && (!f.scheduled || !!f.archiveOverdue),
    warning: f.stale ? `Backups are overdue: ${f.warning}.` : ""
  };
}
