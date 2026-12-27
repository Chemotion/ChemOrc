import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';
import { describe, it, expect, beforeEach } from 'vitest';
import App from '../../App.svelte';
import { mockServer } from '../../../test/app.js';

// The files of the work folder in the whole dashboard.
describe('App Dashboard', () => {
  let fetchSpy;

  beforeEach(() => {
    fetchSpy = mockServer();
  });

  it('renders workspace file explorer and handles viewing and saving a file', async () => {
    render(App);
    await fireEvent.click(screen.getByRole('button', { name: 'Workspace File Explorer' }));

    // Explorer header and chem_orc.log should load
    await waitFor(() => {
      expect(screen.getByRole('heading', { name: 'Workspace File Explorer', level: 2 })).toBeInTheDocument();
      expect(screen.getByText('chem_orc.log')).toBeInTheDocument();
      expect(screen.getByText('instances')).toBeInTheDocument();
    });

    // compose.yml should NOT be visible initially since instances is collapsed
    expect(screen.queryByText('compose.yml')).not.toBeInTheDocument();

    // Click on folder 'instances' to expand it
    const instancesFolderBtn = screen.getByRole('button', { name: /\binstances\b/ });
    await fireEvent.click(instancesFolderBtn);

    // instances/two-0f6e68e1 should now be visible
    await waitFor(() => {
      expect(screen.getByText('two-0f6e68e1')).toBeInTheDocument();
    });

    // Click on folder 'two-0f6e68e1' to expand it
    const subFolderBtn = screen.getByRole('button', { name: /two-0f6e68e1/i });
    await fireEvent.click(subFolderBtn);

    // compose.yml should now be visible
    await waitFor(() => {
      expect(screen.getByText('compose.yml')).toBeInTheDocument();
    });

    // Click on file 'compose.yml' to view it in modal
    const composeFileBtn = screen.getByRole('button', { name: /compose\.yml/i });
    await fireEvent.click(composeFileBtn);

    // Modal should appear
    await waitFor(() => {
      expect(screen.getByRole('heading', { name: 'View (and Edit) Workspace File: instances/two-0f6e68e1/compose.yml', level: 2 })).toBeInTheDocument();
    });

    // Verify textarea is read-only initially
    const textarea = screen.getByPlaceholderText('File content...');
    expect(textarea).toHaveAttribute('readonly');

    // Click edit button
    const editBtn = document.getElementById('btn-edit-workspace-file');
    await fireEvent.click(editBtn);

    // Verify textarea is editable
    await waitFor(() => {
      expect(textarea).not.toHaveAttribute('readonly');
    });

    // Save changes
    const saveChangesBtn = screen.getByRole('button', { name: 'Save Changes' });
    await fireEvent.click(saveChangesBtn);

    // Modal should close
    await waitFor(() => {
      expect(screen.queryByRole('heading', { name: 'View (and Edit) Workspace File: instances/two-0f6e68e1/compose.yml', level: 2 })).not.toBeInTheDocument();
    });
  });

  it('discards unsaved edits to a workspace file without saving', async () => {
    render(App);
    await fireEvent.click(screen.getByRole('button', { name: 'Workspace File Explorer' }));

    await waitFor(() => expect(screen.getByText('chem_orc.log')).toBeInTheDocument());

    await fireEvent.click(screen.getByRole('button', { name: /\binstances\b/ }));
    await waitFor(() => expect(screen.getByText('two-0f6e68e1')).toBeInTheDocument());
    await fireEvent.click(screen.getByRole('button', { name: /two-0f6e68e1/i }));
    await waitFor(() => expect(screen.getByText('compose.yml')).toBeInTheDocument());
    await fireEvent.click(screen.getByRole('button', { name: /compose\.yml/i }));

    await waitFor(() => {
      expect(screen.getByRole('heading', { name: /View \(and Edit\) Workspace File/, level: 2 })).toBeInTheDocument();
    });

    await fireEvent.click(document.getElementById('btn-edit-workspace-file'));

    const textarea = screen.getByPlaceholderText('File content...');
    await waitFor(() => expect(textarea).not.toHaveAttribute('readonly'));
    await fireEvent.input(textarea, { target: { value: 'edited content' } });

    await fireEvent.click(screen.getByRole('button', { name: 'Discard Changes' }));

    // Discarding reverts content and returns to read-only view mode, but the
    // modal itself stays open (unlike Save, which closes it).
    await waitFor(() => {
      expect(textarea).toHaveAttribute('readonly');
      expect(textarea.value).toBe('version: "3.9"\nservices:\n  eln:\n    image: eln\n');
    });
    expect(screen.getByRole('heading', { name: /View \(and Edit\) Workspace File/, level: 2 })).toBeInTheDocument();

    // Fetch/save endpoints must not have been hit by a discard.
    expect(fetchSpy).not.toHaveBeenCalledWith(
      expect.stringContaining('/api/workspace/file?path='),
      expect.objectContaining({ method: 'POST' })
    );
  });
});
