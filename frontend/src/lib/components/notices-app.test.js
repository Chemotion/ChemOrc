import { render, screen, fireEvent, waitFor, within } from '@testing-library/svelte';
import { describe, it, expect, beforeEach } from 'vitest';
import App from '../../App.svelte';
import { mockServer, server } from '../../../test/app.js';

// The notices above the page in the whole dashboard.
describe('App Dashboard', () => {
  beforeEach(() => {
    mockServer();
  });

  it('shows the red line of a critical feed patch until dismissed', async () => {
    server.criticalPatches = [{ instance: 'testinst', id: 'CP-2026-0001', subject: 'Escape the export name', message: 'CRITICAL patch …' }];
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

  it('shows the notice that GitHub has not been reached for a week', async () => {
    server.githubNotice = 'chemOrc has not reached GitHub since 2026-12-01, so it cannot see updates.';
    render(App);
    expect(await screen.findByText(/has not reached GitHub since 2026-12-01/)).toBeInTheDocument();
  });

  it('warns about proxy certificates near their end, and shows nothing when there are none', async () => {
    server.certificateWarnings = [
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
    server.certificateWarnings = [];
    render(App);
    await screen.findByRole('group', { name: 'testinst' });
    expect(screen.queryByText(/certificate/)).toBeNull();
  });
});
