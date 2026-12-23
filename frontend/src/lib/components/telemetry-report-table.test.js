import { render, screen, fireEvent, within } from '@testing-library/svelte';
import { describe, it, expect } from 'vitest';
import TelemetryReportTable from './TelemetryReportTable.svelte';

const body = JSON.stringify({
  install_id: 'abc',
  public_key: 'KEY',
  chemorc_version: '3.0.0',
  os: 'linux',
  arch: 'amd64',
  reported_at: '2026-12-01T10:00:00Z',
  nonce: 'n-1',
  instances: [{ eln_version: '4.0.2', active_users: 7, total_users: 30, address: 'https://eln.example.org' }, { eln_version: '4.0.1', active_users: null, total_users: null, address: '' }],
  test_install: true
});

describe('TelemetryReportTable', () => {
  it('explains every field of the report, instance fields included', () => {
    render(TelemetryReportTable, { body });
    const table = screen.getByTestId('telemetry-table');
    const row = (field) => within(table).getByText(field).closest('tr').textContent;
    expect(row('install_id')).toMatch(/identity/);
    expect(row('public_key')).toMatch(/checks each report's signature/);
    expect(row('nonce')).toMatch(/twice/);
    for (const f of ['chemorc_version', 'os', 'arch', 'reported_at', 'test_install']) expect(row(f).length).toBeGreaterThan(f.length + 10);
    expect(row('instances[0].eln_version')).toContain('4.0.2');
    expect(row('instances[0].active_users')).toContain('7');
    expect(row('instances[0].total_users')).toContain('30');
    expect(row('instances[0].total_users')).toMatch(/people and admins/);
    expect(row('instances[0].address')).toContain('https://eln.example.org');
    expect(row('instances[1].active_users')).toMatch(/–/);
  });

  it('keeps the exact JSON behind a toggle', async () => {
    render(TelemetryReportTable, { body });
    expect(screen.queryByTestId('telemetry-preview')).toBeNull();
    await fireEvent.click(screen.getByRole('button', { name: 'Show the exact report' }));
    expect(screen.getByTestId('telemetry-preview').textContent).toBe(body);
  });

  it('shows a body that is not JSON as it is', () => {
    render(TelemetryReportTable, { body: 'not json' });
    expect(screen.queryByTestId('telemetry-table')).toBeNull();
    expect(screen.getByTestId('telemetry-preview').textContent).toBe('not json');
  });
});
