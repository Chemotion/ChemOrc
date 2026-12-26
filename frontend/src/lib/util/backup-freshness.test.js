import { render, screen } from '@testing-library/svelte';
import { describe, it, expect, beforeEach } from 'vitest';
import { describeFreshness } from './backup-freshness.js';
import InstanceView from '../views/InstanceView.svelte';
import { selectedInstance, selectedInstanceBackupFreshness } from '../state/app-state.js';

// Parity with `instance check status`: the ages of the newest full
// snapshot and archive, the limit, and the overdue warning.
describe('backup freshness', () => {
  it('words the backend\'s freshness like the CLI', () => {
    expect(describeFreshness(null)).toBeNull();
    expect(describeFreshness({ snapshot: '2026-12-05T02:00:00Z', snapshotAge: '3 days', archive: null, archiveAge: '', scheduled: false, limit: '7 days', stale: false })).toEqual({
      snapshot: '3 days old', archive: 'none', limit: 'overdue after 7 days, no schedule', stale: false, snapshotStale: false, archiveStale: false, warning: ''
    });
    const stale = describeFreshness({ snapshot: '2026-12-05T02:00:00Z', snapshotAge: '3 days', archive: null, archiveAge: '', scheduled: true, limit: 'full snapshot 2 days', stale: true, warning: 'main: newest full snapshot 3 days old, scheduled every 1 day' });
    expect(stale.limit).toBe('overdue after full snapshot 2 days');
    expect(stale.warning).toBe('Backups are overdue: main: newest full snapshot 3 days old, scheduled every 1 day.');
    expect(describeFreshness({ retired: true, limit: '7 days' }).limit).toBe('retired: no schedule');
  });

  describe('on the dashboard', () => {
    beforeEach(() => {
      globalThis.fetch = () => Promise.resolve({ ok: true, status: 200, json: () => Promise.resolve([]) });
      selectedInstance.set('main');
    });

    it('shows the ages and warns when overdue', async () => {
      selectedInstanceBackupFreshness.set({ snapshot: null, snapshotAge: '', archive: '2026-12-01T03:00:00Z', archiveAge: '7 days', scheduled: true, limit: 'archive 2 days', stale: true, warning: 'main: newest archive 7 days old, scheduled every 1 day' });
      render(InstanceView, {});
      expect(await screen.findByText(/Newest full snapshot: none/)).toBeTruthy();
      expect(screen.getByText(/Newest archive: 7 days old/)).toBeTruthy();
      expect(screen.getByText(/Backups are overdue: main: newest archive 7 days old/).getAttribute('role')).toBe('alert');
    });

    it('shows no warning when the backups are fresh', async () => {
      selectedInstanceBackupFreshness.set({ snapshot: '2026-12-08T02:00:00Z', snapshotAge: '1 hour', archive: null, archiveAge: '', scheduled: false, limit: '7 days', stale: false, warning: '' });
      render(InstanceView, {});
      expect(await screen.findByText(/Newest full snapshot: 1 hour old/)).toBeTruthy();
      expect(screen.queryByText(/overdue:/)).toBeNull();
    });
  });

  it('marks the kind that is overdue; without a schedule both are', () => {
    const marks = (f) => { const d = describeFreshness({ limit: 'x', stale: true, ...f }); return [d.snapshotStale, d.archiveStale]; };
    expect(marks({ scheduled: true, snapshotOverdue: true })).toEqual([true, false]);
    expect(marks({ scheduled: true, archiveOverdue: true })).toEqual([false, true]);
    expect(marks({ scheduled: false })).toEqual([true, true]);
    expect(marks({ scheduled: false, stale: false })).toEqual([false, false]);
  });
});
