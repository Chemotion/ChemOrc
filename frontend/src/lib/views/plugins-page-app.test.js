import { render, screen, fireEvent, waitFor, within, cleanup } from '@testing-library/svelte';
import { describe, it, expect, beforeEach } from 'vitest';
import App from '../../App.svelte';
import { mockServer, server } from '../../../test/app.js';

// The web tools of the Plugins page, and their links, in the whole dashboard.
describe('App Dashboard', () => {
  let fetchSpy;

  beforeEach(() => {
    fetchSpy = mockServer();
  });

  it('navigates to Plugins and Advanced and fetches proxy/dozzle/stale status', async () => {
    render(App);

    await screen.findByRole('group', { name: 'testinst' });

    await fireEvent.click(screen.getByRole('button', { name: 'Advanced' }));
    await waitFor(() => {
      expect(fetchSpy).toHaveBeenCalledWith(expect.stringContaining('/api/system/cleanup/stale'), expect.any(Object));
    });
    await waitFor(() => expect(screen.getByText('stale_vol')).toBeInTheDocument());

    await fireEvent.click(screen.getByRole('button', { name: 'Plugins' }));
    await waitFor(() => {
      expect(fetchSpy).toHaveBeenCalledWith(expect.stringContaining('/api/system/proxy/status'), expect.any(Object));
      expect(fetchSpy).toHaveBeenCalledWith(expect.stringContaining('/api/system/dozzle/status'), expect.any(Object));
    });

    await waitFor(() => {
      expect(screen.getByText('Reverse Proxy Settings')).toBeInTheDocument();
      expect(screen.getByText('Log Viewer (Dozzle)')).toBeInTheDocument();
      expect(screen.queryByTestId('parcel-panel')).not.toBeInTheDocument();
    });
    // the port field starts from the server's default (not from
    // its own 9999, against the CLI's 24367)
    await waitFor(() => expect(screen.getByLabelText('Dozzle Port')).toHaveValue(24367));
  });

  // The link to Dozzle shows while it runs, at the path the dashboard's
  // server serves it under: the same link locally and through `gui connect`.
  it('offers an Open Dozzle link only while Dozzle runs, at the path the API reports', async () => {
    render(App);
    await screen.findByRole('group', { name: 'testinst' });
    await fireEvent.click(screen.getByRole('button', { name: 'Plugins' }));
    await screen.findByText('Log Viewer (Dozzle)');
    await waitFor(() => expect(screen.getByLabelText('Dozzle Port')).toHaveValue(24367));
    expect(screen.queryByRole('link', { name: 'Open Dozzle' })).not.toBeInTheDocument();

    await fireEvent.click(screen.getByRole('button', { name: 'Start Dozzle' }));
    const link = await screen.findByRole('link', { name: 'Open Dozzle' });
    expect(link).toHaveAttribute('href', '/dozzle/');
    expect(link).toHaveAttribute('target', '_blank');

    await fireEvent.click(screen.getByRole('button', { name: 'Stop Dozzle' }));
    await waitFor(() => expect(screen.queryByRole('link', { name: 'Open Dozzle' })).not.toBeInTheDocument());
  });

  // The sidebar lists what is set up: a stopped tool stays, greyed out, and
  // Traefik's dashboard needs Traefik.
  it('lists the tools that are set up in the sidebar', async () => {
    server.dozzleStatus = 'Running';
    server.goAccess = { status: 'Stopped', port: 24368, anonymize: true };
    render(App);
    const tools = within(await screen.findByRole('navigation', { name: 'Tools' }));
    await tools.findByRole('link', { name: 'System Dashboard' });
    expect(await tools.findByRole('link', { name: 'Dozzle (Logs)' })).toHaveAttribute('href', '/dozzle/');
    const stopped = await tools.findByRole('link', { name: 'Network Dashboard' });
    expect(stopped).toHaveAttribute('aria-disabled', 'true');
    expect(stopped).not.toHaveAttribute('href');
    expect(stopped).toHaveAttribute('title', expect.stringContaining('Plugins'));
    expect(tools.queryByText(/Traefik/)).not.toBeInTheDocument();
    cleanup();

    server.traefikPath = '/traefik/';
    server.proxyStatus = 'Running';
    server.goAccess.status = 'Not Configured';
    render(App);
    const after = within(await screen.findByRole('navigation', { name: 'Tools' }));
    expect(await after.findByRole('link', { name: 'Traefik Dashboard' })).toHaveAttribute('href', '/traefik/');
    expect(after.queryByText(/Network Dashboard/)).not.toBeInTheDocument();
  });

  it('links the running System Dashboard and says whose figures it shows', async () => {
    render(App);
    await screen.findByRole('group', { name: 'testinst' });
    await fireEvent.click(screen.getByRole('button', { name: 'Plugins' }));
    const card = within(await screen.findByTestId('plugin-glances'));
    expect(await card.findByRole('link', { name: 'Open System Dashboard' })).toHaveAttribute('href', '/glances/');
    expect(card.getByText(/virtual machine Docker runs in/)).toBeInTheDocument();
  });

  // The Network Dashboard reads the proxy's log: without a proxy its card
  // stays, blocked with the reason. With one it is set up and started, and
  // opens once it runs. What was typed and not saved survives.
  it('blocks the Network Dashboard without a proxy, and sets it up with one', async () => {
    server.proxyStatus = 'Not Configured';
    render(App);
    await screen.findByRole('group', { name: 'testinst' });
    await fireEvent.click(screen.getByRole('button', { name: 'Plugins' }));
    let card = within(await screen.findByTestId('plugin-goaccess'));
    await waitFor(() => expect(card.getByLabelText('Network Dashboard Port')).toHaveValue(24368));
    expect(card.getByText(/needs a reverse proxy/)).toBeInTheDocument();
    expect(card.getByRole('button', { name: 'Save Configuration' })).toBeDisabled();
    expect(card.getByRole('button', { name: /Start Network Dashboard/ })).toBeDisabled();
    cleanup();

    server.proxyConfigured = { proxyType: 'nginx', httpPort: 80, httpsPort: 443, sslType: 'none' };
    render(App);
    await screen.findByRole('group', { name: 'testinst' });
    await fireEvent.click(screen.getByRole('button', { name: 'Plugins' }));
    card = within(await screen.findByTestId('plugin-goaccess'));
    await waitFor(() => expect(card.getByLabelText('Network Dashboard Port')).toHaveValue(24368));
    expect(card.queryByText(/needs a reverse proxy/)).toBeNull();
    expect(card.getByRole('button', { name: 'Open Network Dashboard' })).toBeDisabled();
    expect(card.getByRole('button', { name: /Start Network Dashboard/ })).toBeDisabled();

    const anonymize = card.getByLabelText(/Leave out the last part/);
    expect(anonymize).toBeChecked();
    await fireEvent.click(anonymize);
    await fireEvent.click(card.getByRole('button', { name: 'Save Configuration' }));
    await waitFor(() => expect(card.getByRole('button', { name: /Start Network Dashboard/ })).toBeEnabled());
    expect(server.goAccess).toMatchObject({ port: 24368, anonymize: false });
    expect(anonymize).not.toBeChecked();

    await fireEvent.click(card.getByRole('button', { name: /Start Network Dashboard/ }));
    expect(await card.findByRole('link', { name: 'Open Network Dashboard' })).toHaveAttribute('href', '/goaccess/');
  });

  // Traefik's dashboard is linked while Traefik is the configured proxy.
  it('offers an Open Traefik Dashboard link only when Traefik is the proxy, and runs', async () => {
    render(App);
    await screen.findByRole('group', { name: 'testinst' });
    await fireEvent.click(screen.getByRole('button', { name: 'Plugins' }));
    await screen.findByText('Reverse Proxy Settings');
    expect(screen.queryByRole('link', { name: 'Open Traefik Dashboard' })).not.toBeInTheDocument();
    cleanup();

    server.traefikPath = '/traefik/';
    server.proxyConfigured = { proxyType: 'traefik', httpPort: 80, httpsPort: 443, sslType: 'none' };
    render(App);
    await screen.findByRole('group', { name: 'testinst' });
    await fireEvent.click(screen.getByRole('button', { name: 'Plugins' }));
    expect(await screen.findByRole('button', { name: 'Open Traefik Dashboard' })).toBeDisabled();
    await fireEvent.click(screen.getByRole('button', { name: 'Start Proxy' }));
    const link = await screen.findByRole('link', { name: 'Open Traefik Dashboard' });
    expect(link).toHaveAttribute('href', '/traefik/');
    expect(link).toHaveAttribute('target', '_blank');
  });
});
