import '@testing-library/jest-dom';
import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';
import { describe, it, expect, beforeEach, vi } from 'vitest';
import PluginsView from './PluginsView.svelte';
import { createSettingsState } from '../state/system-settings.svelte.js';

const reply = (data, ok = true, status = 200) => Promise.resolve({ ok, status, json: () => Promise.resolve(data) });

describe('proxy form and Shibboleth', () => {
  let state;
  let posts;
  let status;

  beforeEach(() => {
    posts = [];
    status = { status: 'Stopped', airgapped: false, configured: { proxyType: 'apache', httpPort: 80, httpsPort: 443, sslType: 'custom', shibboleth: true } };
    globalThis.fetch = vi.fn((url, options = {}) => {
      if (url.endsWith('/api/system/proxy/configure')) {
        posts.push(JSON.parse(options.body));
        return reply({ status: 'success', proxiedInstances: [] });
      }
      if (url.endsWith('/api/system/proxy/status')) return reply(status);
      return reply({});
    });
    state = createSettingsState({ backendUrl: '', notify: { setLoading: vi.fn(), setError: vi.fn(), setSuccess: vi.fn() } });
  });

  async function setup() {
    render(PluginsView, { settings: state });
    await state.fetchProxyStatus();
  }

  it('has no Shibboleth field and sends none', async () => {
    await setup();
    await screen.findByLabelText('Proxy Type');
    for (const text of [/Shibboleth SSO/, /IdP Metadata/, /Contact address on the error pages/, /SP key size/]) {
      expect(screen.queryByLabelText(text)).not.toBeInTheDocument();
    }
    await state.saveProxyConfig();
    await waitFor(() => expect(posts).toHaveLength(1));
    expect(Object.keys(posts[0]).filter((k) => k.toLowerCase().includes('shibboleth'))).toEqual([]);
  });

  it('locks the type to Apache and says how to change it', async () => {
    await setup();
    const select = await screen.findByLabelText('Proxy Type');
    expect(select).toBeDisabled();
    expect(select).toHaveAccessibleDescription(/To change to another type, remove the proxy first/);
  });

  it('offers the guide in the Sign-in section, also when air-gapped', async () => {
    status = { ...status, airgapped: true };
    await setup();
    const button = await screen.findByRole('button', { name: 'Set up Shibboleth sign-in' });
    expect(button.closest('[data-testid="sign-in"]')).not.toBeNull();
  });
});
