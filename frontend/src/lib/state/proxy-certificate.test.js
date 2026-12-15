import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';
import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import PluginsView from '../views/PluginsView.svelte';
import { createSettingsState } from './system-settings.svelte.js';

const reply = (data, ok = true, status = 200) =>
  Promise.resolve({ ok, status, json: () => Promise.resolve(data), text: () => Promise.resolve(JSON.stringify(data)) });

const usable = { name: 'eln.example.org', hosts: ['eln.example.org'], issuer: 'Example CA', until: '2027-12-01T00:00:00Z', daysLeft: 352, chain: [], warnings: ['The certificate of "Example Root" is not included.'] };

describe("the user's own certificate", () => {
  let state;
  let notify;
  let status;
  let check;
  let sent;

  beforeEach(async () => {
    status = { status: 'Stopped', customCertificateHelp: 'Three files.', configured: { proxyType: 'nginx', httpPort: 80, httpsPort: 443, sslType: 'custom' } };
    check = () => reply(usable);
    sent = [];
    globalThis.fetch = vi.fn((url, options) => {
      if (options?.body) sent.push([url, JSON.parse(options.body)]);
      if (url.endsWith('/certificate/check')) return check();
      if (url.endsWith('/proxy/configure')) return reply({ status: 'success' });
      return reply(status);
    });
    notify = { setLoading: vi.fn(), setError: vi.fn(), setSuccess: vi.fn() };
    state = createSettingsState({ backendUrl: '', notify });
    render(PluginsView, { settings: state });
    await state.fetchProxyStatus();
  });
  afterEach(() => vi.restoreAllMocks());

  const save = () => screen.getAllByRole('button', { name: 'Save Configuration' })[0]; // the proxy's form comes first
  const choose = async (label, name, text) => {
    const file = new File([text], name);
    file.text ??= () => Promise.resolve(text);
    await fireEvent.change(await screen.findByLabelText(label), { target: { files: [file] } });
  };

  it('checks the files, shows what they are, and sends them when saved', async () => {
    await choose('Certificate', 'eln.pem', 'CERT');
    await choose('Private key', 'eln.key', 'KEY');
    expect(await screen.findByText('The new certificate can be used')).toBeInTheDocument();
    expect(screen.getByText('Example CA')).toBeInTheDocument();
    expect(screen.getByText(/Example Root/)).toBeInTheDocument();
    await fireEvent.click(save());
    await waitFor(() => expect(notify.setSuccess).toHaveBeenLastCalledWith('Proxy configuration saved successfully'));
    expect(sent.find(([url]) => url.endsWith('/configure'))[1].certificate).toEqual({ certificate: 'CERT', key: 'KEY', chain: '' });
    expect(state.proxyCertificate.chosen).toBe(false);
  });

  it('does not save files the server refuses', async () => {
    check = () => reply({ error: 'the key does not belong to the certificate' }, false, 400);
    await choose('Certificate', 'eln.pem', 'CERT');
    expect(await screen.findByText('the key does not belong to the certificate')).toBeInTheDocument();
    expect(save()).toBeDisabled();
    await fireEvent.click(screen.getByRole('button', { name: 'Discard the files' }));
    expect(save()).toBeEnabled();
  });

  it('asks for the certificate when only the key is chosen', async () => {
    await choose('Private key', 'eln.key', 'KEY');
    expect(await screen.findByText("Choose the certificate's file too.")).toBeInTheDocument();
    expect(save()).toBeDisabled();
    expect(sent).toEqual([]);
  });

  it('refuses a file that is too large without reading it', async () => {
    await choose('Certificate', 'disk.img', 'x'.repeat(256 * 1024 + 1));
    expect(await screen.findByText('disk.img is too large to be a certificate or a key.')).toBeInTheDocument();
    expect(sent).toEqual([]);
  });

  it('shows the certificate the proxy has, and keeps it when none is chosen', async () => {
    status.certificate = { ...usable, warnings: [] };
    await state.fetchProxyStatus();
    expect(await screen.findByText("The proxy's certificate")).toBeInTheDocument();
    await fireEvent.click(save());
    await waitFor(() => expect(sent.length).toBe(1));
    expect(sent[0][1]).not.toHaveProperty('certificate');
  });
});
