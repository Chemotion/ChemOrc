import { render, screen, fireEvent, waitFor, within } from '@testing-library/svelte';
import { describe, it, expect, beforeEach, vi } from 'vitest';
import TelemetryPanel from './TelemetryPanel.svelte';
import { createSettingsState } from '../state/system-settings.svelte.js';

const reply = (data, ok = true, status = 200) => Promise.resolve({ ok, status, json: () => Promise.resolve(data) });

describe('telemetry card', () => {
  let state;
  let calls;
  let notify;
  let enabled;
  let airgapped;
  let endpointSet;
  let receiverSilent;
  let keyAlg;
  let registerAvailable;
  let registerAnswer;
  let registerBodies;

  const telemetryAnswer = () => ({
    state: {
      enabled,
      airgapped,
      endpointSet,
      receiverSilent,
      installId: enabled ? 'a'.repeat(32) : '',
      lastSent: enabled ? '2026-12' : '',
      failures: enabled ? 2 : 0,
      keyAlg
    },
    preview: {
      body: '{"install_id":"abc","public_key":"<redacted here>","instances":[]}',
      note: 'The public key and the signature headers are added when the report is sent.',
      example: !enabled
    },
    privacyUrl: 'https://example.org/privacy-telemetry.md',
    registerAvailable
  });

  beforeEach(() => {
    enabled = false;
    airgapped = false;
    endpointSet = true;
    receiverSilent = false;
    keyAlg = '';
    registerAvailable = true;
    registerAnswer = { status: 'success', sent: true, dryRun: false };
    registerBodies = [];
    calls = [];
    notify = { setLoading: vi.fn(), setError: vi.fn(), setSuccess: vi.fn() };
    globalThis.fetch = vi.fn((url, options = {}) => {
      calls.push(`${options.method || 'GET'} ${url}`);
      if (url.endsWith('/api/system/telemetry/enable')) {
        enabled = true;
        return reply({ status: 'success' });
      }
      if (url.endsWith('/api/system/telemetry/disable')) {
        enabled = false;
        return reply({ status: 'success', noticeDelivered: false });
      }
      if (url.endsWith('/api/system/telemetry/register')) {
        registerBodies.push(options.body);
        return reply(registerAnswer);
      }
      if (url.endsWith('/api/system/telemetry')) return reply(telemetryAnswer());
      return reply({});
    });
    state = createSettingsState({ backendUrl: '', notify });
  });

  it('shows it off with the example preview and the privacy link', async () => {
    render(TelemetryPanel, { settings: state });
    await state.fetchTelemetry();
    await waitFor(() => expect(screen.getByText('Off')).toBeInTheDocument());
    // the report is a table; the exact JSON is behind a toggle
    const table = screen.getByTestId('telemetry-table');
    expect(within(table).getByText('install_id').closest('tr').textContent).toContain('abc');
    expect(within(table).getByText('public_key').closest('tr').textContent).toMatch(/<redacted here>.*signature/);
    expect(screen.queryByTestId('telemetry-preview')).toBeNull();
    await fireEvent.click(screen.getByRole('button', { name: 'Show the exact report' }));
    expect(screen.getByTestId('telemetry-preview').textContent).toContain('"install_id":"abc"');
    expect(screen.getByTestId('telemetry-preview').textContent).toContain('"public_key":"<redacted here>"');
    await fireEvent.click(screen.getByRole('button', { name: 'Hide the exact report' }));
    expect(screen.queryByTestId('telemetry-preview')).toBeNull();
    expect(screen.getByText(/an example, made now/)).toBeInTheDocument();
    expect(screen.getByTestId('telemetry-preview-note').textContent).toContain('added when the report is sent');
    expect(screen.queryByText(/X-Telemetry/)).toBeNull();
    expect(screen.getByRole('link', { name: 'Privacy notice' })).toHaveAttribute('href', 'https://example.org/privacy-telemetry.md');
    expect(screen.getByText(/each instance's address/)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Enable telemetry' })).toBeEnabled();
  });

  it('enables, then offers disable, and tells when the notice was not delivered', async () => {
    render(TelemetryPanel, { settings: state });
    await state.fetchTelemetry();
    await fireEvent.click(await screen.findByRole('button', { name: 'Enable telemetry' }));
    await waitFor(() => expect(screen.getByText('On')).toBeInTheDocument());
    expect(calls).toContain('POST /api/system/telemetry/enable');
    expect(notify.setSuccess).toHaveBeenCalledWith('Telemetry is on');
    expect(screen.getByTestId('telemetry-failures').textContent).toContain('2 failed in a row');

    await fireEvent.click(screen.getByRole('button', { name: 'Disable telemetry' }));
    await waitFor(() => expect(screen.getByText('Off')).toBeInTheDocument());
    expect(calls).toContain('POST /api/system/telemetry/disable');
    expect(notify.setSuccess).toHaveBeenCalledWith('Telemetry is off; the withdrawal notice could not be delivered');
  });

  it('names the key\'s algorithm and offers no key upgrade', async () => {
    keyAlg = 'mldsa44-ed25519';
    render(TelemetryPanel, { settings: state });
    await state.fetchTelemetry();
    await waitFor(() => expect(screen.getByTestId('telemetry-key-alg').textContent).toContain('mldsa44-ed25519'));
    expect(screen.queryByRole('button', { name: /upgrade/i })).not.toBeInTheDocument();
    expect(state.upgradeTelemetryKey).toBeUndefined();
  });

  it('cannot be enabled while air-gapped', async () => {
    airgapped = true;
    render(TelemetryPanel, { settings: state });
    await state.fetchTelemetry();
    await waitFor(() => expect(screen.getByTestId('telemetry-airgapped')).toBeInTheDocument());
    expect(screen.getByRole('button', { name: 'Enable telemetry' })).toBeDisabled();
  });

  it('says nothing is sent when the build has no address', async () => {
    endpointSet = false;
    render(TelemetryPanel, { settings: state });
    await state.fetchTelemetry();
    await waitFor(() => expect(screen.getByTestId('telemetry-no-endpoint')).toBeInTheDocument());
  });

  it('says reports wait while the receiver does not answer', async () => {
    enabled = true;
    receiverSilent = true;
    render(TelemetryPanel, { settings: state });
    await state.fetchTelemetry();
    await waitFor(() => expect(screen.getByTestId('telemetry-receiver-silent')).toBeInTheDocument());
  });

  it('reports a refused enable through the error notice', async () => {
    globalThis.fetch = vi.fn(() => reply({ error: 'this installation is air-gapped' }, false, 400));
    await state.enableTelemetry();
    expect(notify.setError).toHaveBeenCalled();
    expect(notify.setSuccess).not.toHaveBeenCalledWith('Telemetry is on');
  });

  it('is fetched with the other settings', () => {
    state.fetchAll();
    expect(calls).toContain('GET /api/system/telemetry');
  });

  it('registers an address for the mailing list, sending the address alone', async () => {
    render(TelemetryPanel, { settings: state });
    await state.fetchTelemetry();
    const input = await screen.findByLabelText('Chemotion ELN mailing list');
    expect(screen.getByRole('button', { name: 'Register' })).toBeDisabled();
    await fireEvent.input(input, { target: { value: ' someone@example.org ' } });
    await fireEvent.click(screen.getByRole('button', { name: 'Register' }));
    await waitFor(() => expect(registerBodies).toHaveLength(1));
    expect(JSON.parse(registerBodies[0])).toEqual({ email: 'someone@example.org' });
    expect(calls).toContain('POST /api/system/telemetry/register');
    await waitFor(() => expect(notify.setSuccess).toHaveBeenCalledWith(expect.stringContaining('Thank you')));
    expect(state.registerEmail).toBe('');
  });

  it('says when the address could not be sent, and keeps it in the form', async () => {
    registerAnswer = { status: 'success', sent: false, dryRun: false };
    state.registerEmail = 'someone@example.org';
    await state.registerForMailingList();
    expect(notify.setError).toHaveBeenCalledWith(expect.stringContaining('could not be sent'));
    expect(state.registerEmail).toBe('someone@example.org');
  });

  it('offers no form when no address can be sent', async () => {
    registerAvailable = false;
    render(TelemetryPanel, { settings: state });
    await state.fetchTelemetry();
    await waitFor(() => expect(screen.getByText('Off')).toBeInTheDocument());
    expect(screen.queryByTestId('register-form')).not.toBeInTheDocument();
  });
});
