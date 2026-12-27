import { render, screen, fireEvent, waitFor, within } from '@testing-library/svelte';
import { describe, it, expect, beforeEach } from 'vitest';
import App from '../../../App.svelte';
import { mockServer } from '../../../../test/app.js';

// The command log over the whole dashboard.
describe('App Dashboard', () => {
  let fetchSpy;

  beforeEach(() => {
    fetchSpy = mockServer();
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
});
