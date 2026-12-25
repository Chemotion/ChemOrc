import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';
import { describe, it, expect, beforeEach, vi } from 'vitest';
import PatchModal from './PatchModal.svelte';

describe('PatchModal', () => {
  let fetchSpy;
  let listAnswer;
  let feedAnswer;
  let feedReplies;

  const reply = (data, ok = true, status = 200) => Promise.resolve({ ok, status, json: () => Promise.resolve(data) });

  beforeEach(() => {
    listAnswer = {
      supported: true,
      release: 'v4.0.2',
      running: true,
      airgapped: false,
      patches: [
        { sha: '989d489', date: '2026-11-10', subject: 'Fix the README', source: '0001-Fix-the-README.patch', reverted: true, revertedBy: '1a2b3c4' },
        { sha: '5e6f7a8', date: '2026-11-11', subject: 'Speed up the search', source: '', reverted: false }
      ]
    };
    const entry = (id, severity, requires = []) => ({ id, version: 1, subject: `Fix ${id}`, severity, scope: 'global', requires });
    feedAnswer = {
      instance: 'testinst',
      eln: '4.0.2',
      generated: '2026-12-08T13:00:00Z',
      localPatches: [{ sha: '5e6f7a8', subject: 'Speed up the search', source: '0002-Speed-up-the-search.patch' }],
      lines: [
        { entry: entry('CP-2026-0001', 'bugfix'), depth: 0, applied: 0, offered: true, chainSeverity: 'critical', status: 'available', upgrade: false },
        { entry: entry('CP-2026-0002', 'critical', [{ id: 'CP-2026-0001', version: 1 }]), depth: 1, applied: 0, offered: true, chainSeverity: 'critical', status: 'available', upgrade: false }
      ]
    };
    // the answers to POST /patches/feed, in turn
    feedReplies = [];
    fetchSpy = globalThis.fetch = vi.fn((url, options) => {
      if (url.endsWith('/patches')) return reply(listAnswer);
      if (url.endsWith('/patches/available')) return reply(feedAnswer);
      if (url.endsWith('/patches/feed')) return feedReplies.shift();
      if (url.endsWith('/patches/revert')) return reply({ message: 'Patch reverted.', output: '[patch] reverted 5e6f7a8 as 9f9f9f9.', running: true });
      if (url.endsWith('/patches/restart')) return reply({ message: 'eln and worker restarted' });
      if (url.endsWith('/patches/add')) return reply({ message: 'Patches added.', output: '[patch] applied', running: false });
      return reply({ error: 'unexpected ' + url }, false, 500);
    });
  });

  it('lists a reverted patch as reverted and offers revert only for applied ones', async () => {
    render(PatchModal, { show: true, instanceName: 'testinst' });
    await waitFor(() => expect(screen.getByText('Fix the README')).toBeInTheDocument());
    expect(screen.getByText('reverted (1a2b3c4)')).toBeInTheDocument();
    expect(screen.getAllByRole('button', { name: 'Revert' })).toHaveLength(1);
  });

  it('reverts a patch and then offers the restart of eln and worker', async () => {
    const onchanged = vi.fn();
    render(PatchModal, { show: true, instanceName: 'testinst', onchanged });
    await fireEvent.click(await screen.findByRole('button', { name: 'Revert' }));
    await waitFor(() => expect(screen.getByText(/reverted 5e6f7a8 as 9f9f9f9/)).toBeInTheDocument());
    const revertCall = fetchSpy.mock.calls.find(([u]) => u.endsWith('/patches/revert'));
    expect(JSON.parse(revertCall[1].body)).toEqual({ sha: '5e6f7a8' });
    expect(onchanged).toHaveBeenCalled();

    await fireEvent.click(screen.getByRole('button', { name: 'Restart eln and worker now' }));
    await waitFor(() => expect(screen.getByText('eln and worker restarted')).toBeInTheDocument());
    expect(fetchSpy.mock.calls.some(([u, o]) => u.endsWith('/patches/restart') && o.method === 'POST')).toBe(true);
  });

  it('adds from a host path as JSON', async () => {
    render(PatchModal, { show: true, instanceName: 'testinst' });
    await fireEvent.click(await screen.findByLabelText(/File or folder on the host/));
    await fireEvent.input(screen.getByLabelText(/Path on the host/), { target: { value: '/srv/fixes' } });
    await fireEvent.click(screen.getByRole('button', { name: 'Add' }));
    await waitFor(() => expect(screen.getByText('[patch] applied')).toBeInTheDocument());
    const addCall = fetchSpy.mock.calls.find(([u]) => u.endsWith('/patches/add'));
    expect(JSON.parse(addCall[1].body)).toEqual({ path: '/srv/fixes' });
  });

  it('disables repository commits when air-gapped', async () => {
    listAnswer.airgapped = true;
    render(PatchModal, { show: true, instanceName: 'testinst' });
    expect(await screen.findByLabelText(/Commits of a repository/)).toBeDisabled();
  });

  it('says so on an image without chemotion patch', async () => {
    listAnswer = { supported: false, error: 'testinst: this image has no `chemotion patch`', patches: [] };
    render(PatchModal, { show: true, instanceName: 'testinst' });
    expect(await screen.findByText(/this image has no/)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Add' })).toBeNull();
  });

  it('marks feed patches and local ones in the list', async () => {
    listAnswer.feed = { '989d489': { id: 'CP-2026-0009', version: 2, severity: 'high' } };
    render(PatchModal, { show: true, instanceName: 'testinst' });
    expect(await screen.findByText('feed CP-2026-0009 v2, high')).toBeInTheDocument();
    expect(screen.getByText('local')).toBeInTheDocument();
  });

  it('shows the feed as a tree with the local-patch note', async () => {
    render(PatchModal, { show: true, instanceName: 'testinst' });
    const table = await screen.findByRole('table', { name: 'Patch feed' });
    const rows = table.querySelectorAll('tr');
    expect(rows).toHaveLength(2);
    expect(rows[1].querySelector('td').getAttribute('style')).toContain('24px');
    expect(screen.getByText(/via a patch that requires it/)).toBeInTheDocument();
    expect(screen.getByText(/1 local patch\(es\) — check compatibility yourself/)).toBeInTheDocument();
  });

  it('says that no patches are available when none are published', async () => {
    feedAnswer = { instance: 'testinst', eln: '4.0.2', source: '', generated: '0001-01-01T00:00:00Z', localPatches: [], lines: [], notPublished: true };
    render(PatchModal, { show: true, instanceName: 'testinst' });
    expect(await screen.findByText('No patches available for ELN 4.0.2.')).toBeInTheDocument();
    expect(screen.queryByText(/index of/)).not.toBeInTheDocument();
  });

  it('asks before applying the patches a feed patch requires, then sends again', async () => {
    feedReplies = [
      reply({ error: 'needs CP-2026-0001', confirm: [{ kind: 'requires', message: 'CP-2026-0002 requires patches testinst does not have yet', items: ['CP-2026-0001 v1'] }], plan: ['1. apply CP-2026-0001 v1 (required)'] }, false, 409),
      reply({ message: 'CP-2026-0002 applied.', output: '[patch] applied', running: false })
    ];
    render(PatchModal, { show: true, instanceName: 'testinst' });
    await fireEvent.click(await screen.findByRole('button', { name: 'Apply CP-2026-0002' }));
    expect(await screen.findByText(/requires patches testinst does not have yet/)).toBeInTheDocument();
    expect(screen.getByRole('alertdialog').textContent).toContain('CP-2026-0001 v1');
    await fireEvent.click(screen.getByRole('button', { name: 'Go on' }));
    await waitFor(() => expect(screen.getByText('[patch] applied')).toBeInTheDocument());
    const bodies = fetchSpy.mock.calls.filter(([u]) => u.endsWith('/patches/feed')).map(([, o]) => JSON.parse(o.body));
    expect(bodies).toEqual([
      { id: 'CP-2026-0002', withRequires: false, privateConfirmed: false, localPatchesChecked: false },
      { id: 'CP-2026-0002', withRequires: true, privateConfirmed: false, localPatchesChecked: false }
    ]);
  });

  it('adds a patch beside feed patches once the admin agrees', async () => {
    const listed = fetchSpy.getMockImplementation();
    const bodies = [];
    fetchSpy.mockImplementation((url, options) => {
      if (!url.endsWith('/patches/add')) return listed(url, options);
      bodies.push(JSON.parse(options.body));
      return bodies.length === 1
        ? reply({ error: 'needs an answer', confirm: [{ kind: 'feed-patches', message: 'This instance has feed patches.', items: ['CP-2026-0001 v1'] }] }, false, 409)
        : reply({ message: 'Patches added.', running: false });
    });
    render(PatchModal, { show: true, instanceName: 'testinst' });
    await fireEvent.click(await screen.findByLabelText(/File or folder on the host/));
    await fireEvent.input(screen.getByLabelText(/Path on the host/), { target: { value: '/srv/fix.patch' } });
    await fireEvent.click(screen.getByRole('button', { name: 'Add' }));
    await fireEvent.click(await screen.findByRole('button', { name: 'Go on' }));
    await waitFor(() => expect(bodies).toHaveLength(2));
    expect(bodies[1]).toEqual({ path: '/srv/fix.patch', localPatchesChecked: true });
    await waitFor(() => expect(screen.queryByRole('button', { name: 'Go on' })).toBeNull());
  });

  it('shows what a failed feed patch did, and offers the restart', async () => {
    render(PatchModal, { show: true, instanceName: 'testinst' });
    const apply = (await screen.findAllByRole('button', { name: /Apply/ }))[0];
    feedReplies = [reply({ error: 'step 2 failed' }, false, 500)];
    listAnswer = { ...listAnswer, patches: [...listAnswer.patches, { sha: 'abc1234', date: '2026-11-12', subject: 'Step one', source: '', reverted: false }] };
    await fireEvent.click(apply);
    expect(await screen.findByText('Step one')).toBeInTheDocument();
    expect(screen.getByText('step 2 failed')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Restart eln and worker now' })).toBeInTheDocument();
  });

  it('applies nothing when the admin cancels', async () => {
    feedReplies = [reply({ error: 'private', confirm: [{ kind: 'private', message: 'CP-2026-0002 is private', items: [] }], plan: [] }, false, 409)];
    render(PatchModal, { show: true, instanceName: 'testinst' });
    await fireEvent.click(await screen.findByRole('button', { name: 'Apply CP-2026-0002' }));
    await fireEvent.click(await screen.findByRole('button', { name: 'Cancel' }));
    expect(screen.queryByText('CP-2026-0002 is private')).toBeNull();
    expect(fetchSpy.mock.calls.filter(([u]) => u.endsWith('/patches/feed'))).toHaveLength(1);
  });

  it('adds commits of a repository: the URL and the SHAs go as JSON', async () => {
    render(PatchModal, { show: true, instanceName: 'testinst' });
    await fireEvent.click(await screen.findByLabelText(/Commits of a repository/));
    await fireEvent.input(screen.getByLabelText('Repository URL'), { target: { value: ' https://example.org/eln.git ' } });
    const sha = (c) => c.repeat(40);
    await fireEvent.input(screen.getByLabelText(/Full commit SHAs/), { target: { value: `${sha('a')}, ${sha('b')}` } });
    await fireEvent.click(screen.getByRole('button', { name: 'Add' }));
    await waitFor(() => expect(screen.getByText('[patch] applied')).toBeInTheDocument());
    const addCall = fetchSpy.mock.calls.find(([u]) => u.endsWith('/patches/add'));
    expect(JSON.parse(addCall[1].body)).toEqual({ repoUrl: 'https://example.org/eln.git', shas: [sha('a'), sha('b')] });
  });

  it('adds uploaded files as a form, and the radio switches back to them', async () => {
    const { container } = render(PatchModal, { show: true, instanceName: 'testinst' });
    await fireEvent.click(await screen.findByLabelText(/File or folder on the host/));
    expect(screen.getByLabelText(/Path on the host/)).toBeInTheDocument();
    await fireEvent.click(screen.getByLabelText('Upload files'));
    expect(screen.queryByLabelText(/Path on the host/)).toBeNull();
    const file = new File(['diff'], '0001-x.patch', { type: 'text/plain' });
    await fireEvent.change(container.querySelector('#patch-files'), { target: { files: [file] } });
    await fireEvent.click(screen.getByRole('button', { name: 'Add' }));
    await waitFor(() => expect(screen.getByText('[patch] applied')).toBeInTheDocument());
    const addCall = fetchSpy.mock.calls.find(([u]) => u.endsWith('/patches/add'));
    expect(addCall[1].body).toBeInstanceOf(FormData);
    expect(addCall[1].body.getAll('files').map((f) => f.name)).toEqual(['0001-x.patch']);
  });

  it('the close button of the card and the Close button both call onclose', async () => {
    const onclose = vi.fn();
    render(PatchModal, { show: true, instanceName: 'testinst', onclose });
    await fireEvent.click(await screen.findByRole('button', { name: 'Close dialog' }));
    expect(onclose).toHaveBeenCalledTimes(1);
    await fireEvent.click(screen.getByRole('button', { name: 'Close' }));
    expect(onclose).toHaveBeenCalledTimes(2);
  });
});
