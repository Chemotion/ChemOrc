import { render, screen } from '@testing-library/svelte';
import { describe, it, expect } from 'vitest';
import Lede from './Lede.svelte';
import TelemetryPanel from './TelemetryPanel.svelte';

describe('Lede', () => {
  it('shows one short sentence and keeps the full text in the (i) tooltip', () => {
    render(Lede, { short: 'Short.', full: 'The whole explanation, in full.', label: 'Thing' });
    expect(screen.getByText('Short.')).toBeInTheDocument();
    const info = screen.getByRole('button', { name: 'About Thing' });
    expect(document.getElementById(info.getAttribute('aria-describedby'))).toHaveTextContent('The whole explanation, in full.');
  });

  it('has no (i) without a full text', () => {
    render(Lede, { short: 'Only this.', label: 'Thing' });
    expect(screen.queryByRole('button', { name: 'About Thing' })).toBeNull();
  });

  it('is how the telemetry card explains what is reported: the sentence short, the whole list in the tooltip', () => {
    render(TelemetryPanel, { settings: { ready: false, telemetry: null, telemetryPreview: null, telemetryLoaded: true, registerAvailable: false, telemetryPrivacyUrl: '' } });
    const info = screen.getByRole('button', { name: 'About What is reported' });
    expect(document.getElementById(info.getAttribute('aria-describedby')).textContent).toMatch(/how many were active in the last six months/);
  });
});
