import '@testing-library/jest-dom';
import { render, screen, fireEvent, waitFor, within } from '@testing-library/svelte';
import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import PluginsView from './PluginsView.svelte';
import { createSettingsState } from '../state/system-settings.svelte.js';
import { ask } from '../state/ask.svelte.js';

vi.mock('../state/ask.svelte.js', () => ({ ask: vi.fn(async () => true), askText: vi.fn(async () => '') }));

const reply = (data, status = 200) => Promise.resolve({ ok: status < 300, status, json: () => Promise.resolve(data), text: () => Promise.resolve(JSON.stringify(data)) });

describe('proxy types, removal and containers of your own', () => {
  let state, notify, status, calls, answers;

  beforeEach(() => {
    calls = [];
    answers = {};
    status = { status: 'Running', configured: { proxyType: 'nginx', httpPort: 80, httpsPort: 443, sslType: 'none' } };
    globalThis.fetch = vi.fn((url, options = {}) => {
      const path = url.replace(/^.*\/api/, '/api');
      calls.push({ path, body: options.body ? JSON.parse(options.body) : null });
      if (answers[path]) {
        const a = answers[path];
        return typeof a === 'function' ? a(options) : a;
      }
      if (path === '/api/system/proxy/status') return reply(status);
      return reply({ status: 'success' });
    });
    notify = { setLoading: vi.fn(), setError: vi.fn(), setSuccess: vi.fn() };
    state = createSettingsState({ backendUrl: '', notify, onInstancesChanged: vi.fn() });
    ask.mockReset().mockResolvedValue(true);
  });
  afterEach(() => vi.restoreAllMocks());

  async function setup(configured) {
    if (configured) status.configured = { ...status.configured, proxyType: configured };
    if (configured === 'traefik') status.shared = { network: 'chemorc-shared', label: 'chemorc.route', otherContainers: ['blog', 'wiki'] };
    render(PluginsView, { settings: state });
    await state.fetchProxyStatus();
    await screen.findByLabelText('Proxy Type');
  }
  const options = () => Array.from(screen.getByLabelText('Proxy Type').querySelectorAll('option')).map((o) => o.value);

  it('offers every type for nginx and for no proxy', async () => {
    await setup('nginx');
    expect(options()).toEqual(['nginx', 'traefik', 'apache']);
    expect(screen.queryByText(/To change to another type/)).not.toBeInTheDocument();
  });

  it('offers every type while no proxy is configured, and no Remove button', async () => {
    delete status.configured;
    status.status = 'Not Configured';
    render(PluginsView, { settings: state });
    await state.fetchProxyStatus();
    expect(options()).toEqual(['nginx', 'traefik', 'apache']);
    expect(screen.queryByRole('button', { name: 'Remove Proxy' })).not.toBeInTheDocument();
  });

  it.each(['traefik', 'apache'])('locks the select to %s, with the way out', async (type) => {
    await setup(type);
    expect(options()).toEqual([type]);
    expect(screen.getByLabelText('Proxy Type')).toBeDisabled();
    expect(screen.getByText(/To change to another type, remove the proxy first/)).toBeInTheDocument();
  });

  it('removes the proxy after the question and offers the restarts', async () => {
    await setup('nginx');
    answers['/api/system/proxy/remove'] = reply({ status: 'success', restartInstances: ['main'] });
    delete status.configured;
    await fireEvent.click(screen.getByRole('button', { name: 'Remove Proxy' }));
    await waitFor(() => expect(calls.some((c) => c.path === '/api/system/proxy/remove')).toBe(true));
    expect(ask.mock.calls[0][0]).toMatch(/kept aside, with its certificates/);
    expect(ask.mock.calls[0][0]).toMatch(/Network Dashboard stops/);
    expect(await screen.findByRole('button', { name: 'Restart main' })).toBeInTheDocument();
    await waitFor(() => expect(screen.queryByRole('button', { name: 'Remove Proxy' })).not.toBeInTheDocument());
    expect(options()).toEqual(['nginx', 'traefik', 'apache']);
  });

  it('asks again for the Network Dashboard\'s state once the proxy is gone', async () => {
    await setup('nginx');
    answers['/api/system/proxy/remove'] = reply({ status: 'success', restartInstances: [] });
    delete status.configured;
    await fireEvent.click(screen.getByRole('button', { name: 'Remove Proxy' }));
    await waitFor(() => expect(calls.some((c) => c.path === '/api/system/proxy/remove')).toBe(true));
    await waitFor(() => {
      const removed = calls.findIndex((c) => c.path === '/api/system/proxy/remove');
      expect(calls.slice(removed).some((c) => c.path === '/api/system/goaccess/status')).toBe(true);
    });
  });

  it('removes nothing when the question is declined', async () => {
    await setup('nginx');
    ask.mockReset().mockResolvedValue(false);
    await fireEvent.click(screen.getByRole('button', { name: 'Remove Proxy' }));
    await Promise.resolve();
    expect(calls.some((c) => c.path === '/api/system/proxy/remove')).toBe(false);
  });

  it('shows the text of a refusal', async () => {
    await setup('nginx');
    answers['/api/system/proxy/remove'] = reply({ error: 'The ELN of main shows the Shibboleth button.' }, 400);
    await fireEvent.click(screen.getByRole('button', { name: 'Remove Proxy' }));
    await waitFor(() => expect(notify.setError).toHaveBeenLastCalledWith('The ELN of main shows the Shibboleth button.'));
  });

  describe.each([
    ['Stop Proxy', '/api/system/proxy/stop', 'stops'],
    ['Remove Proxy', '/api/system/proxy/remove', 'is removed']
  ])('%s while other containers use Traefik', (label, path, verb) => {
    beforeEach(async () => {
      await setup('traefik');
      answers[path] = (options) =>
        options.body ? reply({ status: 'success', restartInstances: [] }) : reply({ error: 'others', confirm: 'otherContainers', otherContainers: ['blog', 'wiki'] }, 409);
    });

    it('asks for the typed word, then repeats with force', async () => {
      await fireEvent.click(screen.getByRole('button', { name: label }));
      const dialog = await screen.findByTestId('proxy-other-containers');
      expect(dialog).toHaveTextContent('blog, wiki');
      expect(dialog).toHaveTextContent(`once it ${verb}`);
      const button = within(dialog).getByRole('button', { name: label });
      expect(button).toBeDisabled();
      const input = within(dialog).getByLabelText(/Type traefik/);
      await fireEvent.input(input, { target: { value: 'Traefik' } });
      expect(button).toBeDisabled();
      await fireEvent.input(input, { target: { value: 'traefik' } });
      expect(button).toBeEnabled();
      await fireEvent.click(button);
      await waitFor(() => expect(calls.filter((c) => c.path === path).map((c) => c.body)).toEqual([null, { force: true }]));
      expect(screen.queryByTestId('proxy-other-containers')).not.toBeInTheDocument();
      expect(notify.setError.mock.calls.filter(([m]) => m)).toEqual([]);
    });

    it('changes nothing on Cancel', async () => {
      await fireEvent.click(screen.getByRole('button', { name: label }));
      const dialog = await screen.findByTestId('proxy-other-containers');
      await fireEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }));
      expect(screen.queryByTestId('proxy-other-containers')).not.toBeInTheDocument();
      expect(calls.filter((c) => c.path === path)).toHaveLength(1);
    });
  });

  it('shows the containers of your own for Traefik only', async () => {
    await setup('traefik');
    const section = screen.getByTestId('proxy-own-containers');
    expect(section).toHaveTextContent('chemorc-shared');
    expect(section).toHaveTextContent('chemorc.route');
    expect(section).toHaveTextContent('traefik.enable=true');
    expect(section).toHaveTextContent('traefik.docker.network=chemorc-shared');
    expect(section).toHaveTextContent('Used now by: blog, wiki');
  });

  it('shows no such section for nginx', async () => {
    await setup('nginx');
    expect(screen.queryByTestId('proxy-own-containers')).not.toBeInTheDocument();
  });
});
