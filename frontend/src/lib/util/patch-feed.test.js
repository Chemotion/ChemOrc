import { render, screen } from '@testing-library/svelte';
import { describe, it, expect, beforeEach } from 'vitest';
import { describePatchFeed } from './patch-feed.js';
import InstanceView from '../views/InstanceView.svelte';
import { selectedInstance, selectedInstancePatchFeed, selectedInstanceElnVersion } from '../state/app-state.js';

// Parity with the "Patches:" line of `instance check status`: the offers with
// their severity, red only for critical, and the local patch warning.
describe('patch feed', () => {
  it('words the backend\'s patch feed', () => {
    expect(describePatchFeed(null)).toBeNull();
    const d = describePatchFeed({
      checked: '2026-12-08T10:00:00Z',
      localPatches: 2,
      offers: [
        { id: 'a', version: 1, applied: 1, severity: 'low', chainSeverity: 'low' },
        { id: 'b', version: 3, applied: 2, severity: 'high', chainSeverity: 'critical' },
        { id: 'c', version: 1, severity: 'low', chainSeverity: 'low' },
        { id: 'd', version: 2, applied: 1, severity: 'critical', chainSeverity: 'critical' },
        { id: 'e', version: 1, applied: 1, severity: 'critical', chainSeverity: 'critical' }
      ]
    });
    expect(d.offers.map((o) => o.state)).toEqual(['applied', 'update', 'available', 'update', 'applied']);
    // Red only for a patch that is critical itself and not applied yet.
    expect(d.offers.map((o) => o.critical)).toEqual([false, false, false, true, false]);
    expect(d.localWarning).toBe('2 local patch(es), check compatibility yourself.');
    expect(describePatchFeed({ offers: [], localPatches: 0 }).localWarning).toBe('');
  });

  describe('on the dashboard', () => {
    beforeEach(() => {
      globalThis.fetch = () => Promise.resolve({ ok: true, status: 200, json: () => Promise.resolve([]) });
      selectedInstance.set('main');
    });

    it('marks only a critical patch red and warns about local patches', async () => {
      selectedInstancePatchFeed.set({
        checked: '2026-12-08T10:00:00Z',
        localPatches: 1,
        offers: [
          { id: 'fix-a', version: 1, severity: 'low', chainSeverity: 'low' },
          { id: 'fix-b', version: 2, severity: 'critical', chainSeverity: 'critical' }
        ]
      });
      render(InstanceView, {});
      const crit = (await screen.findByText(/fix-b v2/)).closest('.feed-offer');
      expect(crit.classList.contains('critical')).toBe(true);
      expect(screen.getByText(/fix-a v1/).closest('.feed-offer').classList.contains('critical')).toBe(false);
      expect(screen.getByText(/1 local patch\(es\), check compatibility yourself/)).toBeTruthy();
    });

    it('shows no warning without local patches, nothing when never checked', async () => {
      selectedInstancePatchFeed.set({ checked: '2026-12-08T10:00:00Z', localPatches: 0, offers: [] });
      selectedInstanceElnVersion.set('4.0.2');
      const { unmount } = render(InstanceView, {});
      expect(await screen.findByText('No patches available for ELN 4.0.2.')).toBeTruthy();
      expect(screen.queryByText(/local patch/)).toBeNull();
      unmount();
      selectedInstancePatchFeed.set(null);
      render(InstanceView, {});
      expect(screen.queryByText(/No patches available/)).toBeNull();
    });
  });
});
