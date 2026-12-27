import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';
import { describe, it, expect, beforeEach, vi } from 'vitest';
import App from '../../App.svelte';
import { mockServer } from '../../../test/app.js';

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

// The Consoles page in the whole dashboard.
describe('App Dashboard', () => {
  beforeEach(() => {
    mockServer();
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
});
