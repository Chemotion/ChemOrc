import { render, screen, fireEvent, waitFor, within } from '@testing-library/svelte';
import { describe, it, expect, beforeEach } from 'vitest';
import App from '../../App.svelte';
import { tick } from 'svelte';
import { mockServer, openLine, openServices, server, serviceLine } from '../../../test/app.js';

// The Services page and the editor of its files in the whole dashboard.
describe('App Dashboard', () => {
  let fetchSpy;

  beforeEach(() => {
    fetchSpy = mockServer();
  });

  it('switches a service of the running instance with a restart', async () => {
    render(App);
    await openServices();
    const toggle = await screen.findByRole('checkbox', { name: 'Service ketchersvc on' });
    expect(toggle).not.toBeChecked();
    await waitFor(() => expect(toggle).toBeEnabled());
    await fireEvent.click(toggle);
    await fireEvent.click(screen.getByRole('button', { name: 'Restart ELN to Apply Changes' }));
    await waitFor(() => expect(fetchSpy).toHaveBeenCalledWith(
      expect.stringContaining('/api/instances/testinst/services/sources'),
      expect.objectContaining({ method: 'POST', body: JSON.stringify({ services: { ketchersvc: { source: 'here', address: '' } } }) })
    ));
    await waitFor(() => expect(fetchSpy).toHaveBeenCalledWith(expect.stringContaining('/api/instances/testinst/restart'), expect.any(Object)));
  });

  it('lists the services in the API order, the optional ones first, each with what it is for', async () => {
    render(App);
    await openServices();
    await screen.findByTestId('service-spectra');
    const names = [...document.querySelectorAll('.svc-line .svc-name')].map((e) => e.textContent.trim());
    expect(names).toEqual(['spectra', 'msconvert', 'converter', 'ketchersvc', 'indigo_service', 'pdftext', 'db', 'eln']);
    expect(serviceLine('spectra')).toHaveTextContent('Shows spectra and predicts NMR spectra');
    // msconvert goes on and off with spectra: no switch
    expect(serviceLine('msconvert').querySelector('input[type="checkbox"]')).toBeNull();
    expect(within(serviceLine('msconvert')).getByText('With spectra')).toHaveAttribute('title', 'msconvert is switched on and off together with spectra');
    // the .env is on the Instance page
    expect(screen.queryByText(/\.env/)).not.toBeInTheDocument();
  });

  it('renders a structured key/value form (not a textarea) for a structured config kind, and supports add/save/delete', async () => {
    render(App);

    const spectraRow = await openLine('spectra');
    await fireEvent.click(spectraRow.getByRole('button', { name: 'Edit Settings File' }));

    await waitFor(() => {
      expect(screen.getByRole('heading', { name: 'Edit Configuration: config/spectra.yml', level: 2 })).toBeInTheDocument();
    });

    // The structured form renders the existing key as a labeled input, not
    // the raw YAML textarea's "Save Configuration" button.
    await waitFor(() => {
      expect(screen.getByText('host')).toBeInTheDocument();
    });
    expect(screen.queryByRole('button', { name: 'Save Configuration' })).not.toBeInTheDocument();

    // Save an edit to the existing "host" (string) key.
    const hostInput = screen.getByLabelText('host');
    await fireEvent.input(hostInput, { target: { value: 'spectra2' } });
    const rowSaveBtn = hostInput.closest('.structured-config-row').querySelector('button.btn-save');
    await fireEvent.click(rowSaveBtn);

    await waitFor(() => {
      expect(fetchSpy).toHaveBeenCalledWith(
        expect.stringContaining('/api/instances/testinst/config/spectra'),
        expect.objectContaining({ method: 'POST', body: JSON.stringify({ key: 'host', value: 'spectra2' }) })
      );
    });

    // A save reloads the config, which renders the form again: wait for
    // that reload, so the next edit is not overwritten by it.
    await waitFor(() => {
      const reloads = fetchSpy.mock.calls.filter(([url, opts]) => String(url).includes('/config/spectra') && !(opts && opts.method));
      expect(reloads.length).toBeGreaterThanOrEqual(2);
    });
    await tick();

    // Editing the existing "port" (number) key must preserve its original
    // type — chem_orc.yml stores database.yml's `pool: 5` etc. as real YAML
    // integers, and re-saving through this text-input form must not quietly
    // turn it into the string "5001".
    const portInput = screen.getByLabelText('port');
    await fireEvent.input(portInput, { target: { value: '5001' } });
    await fireEvent.click(portInput.closest('.structured-config-row').querySelector('button.btn-save'));

    await waitFor(() => {
      expect(fetchSpy).toHaveBeenCalledWith(
        expect.stringContaining('/api/instances/testinst/config/spectra'),
        expect.objectContaining({ method: 'POST', body: JSON.stringify({ key: 'port', value: 5001 }) })
      );
    });

    // Add a brand-new key via the "Add key" affordance.
    await fireEvent.input(screen.getByLabelText('New configuration key name'), { target: { value: 'timeout' } });
    await fireEvent.input(screen.getByLabelText('New configuration key value'), { target: { value: '30' } });
    await fireEvent.click(screen.getByRole('button', { name: 'Add key' }));

    await waitFor(() => {
      expect(fetchSpy).toHaveBeenCalledWith(
        expect.stringContaining('/api/instances/testinst/config/spectra'),
        // sent as typed: the server works out the YAML type
        expect.objectContaining({ method: 'POST', body: JSON.stringify({ key: 'timeout', value: '30' }) })
      );
    });

    // Delete the "host" key.
    await waitFor(() => {
      expect(screen.getByLabelText('host')).toBeInTheDocument();
    });
    const deleteHostBtn = screen.getByLabelText('host').closest('.structured-config-row').querySelector('button.btn-delete');
    await fireEvent.click(deleteHostBtn);

    await waitFor(() => {
      expect(fetchSpy).toHaveBeenCalledWith(
        expect.stringContaining('/api/instances/testinst/config/spectra?key=host'),
        expect.objectContaining({ method: 'DELETE' })
      );
    });
  });

  it('edits config/converter.yml key by key like the others, and restores the image\'s file', async () => {
    render(App);

    const converterRow = await openLine('converter');
    await fireEvent.click(converterRow.getByRole('button', { name: 'Edit Settings File' }));

    await waitFor(() => {
      expect(screen.getByRole('heading', { name: 'Edit Configuration: config/converter.yml', level: 2 })).toBeInTheDocument();
    });

    // No whole-file text editor: the key/value form (with its Add key row).
    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Add key' })).toBeInTheDocument();
    });
    expect(screen.queryByRole('button', { name: 'Save Configuration' })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Download File' })).not.toBeInTheDocument();
    await fireEvent.click(screen.getByRole('button', { name: 'Close' }));

    // Restore (the whole-file DELETE): the image's own file comes back.
    const deleteBtn = converterRow.getByRole('button', { name: 'Restore Settings File' });
    await fireEvent.click(deleteBtn);

    await waitFor(() => {
      expect(screen.getByRole('heading', { name: "Restore the Image's File", level: 2 })).toBeInTheDocument();
    });

    await fireEvent.click(within(document.querySelector('.modal-card.modal-danger')).getByRole('button', { name: 'Restore' }));

    await waitFor(() => {
      expect(screen.queryByRole('heading', { name: "Restore the Image's File", level: 2 })).not.toBeInTheDocument();
    });
    expect(fetchSpy).toHaveBeenCalledWith(
      expect.stringContaining('/api/instances/testinst/configs/file?filename=config%2Fconverter.yml'),
      expect.objectContaining({ method: 'DELETE' })
    );
  });

  it('offers a restart after a structured config change while the instance is running, but not while stopped', async () => {
    render(App);

    const line = await openLine('spectra');

    // 1. Instance not running (per server.configWasRunning=false) -> saving a
    // changed value must not offer a restart.
    server.configWasRunning = false;
    await fireEvent.click(line.getByRole('button', { name: 'Edit Settings File' }));
    await waitFor(() => {
      expect(screen.getByLabelText('host')).toBeInTheDocument();
    });
    let hostInput = screen.getByLabelText('host');
    await fireEvent.input(hostInput, { target: { value: 'spectra-updated' } });
    await fireEvent.click(hostInput.closest('.structured-config-row').querySelector('button.btn-save'));

    await waitFor(() => {
      expect(fetchSpy).toHaveBeenCalledWith(
        expect.stringContaining('/api/instances/testinst/config/spectra'),
        expect.objectContaining({ method: 'POST' })
      );
    });
    expect(screen.queryByRole('heading', { name: 'Restart Instance to Apply Changes', level: 2 })).not.toBeInTheDocument();

    // 2. Instance running -> the same kind of change now offers a restart.
    server.configWasRunning = true;
    hostInput = screen.getByLabelText('host');
    await fireEvent.input(hostInput, { target: { value: 'spectra-updated-2' } });
    await fireEvent.click(hostInput.closest('.structured-config-row').querySelector('button.btn-save'));

    await waitFor(() => {
      expect(screen.getByRole('heading', { name: 'Restart Instance to Apply Changes', level: 2 })).toBeInTheDocument();
    });

    // Confirming triggers the same restart action/streaming overlay as the
    // dashboard's own "Restart" control.
    await fireEvent.click(screen.getByRole('button', { name: 'Restart Now' }));

    await waitFor(() => {
      expect(fetchSpy).toHaveBeenCalledWith(
        expect.stringContaining('/api/instances/testinst/restart'),
        expect.objectContaining({ method: 'POST' })
      );
    });
  });
});
