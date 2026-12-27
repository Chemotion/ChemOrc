import { render, screen, fireEvent, within } from '@testing-library/svelte';
import { describe, it, expect, beforeEach } from 'vitest';
import App from '../../App.svelte';
import { mockServer, server } from '../../../test/app.js';

// The Isolated Installations page in the whole dashboard.
describe('App Dashboard', () => {
  beforeEach(() => {
    mockServer();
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
    server.airgapped = true;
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
});
