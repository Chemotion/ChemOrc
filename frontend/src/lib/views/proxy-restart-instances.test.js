import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';
import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import PluginsView from './PluginsView.svelte';
import { createSettingsState } from '../state/system-settings.svelte.js';
import { ask } from "../state/ask.svelte.js";

vi.mock("../state/ask.svelte.js", () => ({ ask: vi.fn(async () => true), askText: vi.fn(async () => "") }));


const reply = (data, ok = true, status = 200) =>
  Promise.resolve({ ok, status, json: () => Promise.resolve(data), text: () => Promise.resolve(typeof data === 'string' ? data : JSON.stringify(data)) });

// After a change of the proxy's type the proxy can't reach the instances it
// serves until they are restarted: the dashboard offers that, as the CLI does.
describe('restarting the instances after a change of the proxy type', () => {
  let state;
  let notify;
  let restarted;
  let answers;
  let changed;

  beforeEach(async () => {
    restarted = [];
    answers = {};
    changed = vi.fn();
    globalThis.fetch = vi.fn((url) => {
      const restart = /\/api\/instances\/([^/]+)\/restart$/.exec(url);
      if (restart) {
        restarted.push(restart[1]);
        return reply(answers[restart[1]] ?? 'eln: started\n{"status":"success","message":"done"}\n');
      }
      if (url.endsWith('/api/system/proxy/configure')) return reply({ status: 'success', restartInstances: ['main', 'lab'] });
      return reply({ status: 'Running' });
    });
    notify = { setLoading: vi.fn(), setError: vi.fn(), setSuccess: vi.fn() };
    state = createSettingsState({ notify, onInstancesChanged: changed });
    render(PluginsView, { settings: state });
    await state.saveProxyConfig();
  });
  afterEach(() => vi.restoreAllMocks());

  const button = () => screen.findByRole('button', { name: /^Restart main, lab$/ });

  it('restarts each of them, and the notice goes', async () => {
    ask.mockReset().mockResolvedValue(true);
    await fireEvent.click(await button());
    await waitFor(() => expect(notify.setSuccess).toHaveBeenLastCalledWith('Restarted main, lab'));
    expect(restarted).toEqual(['main', 'lab']);
    await waitFor(() => expect(screen.queryByText(/can't reach .* until restarted/)).not.toBeInTheDocument());
    expect(changed).toHaveBeenCalled();
  });

  it('asks first', async () => {
    ask.mockReset().mockResolvedValue(false);
    await fireEvent.click(await button());
    expect(ask.mock.calls[0][0]).toContain('main, lab');
    expect(restarted).toEqual([]);
  });

  it('stops at a failure and keeps the rest on offer', async () => {
    ask.mockReset().mockResolvedValue(true);
    answers.lab = 'eln: failed\n{"status":"error","message":"no space left"}\n';
    await fireEvent.click(await button());
    await waitFor(() => expect(notify.setError).toHaveBeenLastCalledWith('lab was not restarted: no space left'));
    expect(await screen.findByRole('button', { name: 'Restart lab' })).toBeInTheDocument();
  });
});
