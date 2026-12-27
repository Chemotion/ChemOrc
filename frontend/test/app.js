import { screen, fireEvent, within } from '@testing-library/svelte';
import { vi } from 'vitest';

// What the tests of the whole dashboard (App.svelte) share: a server that
// answers its requests, and the way to its pages.

// What the server answers and what it was last sent. mockServer sets the
// fields; a test changes one before it renders the dashboard.
export const server = {};

// mockServer puts every field back and answers the dashboard's requests from
// now on; it returns the spy that sees them.
export function mockServer() {
  server.composeSources = {
    default: 'embedded',
    sources: [
      { kind: 'built-in', value: 'embedded', version: '4.0.2', label: 'ELN 4.0.2 — built into this chemOrc (no download)', selectable: true },
      { kind: 'pinned', value: 'https://compose.test/4.0.3.yml', version: '4.0.3', label: 'ELN 4.0.3 — supported by this chemOrc (downloads its compose file)', selectable: true },
      { kind: 'newer', version: '4.9.0', label: 'ELN 4.9.0 is available — update chemOrc first (`chemOrc system maintain update`)', selectable: false },
      { kind: 'own', label: 'A compose file of your own (path or URL)', selectable: true }
    ]
  };
  server.composeSourcesFails = false; // the compose sources request fails
  server.privileges = { level: 'standard', services: [], adminKeys: [], warnings: [] }; // GET .../privileges
  server.privilegesRestartNeeded = false; // the POST's restartNeeded
  server.lastPrivilegesBody = null;
  server.networks = { mode: 'shared' }; // GET .../networks
  server.networksRestartNeeded = false; // the POST's restartNeeded
  server.lastNetworksBody = null;
  server.proxyStatus = 'Stopped';
  server.proxied = []; // the configure endpoint's proxiedInstances
  server.restart = []; // its restartInstances
  server.airgapped = false; // the proxy status's airgapped
  server.githubNotice = ''; // the system info's githubNotice
  server.certificateWarnings = []; // the system info's certificateWarnings
  server.dozzleStatus = 'Stopped';
  server.proxyConfigured = undefined; // the proxy status's configured (what it is set to)
  server.goAccess = { status: 'Not Configured', port: 0, anonymize: true }; // the Network Dashboard's status, port and anonymize
  server.dozzlePort = 24367; // the Dozzle status's port
  server.traefikPath = ''; // the proxy status's dashboardPath (Traefik only)
  window.sessionStorage.clear();
  window.history.replaceState({}, '', '/');
  server.upgradeRequired = ''; // the instance status's upgradeRequired
  server.retired = null; // the instance status's retired mark
  server.criticalPatches = []; // the system info's criticalPatches
  server.lastAllRunBody = null;
  server.lastRestoreInstanceBody = null;
  server.lastRollbackBody = null;
  // the place of the snapshots GET .../backups/location?kind=snapshot answers
  server.snapshotPlace = { kind: 'snapshot', location: '', local: true, set: [], backends: [] };
  // Backs the structured config endpoints (GET/POST/DELETE
  // /api/instances/testinst/config/spectra) — a plain object, not the raw
  // "configs/file" YAML text used by config/converter.yml below.
  server.spectraConfig = { host: 'spectra', port: 5000 };
  // Controls the `wasRunning` field the structured-config POST/DELETE mock
  // responses report, so tests can exercise the restart-offer decision
  // (instance-areas.svelte.js only offers a restart when changed && wasRunning are both
  // true) independent of the unrelated selectedInstanceStatus store.
  server.configWasRunning = false;
  server.upgradeWarning = ""; // the upgrade endpoint's "warning" field
  server.lastComposeSourcesURL = "";
  // the API client calls globalThis.fetch for every request, so this sees them all
  globalThis.fetch = vi.fn((url, options) => {
    let data = {};
    if (url.endsWith('/api/instances/testinst/backups/location?kind=snapshot')) {
      data = server.snapshotPlace;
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
        data = { status: 'Up', upgradeRequired: server.upgradeRequired, retired: server.retired };
      }
    } else if (url.endsWith('/api/instances/testinst/users')) {
      data = ['user1@example.com', 'user2@example.com'];
    } else if (url.endsWith('/api/system/chemorc-update')) {
      data = { current: '3.1.2', latest: '3.1.2', available: false, airgapped: false, checkFailed: false };
    } else if (url.includes('/api/system/compose-sources')) {
      server.lastComposeSourcesURL = url;
      if (server.composeSourcesFails) return Promise.resolve(new Response('{"error":"gone"}', { status: 500 }));
      data = server.composeSources;
    } else if (url.endsWith('/api/system/info')) {
      data = {
        cliVersion: '3.1.2',
        cpuCores: 8,
        os: 'linux',
        arch: 'amd64',
        dockerVersion: '20.10.12', // core strips the redundant "Docker version " phrase
        disk: { total: '100.0 GiB', free: '50.0 GiB' },
        memory: { total: '16.0 GiB', free: '8.0 GiB' },
        githubNotice: server.githubNotice,
        certificateWarnings: server.certificateWarnings,
        criticalPatches: server.criticalPatches
      };
    } else if (url.endsWith('/api/instances/from-backup')) {
      // Restore-into-new-instance (getRestoreInstanceForm's endpoint) -
      // record the request body so tests can assert its shape (e.g. that
      // it sends folderFile, not a dead "image" field).
      server.lastRestoreInstanceBody = options && options.body ? JSON.parse(options.body) : null;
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
    } else if (url.endsWith('/api/instances/testinst/services/sources')) {
      data = { services: { ketchersvc: { source: 'here' } } };
    } else if (url.endsWith('/api/instances/testinst/networks')) {
      if (options && options.method === 'POST') {
        server.lastNetworksBody = JSON.parse(options.body);
        server.networks = { mode: server.lastNetworksBody.mode };
        data = { ...server.networks, changed: true, restartNeeded: server.networksRestartNeeded, message: 'Networks set to ' + server.lastNetworksBody.mode + '.' };
      } else {
        data = server.networks;
      }
    } else if (url.endsWith('/api/instances/testinst/health')) {
      data = { up: true, running: 9, services: 9, jobs: { waiting: 0, running: 0, failingCount: 0 }, problems: [] };
    } else if (url.endsWith('/api/instances/testinst/privileges')) {
      if (options && options.method === 'POST') {
        server.lastPrivilegesBody = JSON.parse(options.body);
        server.privileges = { ...server.privileges, level: server.lastPrivilegesBody.level };
        data = { ...server.privileges, changed: true, restartNeeded: server.privilegesRestartNeeded, message: 'Privileges set to ' + server.lastPrivilegesBody.level + '.' };
      } else {
        data = server.privileges;
      }
    } else if (url.endsWith('/api/instances/testinst/backups?type=restorable')) {
      // the complete snapshots, newest first (backup.RestorableSnapshots)
      data = [
        { timestampStr: '20260606-180000', time: '2026-06-06T18:00:00Z', dbFile: 'a.sql.gz', dataFile: 'a.data.tar.gz', elnVersion: '4.0.2' },
        { timestampStr: '20260520-120000', time: '2026-05-20T12:00:00Z', dbFile: 'b.sql.gz', dataFile: 'b.data.tar.gz', externalFile: 'b.external.tar.gz', elnVersion: '4.0.1' }
      ];
    } else if (url.endsWith('/api/instances/testinst/replace')) {
      server.lastRollbackBody = JSON.parse(options.body);
      data = {
        status: 'success',
        message: `Restored testinst from snapshot ${server.lastRollbackBody.stamp}.`,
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
      // server.spectraConfig instead of raw YAML text.
      if (options && options.method === 'POST') {
        const body = JSON.parse(options.body);
        server.spectraConfig = { ...server.spectraConfig, [body.key]: body.value };
        data = { changed: true, wasRunning: server.configWasRunning };
      } else if (options && options.method === 'DELETE') {
        const key = new URL(url, 'http://localhost').searchParams.get('key');
        const rest = { ...server.spectraConfig };
        delete rest[key];
        server.spectraConfig = rest;
        data = { changed: true, wasRunning: server.configWasRunning };
      } else {
        data = server.spectraConfig;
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
      data = { status: server.proxyStatus, sslEmail: 'team@example.org', letsEncryptEmailHelp: 'Your own email address.', letsEncryptHostHelp: 'A public host name is the full name.', airgapped: server.airgapped, dashboardPath: server.traefikPath, configured: server.proxyConfigured };
    } else if (url.endsWith('/api/system/proxy/start')) {
      server.proxyStatus = 'Running';
      data = { message: 'started' };
    } else if (url.endsWith('/api/system/proxy/stop')) {
      server.proxyStatus = 'Stopped';
      data = { message: 'stopped' };
    } else if (url.endsWith('/api/system/proxy/configure')) {
      data = { status: 'success', proxiedInstances: server.proxied, restartInstances: server.restart };
    } else if (url.endsWith('/api/system/glances/status')) {
      data = { status: 'Running', defaultPort: 24369, port: 24369, path: '/glances/', limited: true };
    } else if (url.endsWith('/api/system/goaccess/status')) {
      data = { status: server.goAccess.status, defaultPort: 24368, port: server.goAccess.port, path: '/goaccess/', anonymize: server.goAccess.anonymize };
    } else if (url.endsWith('/api/system/goaccess/configure')) {
      const body = JSON.parse(options.body);
      server.goAccess = { status: 'Stopped', port: body.port, anonymize: body.anonymize };
      data = { status: 'success', restarted: false };
    } else if (url.endsWith('/api/system/goaccess/start')) {
      server.goAccess.status = 'Running';
      data = { status: 'success' };
    } else if (url.endsWith('/api/system/dozzle/status')) {
      data = { status: server.dozzleStatus, defaultPort: 24367, port: server.dozzlePort, path: '/dozzle/' };
    } else if (url.endsWith('/api/system/dozzle/start')) {
      server.dozzleStatus = 'Running';
      data = { message: 'started' };
    } else if (url.endsWith('/api/system/dozzle/stop')) {
      server.dozzleStatus = 'Stopped';
      data = { message: 'stopped' };
    } else if (url.endsWith('/api/system/dozzle/configure')) {
      data = { message: 'configured' };
    } else if (url.endsWith('/api/system/cleanup/retired')) {
      data = [{ givenName: 'retired-old-2026-12-01', internal: 'old-ab12', since: '2026-12-01', replacedBy: 'old', volumeBytes: 1048576, imageBytes: 0 }];
    } else if (url.endsWith('/api/system/backups/schedule')) {
      data = { supported: true, snapshotEnabled: false, archiveEnabled: false };
    } else if (url.endsWith('/api/system/backups/run')) {
      server.lastAllRunBody = JSON.parse(options.body);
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
      data = { status: 'success', message: 'Upgrade preparation completed (pull-only).', warning: server.upgradeWarning };
    }

    return Promise.resolve(new Response(JSON.stringify(data), {
      status: 200,
      headers: { 'Content-Type': 'application/json' }
    }));
  });
  return globalThis.fetch;
}

// switches to another instance with the button beside the side bar's title
export const switchTo = async (name) => {
  await fireEvent.click(await screen.findByRole('button', { name: 'Switch instance' }));
  await fireEvent.click(within(screen.getByRole('group', { name: 'Instances' })).getByRole('button', { name }));
};

// opens the Backups page, once the dashboard has its instance
export const openBackups = async () => {
  await screen.findByRole('group', { name: 'testinst' });
  await fireEvent.click(screen.getByRole('button', { name: 'Backups' }));
};

export const openServices = async () => fireEvent.click(await screen.findByRole('button', { name: 'Services' }));

export const serviceLine = (name) => screen.getByTestId(`service-${name}`);

// openLine opens a service on the Services page and waits for its files,
// which are read apart from the services; it returns the queries of its line.
export async function openLine(name) {
  await openServices();
  await fireEvent.click(await screen.findByRole('button', { name: `Details of ${name}` }));
  const line = within(serviceLine(name));
  await line.findByRole('button', { name: 'Edit Settings File' });
  return line;
}
