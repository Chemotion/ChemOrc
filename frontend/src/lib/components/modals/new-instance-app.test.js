import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';
import { describe, it, expect, beforeEach } from 'vitest';
import App from '../../../App.svelte';
import { mockServer, server } from '../../../../test/app.js';

// The dialog for a new instance in the whole dashboard.
describe('App Dashboard', () => {
  beforeEach(() => {
    mockServer();
  });

  it('toggles new instance modal and displays correct compose source select fields', async () => {
    render(App);

    // the button beside the title opens the modal
    let newInstanceButton;
    await waitFor(() => {
      newInstanceButton = screen.getByRole('button', { name: 'New instance' });
      expect(newInstanceButton).toBeInTheDocument();
    });

    await fireEvent.click(newInstanceButton);

    await waitFor(() => {
      expect(screen.getByText('Configure New Instance')).toBeInTheDocument();
      expect(screen.getByLabelText('Compose file')).toBeInTheDocument();
    });

    // the built-in file is the default; the list is the one for a new instance
    const select = screen.getByLabelText('Compose file');
    await waitFor(() => expect(server.lastComposeSourcesURL).toContain('for=new'));
    await waitFor(() => expect(select.value).toBe('embedded'));
    expect(screen.getByTestId('compose-source-newer')).toBeInTheDocument();

    // the own-file field shows only for the own file
    expect(screen.queryByLabelText('Path or URL of your compose file')).not.toBeInTheDocument();
    await fireEvent.change(select, { target: { value: 'own' } });
    await waitFor(() => {
      expect(screen.getByLabelText('Path or URL of your compose file')).toBeInTheDocument();
    });
  });
});
