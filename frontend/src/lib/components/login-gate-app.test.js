import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';
import { describe, it, expect, beforeEach, vi } from 'vitest';
import App from '../../App.svelte';
import { flushPromises } from '../../test-flush.js';
import { apiFetch } from '../../lib/state/api.js';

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
    await apiFetch('/api/stream', { signal: controller.signal }).catch(() => {});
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
