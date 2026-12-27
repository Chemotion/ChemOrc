import { render, screen, fireEvent, waitFor, within } from '@testing-library/svelte';
import { describe, it, expect, beforeEach } from 'vitest';
import App from '../../App.svelte';
import { mockServer, openBackups, openServices, server } from '../../../test/app.js';

// The Instance page in the whole dashboard: its operations and settings.
describe('App Dashboard', () => {
  let fetchSpy;

  beforeEach(() => {
    fetchSpy = mockServer();
  });

  // An instance below ELN 4 may only be upgraded,
  // stopped, backed up or removed. The dashboard says why and disables the
  // rest (the backend refuses them too).
  it('offers an instance below ELN 4 only upgrade, stop, backups and remove', async () => {
    server.upgradeRequired = 'testinst runs ELN 3.1.5; chemOrc manages ELN 4.0.0 and newer only. Upgrade it first: `chemOrc instance upgrade -i testinst`';
    render(App);

    await waitFor(() => {
      expect(screen.getByRole('alert')).toHaveTextContent('instance upgrade -i testinst');
    });
    for (const name of ['Start', 'Restart', 'Ping', 'Duplicate', 'Restore from Backup', 'Patch', "Reset ELN's code"]) {
      expect(screen.getByRole('button', { name })).toBeDisabled();
    }
    // (allowed ones wait for the dashboard to finish loading)
    await waitFor(() => {
      for (const name of ['Stop', 'Upgrade', 'Remove Instance']) {
        expect(screen.getByRole('button', { name })).not.toBeDisabled();
      }
    });
    await openBackups();
    for (const name of ['Full Snapshot', 'Database Only']) {
      await waitFor(() => expect(screen.getByRole('button', { name })).not.toBeDisabled());
    }
  });

  // A retired instance is shown greyed, with the suggestion to
  // remove it; it can't be restored or snapshotted.
  it('marks a retired instance and offers to remove it', async () => {
    server.retired = { since: '2026-12-07', replaced_by: 'testinst', replacedBy: 'fresh' };
    render(App);
    expect(await screen.findByText(/replaced this instance on 2026-12-07/)).toBeInTheDocument();
    await waitFor(() => expect(screen.getByRole('button', { name: 'Restore from Backup' })).toBeDisabled());
    await openBackups();
    expect(screen.getByRole('button', { name: 'Full Snapshot' })).toBeDisabled();
    await fireEvent.click(screen.getByRole('button', { name: 'Instance' }));
    await fireEvent.click(screen.getByRole('button', { name: 'Remove it' }));
    expect(await screen.findByText('Confirm Delete')).toBeInTheDocument();
  });

  it('shows no upgrade notice for a supported instance', async () => {
    render(App);
    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Duplicate' })).not.toBeDisabled();
    });
    expect(screen.queryByText('Upgrade required.')).not.toBeInTheDocument();
  });

  // ELN 4 images host NMRium themselves (NMRium is always built in): the dashboard has no NMRium row or toggle
  // and never asks the backend about it.
  it('has no NMRium row and never fetches an NMRium endpoint', async () => {
    render(App);
    await openServices();
    await screen.findByTestId('service-ketchersvc');
    expect(screen.queryByText('NMRium')).not.toBeInTheDocument();
    expect(screen.queryByText('Register for NMRium Hosting')).not.toBeInTheDocument();
    const nmriumCalls = fetchSpy.mock.calls.filter(([url]) => String(url).includes('nmrium'));
    expect(nmriumCalls).toEqual([]);
  });

  // Parity with `instance settings privileges minimal|standard`: the switch
  // sends the level, and a running instance is offered the restart the CLI
  // asks about; a stopped one is not.
  it('switches the privileges and offers a restart only when one is needed', async () => {
    render(App);

    let toggle;
    await waitFor(() => {
      toggle = screen.getByRole('checkbox', { name: 'Minimal privileges' });
      expect(toggle).not.toBeDisabled();
    });
    expect(toggle).not.toBeChecked();
    expect(screen.getByText("Standard (the images' own)")).toBeInTheDocument();

    // 1. stopped: no restart offered
    await fireEvent.click(toggle);
    await waitFor(() => {
      expect(server.lastPrivilegesBody).toEqual({ level: 'minimal' });
      expect(screen.getByRole('checkbox', { name: 'Minimal privileges' })).toBeChecked();
    });
    expect(screen.queryByRole('heading', { name: 'Restart Instance to Apply the Privileges', level: 2 })).not.toBeInTheDocument();

    // 2. running: back to standard offers the restart
    server.privilegesRestartNeeded = true;
    await fireEvent.click(screen.getByRole('checkbox', { name: 'Minimal privileges' }));
    await waitFor(() => {
      expect(server.lastPrivilegesBody).toEqual({ level: 'standard' });
      expect(screen.getByRole('heading', { name: 'Restart Instance to Apply the Privileges', level: 2 })).toBeInTheDocument();
    });
    await fireEvent.click(screen.getByRole('button', { name: 'Restart Now' }));
    await waitFor(() => {
      expect(fetchSpy).toHaveBeenCalledWith(
        expect.stringContaining('/api/instances/testinst/restart'),
        expect.objectContaining({ method: 'POST' })
      );
    });
  });

  // Parity with `instance settings networks shared|per-link`: the switch
  // sends the mode, and a running instance is offered the restart the CLI
  // asks about; a stopped one is not.
  it('switches the networks and offers a restart only when one is needed', async () => {
    render(App);

    let toggle;
    await waitFor(() => {
      toggle = screen.getByRole('checkbox', { name: 'Per-link networks' });
      expect(toggle).not.toBeDisabled();
    });
    expect(toggle).not.toBeChecked();
    expect(screen.getByText('Shared (default)')).toBeInTheDocument();

    // 1. stopped: no restart offered
    await fireEvent.click(toggle);
    await waitFor(() => {
      expect(server.lastNetworksBody).toEqual({ mode: 'per-link' });
      expect(screen.getByRole('checkbox', { name: 'Per-link networks' })).toBeChecked();
      expect(screen.getByText('Per-link')).toBeInTheDocument();
    });
    expect(screen.queryByRole('heading', { name: 'Restart Instance to Apply the Networks', level: 2 })).not.toBeInTheDocument();

    // 2. running: back to shared offers the restart
    server.networksRestartNeeded = true;
    await fireEvent.click(screen.getByRole('checkbox', { name: 'Per-link networks' }));
    await waitFor(() => {
      expect(server.lastNetworksBody).toEqual({ mode: 'shared' });
      expect(screen.getByRole('heading', { name: 'Restart Instance to Apply the Networks', level: 2 })).toBeInTheDocument();
    });
    await fireEvent.click(screen.getByRole('button', { name: 'Restart Now' }));
    await waitFor(() => {
      expect(fetchSpy).toHaveBeenCalledWith(
        expect.stringContaining('/api/instances/testinst/restart'),
        expect.objectContaining({ method: 'POST' })
      );
    });
  });

  it.each([
    ['fails', 500, { error: 'the proxy could not be reloaded' }, /the proxy could not be reloaded/],
    ['is refused as another operation runs', 409, { status: 'busy', error: 'busy', operation: 'backup' }, /Another operation is already running/]
  ])('the proxy routing box shows what is true when the change %s', async (_, status, answer, shown) => {
    server.proxyConfigured = { proxyType: 'nginx', httpPort: 80, httpsPort: 443, sslType: 'none' };
    const base = fetchSpy.getMockImplementation();
    fetchSpy.mockImplementation((url, options) => {
      if (url.endsWith('/api/instances/testinst/address')) {
        return Promise.resolve(new Response(JSON.stringify({ address: 'https://eln.example.org', routed: true, noProxy: false }), { status: 200 }));
      }
      if (url.endsWith('/api/instances/testinst/proxy-routing')) return Promise.resolve(new Response(JSON.stringify(answer), { status }));
      return base(url, options);
    });
    render(App);
    const box = await screen.findByRole('checkbox', { name: /Through the reverse proxy/ });
    await waitFor(() => expect(box).not.toBeDisabled());
    expect(box).toBeChecked();
    await fireEvent.click(box);
    expect(await screen.findByText(shown)).toBeInTheDocument();
    expect(fetchSpy.mock.calls.find(([u]) => String(u).endsWith('/proxy-routing'))[1].body).toBe('{"routed":false}');
    await waitFor(() => expect(box).not.toBeDisabled());
    expect(box).toBeChecked();
  });

  it('shows what your own keys leave a service without', async () => {
    server.privileges = {
      level: 'minimal', services: ['dbupgrade'], adminKeys: [],
      warnings: ['dbupgrade drops every capability but lacks CHOWN: it exits 0 without its work']
    };
    render(App);
    await waitFor(() => {
      expect(screen.getByText('Minimal')).toBeInTheDocument();
      expect(screen.getByText(/dbupgrade drops every capability but lacks CHOWN/)).toBeInTheDocument();
    });
  });

  it('requires retyping the instance name before the Reset Program confirm button is enabled', async () => {
    render(App);

    let resetVolumeBtn;
    await waitFor(() => {
      resetVolumeBtn = screen.getByRole('button', { name: "Reset ELN's code" });
      expect(resetVolumeBtn).toBeInTheDocument();
    });
    await fireEvent.click(resetVolumeBtn);

    await waitFor(() => {
      expect(screen.getByRole('heading', { name: 'Confirm Reset' })).toBeInTheDocument();
    });

    // Confirm button starts disabled: the typed-name field is empty and it
    // does not match the instance name "testinst".
    const confirmBtn = screen.getByRole('button', { name: 'Reset now' });
    expect(confirmBtn).toBeDisabled();

    const nameInput = screen.getByLabelText('Type testinst to confirm');

    // Wrong text still leaves it disabled.
    await fireEvent.input(nameInput, { target: { value: 'not-testinst' } });
    expect(confirmBtn).toBeDisabled();

    // Exact match enables it.
    await fireEvent.input(nameInput, { target: { value: 'testinst' } });
    expect(confirmBtn).not.toBeDisabled();

    // Clicking now dispatches the reset request (no dry-run query param,
    // since the "Preview only" checkbox was left unchecked).
    await fireEvent.click(confirmBtn);

    await waitFor(() => {
      expect(fetchSpy).toHaveBeenCalledWith(
        expect.stringMatching(/\/api\/instances\/testinst\/reset$/),
        expect.objectContaining({ method: 'POST' })
      );
    });

    // Modal closes once the reset request is dispatched.
    await waitFor(() => {
      expect(screen.queryByRole('heading', { name: 'Confirm Reset' })).not.toBeInTheDocument();
    });
  });

  it('requires retyping the instance name before the Remove Instance confirm button is enabled', async () => {
    render(App);

    let removeInstanceBtn;
    await waitFor(() => {
      removeInstanceBtn = screen.getByRole('button', { name: 'Remove Instance' });
      expect(removeInstanceBtn).toBeInTheDocument();
    });
    await fireEvent.click(removeInstanceBtn);

    await waitFor(() => {
      expect(screen.getByRole('heading', { name: 'Confirm Delete' })).toBeInTheDocument();
    });

    const confirmBtn = screen.getByRole('button', { name: 'Remove Permanently' });
    expect(confirmBtn).toBeDisabled();

    const nameInput = screen.getByLabelText('Type testinst to confirm');

    await fireEvent.input(nameInput, { target: { value: 'testinst-typo' } });
    expect(confirmBtn).toBeDisabled();

    await fireEvent.input(nameInput, { target: { value: 'testinst' } });
    expect(confirmBtn).not.toBeDisabled();

    await fireEvent.click(confirmBtn);

    await waitFor(() => {
      expect(fetchSpy).toHaveBeenCalledWith(
        expect.stringMatching(/\/api\/instances\/testinst$/),
        expect.objectContaining({ method: 'DELETE' })
      );
    });

    await waitFor(() => {
      expect(screen.queryByRole('heading', { name: 'Confirm Delete' })).not.toBeInTheDocument();
    });
  });

  // The server answers a removal of the selected instance with the stream's
  // status line and selects another instance; the dashboard then shows that
  // one and says what was removed.
  it('shows the next instance after the selected one was removed', async () => {
    const base = fetchSpy.getMockImplementation();
    let removed = false;
    fetchSpy.mockImplementation((url, options) => {
      const json = (data) => Promise.resolve(new Response(JSON.stringify(data), { status: 200 }));
      if (url.endsWith('/api/instances')) return json(removed ? ['other-eln'] : ['testinst', 'other-eln']);
      if (url.endsWith('/api/instances/selected/name')) return json({ selected: removed ? 'other-eln' : 'testinst' });
      if (url.includes('/api/instances/other-eln/switch')) return json({ message: 'switched' });
      if (url.endsWith('/api/instances/other-eln') || url.includes('/api/instances/other-eln?')) return json({ status: 'Up', upgradeRequired: '', retired: null });
      if (options && options.method === 'DELETE' && url.includes('/api/instances/testinst')) {
        removed = true;
        return Promise.resolve(new Response('Removing...\n{"status":"success","message":"Action completed successfully"}\n', { status: 200 }));
      }
      // the other instance answers as the first one does
      return base(url.replace('/other-eln', '/testinst'), options);
    });
    render(App);
    await fireEvent.click(await screen.findByRole('button', { name: 'Remove Instance' }));
    await fireEvent.input(await screen.findByLabelText('Type testinst to confirm'), { target: { value: 'testinst' } });
    await fireEvent.click(screen.getByRole('button', { name: 'Remove Permanently' }));
    expect(await screen.findByRole('group', { name: 'other-eln' })).toBeInTheDocument();
    await waitFor(() => expect(screen.getAllByText('Action completed successfully').length).toBeGreaterThan(0));
  });

  it('opens the patch modal from the dashboard and asks for the patches', async () => {
    render(App);
    await screen.findByRole('group', { name: 'testinst' });
    await fireEvent.click(await screen.findByRole('button', { name: 'Patch' }));
    expect(await screen.findByRole('heading', { name: 'Patches of testinst' })).toBeInTheDocument();
    await waitFor(() =>
      expect(fetchSpy.mock.calls.some(([u]) => String(u).endsWith('/api/instances/testinst/patches'))).toBe(true)
    );
  });

  it('gives every Operations entry a description and an (i) explanation; Advanced and the danger ones sit apart', async () => {
    render(App);
    const ops = await screen.findByTestId('operations');
    const advanced = await screen.findByTestId('instance-advanced');
    const danger = await screen.findByTestId('ops-danger');
    // neither is inside the Operations list
    expect(ops.contains(advanced)).toBe(false);
    expect(ops.contains(danger)).toBe(false);
    const entries = [...within(ops).getAllByTestId('op-entry'), ...within(advanced).getAllByTestId('op-entry'), ...within(danger).getAllByTestId('op-entry')];
    expect(entries.length).toBeGreaterThanOrEqual(11);
    for (const entry of entries) {
      const desc = entry.querySelector('.op-desc');
      expect(desc && desc.textContent.trim().length).toBeGreaterThan(10);
      const info = within(entry).getByRole('button', { name: /^About / });
      const tip = document.getElementById(info.getAttribute('aria-describedby'));
      expect(tip).toHaveAttribute('role', 'tooltip');
      expect(tip.textContent.trim().length).toBeGreaterThan(60);
      // keyboard reachable: a real button, not a hover-only span
      expect(info.tagName).toBe('BUTTON');
    }
    const titlesOf = (box) => within(box).getAllByTestId('op-entry').map((e) => e.querySelector('.op-title').textContent);
    for (const t of ['Power', 'Ping', 'Upgrade', 'Patches', 'Address', 'Duplicate', 'Restore from Backup']) {
      expect(titlesOf(ops)).toContain(t);
    }
    expect(titlesOf(advanced)).toEqual(['Minimal privileges', 'Per-link networks']);
    expect(within(advanced).getByRole('heading', { name: 'Advanced' })).toBeInTheDocument();
    expect(titlesOf(danger)).toEqual(["Reset ELN's code (reset app volume)", 'Remove instance']);
    expect(within(danger).getByRole('heading', { name: /Danger zone/ })).toBeInTheDocument();
  });

  it('says a restore retires the instance', async () => {
    render(App);
    const button = await screen.findByRole('button', { name: 'Restore from Backup' });
    expect(button.getAttribute('title')).toContain('which is retired');
    expect(button.getAttribute('title')).not.toContain('kept, retired');
    await waitFor(() => expect(button).not.toBeDisabled());
    await fireEvent.click(button);
    const heading = await screen.findByRole('heading', { name: 'Restore testinst (step 1 of 2)' });
    const dialog = heading.closest('.modal-card');
    expect(dialog.textContent).toMatch(/it is turned off and retired, and a new instance made from the\s+snapshot takes over/);
    expect(dialog.textContent).not.toContain('kept, retired');
  });
});
