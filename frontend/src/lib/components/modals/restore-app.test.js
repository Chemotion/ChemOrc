import { render, screen, fireEvent, waitFor, within } from '@testing-library/svelte';
import { describe, it, expect, beforeEach } from 'vitest';
import App from '../../../App.svelte';
import { mockServer, openBackups, server } from '../../../../test/app.js';

// Restoring from a backup in the whole dashboard.
describe('App Dashboard', () => {
  beforeEach(() => {
    mockServer();
  });

  it('restores an instance from backup with no dead Docker Image field and a working instance folder field', async () => {
    render(App);

    await openBackups();
    let restoreBackupBtn;
    await waitFor(() => {
      restoreBackupBtn = screen.getByRole('button', { name: 'From Backup Files…' });
      expect(restoreBackupBtn).toBeInTheDocument();
    });
    await fireEvent.click(restoreBackupBtn);

    await waitFor(() => {
      expect(screen.getByText('Restore Instance from Backup')).toBeInTheDocument();
    });

    // The old dead "Docker Image" field (never read by the backend) is gone.
    expect(screen.queryByLabelText('Docker Image (Optional)')).not.toBeInTheDocument();

    await fireEvent.input(screen.getByLabelText('New Instance Name'), { target: { value: 'restored-eln' } });
    await fireEvent.input(screen.getByLabelText('Access Address'), { target: { value: 'http://localhost:4010' } });
    await fireEvent.input(screen.getByLabelText('Database Backup File (Absolute path)'), { target: { value: '/backups/db.sql.gz' } });
    await fireEvent.input(screen.getByLabelText('Data Backup File (Absolute path)'), { target: { value: '/backups/data.tar.gz' } });
    await fireEvent.input(screen.getByLabelText(/^Instance Folder Archive/), { target: { value: '/backups/external.tar.gz' } });

    // The button is disabled while the dashboard is still loading.
    const restoreCreateBtn = screen.getByRole('button', { name: 'Restore & Create' });
    await waitFor(() => {
      expect(restoreCreateBtn).not.toBeDisabled();
    });
    await fireEvent.click(restoreCreateBtn);

    await waitFor(() => {
      expect(server.lastRestoreInstanceBody).not.toBeNull();
    });
    expect(server.lastRestoreInstanceBody).toMatchObject({
      givenName: 'restored-eln',
      accessAddress: 'http://localhost:4010',
      dbFile: '/backups/db.sql.gz',
      dataFile: '/backups/data.tar.gz',
      folderFile: '/backups/external.tar.gz'
    });
    expect(server.lastRestoreInstanceBody).not.toHaveProperty('image');
  });

  // Restore by replacement: pick a full snapshot, the newest
  // preselected; keep the name (the default) or, after a warning, give a new
  // one; the choices go as they are and the porting summary is shown.
  it('restores through the wizard, the newest snapshot preselected', async () => {
    render(App);
    await screen.findByRole('group', { name: 'testinst' });

    await fireEvent.click(await screen.findByRole('button', { name: 'Restore from Backup' }));
    const picker = await screen.findByLabelText('Full snapshot to restore');
    await waitFor(() => expect(picker.value).toBe('20260606-180000'));
    expect(screen.getByRole('option', { name: '20260606-180000 taken 2026-06-06 18:00:00, ELN 4.0.2 (newest)' })).toBeInTheDocument();
    await fireEvent.change(picker, { target: { value: '20260520-120000' } });
    await fireEvent.click(screen.getByRole('button', { name: 'Next' }));

    const takeName = await screen.findByRole('checkbox', { name: /takes the name/ });
    expect(takeName).toBeChecked();
    await fireEvent.click(takeName);
    expect(await screen.findByText(/may break/)).toBeInTheDocument();
    await fireEvent.input(screen.getByLabelText('Name of the new instance'), { target: { value: 'back' } });
    await fireEvent.click(screen.getByRole('checkbox', { name: /Move the backups/ }));

    const submit = within(takeName.closest('form')).getByRole('button', { name: 'Restore' });
    await waitFor(() => expect(submit).not.toBeDisabled());
    await fireEvent.click(submit);
    await waitFor(() => expect(server.lastRollbackBody).toMatchObject({
      stamp: '20260520-120000', takeName: false, newName: 'back', moveBackups: false, moveSchedules: true, removeRetired: false
    }));
    expect(await screen.findByText('Restored testinst from snapshot 20260520-120000.')).toBeInTheDocument();
    expect(screen.getByText('instance: testinst-ab12 -> testinst-cd34')).toBeInTheDocument();
  });

  // A snapshot at the remote place is restored through the same wizard: it
  // names the set and the place, and the request asks the server to fetch it.
  it('restores a snapshot from the remote place through the wizard', async () => {
    server.snapshotPlace = { kind: 'snapshot', location: 's3:https://s3.example.org/b/snaps', local: false, set: [], backends: [] };
    render(App);
    await openBackups();
    await fireEvent.click(await screen.findByRole('button', { name: 'Restore 20261210-050000' }));
    expect(await screen.findByText(/fetched to this computer first/)).toBeInTheDocument();
    await fireEvent.click(screen.getByRole('button', { name: 'Next' }));
    const takeName = await screen.findByRole('checkbox', { name: /takes the name/ });
    const submit = within(takeName.closest('form')).getByRole('button', { name: 'Restore' });
    await waitFor(() => expect(submit).not.toBeDisabled());
    await fireEvent.click(submit);
    await waitFor(() => expect(server.lastRollbackBody).toMatchObject({ stamp: '20261210-050000', archiveId: '', remote: true, takeName: true }));
  });

  // Upgrade, rollback, duplicate and restore refresh the dashboard
  // after success; the refresh must not clear the success message at once.
  it('keeps the success message after an action refreshes the dashboard', async () => {
    render(App);
    await screen.findByRole('group', { name: 'testinst' });

    await fireEvent.click(await screen.findByRole('button', { name: 'Upgrade' }));
    await fireEvent.change(await screen.findByLabelText('Action'), { target: { value: 'pull-only' } });
    const submit = await screen.findByRole('button', { name: 'Pull Image' });
    await waitFor(() => expect(submit).not.toBeDisabled());
    await fireEvent.click(submit);
    expect(await screen.findByText('Upgrade preparation completed (pull-only).')).toBeInTheDocument();
  });
});
