import { render, screen, fireEvent, waitFor, within } from '@testing-library/svelte';
import { describe, it, expect, beforeEach } from 'vitest';
import App from '../../../App.svelte';
import { mockServer, server } from '../../../../test/app.js';

// The upgrade dialog in the whole dashboard.
describe('App Dashboard', () => {
  let fetchSpy;

  beforeEach(() => {
    fetchSpy = mockServer();
  });

  it('offers the compose sources of /api/system/compose-sources in the upgrade modal', async () => {
    render(App);

    await screen.findByRole('group', { name: 'testinst' });

    await fireEvent.click(await screen.findByRole('button', { name: 'Upgrade' }));
    const select = await screen.findByLabelText('Compose file');
    await waitFor(() => expect(server.lastComposeSourcesURL).toContain('for=upgrade'));
    expect(server.lastComposeSourcesURL).toContain('instance=testinst');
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
    server.composeSources = { ...server.composeSources, sources: server.composeSources.sources.filter((s) => s.kind !== 'newer') };
    render(App);
    await screen.findByRole('group', { name: 'testinst' });
    await fireEvent.click(await screen.findByRole('button', { name: 'Upgrade' }));
    await screen.findByRole('option', { name: /built into/ });
    expect(screen.queryByTestId('compose-source-newer')).toBeNull();
  });

  it('makes Upgrade grey and says so when this chemOrc ships no newer ELN', async () => {
    server.composeSources = {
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
    server.composeSourcesFails = true;
    render(App);
    const entry = (await screen.findByRole('button', { name: 'Upgrade' })).closest('[data-testid="op-entry"]');
    await waitFor(() => expect(server.lastComposeSourcesURL).toContain('for=upgrade'));
    expect(within(entry).getByRole('button', { name: 'Upgrade' })).toHaveClass('btn-start');
    expect(entry).not.toHaveTextContent('Up to date');
  });

  // The upgrade endpoint returns the API-client warning when the
  // upgrade crosses into ELN 4; the GUI shows it with the result.
  it('shows the API-client warning the upgrade endpoint returns', async () => {
    server.upgradeWarning = 'ELN 4.0.2 changes the REST API. See https://github.com/Chemotion/ChemotionApi';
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
});
