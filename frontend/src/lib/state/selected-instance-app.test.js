import { render, screen, fireEvent, waitFor, within } from '@testing-library/svelte';
import { describe, it, expect, beforeEach } from 'vitest';
import App from '../../App.svelte';
import { mockServer, switchTo } from '../../../test/app.js';
import { flushPromises } from '../../test-flush.js';

// Switching the instance in the whole dashboard.
describe('App Dashboard', () => {
  let fetchSpy;

  beforeEach(() => {
    fetchSpy = mockServer();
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
});
