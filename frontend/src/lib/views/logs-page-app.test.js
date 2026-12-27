import { render, screen, fireEvent, waitFor, within } from '@testing-library/svelte';
import { describe, it, expect, beforeEach, vi } from 'vitest';
import App from '../../App.svelte';
import { mockServer, openLine, serviceLine, switchTo } from '../../../test/app.js';
import { flushPromises } from '../../test-flush.js';

// The Logs page, and the links to it, in the whole dashboard.
describe('App Dashboard', () => {
  let fetchSpy;

  beforeEach(async () => {
    // the page of the test before may still read and follow the address
    await flushPromises();
    fetchSpy = mockServer();
  });

  it('shows chemOrc\'s own log on the Logs tab, read from /api/system/log', async () => {
    render(App);
    await screen.findByRole('group', { name: 'testinst' });
    await fireEvent.click(screen.getByRole('button', { name: 'Logs' }));
    const log = await screen.findByTestId('chemorc-log');
    expect(await within(log).findByText('2026-12-09 10:00:00 INF Instance started  instance=testinst', { normalizer: (t) => t })).toBeInTheDocument();
    expect(within(log).getByText('2026-12-09 10:05:00 WRN Backup overdue')).toBeInTheDocument();
    const call = fetchSpy.mock.calls.map(([u]) => String(u)).find((u) => u.includes('/api/system/log?'));
    expect(call).toContain('limit=500');
    // the service logs of the selected instance are on the same tab
    expect(screen.getByTestId('service-logs')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Dump Logs' })).toBeInTheDocument();

    // only the selected instance's lines, when asked
    await fireEvent.click(within(log).getByRole('checkbox'));
    await waitFor(() =>
      expect(fetchSpy.mock.calls.some(([u]) => String(u).includes('/api/system/log?') && String(u).includes('instance=testinst'))).toBe(true)
    );
  });

  it('opens the Logs tab with the service chosen from its Logs button', async () => {
    const base = fetchSpy.getMockImplementation();
    fetchSpy.mockImplementation((url, options) => {
      if (String(url).endsWith('/api/instances/testinst/services')) {
        return Promise.resolve(new Response(JSON.stringify([{ name: 'spectra', enabled: true, source: 'here', optional: true, file: 'config/spectra.yml', runtime: { state: 'running' } }]), { status: 200 }));
      }
      return base(url, options);
    });
    render(App);
    await openLine('spectra');
    await fireEvent.click(within(serviceLine('spectra')).getByRole('button', { name: 'Logs' }));
    expect(await screen.findByTestId('service-logs')).toBeInTheDocument();
    expect(screen.getByLabelText('Service')).toHaveValue('spectra');
    await waitFor(() =>
      expect(fetchSpy.mock.calls.some(([u]) => String(u).includes('/api/instances/testinst/logs?service=spectra'))).toBe(true)
    );
  });

  // The hint of a long start points to the Logs page; that page has to be
  // readable while the command log, which cannot be closed, is up.
  it('the logs link of the waiting hint shows the Logs page, not the command log', async () => {
    const base = fetchSpy.getMockImplementation();
    let finish;
    fetchSpy.mockImplementation((url, options) => {
      if (url.endsWith('/api/instances/testinst/stop')) {
        return new Promise((resolve) => {
          finish = () => resolve(new Response('{"status":"success","message":"stopped"}\n', { status: 200 }));
        });
      }
      if (url.endsWith('/api/operations/current')) {
        return Promise.resolve(new Response(JSON.stringify({ active: true, title: 'Stop', logsHint: { instance: 'testinst', service: 'eln', dozzle: '', minutes: 25 } }), { status: 200 }));
      }
      return base(url, options);
    });
    render(App);
    await waitFor(() => expect(screen.getByRole('button', { name: 'Stop' })).not.toBeDisabled());
    await fireEvent.click(screen.getByRole('button', { name: 'Stop' }));
    await fireEvent.click(await screen.findByRole('link', { name: 'its Logs page' }));

    await waitFor(() => expect(screen.getByTestId('service-logs')).toBeInTheDocument());
    expect(screen.queryByText('Command Execution Log')).not.toBeInTheDocument();
  });

  it('a #logs link to an instance that is not there says so and opens no page', async () => {
    render(App);
    await screen.findByRole('group', { name: 'testinst' });
    await waitFor(() => expect(screen.getByRole('button', { name: 'Stop' })).not.toBeDisabled());
    window.location.hash = '#logs/gone/eln';
    expect(await screen.findByText('The link names the instance gone, which is not there.')).toBeInTheDocument();
    expect(window.location.hash).toBe('');
    expect(screen.queryByTestId('service-logs')).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Stop' })).toBeInTheDocument();
  });
});

// The Logs page opened by a link that names another instance (#logs/<instance>/<service>).
describe('App logs page of a linked instance', () => {
  beforeEach(() => {
    window.sessionStorage.clear();
    window.history.replaceState({}, '', '/#logs/other/eln');
    globalThis.fetch = vi.fn((url) => {
      let data = {};
      if (url.endsWith('/api/instances')) {
        data = ['testinst', 'other', 'third'];
      } else if (url.endsWith('/api/instances/selected/name')) {
        data = { selected: 'testinst' };
      } else if (/\/api\/instances\/[a-z]+$/.test(url)) {
        data = { status: 'Up' };
      } else if (url.includes('/logs?')) {
        data = { logs: 'line one' };
      } else if (url.endsWith('/services') || url.endsWith('/configs') || url.endsWith('/api/workspace/files')) {
        data = [];
      } else if (url.endsWith('/api/system/info')) {
        data = {
          cliVersion: '3.1.2', cpuCores: 8, os: 'linux', arch: 'amd64', dockerVersion: '20.10.12',
          disk: { total: '100.0 GiB', free: '50.0 GiB' }, memory: { total: '16.0 GiB', free: '8.0 GiB' }
        };
      } else if (url.endsWith('/api/operations/current')) {
        data = { active: false };
      }
      return Promise.resolve(new Response(JSON.stringify(data), { status: 200, headers: { 'Content-Type': 'application/json' } }));
    });
  });

  it('names the linked service in the Service list', async () => {
    render(App);
    const select = await screen.findByLabelText('Service');
    await waitFor(() => expect(within(select).getByRole('option', { name: 'eln' })).toBeInTheDocument());
    expect(select.options[select.selectedIndex].textContent).toBe('eln');
  });

  it('stops showing the linked instance when another one is chosen', async () => {
    render(App);
    await waitFor(() => expect(screen.getByText('other', { selector: 'h3 .instance-name' })).toBeInTheDocument());
    await switchTo('third');
    await waitFor(() => expect(screen.getByText('third', { selector: 'h3 .instance-name' })).toBeInTheDocument());
    expect(screen.queryByText('other', { selector: 'h3 .instance-name' })).toBeNull();
  });
});
