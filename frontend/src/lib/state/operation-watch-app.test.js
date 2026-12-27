import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';
import { describe, it, expect, beforeEach, vi } from 'vitest';
import App from '../../App.svelte';

// Coverage for the single-operation blocking overlay (see
// operation-watch.svelte.js, which polls the gate-exempt /api/operations/current
// endpoint — the same single-operation gate api/operations.go enforces via a
// 409 on mutating requests, exposed here as {active, operation} so any tab,
// even one with no code in its URL, can discover and render it).
describe('App operation-in-progress overlay', () => {
  beforeEach(() => {
    globalThis.fetch = vi.fn((url) => {
      let data = {};
      if (url.endsWith('/api/instances')) {
        data = ['testinst'];
      } else if (url.endsWith('/api/instances/selected/name')) {
        data = { selected: 'testinst' };
      } else if (url.endsWith('/api/instances/testinst')) {
        data = { status: 'Up' };
      } else if (url.endsWith('/api/instances/testinst/services')) {
        data = [];
      } else if (url.endsWith('/api/instances/testinst/configs')) {
        data = [];
      } else if (url.endsWith('/api/system/info')) {
        data = {
          cliVersion: '3.1.2', cpuCores: 8, os: 'linux', arch: 'amd64',
          dockerVersion: '20.10.12',
          disk: { total: '100.0 GiB', free: '50.0 GiB' },
          memory: { total: '16.0 GiB', free: '8.0 GiB' }
        };
      } else if (url.endsWith('/api/workspace/files')) {
        data = [];
      } else if (url.endsWith('/api/operations/current')) {
        // Mimics api/operations.go's single-operation gate: another
        // session/tab is holding it, running an "upgrade".
        data = { active: true, operation: 'upgrade' };
      }
      return Promise.resolve(new Response(JSON.stringify(data), {
        status: 200,
        headers: { 'Content-Type': 'application/json' }
      }));
    });
  });

  it('renders the blocking overlay with the operation label when another session holds the gate', async () => {
    render(App);

    await waitFor(() => {
      const overlay = screen.getByRole('alert');
      expect(overlay).toHaveAttribute('aria-busy', 'true');
      expect(screen.getByText('Operation in progress')).toBeInTheDocument();
      expect(screen.getByText('upgrade')).toBeInTheDocument();
    });

    // The message is split across a text node and a <code> element, so
    // match on the paragraph's combined text content directly.
    expect(
      screen.getByText((_, node) => node?.tagName === 'P' && node.textContent === 'Another session is running: upgrade')
    ).toBeInTheDocument();
  });

  // Regression test: a 409 from this tab's own mutating request must not only set a
  // one-off errorMessage: it starts the watch of operation-watch.svelte.js,
  // so the labeled blocking overlay appears and the tab
  // auto-unblocks/refreshes once the other session's operation finished.
  it('a 409 on this tab\'s own mutating request jumpstarts the remote-operation watch loop', async () => {
    let operationsCurrentCalls = 0;
    globalThis.fetch = vi.fn((url, options) => {
      let data = {};
      let status = 200;
      if (url.endsWith('/api/instances')) {
        data = ['testinst'];
      } else if (url.endsWith('/api/instances/selected/name')) {
        data = { selected: 'testinst' };
      } else if (url.endsWith('/api/instances/testinst')) {
        data = { status: 'Up' };
      } else if (url.endsWith('/api/instances/testinst/services')) {
        data = [{ name: 'ketchersvc', enabled: false, source: 'off', optional: true, file: 'config/ketcher_service.yml' }];
      } else if (url.endsWith('/api/instances/testinst/configs')) {
        data = [];
      } else if (url.endsWith('/api/system/info')) {
        data = {
          cliVersion: '3.1.2', cpuCores: 8, os: 'linux', arch: 'amd64',
          dockerVersion: '20.10.12',
          disk: { total: '100.0 GiB', free: '50.0 GiB' },
          memory: { total: '16.0 GiB', free: '8.0 GiB' }
        };
      } else if (url.endsWith('/api/workspace/files')) {
        data = [];
      } else if (url.endsWith('/api/instances/testinst/services/sources')) {
        // The single-operation gate rejects this tab's own mutation because
        // another session already holds it.
        status = 409;
        data = { status: 'busy', error: 'another operation is in progress', operation: 'backup' };
      } else if (url.endsWith('/api/operations/current')) {
        operationsCurrentCalls += 1;
        // First check (at startup): gate is free. Second check (jumpstarted by
        // the 409 above): the other session's operation is now visible.
        data = operationsCurrentCalls === 1
          ? { active: false }
          : { active: true, operation: 'backup' };
      }
      return Promise.resolve(new Response(JSON.stringify(data), {
        status,
        headers: { 'Content-Type': 'application/json' }
      }));
    });

    render(App);

    await fireEvent.click(await screen.findByRole('button', { name: 'Services' }));
    const checkbox = await screen.findByRole('checkbox', { name: 'Service ketchersvc on' });
    await waitFor(() => expect(checkbox).toBeEnabled());
    await fireEvent.click(checkbox);
    await fireEvent.click(screen.getByRole('button', { name: 'Restart ELN to Apply Changes' }));

    await waitFor(() => {
      const overlay = screen.getByRole('alert');
      expect(overlay).toHaveAttribute('aria-busy', 'true');
      expect(
        screen.getByText((_, node) => node?.tagName === 'P' && node.textContent === 'Another session is running: backup')
      ).toBeInTheDocument();
    });
  });
});
