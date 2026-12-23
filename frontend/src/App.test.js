import { render, screen, fireEvent, waitFor, within, cleanup } from '@testing-library/svelte';
import { describe, it, expect, beforeEach, vi } from 'vitest';
import App from './App.svelte';
import { tick } from 'svelte';
import { flushPromises } from './test-flush.js';

// xterm needs canvas and matchMedia, which jsdom lacks; the tests only
// look at the console's websocket
vi.mock('xterm', () => ({
  Terminal: class {
    cols = 80;
    rows = 24;
    loadAddon() {}
    open() {}
    write() {}
    onData() {}
    dispose() {}
  }
}));
vi.mock('xterm-addon-fit', () => ({ FitAddon: class { fit() {} } }));

// switches to another instance with the button beside the side bar's title
const switchTo = async (name) => {
  await fireEvent.click(await screen.findByRole('button', { name: 'Switch instance' }));
  await fireEvent.click(within(screen.getByRole('group', { name: 'Instances' })).getByRole('button', { name }));
};

// opens the Backups page, once the dashboard has its instance
const openBackups = async () => {
  await screen.findByRole('group', { name: 'testinst' });
  await fireEvent.click(screen.getByRole('button', { name: 'Backups' }));
};

describe('App Dashboard', () => {
  // App.svelte wraps window.fetch on mount (unconditionally, since a reload with
  // no ?token= still needs the mutation-tracking wrapper — see App.svelte's fetch
  // interception comment). That means globalThis.fetch is not this spy while
  // App is mounted (unmount restores it); capture the spy itself so assertions
  // keep working.
  let fetchSpy;
  let upgradeWarning; // the upgrade endpoint's "warning" field
  let mockProxyStatus;
  let mockProxied; // the configure endpoint's proxiedInstances
  let mockRestart; // its restartInstances
  let mockAirgapped; // the proxy status's airgapped
  let mockGithubNotice; // the system info's githubNotice
  let mockCertificateWarnings; // the system info's certificateWarnings
  let mockDozzleStatus;
  let mockGoAccess; // the Network Dashboard's status, port and anonymize
  let mockDozzlePort; // the Dozzle status's port
  let mockProxyConfigured; // the proxy status's configured (what it is set to)
  let mockTraefikPath; // the proxy status's dashboardPath (Traefik only)
  let mockUpgradeRequired; // the instance status's upgradeRequired
  let mockRetired; // the instance status's retired mark
  let mockCriticalPatches; // the system info's criticalPatches
  let lastAllRunBody;
  let mockSpectraConfig;
  let mockConfigWasRunning;
  let lastRestoreInstanceBody;
  let lastRollbackBody;
  // the place of the snapshots GET .../backups/location?kind=snapshot answers
  let mockSnapshotPlace;
  let mockPrivileges; // GET .../privileges
  let mockPrivilegesRestartNeeded; // the POST's restartNeeded
  let lastPrivilegesBody;
  let mockNetworks; // GET .../networks
  let mockNetworksRestartNeeded; // the POST's restartNeeded
  let lastNetworksBody;
  let mockComposeSources; // GET /api/system/compose-sources
  let lastComposeSourcesURL;
  let mockComposeSourcesFails; // the compose sources request fails

  beforeEach(() => {
    mockComposeSources = {
      default: 'embedded',
      sources: [
        { kind: 'built-in', value: 'embedded', version: '4.0.2', label: 'ELN 4.0.2 — built into this chemOrc (no download)', selectable: true },
        { kind: 'pinned', value: 'https://compose.test/4.0.3.yml', version: '4.0.3', label: 'ELN 4.0.3 — supported by this chemOrc (downloads its compose file)', selectable: true },
        { kind: 'newer', version: '4.9.0', label: 'ELN 4.9.0 is available — update chemOrc first (`chemOrc system maintain update`)', selectable: false },
        { kind: 'own', label: 'A compose file of your own (path or URL)', selectable: true }
      ]
    };
    mockComposeSourcesFails = false;
    mockPrivileges = { level: 'standard', services: [], adminKeys: [], warnings: [] };
    mockPrivilegesRestartNeeded = false;
    lastPrivilegesBody = null;
    mockNetworks = { mode: 'shared' };
    mockNetworksRestartNeeded = false;
    lastNetworksBody = null;
    mockProxyStatus = 'Stopped';
    mockProxied = [];
    mockRestart = [];
    mockAirgapped = false;
    mockGithubNotice = '';
    mockCertificateWarnings = [];
    mockDozzleStatus = 'Stopped';
    mockProxyConfigured = undefined;
    mockGoAccess = { status: 'Not Configured', port: 0, anonymize: true };
    mockDozzlePort = 24367;
    mockTraefikPath = '';
    window.sessionStorage.clear();
    window.history.replaceState({}, '', '/');
    mockUpgradeRequired = '';
    mockRetired = null;
    mockCriticalPatches = [];
    lastAllRunBody = null;
    lastRestoreInstanceBody = null;
    lastRollbackBody = null;
    mockSnapshotPlace = { kind: 'snapshot', location: '', local: true, set: [], backends: [] };
    // Backs the structured config endpoints (GET/POST/DELETE
    // /api/instances/testinst/config/spectra) — a plain object, not the raw
    // "configs/file" YAML text used by config/converter.yml below.
    mockSpectraConfig = { host: 'spectra', port: 5000 };
    // Controls the `wasRunning` field the structured-config POST/DELETE mock
    // responses report, so tests can exercise the restart-offer decision
    // (App.svelte only offers a restart when changed && wasRunning are both
    // true) independent of the unrelated selectedInstanceStatus store.
    mockConfigWasRunning = false;
    upgradeWarning = "";
    lastComposeSourcesURL = "";
    // Mock global fetch
    fetchSpy = globalThis.fetch = vi.fn((url, options) => {
      let data = {};
      if (url.endsWith('/api/instances/testinst/backups/location?kind=snapshot')) {
        data = mockSnapshotPlace;
      } else if (url.endsWith('/api/instances/testinst/backups?type=remote-snapshot')) {
        data = [{ id: 'feedface01', stamp: '20261210-050000', time: '2026-12-10T05:00:00Z', full: true, keep: true, reason: 'newest', elnVersion: '4.0.2' }];
      } else if (url.endsWith('/api/instances')) {
        data = ['testinst'];
      } else if (url.endsWith('/api/instances/selected/name')) {
        data = { selected: 'testinst' };
      } else if (url.includes('/api/instances/testinst/switch')) {
        data = { message: 'switched' };
      } else if (url.endsWith('/api/instances/testinst') || url.includes('/api/instances/testinst?')) {
        if (options && options.method === 'DELETE') {
          // removeInstance() reads this via readStreamResponse, which expects
          // NDJSON lines; a lone `{"status":...}` line works fine.
          data = { status: 'success', message: 'Instance removed successfully' };
        } else {
          data = { status: 'Up', upgradeRequired: mockUpgradeRequired, retired: mockRetired };
        }
      } else if (url.endsWith('/api/instances/testinst/users')) {
        data = ['user1@example.com', 'user2@example.com'];
      } else if (url.endsWith('/api/system/chemorc-update')) {
        data = { current: '3.1.2', latest: '3.1.2', available: false, airgapped: false, checkFailed: false };
      } else if (url.includes('/api/system/compose-sources')) {
        lastComposeSourcesURL = url;
        if (mockComposeSourcesFails) return Promise.resolve(new Response('{"error":"gone"}', { status: 500 }));
        data = mockComposeSources;
      } else if (url.endsWith('/api/system/info')) {
        data = {
          cliVersion: '3.1.2',
          cpuCores: 8,
          os: 'linux',
          arch: 'amd64',
          dockerVersion: '20.10.12', // core strips the redundant "Docker version " phrase
          disk: { total: '100.0 GiB', free: '50.0 GiB' },
          memory: { total: '16.0 GiB', free: '8.0 GiB' },
          githubNotice: mockGithubNotice,
          certificateWarnings: mockCertificateWarnings,
          criticalPatches: mockCriticalPatches
        };
      } else if (url.endsWith('/api/instances/from-backup')) {
        // Restore-into-new-instance (getRestoreInstanceForm's endpoint) -
        // record the request body so tests can assert its shape (e.g. that
        // it sends folderFile, not a dead "image" field).
        lastRestoreInstanceBody = options && options.body ? JSON.parse(options.body) : null;
        data = { message: 'Restore process initiated successfully.' };
      } else if (url.endsWith('/api/instances/testinst/services')) {
        data = [
          { name: 'db', enabled: true, source: 'here' },
          { name: 'eln', enabled: true, source: 'here' },
          { name: 'spectra', enabled: true, source: 'here', optional: true, file: 'config/spectra.yml', purpose: 'Shows spectra and predicts NMR spectra' },
          { name: 'msconvert', enabled: true, source: 'here', optional: true, goes_with: 'spectra' },
          { name: 'converter', enabled: true, source: 'here', optional: true, file: 'config/converter.yml' },
          { name: 'ketchersvc', enabled: false, source: 'off', optional: true, file: 'config/ketcher_service.yml' },
          { name: 'indigo_service', enabled: false, source: 'off', optional: true, file: 'config/indigo_service.yml' },
          { name: 'pdftext', enabled: true, source: 'here', optional: true, file: 'config/sds_text_service.yml' }
        ];
      } else if (url.endsWith('/api/instances/testinst/services/ketchersvc/source')) {
        data = { source: 'here' };
      } else if (url.endsWith('/api/instances/testinst/networks')) {
        if (options && options.method === 'POST') {
          lastNetworksBody = JSON.parse(options.body);
          mockNetworks = { mode: lastNetworksBody.mode };
          data = { ...mockNetworks, changed: true, restartNeeded: mockNetworksRestartNeeded, message: 'Networks set to ' + lastNetworksBody.mode + '.' };
        } else {
          data = mockNetworks;
        }
      } else if (url.endsWith('/api/instances/testinst/health')) {
        data = { up: true, running: 9, services: 9, jobs: { waiting: 0, running: 0, failingCount: 0 }, problems: [] };
      } else if (url.endsWith('/api/instances/testinst/privileges')) {
        if (options && options.method === 'POST') {
          lastPrivilegesBody = JSON.parse(options.body);
          mockPrivileges = { ...mockPrivileges, level: lastPrivilegesBody.level };
          data = { ...mockPrivileges, changed: true, restartNeeded: mockPrivilegesRestartNeeded, message: 'Privileges set to ' + lastPrivilegesBody.level + '.' };
        } else {
          data = mockPrivileges;
        }
      } else if (url.endsWith('/api/instances/testinst/backups?type=restorable')) {
        // the complete snapshots, newest first (core.RestorableSnapshots)
        data = [
          { timestampStr: '20260606-180000', time: '2026-06-06T18:00:00Z', dbFile: 'a.sql.gz', dataFile: 'a.data.tar.gz', elnVersion: '4.0.2' },
          { timestampStr: '20260520-120000', time: '2026-05-20T12:00:00Z', dbFile: 'b.sql.gz', dataFile: 'b.data.tar.gz', externalFile: 'b.external.tar.gz', elnVersion: '4.0.1' }
        ];
      } else if (url.endsWith('/api/instances/testinst/replace')) {
        lastRollbackBody = JSON.parse(options.body);
        data = {
          status: 'success',
          message: `Restored testinst from snapshot ${lastRollbackBody.stamp}.`,
          result: { newName: 'testinst', retiredName: 'retired-testinst-2026-12-07', retiredRemoved: false },
          porting: ['instance: testinst-ab12 -> testinst-cd34']
        };
      } else if (url.includes('/api/instances/testinst/backups?type=archive')) {
        data = [];
      } else if (url.includes('/api/instances/testinst/backups?type=')) {
        data = [
          { timestampStr: '20260606-180000', time: '2026-06-06T18:00:00Z', dbFile: 'backup-20260606-180000.sql.gz', keep: true, reason: 'Within last 7 days' },
          { timestampStr: '20260520-120000', time: '2026-05-20T12:00:00Z', dbFile: 'backup-20260520-120000.sql.gz', keep: false, reason: 'Exceeds weekly limit' }
        ];
      } else if (url.endsWith('/api/instances/testinst/backups/prune')) {
        data = { message: 'Successfully deleted 1 old backup files.', deletedCount: 1 };
      } else if (url.endsWith('/api/instances/testinst/configs')) {
        data = [
          { name: 'config/spectra.yml', kind: 'spectra', exists: true },
          { name: 'config/converter.yml', kind: 'converter', exists: true },
          { name: 'config/ketcher_service.yml', kind: 'ketcher_service', exists: false },
          { name: 'config/indigo_service.yml', kind: 'indigo_service', exists: false },
          { name: 'config/sds_text_service.yml', kind: 'sds_text_service', exists: false },
          { name: '.env', kind: 'env', exists: false, purpose: 'Environment settings of the ELN' }
        ];
      } else if (url.includes('/api/instances/testinst/configs/file')) {
        if (options && options.method === 'POST') {
          data = { message: 'Configuration saved successfully', changed: true, wasRunning: false };
        } else if (options && options.method === 'DELETE') {
          data = { message: "The image's own file is back", changed: true, wasRunning: false };
        } else {
          data = { content: '# converter placeholder\n' };
        }
      } else if (url.includes('/api/instances/testinst/config/spectra')) {
        // Structured config route (singular "config") — spectra.yml is one
        // of the files edited key by key, backed by
        // mockSpectraConfig instead of raw YAML text.
        if (options && options.method === 'POST') {
          const body = JSON.parse(options.body);
          mockSpectraConfig = { ...mockSpectraConfig, [body.key]: body.value };
          data = { changed: true, wasRunning: mockConfigWasRunning };
        } else if (options && options.method === 'DELETE') {
          const key = new URL(url, 'http://localhost').searchParams.get('key');
          const rest = { ...mockSpectraConfig };
          delete rest[key];
          mockSpectraConfig = rest;
          data = { changed: true, wasRunning: mockConfigWasRunning };
        } else {
          data = mockSpectraConfig;
        }
      } else if (url.endsWith('/api/instances/testinst/restart')) {
        // performAction("restart") reads this via readStreamResponse, which
        // expects NDJSON lines; a lone `{"status":...}` line works fine.
        data = { status: 'success', message: 'Instance restarted successfully' };
      } else if (url.endsWith('/api/workspace/files')) {
        data = [
          { path: 'chem_orc.log', isDir: false, size: 123 },
          { path: 'instances', isDir: true, size: 0 },
          { path: 'instances/two-0f6e68e1', isDir: true, size: 0, instance: 'two' },
          { path: 'instances/two-0f6e68e1/compose.yml', isDir: false, size: 456, instance: 'two' }
        ];
      } else if (url.includes('/api/workspace/file')) {
        if (options && options.method === 'POST') {
          data = { message: 'File saved successfully' };
        } else {
          data = { path: 'instances/two-0f6e68e1/compose.yml', content: 'version: "3.9"\nservices:\n  eln:\n    image: eln\n' };
        }
      } else if (url.includes('/api/instances/testinst/reset')) {
        // resetInstance() reads this via readStreamResponse, which expects
        // NDJSON lines; a lone `{"status":...}` line works fine.
        data = { status: 'success', message: "ELN's code reset successfully" };
      } else if (url.endsWith('/api/system/proxy/status')) {
        data = { status: mockProxyStatus, sslEmail: 'team@example.org', letsEncryptEmailHelp: 'Your own email address.', letsEncryptHostHelp: 'A public host name is the full name.', airgapped: mockAirgapped, dashboardPath: mockTraefikPath, configured: mockProxyConfigured };
      } else if (url.endsWith('/api/system/proxy/start')) {
        mockProxyStatus = 'Running';
        data = { message: 'started' };
      } else if (url.endsWith('/api/system/proxy/stop')) {
        mockProxyStatus = 'Stopped';
        data = { message: 'stopped' };
      } else if (url.endsWith('/api/system/proxy/configure')) {
        data = { status: 'success', proxiedInstances: mockProxied, restartInstances: mockRestart };
      } else if (url.endsWith('/api/system/glances/status')) {
        data = { status: 'Running', defaultPort: 24369, port: 24369, path: '/glances/', limited: true };
      } else if (url.endsWith('/api/system/goaccess/status')) {
        data = { status: mockGoAccess.status, defaultPort: 24368, port: mockGoAccess.port, path: '/goaccess/', anonymize: mockGoAccess.anonymize };
      } else if (url.endsWith('/api/system/goaccess/configure')) {
        const body = JSON.parse(options.body);
        mockGoAccess = { status: 'Stopped', port: body.port, anonymize: body.anonymize };
        data = { status: 'success', restarted: false };
      } else if (url.endsWith('/api/system/goaccess/start')) {
        mockGoAccess.status = 'Running';
        data = { status: 'success' };
      } else if (url.endsWith('/api/system/dozzle/status')) {
        data = { status: mockDozzleStatus, defaultPort: 24367, port: mockDozzlePort, path: '/dozzle/' };
      } else if (url.endsWith('/api/system/dozzle/start')) {
        mockDozzleStatus = 'Running';
        data = { message: 'started' };
      } else if (url.endsWith('/api/system/dozzle/stop')) {
        mockDozzleStatus = 'Stopped';
        data = { message: 'stopped' };
      } else if (url.endsWith('/api/system/dozzle/configure')) {
        data = { message: 'configured' };
      } else if (url.endsWith('/api/system/cleanup/retired')) {
        data = [{ givenName: 'retired-old-2026-12-01', internal: 'old-ab12', since: '2026-12-01', replacedBy: 'old', volumeBytes: 1048576, imageBytes: 0 }];
      } else if (url.endsWith('/api/system/backups/schedule')) {
        data = { supported: true, snapshotEnabled: false, archiveEnabled: false };
      } else if (url.endsWith('/api/system/backups/run')) {
        lastAllRunBody = JSON.parse(options.body);
        data = { done: ['testinst'], failed: {} };
      } else if (url.endsWith('/api/system/cleanup/stale')) {
        data = [{ Type: 'volume', Name: 'stale_vol', Instance: 'old-one', LabelKey: 'chemorc.instance' }];
      } else if (url.endsWith('/api/system/cleanup/images')) {
        data = { tracked: [], untracked: [], kept: [] };
      } else if (url.endsWith('/api/system/cleanup/prune')) {
        data = { message: 'Successfully pruned 1 stale resources.', deletedCount: 1 };
      } else if (url.endsWith('/api/system/addresses')) {
        data = { addresses: [], airgapped: false };
      } else if (url.includes('/api/system/log?')) {
        data = {
          entries: [
            { level: 'info', message: 'Instance started', fields: { instance: 'testinst' }, line: '2026-12-09 10:00:00 INF Instance started  instance=testinst' },
            { level: 'warn', message: 'Backup overdue', fields: {}, line: '2026-12-09 10:05:00 WRN Backup overdue' }
          ],
          count: 2,
          truncated: false
        };
      } else if (url.endsWith('/api/instances/testinst/upgrade')) {
        data = { status: 'success', message: 'Upgrade preparation completed (pull-only).', warning: upgradeWarning };
      }

      return Promise.resolve(new Response(JSON.stringify(data), {
        status: 200,
        headers: { 'Content-Type': 'application/json' }
      }));
    });
  });

  it('renders dashboard headers, titles, and layouts', async () => {
    render(App);

    // Verify main header and logo
    await waitFor(() => {
      expect(screen.getByText('Chemotion')).toBeInTheDocument();
      expect(screen.getByText('Orchestrator')).toBeInTheDocument();
    });

    // Verify system diagnostic specs in the rail
    await waitFor(() => {
      expect(screen.getByText('CPU Cores')).toBeInTheDocument();
      expect(screen.getByText('Docker Version')).toBeInTheDocument();
      expect(screen.getByText('20.10.12')).toBeInTheDocument();
    });
  });

  it('renders the backup tools: a full snapshot and a database-only one', async () => {
    render(App);
    expect(await screen.findByRole('button', { name: 'Restore from Backup' })).toBeInTheDocument();
    await openBackups();

    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Full Snapshot' })).toBeInTheDocument();
      expect(screen.getByRole('button', { name: 'Database Only' })).toBeInTheDocument();
    });
    expect(screen.queryByRole('button', { name: 'Backup Ext' })).not.toBeInTheDocument();
  });

  it('displays instances and toggles users modal', async () => {
    render(App);

    // the rail's Instance tab names the selected instance
    await screen.findByRole('group', { name: 'testinst' });

    await fireEvent.click(screen.getByRole('button', { name: 'Users' }));

    // Wait for "+ Create User" button to appear (meaning selectInstance completed)
    let createUserButton;
    await waitFor(() => {
      createUserButton = screen.getByRole('button', { name: '+ Create User' });
      expect(createUserButton).toBeInTheDocument();
    });

    await fireEvent.click(createUserButton);
    await waitFor(() => {
      expect(screen.getByText('Register New Account')).toBeInTheDocument();
    });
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
      expect.stringContaining('/api/instances/testinst/services/ketchersvc/source'),
      expect.objectContaining({ method: 'POST', body: JSON.stringify({ source: 'here', address: '' }) })
    ));
    await waitFor(() => expect(fetchSpy).toHaveBeenCalledWith(expect.stringContaining('/api/instances/testinst/restart'), expect.any(Object)));
  });

  // An instance below ELN 4 may only be upgraded,
  // stopped, backed up or removed. The dashboard says why and disables the
  // rest (the backend refuses them too).
  it('offers an instance below ELN 4 only upgrade, stop, backups and remove', async () => {
    mockUpgradeRequired = 'testinst runs ELN 3.1.5; chemOrc manages ELN 4.0.0 and newer only. Upgrade it first: `chemOrc instance upgrade -i testinst`';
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
    mockRetired = { since: '2026-12-07', replaced_by: 'testinst', replacedBy: 'fresh' };
    render(App);
    expect(await screen.findByText(/replaced this instance on 2026-12-07/)).toBeInTheDocument();
    await waitFor(() => expect(screen.getByRole('button', { name: 'Restore from Backup' })).toBeDisabled());
    await openBackups();
    expect(screen.getByRole('button', { name: 'Full Snapshot' })).toBeDisabled();
    await fireEvent.click(screen.getByRole('button', { name: 'Instance' }));
    await fireEvent.click(screen.getByRole('button', { name: 'Remove it' }));
    expect(await screen.findByText('Confirm Delete')).toBeInTheDocument();
  });

  it('reads the backups only once their page is open', async () => {
    render(App);
    await waitFor(() => expect(screen.getByRole('button', { name: 'Duplicate' })).not.toBeDisabled());
    const listCalls = () => fetchSpy.mock.calls.filter(([url]) => String(url).includes('/api/instances/testinst/backups')).length;
    expect(listCalls()).toBe(0);
    await openBackups();
    await waitFor(() => expect(listCalls()).toBeGreaterThan(0));
  });

  it('opens the Backups page from a #backups link, and takes the hash off', async () => {
    window.location.hash = '#backups';
    render(App);
    expect(await screen.findByRole('heading', { name: 'Backups of testinst', level: 2 })).toBeInTheDocument();
    expect(window.location.hash).toBe('');
  });

  it('opens the Backups page from a #backups link followed later', async () => {
    render(App);
    await waitFor(() => expect(screen.getByRole('button', { name: 'Duplicate' })).not.toBeDisabled());
    window.location.hash = '#backups';
    window.dispatchEvent(new HashChangeEvent('hashchange'));
    expect(await screen.findByRole('heading', { name: 'Backups of testinst', level: 2 })).toBeInTheDocument();
  });

  it('runs a snapshot of all instances from the Backups page', async () => {
    render(App);
    await openBackups();
    const run = await screen.findByRole('button', { name: 'Snapshot All Instances' });
    await waitFor(() => expect(run).not.toBeDisabled());
    await fireEvent.click(run);
    await waitFor(() => expect(lastAllRunBody).toEqual({ job: 'snapshot' }));
    expect(await screen.findByText('The snapshot is done for: testinst.')).toBeInTheDocument();
  });

  it('lists the retired instances in the Advanced cleanup', async () => {
    render(App);
    await screen.findByRole('group', { name: 'testinst' });
    await fireEvent.click(screen.getByRole('button', { name: 'Advanced' }));
    await fireEvent.click(await screen.findByRole('button', { name: 'Scan Retired' }));
    expect(await screen.findByText('retired-old-2026-12-01')).toBeInTheDocument();
    expect(screen.getByText(/frees 1.0 MiB/)).toBeInTheDocument();
  });

  it('shows the red line of a critical feed patch until dismissed', async () => {
    mockCriticalPatches = [{ instance: 'testinst', id: 'CP-2026-0001', subject: 'Escape the export name', message: 'CRITICAL patch …' }];
    render(App);
    const line = await screen.findByText((_, el) => el?.tagName === 'STRONG' && el.textContent === 'CRITICAL patch CP-2026-0001 for testinst:');
    expect(line.parentElement.textContent).toContain('Escape the export name');
    await fireEvent.click(screen.getByRole('button', { name: 'Dismiss' }));
    expect(screen.queryByText(/CRITICAL patch CP-2026-0001/)).toBeNull();
  });

  it('shows no critical patch line when the feed has none', async () => {
    render(App);
    await waitFor(() => expect(screen.getByRole('button', { name: 'Duplicate' })).toBeInTheDocument());
    expect(screen.queryByText(/CRITICAL patch/)).toBeNull();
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

  it('renders the Backups page and handles viewing and pruning backups', async () => {
    render(App);
    await openBackups();

    await waitFor(() => {
      expect(screen.getByRole('heading', { name: 'Backups of testinst', level: 2 })).toBeInTheDocument();
      expect(screen.getByText('20260606-180000')).toBeInTheDocument();
      expect(screen.getByTitle('Within last 7 days')).toBeInTheDocument();
      expect(screen.getByText('20260520-120000')).toBeInTheDocument();
      expect(screen.getByText(/Exceeds weekly limit/)).toBeInTheDocument();
    });

    // the button that deletes them should be enabled
    const pruneBtn = screen.getByRole('button', { name: 'Delete Old Snapshots Now' });
    expect(pruneBtn).toBeInTheDocument();
    // the initial load may still be finishing: the button stays disabled until the last request ends
    await waitFor(() => expect(pruneBtn).not.toBeDisabled());

    // Trigger prune: it asks first, naming how many go
    await fireEvent.click(pruneBtn);
    const question = await screen.findByRole('dialog', { name: 'Delete Old Snapshots' });
    expect(question).toHaveTextContent(/Delete the \d+ old snapshots? on this computer/);
    await fireEvent.click(within(question).getByRole('button', { name: 'Delete' }));

    // Should call fetch prune endpoint
    await waitFor(() => {
      expect(fetchSpy).toHaveBeenCalledWith(expect.stringContaining('/api/instances/testinst/backups/prune'), expect.any(Object));
    });

    // another tab hides the backups
    await fireEvent.click(screen.getByRole('button', { name: 'Users' }));
    await waitFor(() => {
      expect(screen.queryByRole('heading', { name: 'Backups of testinst', level: 2 })).not.toBeInTheDocument();
    });
  });

  it('restores an instance from backup with no dead Docker Image field and a working instance folder field', async () => {
    render(App);

    await openBackups();
    let restoreBackupBtn;
    await waitFor(() => {
      restoreBackupBtn = screen.getByRole('button', { name: 'From Backup Files…' });
      expect(restoreBackupBtn).toBeInTheDocument();
    });
    await fireEvent.click(restoreBackupBtn);

    await waitFor(() => {
      expect(screen.getByText('Restore Instance from Backup')).toBeInTheDocument();
    });

    // The old dead "Docker Image" field (never read by the backend) is gone.
    expect(screen.queryByLabelText('Docker Image (Optional)')).not.toBeInTheDocument();

    await fireEvent.input(screen.getByLabelText('New Instance Name'), { target: { value: 'restored-eln' } });
    await fireEvent.input(screen.getByLabelText('Access Address'), { target: { value: 'http://localhost:4010' } });
    await fireEvent.input(screen.getByLabelText('Database Backup File (Absolute path)'), { target: { value: '/backups/db.sql.gz' } });
    await fireEvent.input(screen.getByLabelText('Data Backup File (Absolute path)'), { target: { value: '/backups/data.tar.gz' } });
    await fireEvent.input(screen.getByLabelText(/^Instance Folder Archive/), { target: { value: '/backups/external.tar.gz' } });

    // The button is disabled while the dashboard is still loading.
    const restoreCreateBtn = screen.getByRole('button', { name: 'Restore & Create' });
    await waitFor(() => {
      expect(restoreCreateBtn).not.toBeDisabled();
    });
    await fireEvent.click(restoreCreateBtn);

    await waitFor(() => {
      expect(lastRestoreInstanceBody).not.toBeNull();
    });
    expect(lastRestoreInstanceBody).toMatchObject({
      givenName: 'restored-eln',
      accessAddress: 'http://localhost:4010',
      dbFile: '/backups/db.sql.gz',
      dataFile: '/backups/data.tar.gz',
      folderFile: '/backups/external.tar.gz'
    });
    expect(lastRestoreInstanceBody).not.toHaveProperty('image');
  });

  const openServices = async () => fireEvent.click(await screen.findByRole('button', { name: 'Services' }));
  const serviceLine = (name) => screen.getByTestId(`service-${name}`);

  // openLine opens a service on the Services page and waits for its files,
  // which are read apart from the services; it returns the queries of its line.
  async function openLine(name) {
    await openServices();
    await fireEvent.click(await screen.findByRole('button', { name: `Details of ${name}` }));
    const line = within(serviceLine(name));
    await line.findByRole('button', { name: 'Edit Settings File' });
    return line;
  }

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
        // A brand-new key with numeric-looking text is auto-coerced to a
        // number (see ConfigEditorModal's coerceValue) so a value like
        // database.yml's `pool: 5` round-trips as a real YAML integer
        // instead of silently becoming the string "5".
        expect.objectContaining({ method: 'POST', body: JSON.stringify({ key: 'timeout', value: 30 }) })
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

    // 1. Instance not running (per mockConfigWasRunning=false) -> saving a
    // changed value must not offer a restart.
    mockConfigWasRunning = false;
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
    mockConfigWasRunning = true;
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
      expect(lastPrivilegesBody).toEqual({ level: 'minimal' });
      expect(screen.getByRole('checkbox', { name: 'Minimal privileges' })).toBeChecked();
    });
    expect(screen.queryByRole('heading', { name: 'Restart Instance to Apply the Privileges', level: 2 })).not.toBeInTheDocument();

    // 2. running: back to standard offers the restart
    mockPrivilegesRestartNeeded = true;
    await fireEvent.click(screen.getByRole('checkbox', { name: 'Minimal privileges' }));
    await waitFor(() => {
      expect(lastPrivilegesBody).toEqual({ level: 'standard' });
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
      expect(lastNetworksBody).toEqual({ mode: 'per-link' });
      expect(screen.getByRole('checkbox', { name: 'Per-link networks' })).toBeChecked();
      expect(screen.getByText('Per-link')).toBeInTheDocument();
    });
    expect(screen.queryByRole('heading', { name: 'Restart Instance to Apply the Networks', level: 2 })).not.toBeInTheDocument();

    // 2. running: back to shared offers the restart
    mockNetworksRestartNeeded = true;
    await fireEvent.click(screen.getByRole('checkbox', { name: 'Per-link networks' }));
    await waitFor(() => {
      expect(lastNetworksBody).toEqual({ mode: 'shared' });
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
    mockProxyConfigured = { proxyType: 'nginx', httpPort: 80, httpsPort: 443, sslType: 'none' };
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
    mockPrivileges = {
      level: 'minimal', services: ['dbupgrade'], adminKeys: [],
      warnings: ['dbupgrade drops every capability but lacks CHOWN: it exits 0 without its work']
    };
    render(App);
    await waitFor(() => {
      expect(screen.getByText('Minimal')).toBeInTheDocument();
      expect(screen.getByText(/dbupgrade drops every capability but lacks CHOWN/)).toBeInTheDocument();
    });
  });

  it('toggles new instance modal and displays correct compose source select fields', async () => {
    render(App);

    // the button beside the title opens the modal
    let newInstanceButton;
    await waitFor(() => {
      newInstanceButton = screen.getByRole('button', { name: 'New instance' });
      expect(newInstanceButton).toBeInTheDocument();
    });

    await fireEvent.click(newInstanceButton);

    await waitFor(() => {
      expect(screen.getByText('Configure New Instance')).toBeInTheDocument();
      expect(screen.getByLabelText('Compose file')).toBeInTheDocument();
    });

    // the built-in file is the default; the list is the one for a new instance
    const select = screen.getByLabelText('Compose file');
    await waitFor(() => expect(lastComposeSourcesURL).toContain('for=new'));
    await waitFor(() => expect(select.value).toBe('embedded'));
    expect(screen.getByTestId('compose-source-newer')).toBeInTheDocument();

    // the own-file field shows only for the own file
    expect(screen.queryByLabelText('Path or URL of your compose file')).not.toBeInTheDocument();
    await fireEvent.change(select, { target: { value: 'own' } });
    await waitFor(() => {
      expect(screen.getByLabelText('Path or URL of your compose file')).toBeInTheDocument();
    });
  });

  it('renders workspace file explorer and handles viewing and saving a file', async () => {
    render(App);
    await fireEvent.click(screen.getByRole('button', { name: 'Workspace File Explorer' }));

    // Explorer header and chem_orc.log should load
    await waitFor(() => {
      expect(screen.getByRole('heading', { name: 'Workspace File Explorer', level: 2 })).toBeInTheDocument();
      expect(screen.getByText('chem_orc.log')).toBeInTheDocument();
      expect(screen.getByText('instances')).toBeInTheDocument();
    });

    // compose.yml should NOT be visible initially since instances is collapsed
    expect(screen.queryByText('compose.yml')).not.toBeInTheDocument();

    // Click on folder 'instances' to expand it
    const instancesFolderBtn = screen.getByRole('button', { name: /instances/i });
    await fireEvent.click(instancesFolderBtn);

    // instances/two-0f6e68e1 should now be visible
    await waitFor(() => {
      expect(screen.getByText('two-0f6e68e1')).toBeInTheDocument();
    });

    // Click on folder 'two-0f6e68e1' to expand it
    const subFolderBtn = screen.getByRole('button', { name: /two-0f6e68e1/i });
    await fireEvent.click(subFolderBtn);

    // compose.yml should now be visible
    await waitFor(() => {
      expect(screen.getByText('compose.yml')).toBeInTheDocument();
    });

    // Click on file 'compose.yml' to view it in modal
    const composeFileBtn = screen.getByRole('button', { name: /compose\.yml/i });
    await fireEvent.click(composeFileBtn);

    // Modal should appear
    await waitFor(() => {
      expect(screen.getByRole('heading', { name: 'View (and Edit) Workspace File: instances/two-0f6e68e1/compose.yml', level: 2 })).toBeInTheDocument();
    });

    // Verify textarea is read-only initially
    const textarea = screen.getByPlaceholderText('File content...');
    expect(textarea).toHaveAttribute('readonly');

    // Click edit button
    const editBtn = document.getElementById('btn-edit-workspace-file');
    await fireEvent.click(editBtn);

    // Verify textarea is editable
    await waitFor(() => {
      expect(textarea).not.toHaveAttribute('readonly');
    });

    // Save changes
    const saveChangesBtn = screen.getByRole('button', { name: 'Save Changes' });
    await fireEvent.click(saveChangesBtn);

    // Modal should close
    await waitFor(() => {
      expect(screen.queryByRole('heading', { name: 'View (and Edit) Workspace File: instances/two-0f6e68e1/compose.yml', level: 2 })).not.toBeInTheDocument();
    });
  });

  // Characterization test written BEFORE extracting the workspace-files domain
  // out of App.svelte into lib/state/workspace.svelte.js — asserts only rendered,
  // user-visible behavior so it survives the extraction unchanged.
  it('discards unsaved edits to a workspace file without saving', async () => {
    render(App);
    await fireEvent.click(screen.getByRole('button', { name: 'Workspace File Explorer' }));

    await waitFor(() => expect(screen.getByText('chem_orc.log')).toBeInTheDocument());

    await fireEvent.click(screen.getByRole('button', { name: /instances/i }));
    await waitFor(() => expect(screen.getByText('two-0f6e68e1')).toBeInTheDocument());
    await fireEvent.click(screen.getByRole('button', { name: /two-0f6e68e1/i }));
    await waitFor(() => expect(screen.getByText('compose.yml')).toBeInTheDocument());
    await fireEvent.click(screen.getByRole('button', { name: /compose\.yml/i }));

    await waitFor(() => {
      expect(screen.getByRole('heading', { name: /View \(and Edit\) Workspace File/, level: 2 })).toBeInTheDocument();
    });

    await fireEvent.click(document.getElementById('btn-edit-workspace-file'));

    const textarea = screen.getByPlaceholderText('File content...');
    await waitFor(() => expect(textarea).not.toHaveAttribute('readonly'));
    await fireEvent.input(textarea, { target: { value: 'edited content' } });

    await fireEvent.click(screen.getByRole('button', { name: 'Discard Changes' }));

    // Discarding reverts content and returns to read-only view mode, but the
    // modal itself stays open (unlike Save, which closes it).
    await waitFor(() => {
      expect(textarea).toHaveAttribute('readonly');
      expect(textarea.value).toBe('version: "3.9"\nservices:\n  eln:\n    image: eln\n');
    });
    expect(screen.getByRole('heading', { name: /View \(and Edit\) Workspace File/, level: 2 })).toBeInTheDocument();

    // Fetch/save endpoints must not have been hit by a discard.
    expect(fetchSpy).not.toHaveBeenCalledWith(
      expect.stringContaining('/api/workspace/file?path='),
      expect.objectContaining({ method: 'POST' })
    );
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

  // Characterization tests for the Settings domain (proxy / dozzle / stale-resource
  // cleanup), written BEFORE extracting this domain out of App.svelte into
  // lib/state/system-settings.svelte.js — these assert only user-visible behavior (rendered DOM,
  // not internal state), so they should keep passing unchanged after the extraction.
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

  it('holds the air-gap parcels on their own Beta page, its steps in order', async () => {
    render(App);
    await screen.findByRole('group', { name: 'testinst' });
    await fireEvent.click(screen.getByRole('button', { name: 'Isolated Installations (Beta)' }));
    expect(await screen.findByRole('heading', { name: /Isolated Installations/ })).toHaveTextContent('Beta');
    expect(await screen.findByTestId('airgap-off')).toHaveTextContent('Networked');
    const here = screen.getByTestId('airgap-this');
    const remotes = screen.getAllByTestId('airgap-remote');
    expect(screen.getAllByRole('heading', { name: /\((isolated|networked)\)$/ }).map((h) => h.textContent)).toEqual([
      'Remote computer (isolated)',
      'This Computer (networked)',
      'Remote computer (isolated)'
    ]);
    expect(screen.getAllByTestId('airgap-step').map((s) => s.dataset.step)).toEqual(['1', '2', '3', '4']);
    // a networked computer builds the parcel; the isolated one asks and uses it
    expect(within(here).getByRole('button', { name: 'Build and Download Parcel' })).toBeInTheDocument();
    expect(screen.getAllByTestId('airgap-handover')[1]).toHaveTextContent('Carry the downloaded parcel to the isolated computer.');
    expect(screen.queryByRole('button', { name: 'Load Images' })).not.toBeInTheDocument();
    expect(screen.queryByTestId('parcel-request-card')).not.toBeInTheDocument();
    expect(remotes[0]).toHaveTextContent('chemOrc system maintain parcel request --name <instance>');
    expect(remotes[1]).toHaveTextContent('chemOrc system maintain parcel upgrade <instance>.parcel.tar.gz --name <instance>');
    for (const remote of remotes) expect(within(remote).queryAllByRole('button')).toEqual([]);
  });

  it('swaps the computers on an air-gapped installation, the steps staying in order', async () => {
    mockAirgapped = true;
    render(App);
    await screen.findByRole('group', { name: 'testinst' });
    await fireEvent.click(screen.getByRole('button', { name: 'Isolated Installations (Beta)' }));
    expect(await screen.findByTestId('airgap-on')).toHaveTextContent('Air-gapped');
    const here = screen.getAllByTestId('airgap-this');
    const remote = screen.getByTestId('airgap-remote');
    expect(screen.getAllByRole('heading', { name: /\((isolated|networked)\)$/ }).map((h) => h.textContent)).toEqual([
      'This Computer (isolated)',
      'Remote computer (networked)',
      'This Computer (isolated)'
    ]);
    expect(screen.getAllByTestId('airgap-step').map((s) => s.dataset.step)).toEqual(['1', '2', '3', '4']);
    expect(within(here[0]).getByTestId('parcel-request-card')).toBeInTheDocument();
    expect(within(here[1]).getByRole('button', { name: 'Load Images' })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Build and Download Parcel' })).not.toBeInTheDocument();
    expect(remote).toHaveTextContent('chemOrc system maintain parcel export --request <instance>.parcel-request.yml --out <instance>.parcel.tar.gz');
    expect(within(remote).queryAllByRole('button')).toEqual([]);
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
    mockDozzleStatus = 'Running';
    mockGoAccess = { status: 'Stopped', port: 24368, anonymize: true };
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

    mockTraefikPath = '/traefik/';
    mockProxyStatus = 'Running';
    mockGoAccess.status = 'Not Configured';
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
    mockProxyStatus = 'Not Configured';
    render(App);
    await screen.findByRole('group', { name: 'testinst' });
    await fireEvent.click(screen.getByRole('button', { name: 'Plugins' }));
    let card = within(await screen.findByTestId('plugin-goaccess'));
    await waitFor(() => expect(card.getByLabelText('Network Dashboard Port')).toHaveValue(24368));
    expect(card.getByText(/needs a reverse proxy/)).toBeInTheDocument();
    expect(card.getByRole('button', { name: 'Save Configuration' })).toBeDisabled();
    expect(card.getByRole('button', { name: /Start Network Dashboard/ })).toBeDisabled();
    cleanup();

    mockProxyConfigured = { proxyType: 'nginx', httpPort: 80, httpsPort: 443, sslType: 'none' };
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
    expect(mockGoAccess).toMatchObject({ port: 24368, anonymize: false });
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

    mockTraefikPath = '/traefik/';
    mockProxyConfigured = { proxyType: 'traefik', httpPort: 80, httpsPort: 443, sslType: 'none' };
    render(App);
    await screen.findByRole('group', { name: 'testinst' });
    await fireEvent.click(screen.getByRole('button', { name: 'Plugins' }));
    expect(await screen.findByRole('button', { name: 'Open Traefik Dashboard' })).toBeDisabled();
    await fireEvent.click(screen.getByRole('button', { name: 'Start Proxy' }));
    const link = await screen.findByRole('link', { name: 'Open Traefik Dashboard' });
    expect(link).toHaveAttribute('href', '/traefik/');
    expect(link).toHaveAttribute('target', '_blank');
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

  it('shows the notice that GitHub has not been reached for a week', async () => {
    mockGithubNotice = 'chemOrc has not reached GitHub since 2026-12-01, so it cannot see updates.';
    render(App);
    expect(await screen.findByText(/has not reached GitHub since 2026-12-01/)).toBeInTheDocument();
  });

  it('warns about proxy certificates near their end, and shows nothing when there are none', async () => {
    mockCertificateWarnings = [
      { message: "The proxy's self-signed certificate (proxy/ssl/cert.pem) expires on 2027-01-01, in 20 days.", expired: false },
      { message: 'The Shibboleth SP certificate (proxy/sp-cert.pem) expired on 2026-11-30.', expired: true }
    ];
    const { unmount } = render(App);
    expect(await screen.findByText(/self-signed certificate \(proxy\/ssl\/cert.pem\) expires on 2027-01-01/)).toBeInTheDocument();
    expect(screen.getByText(/Shibboleth SP certificate .* expired on 2026-11-30/)).toBeInTheDocument();
    expect(document.querySelector('.certificate-warnings')).toHaveClass('alert-danger');
    // the proxy's card shows them too, also once the banner is dismissed
    await fireEvent.click(within(document.querySelector('.certificate-warnings')).getByRole('button', { name: 'Dismiss' }));
    await fireEvent.click(screen.getByRole('button', { name: 'Plugins' }));
    expect(await screen.findByText(/Shibboleth SP certificate .* expired on 2026-11-30/)).toBeInTheDocument();
    unmount();
    mockCertificateWarnings = [];
    render(App);
    await screen.findByRole('group', { name: 'testinst' });
    expect(screen.queryByText(/certificate/)).toBeNull();
  });

  it('offers the compose sources of /api/system/compose-sources in the upgrade modal', async () => {
    render(App);

    await screen.findByRole('group', { name: 'testinst' });

    await fireEvent.click(await screen.findByRole('button', { name: 'Upgrade' }));
    const select = await screen.findByLabelText('Compose file');
    await waitFor(() => expect(lastComposeSourcesURL).toContain('for=upgrade'));
    expect(lastComposeSourcesURL).toContain('instance=testinst');
    // the built-in file first and chosen; the pinned one of another
    // shipped version; the own file; the newer ELN only as a note
    const options = within(select).getAllByRole('option');
    expect(options.map((o) => o.value)).toEqual(['embedded', 'https://compose.test/4.0.3.yml', 'own']);
    expect(options[0]).toHaveTextContent('ELN 4.0.2 — built into this chemOrc (no download)');
    await waitFor(() => expect(select.value).toBe('embedded'));
    expect(screen.queryByRole('option', { name: /4\.9\.0/ })).toBeNull();
    expect(screen.getByTestId('compose-source-newer')).toHaveTextContent('ELN 4.9.0 is available — update chemOrc first');
    expect(screen.queryByText(/Embedded Latest|standard latest release/)).toBeNull();

    // the own file reveals a field; what is typed is what goes as "use"
    await fireEvent.change(select, { target: { value: 'own' } });
    const own = await screen.findByLabelText('Path or URL of your compose file');
    await fireEvent.input(own, { target: { value: '/srv/my-compose.yml' } });
    await fireEvent.change(await screen.findByLabelText('Action'), { target: { value: 'pull-only' } });
    const submit = await screen.findByRole('button', { name: 'Pull Image' });
    await waitFor(() => expect(submit).not.toBeDisabled());
    await fireEvent.click(submit);
    await waitFor(() => {
      const call = fetchSpy.mock.calls.find(([u]) => String(u).endsWith('/api/instances/testinst/upgrade'));
      expect(call && JSON.parse(call[1].body).use).toBe('/srv/my-compose.yml');
    });
  });

  it('shows no note when this chemOrc ships the newest ELN', async () => {
    mockComposeSources = { ...mockComposeSources, sources: mockComposeSources.sources.filter((s) => s.kind !== 'newer') };
    render(App);
    await screen.findByRole('group', { name: 'testinst' });
    await fireEvent.click(await screen.findByRole('button', { name: 'Upgrade' }));
    await screen.findByRole('option', { name: /built into/ });
    expect(screen.queryByTestId('compose-source-newer')).toBeNull();
  });

  it('makes Upgrade grey and says so when this chemOrc ships no newer ELN', async () => {
    mockComposeSources = {
      default: 'embedded',
      sources: [
        { kind: 'built-in', value: 'embedded', version: '4.0.2', label: 'ELN 4.0.2', current: true, selectable: true },
        { kind: 'newer', version: '4.9.0', label: 'newer', selectable: false },
        { kind: 'own', label: 'own', selectable: true }
      ]
    };
    render(App);
    const entry = (await screen.findByRole('button', { name: 'Upgrade' })).closest('[data-testid="op-entry"]');
    await waitFor(() => expect(within(entry).getByRole('button', { name: 'Upgrade' })).toHaveClass('btn-neutral'));
    expect(within(entry).getByRole('button', { name: 'Upgrade' })).not.toHaveClass('btn-start');
    expect(entry).toHaveTextContent('Up to date: no newer ELN version comes with this chemOrc. A compose file of your own can still be used.');
  });

  it('keeps Upgrade green and names the ELN that is available', async () => {
    render(App);
    const entry = (await screen.findByRole('button', { name: 'Upgrade' })).closest('[data-testid="op-entry"]');
    await waitFor(() => expect(entry).toHaveTextContent('ELN 4.0.3 is available.'));
    expect(within(entry).getByRole('button', { name: 'Upgrade' })).toHaveClass('btn-start');
  });

  it('keeps Upgrade green when the compose sources can not be read', async () => {
    mockComposeSourcesFails = true;
    render(App);
    const entry = (await screen.findByRole('button', { name: 'Upgrade' })).closest('[data-testid="op-entry"]');
    await waitFor(() => expect(lastComposeSourcesURL).toContain('for=upgrade'));
    expect(within(entry).getByRole('button', { name: 'Upgrade' })).toHaveClass('btn-start');
    expect(entry).not.toHaveTextContent('Up to date');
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

  // Restore by replacement: pick a full snapshot, the newest
  // preselected; keep the name (the default) or, after a warning, give a new
  // one; the choices go as they are and the porting summary is shown.
  it('restores through the wizard, the newest snapshot preselected', async () => {
    render(App);
    await screen.findByRole('group', { name: 'testinst' });

    await fireEvent.click(await screen.findByRole('button', { name: 'Restore from Backup' }));
    const picker = await screen.findByLabelText('Full snapshot to restore');
    await waitFor(() => expect(picker.value).toBe('20260606-180000'));
    expect(screen.getByRole('option', { name: '20260606-180000 taken 2026-06-06 18:00:00, ELN 4.0.2 (newest)' })).toBeInTheDocument();
    await fireEvent.change(picker, { target: { value: '20260520-120000' } });
    await fireEvent.click(screen.getByRole('button', { name: 'Next' }));

    const takeName = await screen.findByRole('checkbox', { name: /takes the name/ });
    expect(takeName).toBeChecked();
    await fireEvent.click(takeName);
    expect(await screen.findByText(/may break/)).toBeInTheDocument();
    await fireEvent.input(screen.getByLabelText('Name of the new instance'), { target: { value: 'back' } });
    await fireEvent.click(screen.getByRole('checkbox', { name: /Move the backups/ }));

    const submit = within(takeName.closest('form')).getByRole('button', { name: 'Restore' });
    await waitFor(() => expect(submit).not.toBeDisabled());
    await fireEvent.click(submit);
    await waitFor(() => expect(lastRollbackBody).toMatchObject({
      stamp: '20260520-120000', takeName: false, newName: 'back', moveBackups: false, moveSchedules: true, removeRetired: false
    }));
    expect(await screen.findByText('Restored testinst from snapshot 20260520-120000.')).toBeInTheDocument();
    expect(screen.getByText('instance: testinst-ab12 -> testinst-cd34')).toBeInTheDocument();
  });

  // A snapshot at the remote place is restored through the same wizard: it
  // names the set and the place, and the request asks the server to fetch it.
  it('restores a snapshot from the remote place through the wizard', async () => {
    mockSnapshotPlace = { kind: 'snapshot', location: 's3:https://s3.example.org/b/snaps', local: false, set: [], backends: [] };
    render(App);
    await openBackups();
    await fireEvent.click(await screen.findByRole('button', { name: 'Restore 20261210-050000' }));
    expect(await screen.findByText(/fetched to this computer first/)).toBeInTheDocument();
    await fireEvent.click(screen.getByRole('button', { name: 'Next' }));
    const takeName = await screen.findByRole('checkbox', { name: /takes the name/ });
    const submit = within(takeName.closest('form')).getByRole('button', { name: 'Restore' });
    await waitFor(() => expect(submit).not.toBeDisabled());
    await fireEvent.click(submit);
    await waitFor(() => expect(lastRollbackBody).toMatchObject({ stamp: '20261210-050000', archiveId: '', remote: true, takeName: true }));
  });

  // Upgrade, rollback, duplicate and restore refresh the dashboard
  // after success; the refresh must not clear the success message at once.
  it('keeps the success message after an action refreshes the dashboard', async () => {
    render(App);
    await screen.findByRole('group', { name: 'testinst' });

    await fireEvent.click(await screen.findByRole('button', { name: 'Upgrade' }));
    await fireEvent.change(await screen.findByLabelText('Action'), { target: { value: 'pull-only' } });
    const submit = await screen.findByRole('button', { name: 'Pull Image' });
    await waitFor(() => expect(submit).not.toBeDisabled());
    await fireEvent.click(submit);
    expect(await screen.findByText('Upgrade preparation completed (pull-only).')).toBeInTheDocument();
  });

  // The upgrade endpoint returns the API-client warning when the
  // upgrade crosses into ELN 4; the GUI shows it with the result.
  it('shows the API-client warning the upgrade endpoint returns', async () => {
    upgradeWarning = 'ELN 4.0.2 changes the REST API. See https://github.com/Chemotion/ChemotionApi';
    render(App);
    await screen.findByRole('group', { name: 'testinst' });

    await fireEvent.click(await screen.findByRole('button', { name: 'Upgrade' }));
    await fireEvent.change(await screen.findByLabelText('Action'), { target: { value: 'pull-only' } });
    const submit = await screen.findByRole('button', { name: 'Pull Image' });
    await waitFor(() => expect(submit).not.toBeDisabled());
    await fireEvent.click(submit);
    expect(await screen.findByText(
      'Upgrade preparation completed (pull-only). ELN 4.0.2 changes the REST API. See https://github.com/Chemotion/ChemotionApi'
    )).toBeInTheDocument();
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
    mockProxyConfigured = { proxyType: 'nginx', httpPort: 80, httpsPort: 443, sslType: 'none' };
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
    mockProxyConfigured = { proxyType: 'apache', httpPort: 8081, httpsPort: 8444, sslType: 'custom', shibboleth: false };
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
    mockProxied = ['web', 'lab'];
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
    mockProxyConfigured = { proxyType: 'traefik', httpPort: 80, httpsPort: 443, sslType: 'none', dashboardPort: 24371 };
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

  // A changed proxy type leaves routed instances answering 404 until restarted.
  it('names the running instances to restart after the proxy type changed', async () => {
    mockRestart = ['web'];
    render(App);
    await screen.findByRole('group', { name: 'testinst' });
    await fireEvent.click(screen.getByRole('button', { name: 'Plugins' }));
    await waitFor(() => expect(screen.getByText('Reverse Proxy Settings')).toBeInTheDocument());

    const [saveProxyBtn] = screen.getAllByRole('button', { name: 'Save Configuration' });
    await fireEvent.click(saveProxyBtn);
    expect(await screen.findByText(
      "The proxy's type changed: web answer(s) 404 until restarted."
    )).toBeInTheDocument();
  });

  // The proxy form has no Shibboleth field; the guide in the Sign-in section
  // does it. Let's Encrypt still needs the internet.
  it('leaves Shibboleth to the guide, and has no Let\'s Encrypt when air-gapped', async () => {
    mockAirgapped = true;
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

  it('starts Dozzle from Plugins, and scans/prunes stale resources from Advanced', async () => {
    render(App);
    await screen.findByRole('group', { name: 'testinst' });
    await fireEvent.click(screen.getByRole('button', { name: 'Plugins' }));
    await waitFor(() => expect(screen.getByText('Log Viewer (Dozzle)')).toBeInTheDocument());

    await fireEvent.click(screen.getByRole('button', { name: 'Start Dozzle' }));
    await waitFor(() => {
      expect(fetchSpy).toHaveBeenCalledWith(expect.stringContaining('/api/system/dozzle/start'), expect.objectContaining({ method: 'POST' }));
      expect(screen.getByRole('button', { name: 'Stop Dozzle' })).toBeInTheDocument();
    });

    await fireEvent.click(screen.getByRole('button', { name: 'Advanced' }));
    await waitFor(() => expect(screen.getByText('stale_vol')).toBeInTheDocument());
    await fireEvent.click(screen.getByRole('button', { name: 'Prune Containers, Volumes and Networks' }));
    const question = await screen.findByRole('dialog', { name: 'Remove Stale Resources' });
    expect(question).toHaveTextContent('volume');
    await fireEvent.click(within(question).getByRole('button', { name: 'Remove' }));
    await waitFor(() => {
      expect(fetchSpy).toHaveBeenCalledWith(expect.stringContaining('/api/system/cleanup/prune'), expect.objectContaining({ method: 'POST' }));
    });
  });

  // onMount(async ...) returned a Promise, so Svelte never ran the cleanup
  // and the 10 s status poll outlived the component.
  it('clears the status poll interval on unmount', async () => {
    const setSpy = vi.spyOn(globalThis, 'setInterval');
    const clearSpy = vi.spyOn(globalThis, 'clearInterval');
    const { unmount } = render(App);
    await waitFor(() => expect(setSpy.mock.calls.some(([, ms]) => ms === 10000)).toBe(true));
    const idx = setSpy.mock.calls.findIndex(([, ms]) => ms === 10000);
    const pollId = setSpy.mock.results[idx].value;
    unmount();
    expect(clearSpy).toHaveBeenCalledWith(pollId);
    setSpy.mockRestore();
    clearSpy.mockRestore();
  });

  // The log overlay's footer read the toast's errorMessage, which clears
  // itself after 5 s; a failed command then showed as successful.
  it('a failed command stays failed in the log overlay after the error toast clears', async () => {
    const base = fetchSpy.getMockImplementation();
    fetchSpy.mockImplementation((url, options) => {
      if (url.endsWith('/api/instances/testinst/stop')) {
        return Promise.resolve(new Response('stopping...\n{"status":"error","message":"stop failed"}\n', { status: 200 }));
      }
      return base(url, options);
    });
    render(App);
    await waitFor(() => expect(screen.getByRole('button', { name: 'Stop' })).not.toBeDisabled());
    await fireEvent.click(screen.getByRole('button', { name: 'Stop' }));

    await waitFor(() => expect(screen.getByText('Command failed')).toBeInTheDocument());
    // what the 5 s auto-clear does
    const toast = screen.getByText('stop failed').closest('.alert');
    await fireEvent.click(within(toast).getByRole('button'));
    await waitFor(() => expect(screen.queryByText('stop failed')).not.toBeInTheDocument());
    expect(screen.getByText('Command failed')).toBeInTheDocument();
    expect(screen.queryByText('Command completed successfully')).not.toBeInTheDocument();
  });

  // The Console page is the one place consoles run: it starts with the shell,
  // a console starts the first time it is shown, and switching type or page
  // hides consoles without ending them.
  it('the Consoles page starts with the shell and keeps its consoles while hidden', async () => {
    const sockets = [];
    const origWebSocket = globalThis.WebSocket;
    globalThis.WebSocket = class {
      static OPEN = 1;
      constructor(url) {
        this.url = url;
        this.closed = false;
        sockets.push(this);
      }
      send() {}
      close() {
        this.closed = true;
      }
    };
    try {
      render(App);
      await screen.findByRole('group', { name: 'testinst' });
      await fireEvent.click(screen.getByRole('button', { name: 'Consoles' }));
      await waitFor(() => expect(sockets.length).toBeGreaterThan(0));
      expect(sockets).toHaveLength(1);
      expect(sockets[0].url).toContain('type=shell');

      await fireEvent.click(screen.getByRole('button', { name: 'Rails Console' }));
      await waitFor(() => expect(sockets).toHaveLength(2));
      expect(sockets[1].url).toContain('type=railsc');

      // back to the shell, away to the dashboard and back: no console ends,
      // none is started again
      await fireEvent.click(screen.getByRole('button', { name: 'Shell' }));
      await fireEvent.click(screen.getByRole('button', { name: 'Instance' }));
      await waitFor(() => expect(screen.queryByRole('heading', { name: /^Consoles of/ })).not.toBeInTheDocument());
      await fireEvent.click(screen.getByRole('button', { name: 'Consoles' }));
      expect(await screen.findByRole('heading', { name: 'Consoles of testinst' })).toBeInTheDocument();
      expect(sockets).toHaveLength(2);
      expect(sockets.some((s) => s.closed)).toBe(false);
    } finally {
      globalThis.WebSocket = origWebSocket;
    }
  });

  // The rail: one tab per area, in this order; the Instance tab names the
  // selected instance.
  it('shows the rail in two groups, the first under the name of the selected instance', async () => {
    render(App);
    const group = await screen.findByRole('group', { name: 'testinst' });
    const names = (el) => within(el).getAllByRole('button').map((b) => b.textContent.trim());
    expect(names(group)).toEqual(['Instance', 'Backups', 'Services', 'Users', 'Logs', 'Consoles', 'Help']);
    expect(within(group).getByRole('button', { name: 'Instance' })).toHaveAttribute('aria-current', 'page');
    const rail = screen.getByRole('navigation', { name: 'Main' });
    const labels = within(rail).getAllByRole('button').map((b) => b.textContent.replace(/\s+/g, ' ').trim());
    expect(labels).toEqual([
      'Instance',
      'Backups',
      'Services',
      'Users',
      'Logs',
      'Consoles',
      'Help',
      'Workspace File Explorer',
      'Plugins',
      'Isolated Installations (Beta)',
      'Advanced'
    ]);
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

  it('has Telemetry on the Advanced page and the Support Bundle on the Help page', async () => {
    render(App);
    await screen.findByRole('group', { name: 'testinst' });
    // neither is on the Instance page
    expect(screen.queryByTestId('telemetry-card')).not.toBeInTheDocument();
    expect(screen.queryByTestId('support-bundle-panel')).not.toBeInTheDocument();
    await fireEvent.click(screen.getByRole('button', { name: 'Advanced' }));
    expect(await screen.findByTestId('telemetry-card')).toBeInTheDocument();
    await fireEvent.click(screen.getByRole('button', { name: 'Help' }));
    expect(await screen.findByTestId('support-bundle-panel')).toBeInTheDocument();
    expect(screen.queryByTestId('telemetry-card')).not.toBeInTheDocument();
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

  // Escape closes whichever modal is open.
  it.each([
    ['duplicate', 'Duplicate', 'Duplicate Instance: testinst'],
    ['restore', 'Restore from Backup', 'Restore testinst (step 1 of 2)'],
    ['upgrade', 'Upgrade', 'Upgrade Instance: testinst'],
    ['patch', 'Patch', 'Patches of testinst']
  ])('Escape closes the %s modal', async (_, button, heading) => {
    const origWebSocket = globalThis.WebSocket;
    globalThis.WebSocket = class {
      static OPEN = 1;
      send() {}
      close() {}
    };
    try {
      render(App);
      await waitFor(() => expect(screen.getByRole('button', { name: button })).not.toBeDisabled());
      await fireEvent.click(screen.getByRole('button', { name: button }));
      expect(await screen.findByRole('heading', { name: heading })).toBeInTheDocument();
      await fireEvent.keyDown(window, { key: 'Escape' });
      await waitFor(() => expect(screen.queryByRole('heading', { name: heading })).not.toBeInTheDocument());
    } finally {
      globalThis.WebSocket = origWebSocket;
    }
  });

  it('Escape closes the restore-from-backup modal', async () => {
    render(App);
    await openBackups();
    await fireEvent.click(screen.getByRole('button', { name: 'From Backup Files…' }));
    expect(await screen.findByText('Restore Instance from Backup')).toBeInTheDocument();
    await fireEvent.keyDown(window, { key: 'Escape' });
    await waitFor(() => expect(screen.queryByText('Restore Instance from Backup')).not.toBeInTheDocument());
  });

  // The command log can't be closed while its command runs (it has no close
  // button then); Escape must not close it, nor a modal below it.
  it('Escape leaves the command log open while its command runs', async () => {
    const base = fetchSpy.getMockImplementation();
    let finish;
    fetchSpy.mockImplementation((url, options) => {
      if (url.endsWith('/api/instances/testinst/stop')) {
        return new Promise((resolve) => {
          finish = () => resolve(new Response('{"status":"success","message":"stopped"}\n', { status: 200 }));
        });
      }
      return base(url, options);
    });
    render(App);
    await waitFor(() => expect(screen.getByRole('button', { name: 'Stop' })).not.toBeDisabled());
    await fireEvent.click(screen.getByRole('button', { name: 'Stop' }));
    expect(await screen.findByText('Command Execution Log')).toBeInTheDocument();
    await waitFor(() => expect(finish).toBeDefined());

    await fireEvent.keyDown(window, { key: 'Escape' });
    expect(screen.getByText('Command Execution Log')).toBeInTheDocument();

    finish();
    await waitFor(() => expect(screen.getByText('Command completed successfully')).toBeInTheDocument());
    await fireEvent.keyDown(window, { key: 'Escape' });
    await waitFor(() => expect(screen.queryByText('Command Execution Log')).not.toBeInTheDocument());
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

  // A failed switch left the dashboard showing the new instance while the
  // backend still managed the old one.
  it('stays on the current instance and shows the error when the switch fails', async () => {
    const base = fetchSpy.getMockImplementation();
    fetchSpy.mockImplementation((url, options) => {
      if (url.endsWith('/api/instances')) {
        return Promise.resolve(new Response(JSON.stringify(['testinst', 'other']), { status: 200 }));
      }
      if (url.endsWith('/api/instances/other/switch')) {
        return Promise.resolve(new Response(JSON.stringify({ error: 'instance other is broken' }), { status: 400 }));
      }
      return base(url, options);
    });
    render(App);
    await screen.findByRole('group', { name: 'testinst' });
    await waitFor(() => expect(screen.getByRole('button', { name: 'Stop' })).not.toBeDisabled());

    await switchTo('other');
    expect(await screen.findByText(/instance other is broken/)).toBeInTheDocument();
    expect(screen.getByRole('group', { name: 'testinst' })).toBeInTheDocument();
    expect(fetchSpy.mock.calls.some(([u]) => /\/api\/instances\/other(\/(services|configs|users)|\?|$)/.test(String(u)))).toBe(false);
  });

  // A switch overtaken by a later one must stop reading: its answers would
  // land in the instance chosen last.
  it('a switch overtaken by a later one reads nothing more for its instance', async () => {
    const base = fetchSpy.getMockImplementation();
    let release;
    fetchSpy.mockImplementation((url, options) => {
      if (url.endsWith('/api/instances')) {
        return Promise.resolve(new Response(JSON.stringify(['testinst', 'other', 'third']), { status: 200 }));
      }
      if (/\/api\/instances\/(other|third)\/switch$/.test(url)) {
        return Promise.resolve(new Response('{"status":"success"}', { status: 200 }));
      }
      if (url.endsWith('/api/instances/other/services')) {
        return new Promise((resolve) => {
          release = () => resolve(new Response('[]', { status: 200 }));
        });
      }
      if (/\/api\/instances\/(other|third)\/(services|configs)$/.test(url)) {
        return Promise.resolve(new Response('[]', { status: 200 }));
      }
      return base(url, options);
    });
    render(App);
    await waitFor(() => expect(screen.getByRole('button', { name: 'Stop' })).not.toBeDisabled());

    await switchTo('other');
    await waitFor(() => expect(release).toBeDefined());
    await switchTo('third');
    await waitFor(() => expect(fetchSpy.mock.calls.some(([u]) => String(u).endsWith('/api/instances/third/services'))).toBe(true));
    release();
    await new Promise((r) => setTimeout(r, 50));
    expect(fetchSpy.mock.calls.some(([u]) => String(u).endsWith('/api/instances/other/configs'))).toBe(false);
  });

  // What a switch reads, and in which order: each area once, the page's own
  // reads (users, backups) only while that page is shown.
  it.each([
    ['Instance', ['', 'services', 'configs', 'privileges', 'networks', 'address']],
    ['Users', ['', 'users', 'services', 'configs', 'privileges', 'networks', 'address']],
    ['Backups', ['', 'services', 'configs', 'privileges', 'networks', 'address', 'backups?type=snapshot', 'backups/schedule']]
  ])('a switch on the %s page reads the areas of the new instance in order', async (page, expected) => {
    const base = fetchSpy.getMockImplementation();
    fetchSpy.mockImplementation((url, options) => {
      if (url.endsWith('/api/instances')) return Promise.resolve(new Response(JSON.stringify(['testinst', 'other']), { status: 200 }));
      return base(url.replace('/instances/other', '/instances/testinst'), options);
    });
    render(App);
    await waitFor(() => expect(screen.getByRole('button', { name: 'Stop' })).not.toBeDisabled());
    await fireEvent.click(within(screen.getByRole('navigation', { name: 'Main' })).getByRole('button', { name: page }));
    fetchSpy.mockClear();
    await switchTo('other');
    const reads = () =>
      fetchSpy.mock.calls
        .filter(([u, o]) => !o?.method || o.method === 'GET')
        .map(([u]) => /\/api\/instances\/other(?:\/(.*))?$/.exec(String(u)))
        .filter(Boolean)
        .map((m) => m[1] || '');
    const inOrder = () => reads().filter((r) => expected.includes(r));
    await waitFor(() => expect(inOrder().length).toBeGreaterThanOrEqual(expected.length));
    await flushPromises();
    expect(inOrder()).toEqual(expected);
    if (page !== 'Users') expect(reads()).not.toContain('users');
    if (page !== 'Backups') expect(reads().filter((r) => r.startsWith('backups'))).toEqual([]);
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

  // The restart offer sits on top of the editor a saved key leaves open.
  it('Escape closes the restart offer first, then the editor below it', async () => {
    mockConfigWasRunning = true;
    render(App);
    const line = await openLine('spectra');
    await waitFor(() => expect(line.getByRole('button', { name: 'Edit Settings File' })).toBeEnabled());
    await fireEvent.click(line.getByRole('button', { name: 'Edit Settings File' }));
    const field = await screen.findByDisplayValue('5000');
    await fireEvent.input(field, { target: { value: '5001' } });
    const save = field.closest('.structured-config-row').querySelector('button.btn-save');
    await waitFor(() => expect(save).toBeEnabled());
    await fireEvent.click(save);
    expect(await screen.findByText('Restart Instance to Apply Changes')).toBeInTheDocument();
    await fireEvent.keyDown(window, { key: 'Escape' });
    await waitFor(() => expect(screen.queryByText('Restart Instance to Apply Changes')).not.toBeInTheDocument());
    expect(screen.getByDisplayValue('5001')).toBeInTheDocument();
    await fireEvent.keyDown(window, { key: 'Escape' });
    await waitFor(() => expect(screen.queryByDisplayValue('5001')).not.toBeInTheDocument());
  });

  // The fetch wrapper must not stay installed after unmount, or wrappers
  // chain across remounts (every test render would wrap the previous one).
  it('restores window.fetch on unmount', async () => {
    const { unmount } = render(App);
    await waitFor(() => expect(globalThis.fetch).not.toBe(fetchSpy));
    unmount();
    expect(globalThis.fetch).toBe(fetchSpy);
  });
});

// Coverage for the single-operation blocking overlay (see App.svelte's
// `checkRemoteOperation`, which polls the gate-exempt /api/operations/current
// endpoint — the same single-operation gate api/operations.go enforces via a
// 409 on mutating requests, exposed here as {active, operation} so any tab,
// even one with no SSO token in its URL, can discover and render it).
describe('App operation-in-progress overlay', () => {
  beforeEach(() => {
    globalThis.fetch = vi.fn((url) => {
      let data = {};
      if (url.endsWith('/api/instances')) {
        data = ['testinst'];
      } else if (url.endsWith('/api/instances/selected/name')) {
        data = { selected: 'testinst' };
      } else if (url.endsWith('/api/instances/testinst')) {
        data = { status: 'Up' };
      } else if (url.endsWith('/api/instances/testinst/services')) {
        data = [];
      } else if (url.endsWith('/api/instances/testinst/configs')) {
        data = [];
      } else if (url.endsWith('/api/system/info')) {
        data = {
          cliVersion: '3.1.2', cpuCores: 8, os: 'linux', arch: 'amd64',
          dockerVersion: '20.10.12',
          disk: { total: '100.0 GiB', free: '50.0 GiB' },
          memory: { total: '16.0 GiB', free: '8.0 GiB' }
        };
      } else if (url.endsWith('/api/workspace/files')) {
        data = [];
      } else if (url.endsWith('/api/operations/current')) {
        // Mimics api/operations.go's single-operation gate: another
        // session/tab is holding it, running an "upgrade".
        data = { active: true, operation: 'upgrade' };
      }
      return Promise.resolve(new Response(JSON.stringify(data), {
        status: 200,
        headers: { 'Content-Type': 'application/json' }
      }));
    });
  });

  it('renders the blocking overlay with the operation label when another session holds the gate', async () => {
    render(App);

    await waitFor(() => {
      const overlay = screen.getByRole('alert');
      expect(overlay).toHaveAttribute('aria-busy', 'true');
      expect(screen.getByText('Operation in progress')).toBeInTheDocument();
      expect(screen.getByText('upgrade')).toBeInTheDocument();
    });

    // The message is split across a text node and a <code> element, so
    // match on the paragraph's combined text content directly.
    expect(
      screen.getByText((_, node) => node?.tagName === 'P' && node.textContent === 'Another session is running: upgrade')
    ).toBeInTheDocument();
  });

  // Regression test: a 409 from this tab's own mutating request must not only set a
  // one-off errorMessage: it jumpstarts checkRemoteOperation() (as that doc
  // comment says), so the labeled blocking overlay appears and the tab
  // auto-unblocks/refreshes once the other session's operation finished.
  it('a 409 on this tab\'s own mutating request jumpstarts the remote-operation watch loop', async () => {
    let operationsCurrentCalls = 0;
    globalThis.fetch = vi.fn((url, options) => {
      let data = {};
      let status = 200;
      if (url.endsWith('/api/instances')) {
        data = ['testinst'];
      } else if (url.endsWith('/api/instances/selected/name')) {
        data = { selected: 'testinst' };
      } else if (url.endsWith('/api/instances/testinst')) {
        data = { status: 'Up' };
      } else if (url.endsWith('/api/instances/testinst/services')) {
        data = [{ name: 'ketchersvc', enabled: false, source: 'off', optional: true, file: 'config/ketcher_service.yml' }];
      } else if (url.endsWith('/api/instances/testinst/configs')) {
        data = [];
      } else if (url.endsWith('/api/system/info')) {
        data = {
          cliVersion: '3.1.2', cpuCores: 8, os: 'linux', arch: 'amd64',
          dockerVersion: '20.10.12',
          disk: { total: '100.0 GiB', free: '50.0 GiB' },
          memory: { total: '16.0 GiB', free: '8.0 GiB' }
        };
      } else if (url.endsWith('/api/workspace/files')) {
        data = [];
      } else if (url.endsWith('/api/instances/testinst/services/ketchersvc/source')) {
        // The single-operation gate rejects this tab's own mutation because
        // another session already holds it.
        status = 409;
        data = { status: 'busy', error: 'another operation is in progress', operation: 'backup' };
      } else if (url.endsWith('/api/operations/current')) {
        operationsCurrentCalls += 1;
        // First check (at startup): gate is free. Second check (jumpstarted by
        // the 409 above): the other session's operation is now visible.
        data = operationsCurrentCalls === 1
          ? { active: false }
          : { active: true, operation: 'backup' };
      }
      return Promise.resolve(new Response(JSON.stringify(data), {
        status,
        headers: { 'Content-Type': 'application/json' }
      }));
    });

    render(App);

    await fireEvent.click(await screen.findByRole('button', { name: 'Services' }));
    const checkbox = await screen.findByRole('checkbox', { name: 'Service ketchersvc on' });
    await waitFor(() => expect(checkbox).toBeEnabled());
    await fireEvent.click(checkbox);
    await fireEvent.click(screen.getByRole('button', { name: 'Restart ELN to Apply Changes' }));

    await waitFor(() => {
      const overlay = screen.getByRole('alert');
      expect(overlay).toHaveAttribute('aria-busy', 'true');
      expect(
        screen.getByText((_, node) => node?.tagName === 'P' && node.textContent === 'Another session is running: backup')
      ).toBeInTheDocument();
    });
  });
});

// Regression coverage for a blank slate (no instances installed at all, e.g. right
// after `system maintain uninstall`): the CLI only offers "install"/"advanced" in this
// state, but the dashboard must not render its full Backup Manager UI regardless of
// whether an instance was selected, which would let the user trigger real API calls (backup,
// restore, prune) with an empty instance name — surfacing the backend's raw
// "can not accept empty value" validation error instead of a graceful message.
describe('App blank slate (no instances installed)', () => {
  let blankFetch; // the spy itself: App wraps window.fetch while mounted
  beforeEach(() => {
    blankFetch = globalThis.fetch = vi.fn((url) => {
      let data = {};
      if (url.endsWith('/api/instances')) {
        data = [];
      } else if (url.endsWith('/api/instances/selected/name')) {
        data = { selected: '' };
      } else if (url.endsWith('/api/system/info')) {
        data = {
          cliVersion: '3.1.2', cpuCores: 8, os: 'linux', arch: 'amd64',
          dockerVersion: '20.10.12',
          disk: { total: '100.0 GiB', free: '50.0 GiB' },
          memory: { total: '16.0 GiB', free: '8.0 GiB' }
        };
      } else if (url.endsWith('/api/workspace/files')) {
        data = [];
      }
      return Promise.resolve(new Response(JSON.stringify(data), {
        status: 200,
        headers: { 'Content-Type': 'application/json' }
      }));
    });
  });

  it('shows a graceful empty state instead of firing doomed requests', async () => {
    render(App);

    await waitFor(() => {
      expect(screen.getByText('No instance selected.')).toBeInTheDocument();
    });

    // nothing to switch to: the button beside the title makes a new instance
    expect(screen.queryByRole('button', { name: 'Switch instance' })).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'New instance' })).toHaveTextContent('➕');
    expect(screen.getByRole('group', { name: 'No instance yet' })).toBeInTheDocument();

    await fireEvent.click(screen.getByRole('button', { name: 'Backups' }));
    await waitFor(() => expect(screen.getByTestId('no-instance')).toHaveTextContent('There is no instance yet.'));
    expect(screen.queryByTestId('backups-block')).not.toBeInTheDocument();
    await fireEvent.click(screen.getByRole('button', { name: 'Instance' }));

    // the Instance page shows no backup controls, only the way to a new instance
    expect(screen.getByRole('button', { name: 'Instance' })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Full Snapshot' })).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: '+ New Instance' })).toBeInTheDocument();
    expect(screen.queryByText('can not accept empty value')).not.toBeInTheDocument();

    // every page that needs an instance says so and offers to create one
    for (const tab of ['Users', 'Logs', 'Consoles']) {
      await fireEvent.click(screen.getByRole('button', { name: tab }));
      await waitFor(() => expect(screen.getByTestId('no-instance')).toBeInTheDocument());
      expect(screen.getByTestId('no-instance')).toHaveTextContent('There is no instance yet.');
    }
    expect(blankFetch.mock.calls.some(([u]) => /\/api\/instances\/\/|\/api\/instances\/undefined/.test(String(u)))).toBe(false);
  });
});

// Coverage for the login/logout gate (lib/state/session.js's connection state
// machine + lib/components/LoginGate.svelte): a 401 from the backend surfaces the login
// modal instead of the old generic "Connection Failed" overlay, a successful
// token exchange dismisses it, and the rail's Logout button drives the whole
// server's shutdown endpoint.
describe('App login/logout gate', () => {
  let fetchSpy;
  let instancesStatus;

  beforeEach(() => {
    instancesStatus = 401;
    fetchSpy = globalThis.fetch = vi.fn((url, options) => {
      if (url.endsWith('/api/auth/exchange')) {
        let body = {};
        try {
          body = JSON.parse(options.body);
        } catch (e) {
          // ignore
        }
        const status = body.token === 'acid-zoom-crane-jolt' ? 200 : body.token === 'rate-limited-token-here' ? 429 : 401;
        return Promise.resolve(new Response('{}', { status }));
      }
      if (url.endsWith('/api/shutdown')) {
        return Promise.resolve(new Response(JSON.stringify({ status: 'shutting down' }), { status: 200 }));
      }
      if (url.endsWith('/api/instances')) {
        return Promise.resolve(new Response(JSON.stringify([]), { status: instancesStatus }));
      }
      if (url.endsWith('/api/system/info')) {
        return Promise.resolve(new Response(JSON.stringify({
          cliVersion: '3.1.2',
          cpuCores: 8,
          os: 'linux',
          arch: 'amd64',
          dockerVersion: '20.10.12',
          disk: { total: '100.0 GiB', free: '50.0 GiB' },
          memory: { total: '16.0 GiB', free: '8.0 GiB' }
        }), { status: 200 }));
      }
      if (url.endsWith('/api/workspace/files')) {
        return Promise.resolve(new Response(JSON.stringify([]), { status: 200 }));
      }
      return Promise.resolve(new Response('{}', { status: 200 }));
    });
  });

  it('shows the login gate (not the generic offline overlay) on a 401 from the backend', async () => {
    render(App);

    await waitFor(() => {
      expect(screen.getByRole('heading', { name: 'Log In' })).toBeInTheDocument();
    });
    expect(screen.queryByText('Connection Failed')).not.toBeInTheDocument();
  });

  it('stops after the first 401 instead of sending the rest of the start-up requests', async () => {
    render(App);
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Log In' })).toBeInTheDocument());
    await new Promise((r) => setTimeout(r, 50));
    const apiCalls = fetchSpy.mock.calls.filter(([u]) => String(u).includes('/api/'));
    expect(apiCalls.map(([u]) => String(u))).toEqual(['/api/instances']);
  });

  it('stops the start-up reads and says so when the server limits the requests', async () => {
    instancesStatus = 429;
    render(App);
    await waitFor(() => expect(screen.getByText(/limiting the requests from this address/)).toBeInTheDocument());
    await flushPromises();
    const apiCalls = fetchSpy.mock.calls.filter(([u]) => String(u).includes('/api/'));
    expect(apiCalls.map(([u]) => String(u))).toEqual(['/api/instances']);
  });

  it('says so when the server answers 429 to the token', async () => {
    render(App);
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Log In' })).toBeInTheDocument());
    await fireEvent.input(screen.getByPlaceholderText('word-word-word-word'), { target: { value: 'rate-limited-token-here' } });
    await fireEvent.click(screen.getByRole('button', { name: 'Log In' }));
    await waitFor(() => expect(screen.getByText(/Too many failed attempts/)).toBeInTheDocument());
    expect(screen.queryByText('Invalid or expired token.')).not.toBeInTheDocument();
  });

  it('never shows an "API Connected"/"Offline" indicator anywhere', async () => {
    render(App);
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Log In' })).toBeInTheDocument());
    expect(screen.queryByText('API Connected')).not.toBeInTheDocument();
    expect(screen.queryByText('Offline')).not.toBeInTheDocument();
  });

  it('converts spaces to hyphens as the token is typed', async () => {
    render(App);
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Log In' })).toBeInTheDocument());

    const input = screen.getByPlaceholderText('word-word-word-word');
    await fireEvent.input(input, { target: { value: 'acid zoom crane jolt' } });
    expect(input.value).toBe('acid-zoom-crane-jolt');
  });

  it('logs in with a valid token and dismisses the gate', async () => {
    render(App);
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Log In' })).toBeInTheDocument());

    instancesStatus = 200; // the backend is "sane" again once authenticated
    const input = screen.getByPlaceholderText('word-word-word-word');
    await fireEvent.input(input, { target: { value: 'acid-zoom-crane-jolt' } });
    await fireEvent.click(screen.getByRole('button', { name: 'Log In' }));

    await waitFor(() => {
      expect(screen.queryByRole('heading', { name: 'Log In' })).not.toBeInTheDocument();
    });
  });

  // the start of the page asks what runs only when it is logged in already
  it('shows the running operation of another session after a login too', async () => {
    const base = fetchSpy.getMockImplementation();
    fetchSpy.mockImplementation((url, options) => {
      if (url.endsWith('/api/operations/current')) return Promise.resolve(new Response('{"active":true,"operation":"upgrade"}', { status: 200 }));
      return base(url, options);
    });
    render(App);
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Log In' })).toBeInTheDocument());
    instancesStatus = 200;
    await fireEvent.input(screen.getByPlaceholderText('word-word-word-word'), { target: { value: 'acid-zoom-crane-jolt' } });
    await fireEvent.click(screen.getByRole('button', { name: 'Log In' }));
    expect(await screen.findByText(/Another session is running:/)).toBeInTheDocument();
  });

  it('shows an error and stays on the gate for an invalid token', async () => {
    render(App);
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Log In' })).toBeInTheDocument());

    const input = screen.getByPlaceholderText('word-word-word-word');
    await fireEvent.input(input, { target: { value: 'wrong-words-here-now' } });
    await fireEvent.click(screen.getByRole('button', { name: 'Log In' }));

    await waitFor(() => {
      expect(screen.getByText('Invalid or expired token.')).toBeInTheDocument();
    });
    expect(screen.getByRole('heading', { name: 'Log In' })).toBeInTheDocument();
  });

  it('logging out calls /api/shutdown and shows the login gate', async () => {
    instancesStatus = 200;
    render(App);

    let logoutBtn;
    await waitFor(() => {
      logoutBtn = screen.getByRole('button', { name: 'Log Out' });
      expect(logoutBtn).toBeInTheDocument();
    });

    await fireEvent.click(logoutBtn);

    await waitFor(() => {
      expect(fetchSpy).toHaveBeenCalledWith('/api/shutdown', expect.objectContaining({ method: 'POST' }));
      expect(screen.getByRole('heading', { name: 'Log In' })).toBeInTheDocument();
    });
  });

  it('a request the page aborted itself does not show the connection-failed overlay', async () => {
    instancesStatus = 200;
    render(App);
    await waitFor(() => expect(screen.getByRole('button', { name: 'Log Out' })).toBeInTheDocument());
    // the start-up reads are done: no later answer ends a "reconnecting" state
    await waitFor(() => expect(fetchSpy.mock.calls.some(([u]) => String(u).endsWith('/api/operations/current'))).toBe(true));
    await new Promise((r) => setTimeout(r, 50));
    const controller = new AbortController();
    const original = fetchSpy.getMockImplementation();
    fetchSpy.mockImplementation((url, options) => {
      if (String(url).endsWith('/stream')) {
        return Promise.reject(Object.assign(new Error('aborted'), { name: 'AbortError' }));
      }
      return original(url, options);
    });
    controller.abort();
    await window.fetch('/api/stream', { signal: controller.signal }).catch(() => {});
    await new Promise((r) => setTimeout(r, 20));
    expect(screen.queryByText('Connection Failed')).not.toBeInTheDocument();
  });

  it('closes the dialogs of the session: the next login does not find one open', async () => {
    instancesStatus = 200;
    render(App);
    await waitFor(() => expect(screen.getByRole('button', { name: '+ New Instance' })).toBeInTheDocument());
    await fireEvent.click(screen.getByRole('button', { name: '+ New Instance' }));
    await waitFor(() => expect(screen.getByText('Configure New Instance')).toBeInTheDocument());
    await fireEvent.click(screen.getByRole('button', { name: 'Log Out' }));
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Log In' })).toBeInTheDocument());
    const input = screen.getByPlaceholderText('word-word-word-word');
    await fireEvent.input(input, { target: { value: 'acid-zoom-crane-jolt' } });
    await fireEvent.click(screen.getByRole('button', { name: 'Log In' }));
    await waitFor(() => expect(screen.queryByRole('heading', { name: 'Log In' })).not.toBeInTheDocument());
    await waitFor(() => expect(screen.getByRole('button', { name: 'Log Out' })).toBeInTheDocument());
    expect(screen.queryByText('Configure New Instance')).not.toBeInTheDocument();
  });

  it('hides the messages of the session and ignores Escape while logged out', async () => {
    instancesStatus = 200;
    render(App);
    await waitFor(() => expect(screen.getByRole('button', { name: 'Log Out' })).toBeInTheDocument());
    await fireEvent.click(screen.getByRole('button', { name: 'Log Out' }));
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Log In' })).toBeInTheDocument());
    expect(document.querySelector('.floating-toasts')).toBeNull();
    expect(document.querySelector('.offline-overlay')).toBeNull();
  });

  it('the theme toggle lives in the rail, not the topbar, alongside Log Out', async () => {
    instancesStatus = 200;
    render(App);

    await waitFor(() => expect(screen.getByRole('button', { name: 'Log Out' })).toBeInTheDocument());
    expect(screen.getByRole('button', { name: 'dark' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'light' })).toBeInTheDocument();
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
