import { render, screen, fireEvent, waitFor, within } from '@testing-library/svelte';
import { describe, it, expect, beforeEach } from 'vitest';
import App from '../../App.svelte';
import { mockServer, openBackups, server } from '../../../test/app.js';
import { flushPromises } from '../../test-flush.js';

// The Backups page in the whole dashboard.
describe('App Dashboard', () => {
  let fetchSpy;

  beforeEach(async () => {
    // the page of the test before may still read and follow the address
    await flushPromises();
    fetchSpy = mockServer();
  });

  it('renders the backup tools: a full snapshot and a database-only one', async () => {
    render(App);
    expect(await screen.findByRole('button', { name: 'Restore from Backup' })).toBeInTheDocument();
    await openBackups();

    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Full Snapshot' })).toBeInTheDocument();
      expect(screen.getByRole('button', { name: 'Database Only' })).toBeInTheDocument();
    });
    expect(screen.queryByRole('button', { name: 'Backup Ext' })).not.toBeInTheDocument();
  });

  it('reads the backups only once their page is open', async () => {
    render(App);
    await waitFor(() => expect(screen.getByRole('button', { name: 'Duplicate' })).not.toBeDisabled());
    const listCalls = () => fetchSpy.mock.calls.filter(([url]) => String(url).includes('/api/instances/testinst/backups')).length;
    expect(listCalls()).toBe(0);
    await openBackups();
    await waitFor(() => expect(listCalls()).toBeGreaterThan(0));
  });

  it('opens the Backups page from a #backups link, and takes the hash off', async () => {
    window.location.hash = '#backups';
    render(App);
    expect(await screen.findByRole('heading', { name: 'Backups of testinst', level: 2 })).toBeInTheDocument();
    expect(window.location.hash).toBe('');
  });

  it('opens the Backups page from a #backups link followed later', async () => {
    render(App);
    await waitFor(() => expect(screen.getByRole('button', { name: 'Duplicate' })).not.toBeDisabled());
    window.location.hash = '#backups';
    window.dispatchEvent(new HashChangeEvent('hashchange'));
    expect(await screen.findByRole('heading', { name: 'Backups of testinst', level: 2 })).toBeInTheDocument();
  });

  it('runs a snapshot of all instances from the Backups page', async () => {
    render(App);
    await openBackups();
    const run = await screen.findByRole('button', { name: 'Snapshot All Instances' });
    await waitFor(() => expect(run).not.toBeDisabled());
    await fireEvent.click(run);
    await waitFor(() => expect(server.lastAllRunBody).toEqual({ job: 'snapshot' }));
    expect(await screen.findByText('The snapshot is done for: testinst.')).toBeInTheDocument();
  });

  it('renders the Backups page and handles viewing and pruning backups', async () => {
    render(App);
    await openBackups();

    await waitFor(() => {
      expect(screen.getByRole('heading', { name: 'Backups of testinst', level: 2 })).toBeInTheDocument();
      expect(screen.getByText('20260606-180000')).toBeInTheDocument();
      expect(screen.getByTitle('Within last 7 days')).toBeInTheDocument();
      expect(screen.getByText('20260520-120000')).toBeInTheDocument();
      expect(screen.getByText(/Exceeds weekly limit/)).toBeInTheDocument();
    });

    // the button that deletes them should be enabled
    const pruneBtn = screen.getByRole('button', { name: 'Delete Old Snapshots Now' });
    expect(pruneBtn).toBeInTheDocument();
    // the initial load may still be finishing: the button stays disabled until the last request ends
    await waitFor(() => expect(pruneBtn).not.toBeDisabled());

    // Trigger prune: it asks first, naming how many go
    await fireEvent.click(pruneBtn);
    const question = await screen.findByRole('dialog', { name: 'Delete Old Snapshots' });
    expect(question).toHaveTextContent(/Delete the \d+ old snapshots? on this computer/);
    await fireEvent.click(within(question).getByRole('button', { name: 'Delete' }));

    // Should call fetch prune endpoint
    await waitFor(() => {
      expect(fetchSpy).toHaveBeenCalledWith(expect.stringContaining('/api/instances/testinst/backups/prune'), expect.any(Object));
    });

    // another tab hides the backups
    await fireEvent.click(screen.getByRole('button', { name: 'Users' }));
    await waitFor(() => {
      expect(screen.queryByRole('heading', { name: 'Backups of testinst', level: 2 })).not.toBeInTheDocument();
    });
  });
});
