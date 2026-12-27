import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';
import { describe, it, expect, beforeEach } from 'vitest';
import App from '../../App.svelte';
import { mockServer, server } from '../../../test/app.js';

// The reverse proxy of the Plugins page in the whole dashboard.
describe('App Dashboard', () => {
  let fetchSpy;

  beforeEach(() => {
    fetchSpy = mockServer();
  });

  it("explains what Let's Encrypt needs and prefills the address given before", async () => {
    render(App);

    await screen.findByRole('group', { name: 'testinst' });

    await fireEvent.click(screen.getByRole('button', { name: 'Plugins' }));
    const sslType = await screen.findByLabelText('SSL Setup Mode');
    await fireEvent.change(sslType, { target: { value: 'letsencrypt' } });

    const email = await screen.findByLabelText("Email address for Let's Encrypt");
    await waitFor(() => expect(email.value).toBe('team@example.org'));
    expect(screen.getByText('Your own email address.')).toBeInTheDocument();
    expect(screen.getByText('A public host name is the full name.')).toBeInTheDocument();
  });

  it('keeps Start Proxy off, with a hint, until a configuration is saved', async () => {
    render(App);
    await screen.findByRole('group', { name: 'testinst' });
    await fireEvent.click(screen.getByRole('button', { name: 'Plugins' }));
    await screen.findByText('Reverse Proxy Settings');
    expect(screen.getByRole('button', { name: 'Start Proxy' })).toBeDisabled();
    expect(screen.getByText('Save the settings first.')).toBeInTheDocument();
  });

  it('starts and stops the reverse proxy from the Plugins page', async () => {
    server.proxyConfigured = { proxyType: 'nginx', httpPort: 80, httpsPort: 443, sslType: 'none' };
    render(App);
    await screen.findByRole('group', { name: 'testinst' });
    await fireEvent.click(screen.getByRole('button', { name: 'Plugins' }));
    await waitFor(() => expect(screen.getByText('Reverse Proxy Settings')).toBeInTheDocument());
    await waitFor(() => expect(screen.getByRole('button', { name: 'Start Proxy' })).not.toBeDisabled());

    await fireEvent.click(screen.getByRole('button', { name: 'Start Proxy' }));
    await waitFor(() => {
      expect(fetchSpy).toHaveBeenCalledWith(expect.stringContaining('/api/system/proxy/start'), expect.objectContaining({ method: 'POST' }));
      expect(screen.getByRole('button', { name: 'Stop Proxy' })).toBeInTheDocument();
    });

    await fireEvent.click(screen.getByRole('button', { name: 'Stop Proxy' }));
    await waitFor(() => {
      expect(fetchSpy).toHaveBeenCalledWith(expect.stringContaining('/api/system/proxy/stop'), expect.objectContaining({ method: 'POST' }));
      expect(screen.getByRole('button', { name: 'Start Proxy' })).toBeInTheDocument();
    });
  });

  it('saves proxy configuration with edited fields from the Plugins page', async () => {
    render(App);
    await screen.findByRole('group', { name: 'testinst' });
    await fireEvent.click(screen.getByRole('button', { name: 'Plugins' }));
    await waitFor(() => expect(screen.getByText('Reverse Proxy Settings')).toBeInTheDocument());

    const httpPortInput = screen.getByLabelText('HTTP Port');
    await fireEvent.input(httpPortInput, { target: { value: '8080' } });

    // Two panels (proxy, dozzle) both have a "Save Configuration" button; the
    // first one in DOM order is the proxy panel.
    const [saveProxyBtn] = screen.getAllByRole('button', { name: 'Save Configuration' });
    await fireEvent.click(saveProxyBtn);
    await waitFor(() => {
      expect(fetchSpy).toHaveBeenCalledWith(
        expect.stringContaining('/api/system/proxy/configure'),
        expect.objectContaining({ method: 'POST', body: expect.stringContaining('"httpPort":8080') })
      );
    });
  });

  // Saving the form must not turn a configured proxy back into the defaults.
  it('starts the proxy form from what is configured', async () => {
    server.proxyConfigured = { proxyType: 'apache', httpPort: 8081, httpsPort: 8444, sslType: 'custom', shibboleth: false };
    render(App);
    await screen.findByRole('group', { name: 'testinst' });
    await fireEvent.click(screen.getByRole('button', { name: 'Plugins' }));
    await waitFor(() => expect(screen.getByLabelText('Proxy Type')).toHaveValue('apache'));
    expect(screen.getByLabelText('HTTP Port')).toHaveValue(8081);
    expect(screen.getByLabelText('SSL Setup Mode')).toHaveValue('custom');

    // a later status doesn't take back what was typed
    await fireEvent.input(screen.getByLabelText('HTTP Port'), { target: { value: '8090' } });
    await fireEvent.click(screen.getByRole('button', { name: 'Start Proxy' }));
    await screen.findByRole('button', { name: 'Stop Proxy' });
    expect(screen.getByLabelText('HTTP Port')).toHaveValue(8090);
  });

  // As the CLI does after configure: the instances whose PUBLIC_URL now is
  // the proxy's need a restart (if running) to pick it up.
  it('says which instances need a restart after a proxy configure', async () => {
    server.proxied = ['web', 'lab'];
    render(App);
    await screen.findByRole('group', { name: 'testinst' });
    await fireEvent.click(screen.getByRole('button', { name: 'Plugins' }));
    await waitFor(() => expect(screen.getByText('Reverse Proxy Settings')).toBeInTheDocument());

    const [saveProxyBtn] = screen.getAllByRole('button', { name: 'Save Configuration' });
    await fireEvent.click(saveProxyBtn);
    expect(await screen.findByText(
      "The public address (PUBLIC_URL) of web, lab now is the proxy's; restart the running ones to apply it."
    )).toBeInTheDocument();
  });

  // Traefik's dashboard port: asked for with Traefik only, started from what is configured.
  it("offers Traefik's dashboard port with Traefik only and sends it", async () => {
    server.proxyConfigured = { proxyType: 'traefik', httpPort: 80, httpsPort: 443, sslType: 'none', dashboardPort: 24371 };
    render(App);
    await screen.findByRole('group', { name: 'testinst' });
    await fireEvent.click(screen.getByRole('button', { name: 'Plugins' }));
    const field = await screen.findByLabelText('Traefik dashboard port (this machine only)');
    expect(field).toHaveValue(24371);
    await fireEvent.input(field, { target: { value: '24380' } });
    const [saveProxyBtn] = screen.getAllByRole('button', { name: 'Save Configuration' });
    await fireEvent.click(saveProxyBtn);
    await waitFor(() => {
      expect(fetchSpy).toHaveBeenCalledWith(
        expect.stringContaining('/api/system/proxy/configure'),
        expect.objectContaining({ method: 'POST', body: expect.stringContaining('"dashboardPort":24380') })
      );
    });
    // Traefik can only stay Traefik: the select offers no other type
    expect(Array.from(screen.getByLabelText('Proxy Type').querySelectorAll('option')).map((o) => o.value)).toEqual(['traefik']);
  });

  // A changed proxy type can't reach routed instances until they are restarted.
  it('names the running instances to restart after the proxy type changed', async () => {
    server.restart = ['web'];
    render(App);
    await screen.findByRole('group', { name: 'testinst' });
    await fireEvent.click(screen.getByRole('button', { name: 'Plugins' }));
    await waitFor(() => expect(screen.getByText('Reverse Proxy Settings')).toBeInTheDocument());

    const [saveProxyBtn] = screen.getAllByRole('button', { name: 'Save Configuration' });
    await fireEvent.click(saveProxyBtn);
    expect(await screen.findByText(
      "The proxy can't reach web until restarted."
    )).toBeInTheDocument();
  });

  // The proxy form has no Shibboleth field; the guide in the Sign-in section
  // does it. Let's Encrypt still needs the internet.
  it('leaves Shibboleth to the guide, and has no Let\'s Encrypt when air-gapped', async () => {
    server.airgapped = true;
    render(App);
    await screen.findByRole('group', { name: 'testinst' });
    await fireEvent.click(screen.getByRole('button', { name: 'Plugins' }));
    await fireEvent.change(await screen.findByLabelText('Proxy Type'), { target: { value: 'apache' } });
    expect(screen.queryByLabelText('Enable Shibboleth SSO integration')).not.toBeInTheDocument();
    const modes = [...screen.getByLabelText('SSL Setup Mode').options].map((o) => o.value);
    expect(modes).toEqual(['none', 'self-signed', 'custom']);

    const [saveProxyBtn] = screen.getAllByRole('button', { name: 'Save Configuration' });
    await fireEvent.click(saveProxyBtn);
    await waitFor(() => {
      expect(fetchSpy).toHaveBeenCalledWith(
        expect.stringContaining('/api/system/proxy/configure'),
        expect.objectContaining({ body: expect.not.stringContaining('hibboleth') })
      );
    });
  });
});
