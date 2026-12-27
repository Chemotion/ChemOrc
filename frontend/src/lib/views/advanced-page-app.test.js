import { render, screen, fireEvent, waitFor, within } from '@testing-library/svelte';
import { describe, it, expect, beforeEach } from 'vitest';
import App from '../../App.svelte';
import { mockServer } from '../../../test/app.js';

// The Advanced page in the whole dashboard.
describe('App Dashboard', () => {
  let fetchSpy;

  beforeEach(() => {
    fetchSpy = mockServer();
  });

  it('lists the retired instances in the Advanced cleanup', async () => {
    render(App);
    await screen.findByRole('group', { name: 'testinst' });
    await fireEvent.click(screen.getByRole('button', { name: 'Advanced' }));
    await fireEvent.click(await screen.findByRole('button', { name: 'Scan Retired' }));
    expect(await screen.findByText('retired-old-2026-12-01')).toBeInTheDocument();
    expect(screen.getByText(/frees 1.0 MiB/)).toBeInTheDocument();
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
});
