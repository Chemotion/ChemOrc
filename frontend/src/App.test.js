import { render, screen, fireEvent, waitFor, within } from '@testing-library/svelte';
import { describe, it, expect, beforeEach, vi } from 'vitest';
import App from './App.svelte';
import { mockServer, openBackups, openLine, server } from '../test/app.js';
import { apiFetch } from './lib/state/api.js';

describe('App Dashboard', () => {
  let fetchSpy;

  beforeEach(() => {
    fetchSpy = mockServer();
  });

  it('renders dashboard headers, titles, and layouts', async () => {
    render(App);

    // Verify main header and logo
    await waitFor(() => {
      expect(screen.getByText('Chemotion')).toBeInTheDocument();
      expect(screen.getByText('Orchestrator')).toBeInTheDocument();
    });

    // Verify system diagnostic specs in the rail
    await waitFor(() => {
      expect(screen.getByText('CPU Cores')).toBeInTheDocument();
      expect(screen.getByText('Docker Version')).toBeInTheDocument();
      expect(screen.getByText('20.10.12')).toBeInTheDocument();
    });
  });

  it('displays instances and toggles users modal', async () => {
    render(App);

    // the rail's Instance tab names the selected instance
    await screen.findByRole('group', { name: 'testinst' });

    await fireEvent.click(screen.getByRole('button', { name: 'Users' }));

    // Wait for "+ Create User" button to appear (meaning selectInstance completed)
    let createUserButton;
    await waitFor(() => {
      createUserButton = screen.getByRole('button', { name: '+ Create User' });
      expect(createUserButton).toBeInTheDocument();
    });

    await fireEvent.click(createUserButton);
    await waitFor(() => {
      expect(screen.getByText('Register New Account')).toBeInTheDocument();
    });
  });

  // onMount(async ...) returned a Promise, so Svelte never ran the cleanup
  // and the 10 s status poll outlived the component.
  it('clears the status poll interval on unmount', async () => {
    const setSpy = vi.spyOn(globalThis, 'setInterval');
    const clearSpy = vi.spyOn(globalThis, 'clearInterval');
    const { unmount } = render(App);
    await waitFor(() => expect(setSpy.mock.calls.some(([, ms]) => ms === 10000)).toBe(true));
    const idx = setSpy.mock.calls.findIndex(([, ms]) => ms === 10000);
    const pollId = setSpy.mock.results[idx].value;
    unmount();
    expect(clearSpy).toHaveBeenCalledWith(pollId);
    setSpy.mockRestore();
    clearSpy.mockRestore();
  });

  // The rail: one tab per area, in this order; the Instance tab names the
  // selected instance.
  it('shows the rail in two groups, the first under the name of the selected instance', async () => {
    render(App);
    const group = await screen.findByRole('group', { name: 'testinst' });
    const names = (el) => within(el).getAllByRole('button').map((b) => b.textContent.trim());
    expect(names(group)).toEqual(['Instance', 'Backups', 'Services', 'Users', 'Logs', 'Consoles', 'Help']);
    expect(within(group).getByRole('button', { name: 'Instance' })).toHaveAttribute('aria-current', 'page');
    const rail = screen.getByRole('navigation', { name: 'Main' });
    const labels = within(rail).getAllByRole('button').map((b) => b.textContent.replace(/\s+/g, ' ').trim());
    expect(labels).toEqual([
      'Instance',
      'Backups',
      'Services',
      'Users',
      'Logs',
      'Consoles',
      'Help',
      'All Instances',
      'Workspace File Explorer',
      'Plugins',
      'Isolated Installations (Beta)',
      'Advanced'
    ]);
  });

  // Escape closes whichever modal is open.
  it.each([
    ['duplicate', 'Duplicate', 'Duplicate Instance: testinst'],
    ['restore', 'Restore from Backup', 'Restore testinst (step 1 of 2)'],
    ['upgrade', 'Upgrade', 'Upgrade Instance: testinst'],
    ['patch', 'Patch', 'Patches of testinst']
  ])('Escape closes the %s modal', async (_, button, heading) => {
    const origWebSocket = globalThis.WebSocket;
    globalThis.WebSocket = class {
      static OPEN = 1;
      send() {}
      close() {}
    };
    try {
      render(App);
      await waitFor(() => expect(screen.getByRole('button', { name: button })).not.toBeDisabled());
      await fireEvent.click(screen.getByRole('button', { name: button }));
      expect(await screen.findByRole('heading', { name: heading })).toBeInTheDocument();
      await fireEvent.keyDown(window, { key: 'Escape' });
      await waitFor(() => expect(screen.queryByRole('heading', { name: heading })).not.toBeInTheDocument());
    } finally {
      globalThis.WebSocket = origWebSocket;
    }
  });

  it('Escape closes the restore-from-backup modal', async () => {
    render(App);
    await openBackups();
    await fireEvent.click(screen.getByRole('button', { name: 'From Backup Files…' }));
    expect(await screen.findByText('Restore Instance from Backup')).toBeInTheDocument();
    await fireEvent.keyDown(window, { key: 'Escape' });
    await waitFor(() => expect(screen.queryByText('Restore Instance from Backup')).not.toBeInTheDocument());
  });

  // The restart offer sits on top of the editor a saved key leaves open.
  it('Escape closes the restart offer first, then the editor below it', async () => {
    server.configWasRunning = true;
    render(App);
    const line = await openLine('spectra');
    await waitFor(() => expect(line.getByRole('button', { name: 'Edit Settings File' })).toBeEnabled());
    await fireEvent.click(line.getByRole('button', { name: 'Edit Settings File' }));
    const field = await screen.findByDisplayValue('5000');
    await fireEvent.input(field, { target: { value: '5001' } });
    const save = field.closest('.structured-config-row').querySelector('button.btn-save');
    await waitFor(() => expect(save).toBeEnabled());
    await fireEvent.click(save);
    expect(await screen.findByText('Restart Instance to Apply Changes')).toBeInTheDocument();
    await fireEvent.keyDown(window, { key: 'Escape' });
    await waitFor(() => expect(screen.queryByText('Restart Instance to Apply Changes')).not.toBeInTheDocument());
    expect(screen.getByDisplayValue('5001')).toBeInTheDocument();
    await fireEvent.keyDown(window, { key: 'Escape' });
    await waitFor(() => expect(screen.queryByDisplayValue('5001')).not.toBeInTheDocument());
  });

  // The client must not stay configured after unmount: requests would go on
  // to report to a page that is gone.
  it('takes the API client\'s configuration back on unmount', async () => {
    const { unmount } = render(App);
    await apiFetch('/api/instances');
    expect(fetchSpy.mock.lastCall[1].headers.get('X-Requested-With')).toBe('chemOrc');
    expect(globalThis.fetch).toBe(fetchSpy);
    unmount();
    await apiFetch('/api/instances');
    expect(fetchSpy.mock.lastCall).toEqual(['/api/instances']);
  });
});

// Regression coverage for a blank slate (no instances installed at all, e.g. right
// after `system maintain uninstall`): the CLI only offers "install"/"advanced" in this
// state, but the dashboard must not render the controls of the Backups page regardless of
// whether an instance was selected, which would let the user trigger real API calls (backup,
// restore, prune) with an empty instance name — surfacing the backend's raw
// "can not accept empty value" validation error instead of a graceful message.
describe('App blank slate (no instances installed)', () => {
  let blankFetch;
  beforeEach(() => {
    blankFetch = globalThis.fetch = vi.fn((url) => {
      let data = {};
      if (url.endsWith('/api/instances')) {
        data = [];
      } else if (url.endsWith('/api/instances/selected/name')) {
        data = { selected: '' };
      } else if (url.endsWith('/api/system/info')) {
        data = {
          cliVersion: '3.1.2', cpuCores: 8, os: 'linux', arch: 'amd64',
          dockerVersion: '20.10.12',
          disk: { total: '100.0 GiB', free: '50.0 GiB' },
          memory: { total: '16.0 GiB', free: '8.0 GiB' }
        };
      } else if (url.endsWith('/api/workspace/files')) {
        data = [];
      }
      return Promise.resolve(new Response(JSON.stringify(data), {
        status: 200,
        headers: { 'Content-Type': 'application/json' }
      }));
    });
  });

  it('shows a graceful empty state instead of firing doomed requests', async () => {
    render(App);

    await waitFor(() => {
      expect(screen.getByText('No instance selected.')).toBeInTheDocument();
    });

    // nothing to switch to: the button beside the title makes a new instance
    expect(screen.queryByRole('button', { name: 'Switch instance' })).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'New instance' })).toHaveTextContent('➕');
    expect(screen.getByRole('group', { name: 'No instance yet' })).toBeInTheDocument();

    await fireEvent.click(screen.getByRole('button', { name: 'Backups' }));
    await waitFor(() => expect(screen.getByTestId('no-instance')).toHaveTextContent('There is no instance yet.'));
    expect(screen.queryByTestId('backups-block')).not.toBeInTheDocument();
    await fireEvent.click(screen.getByRole('button', { name: 'Instance' }));

    // the Instance page shows no backup controls, only the way to a new instance
    expect(screen.getByRole('button', { name: 'Instance' })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Full Snapshot' })).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: '+ New Instance' })).toBeInTheDocument();
    expect(screen.queryByText('can not accept empty value')).not.toBeInTheDocument();

    // every page that needs an instance says so and offers to create one
    for (const tab of ['Users', 'Logs', 'Consoles']) {
      await fireEvent.click(screen.getByRole('button', { name: tab }));
      await waitFor(() => expect(screen.getByTestId('no-instance')).toBeInTheDocument());
      expect(screen.getByTestId('no-instance')).toHaveTextContent('There is no instance yet.');
    }
    expect(blankFetch.mock.calls.some(([u]) => /\/api\/instances\/\/|\/api\/instances\/undefined/.test(String(u)))).toBe(false);
  });
});
