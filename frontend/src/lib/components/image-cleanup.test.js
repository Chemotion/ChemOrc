import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';
import { describe, it, expect, beforeEach, vi } from 'vitest';
import CleanupPanel from './CleanupPanel.svelte';
import { createSettingsState } from '../state/system-settings.svelte.js';
import { ask } from "../state/ask.svelte.js";

vi.mock("../state/ask.svelte.js", () => ({ ask: vi.fn(async () => true), askText: vi.fn(async () => "") }));


const reply = (data, ok = true, status = 200) => Promise.resolve({ ok, status, json: () => Promise.resolve(data) });

// The dashboard's image cleanup (parity with `system maintain cleanup`):
// this installation's images selected, the others not, a warning when one
// of those is selected, and removal of exactly the IDs selected.
describe('image cleanup panel', () => {
  let state;
  let posts;
  let notify;

  beforeEach(() => {
    posts = [];
    notify = { setLoading: vi.fn(), setError: vi.fn(), setSuccess: vi.fn() };
    ask.mockReset().mockResolvedValue(true);
    globalThis.fetch = vi.fn((url, options = {}) => {
      if (url.endsWith('/api/system/cleanup/images/remove')) {
        const body = JSON.parse(options.body);
        posts.push(body);
        return reply({ removed: body.ids.map((id) => ({ id, name: id, size: 1 })), freed: body.ids.length });
      }
      if (url.endsWith('/api/system/cleanup/images')) {
        return reply({
          tracked: [{ id: 'sha256:ours', refs: ['ptrxyz/chemotion:eln-3.1.2'], size: 2147483648, tracked: true, reason: 'this installation used it' }],
          untracked: [{ id: 'sha256:theirs', refs: ['complat/chemotion:eln-3.1.5'], size: 1024, tracked: false, reason: 'a Chemotion image' }],
          kept: [],
          history: 'embedded'
        });
      }
      return reply([]);
    });
    state = createSettingsState({ backendUrl: '', notify });
  });

  it('selects this installation\'s images only, warns for the others, removes the IDs selected', async () => {
    render(CleanupPanel, { settings: state });
    await fireEvent.click(screen.getByRole('button', { name: 'Scan Images' }));
    const ours = await screen.findByRole('checkbox', { name: 'ptrxyz/chemotion:eln-3.1.2' });
    const theirs = screen.getByRole('checkbox', { name: 'complat/chemotion:eln-3.1.5' });
    expect(ours).toBeChecked();
    expect(theirs).not.toBeChecked();
    expect(screen.getByText('2.0 GiB')).toBeInTheDocument();
    expect(screen.queryByTestId('image-warning')).toBeNull();

    await fireEvent.click(theirs);
    await waitFor(() => expect(screen.getByTestId('image-warning').textContent).toContain('1 of these were not used by this installation'));

    await fireEvent.click(screen.getByRole('button', { name: /Remove Selected Images \(2\)/ }));
    await waitFor(() => expect(posts).toHaveLength(1));
    expect(ask.mock.calls[0][0]).toContain('not used by this installation');
    expect(posts[0].ids).toEqual(['sha256:ours', 'sha256:theirs']);
    expect(notify.setSuccess).toHaveBeenCalledWith('Removed 2 image(s)');
  });

  it('sends nothing when the final question is declined', async () => {
    ask.mockResolvedValue(false);
    render(CleanupPanel, { settings: state });
    await fireEvent.click(screen.getByRole('button', { name: 'Scan Images' }));
    await screen.findByRole('checkbox', { name: 'ptrxyz/chemotion:eln-3.1.2' });
    await fireEvent.click(screen.getByRole('button', { name: /Remove Selected Images \(1\)/ }));
    expect(posts).toHaveLength(0);
  });
});
