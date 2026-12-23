import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';
import { describe, it, expect, vi, afterEach } from 'vitest';
import RestoreBackupModal from './RestoreBackupModal.svelte';

const reply = (data) => Promise.resolve({ ok: true, status: 200, json: () => Promise.resolve(data) });

describe('RestoreBackupModal', () => {
  afterEach(() => vi.unstubAllGlobals());

  const props = (executeRestoreInstance, address) => ({
    instanceActions: { executeRestoreInstance },
    loading: false,
    restoreAccessAddress: address,
    restoreDBFile: '/b/db.sql.gz',
    restoreDataFile: '/b/data.tar.gz',
    restoreExternalFile: '',
    restoreGivenName: 'restored',
    restorePort: '',
    showRestoreBackupModal: true
  });

  it('does not restore on Enter while the address is not valid', async () => {
    vi.stubGlobal('fetch', vi.fn(() => reply({ ok: true, reason: '' })));
    const execute = vi.fn();
    render(RestoreBackupModal, props(execute, 'https://'));
    const form = screen.getByLabelText('Access Address').closest('form');
    await fireEvent.submit(form);
    expect(execute).not.toHaveBeenCalled();
  });

  it('restores on Enter once the address has passed', async () => {
    vi.stubGlobal('fetch', vi.fn(() => reply({ ok: true, reason: '' })));
    const execute = vi.fn();
    render(RestoreBackupModal, props(execute, 'https://eln.example.org'));
    await waitFor(() => expect(screen.getByRole('button', { name: /Restore/ })).toBeEnabled());
    await fireEvent.submit(screen.getByLabelText('Access Address').closest('form'));
    expect(execute).toHaveBeenCalledTimes(1);
  });
});
