import "@testing-library/jest-dom";
import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';
import { describe, it, expect, beforeEach, vi } from 'vitest';
import ServicesPanel from './ServicesPanel.svelte';
import AskDialog from './AskDialog.svelte';
import { createServiceSwitches } from '../state/service-switches.svelte.js';
import {
  stateText,
  stateClass,
  pinText,
  optionLabel,
  changeOutcome,
  parcelRequestUrl,
  parcelTargetLabel
} from '../util/service-versions.js';

const spectra = {
  name: 'spectra',
  enabled: true,
  source: 'here',
  optional: true,
  image: 'c:spectra-4.0.1',
  default_image: 'c:spectra-4.0.1',
  image_why: 'default',
  product: 'chem-spectra-app 1.6.0',
  stops: 'spectra viewing stops working',
  movable: true,
  options: [
    { image: 'c:spectra-4.0.1', kind: 'default', relation: 'current' },
    { image: 'c:spectra-4.1.0', product: 'chem-spectra-app 1.7.0', kind: 'alternative', relation: 'newer' }
  ],
  runtime: { state: 'running', health: 'healthy' }
};
const db = { name: 'db', enabled: true, source: 'here', image: 'pg', default_image: 'pg', movable: false, options: [], runtime: { state: 'running' } };
const eln = { ...spectra, name: 'eln', image: 'c:eln', default_image: 'c:eln', product: '', moves_with: ['eln', 'worker'], options: [], runtime: {} };
// the details of a service, where its version is
const details = async (...names) => {
  for (const name of names) await fireEvent.click(await screen.findByRole('button', { name: `Details of ${name}` }));
};
const noSwitches = () => createServiceSwitches({ notify: {}, getInstance: () => '', restart: () => true });

describe('ServicesPanel', () => {
  let fetchSpy;
  let list;
  const reply = (data, ok = true, status = 200) => Promise.resolve({ ok, status, json: () => Promise.resolve(data) });

  beforeEach(() => {
    list = [eln, db, spectra];
    fetchSpy = globalThis.fetch = vi.fn((url) => {
      if (url.endsWith('/services')) return reply(list);
      if (url.endsWith('/spectra/version'))
        return reply({ message: 'spectra of testinst now runs c:spectra-4.1.0 and is healthy.', warnings: [] });
      if (url.endsWith('/spectra/rollback'))
        return reply({ error: 'spectra did not get healthy; rolled back to c:spectra-4.0.1', result: { rolledBack: true } }, false, 500);
      return reply({ error: 'unexpected ' + url }, false, 500);
    });
  });

  it('shows image, product, state, the allowed images and what can not move', async () => {
    render(ServicesPanel, { switches: noSwitches(), instanceName: 'testinst' });
    await screen.findByText('running, healthy');
    expect(screen.queryByText('chem-spectra-app 1.6.0')).toBeNull();
    await details('eln', 'db', 'spectra');
    expect(screen.getByRole('option', { name: 'c:spectra-4.0.1 (runs now)' })).toBeInTheDocument();
    expect(screen.getByText('chem-spectra-app 1.6.0')).toBeInTheDocument();
    expect(screen.getAllByText('without it: spectra viewing stops working').length).toBeGreaterThan(0);
    expect(screen.getByText('running, healthy')).toBeInTheDocument();
    // the switch stands with the state it changes
    expect(screen.getByRole('checkbox', { name: 'Service spectra on' }).closest('.svc-head')).toHaveTextContent('running, healthy');
    expect(screen.getByRole('option', { name: 'c:spectra-4.1.0 (chem-spectra-app 1.7.0, newer)' })).toBeInTheDocument();
    expect(screen.getByText('changes only with a full ELN upgrade')).toBeInTheDocument();
    // without another image the running one is plain text, and nothing offers a change yet
    expect(screen.getAllByRole('combobox')).toHaveLength(1);
    expect(screen.getByText('c:eln').tagName).toBe('CODE');
    expect(screen.queryByRole('button', { name: /^Change/ })).toBeNull();
  });

  it('does not carry a picked image over to another instance', async () => {
    const { rerender } = render(ServicesPanel, { switches: noSwitches(), instanceName: 'testinst' });
    await details('spectra');
    const select = screen.getByRole('combobox', { name: 'Image of spectra' });
    await fireEvent.change(select, { target: { value: 'c:spectra-4.1.0' } });
    await rerender({ instanceName: 'other' });
    await waitFor(() => expect(select).not.toBeInTheDocument());
    await details('spectra');
    const again = await screen.findByRole('combobox', { name: 'Image of spectra' });
    await waitFor(() => expect(again.value).not.toBe('c:spectra-4.1.0'));
    expect(screen.queryByRole('button', { name: /^Change/ })).toBeNull();
    expect(fetchSpy.mock.calls.some(([u]) => u.endsWith('/spectra/version'))).toBe(false);
  });

  it('changes the version of one service and reports the result', async () => {
    const onchanged = vi.fn();
    render(ServicesPanel, { switches: noSwitches(), instanceName: 'testinst', onchanged });
    await details('spectra');
    const select = screen.getByRole('combobox', { name: 'Image of spectra' });
    await fireEvent.change(select, { target: { value: 'c:spectra-4.1.0' } });
    await fireEvent.click(screen.getByRole('button', { name: 'Change spectra' }));
    await waitFor(() => expect(screen.getByText(/now runs c:spectra-4.1.0 and is healthy/)).toBeInTheDocument());
    const call = fetchSpy.mock.calls.find(([u]) => u.endsWith('/spectra/version'));
    expect(JSON.parse(call[1].body)).toEqual({ target: 'c:spectra-4.1.0', unsupported: false });
    expect(onchanged).toHaveBeenCalled();
  });

  it('offers rollback only with a previous image and shows an automatic rollback', async () => {
    list = [{ ...spectra, previous_image: 'c:spectra-4.0.0' }];
    render(ServicesPanel, { switches: noSwitches(), instanceName: 'testinst' });
    await details('spectra');
    await fireEvent.click(screen.getByRole('button', { name: 'Roll back spectra' }));
    await waitFor(() => expect(screen.getByText(/rolled back to c:spectra-4.0.1/)).toBeInTheDocument());
  });
});

describe('the choice of a service image', () => {
  const alt = { image: 'c:eln-new', kind: 'alternative', relation: 'newer' };
  const pair = ['eln', 'worker'].map((name) => ({ ...eln, name, options: [{ image: 'c:eln', relation: 'current' }, alt] }));
  let fetchSpy;
  const reply = (data) => Promise.resolve({ ok: true, status: 200, json: () => Promise.resolve(data) });
  const sent = () => fetchSpy.mock.calls.filter(([, o]) => o?.method === 'POST').map(([u, o]) => [u, JSON.parse(o.body)]);
  beforeEach(() => {
    fetchSpy = globalThis.fetch = vi.fn((url) => (url.endsWith('/services') ? reply([...pair, db, spectra]) : reply({ message: 'done', warnings: [] })));
  });

  it('is one for eln and worker, with one button; what runs now takes it back', async () => {
    render(ServicesPanel, { switches: noSwitches(), instanceName: 'testinst' });
    await details('eln', 'worker');
    const worker = screen.getByRole('combobox', { name: 'Image of worker' });
    await fireEvent.change(worker, { target: { value: 'c:eln-new' } });
    expect(screen.getByRole('combobox', { name: 'Image of eln' })).toHaveValue('c:eln-new');
    expect(screen.getAllByRole('button', { name: 'Change eln + worker' })).toHaveLength(1);
    expect(screen.getByText('changes together with worker')).toBeInTheDocument();
    await fireEvent.change(worker, { target: { value: 'c:eln' } });
    expect(screen.queryByRole('button', { name: /^Change/ })).toBeNull();
    await fireEvent.change(worker, { target: { value: 'c:eln-new' } });
    await fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    expect(worker).toHaveValue('c:eln');
    expect(sent()).toEqual([]);
  });

  it('allows any image, with the allowed ones recommended, only after one switch with its warning', async () => {
    render(ServicesPanel, { switches: noSwitches(), instanceName: 'testinst' });
    await details('spectra', 'db', 'eln', 'worker');
    const toggle = screen.getByRole('button', { name: 'Enable unsupported images' });
    expect(toggle).toHaveAttribute('title', expect.stringContaining('not tested with this ELN'));
    await fireEvent.click(toggle);
    expect(screen.getByText(/not tested with this ELN/)).toBeInTheDocument();
    const field = screen.getByLabelText('Image of spectra');
    expect(field.tagName).toBe('INPUT');
    expect([...document.getElementById(field.getAttribute('list')).options].map((o) => o.value)).toEqual(['c:spectra-4.1.0']);
    expect(screen.queryByLabelText('Image of db')).toBeNull();
    // eln and worker move together and never take an image outside the list
    expect(screen.getByLabelText('Image of eln').tagName).toBe('SELECT');
    // a recommended image is a supported one, whichever way it was entered
    await fireEvent.input(field, { target: { value: 'c:spectra-4.1.0' } });
    await fireEvent.click(screen.getByRole('button', { name: 'Change spectra' }));
    await waitFor(() => expect(sent()).toHaveLength(1));
    await waitFor(() => expect(field).toHaveValue(''));
    await fireEvent.input(field, { target: { value: ' my/spectra:9 ' } });
    await fireEvent.click(screen.getByRole('button', { name: 'Change spectra' }));
    await waitFor(() => expect(sent()).toHaveLength(2));
    expect(sent().map(([, body]) => body)).toEqual([
      { target: 'c:spectra-4.1.0', unsupported: false },
      { target: 'my/spectra:9', unsupported: true }
    ]);
    await waitFor(() => expect(screen.getByRole('button', { name: 'Only supported images' })).toBeEnabled());
    await fireEvent.click(screen.getByRole('button', { name: 'Only supported images' }));
    expect(screen.getByRole('combobox', { name: 'Image of spectra' }).tagName).toBe('SELECT');
  });
});

describe('where a service comes from', () => {
  const FAR = 'https://spectra.example.org';
  let service;
  let answer; // of the check
  let fetchSpy;
  const reply = (data, status = 200) => Promise.resolve(new Response(JSON.stringify(data), { status }));
  const sent = (path) => fetchSpy.mock.calls.filter(([u]) => u.endsWith(path)).map(([, o]) => JSON.parse(o.body));
  beforeEach(() => {
    service = { ...spectra, runtime: {} };
    answer = { address: FAR, state: 'works', text: 'it answers as it should' };
    fetchSpy = globalThis.fetch = vi.fn((url, options) => {
      if (url.endsWith('/services')) return reply([service]);
      if (url.endsWith('/check')) return answer.error ? reply(answer, 400) : reply(answer);
      const { source, address } = JSON.parse(options.body);
      service = { ...service, source, enabled: source === 'here', address: address || service.address, unused: false };
      return reply({ source, address });
    });
  });
  async function open() {
    render(AskDialog);
    render(ServicesPanel, { switches: noSwitches(), instanceName: 'testinst' });
    await details('spectra');
  }
  async function typeServer(address) {
    await fireEvent.click(screen.getByLabelText('Another server'));
    await fireEvent.input(screen.getByLabelText('Address of spectra'), { target: { value: address } });
    await fireEvent.click(screen.getByRole('button', { name: 'Use This Server' }));
  }

  it('is another server after it was asked, and this computer again', async () => {
    await open();
    await typeServer(' spectra.example.org ');
    await screen.findByText('on spectra.example.org');
    expect(screen.getByText('On this computer it would run:')).toBeInTheDocument();
    expect(screen.queryByText(/runs now/)).toBeNull();
    expect(sent('/check')).toEqual([{ address: 'spectra.example.org' }]);
    expect(sent('/source')).toEqual([{ source: 'elsewhere', address: FAR }]);
    expect(screen.getByRole('checkbox', { name: 'Service spectra on' })).toBeChecked();
    // the server in use can be asked again
    await waitFor(() => expect(screen.getByRole('button', { name: 'Check' })).toBeEnabled());
    await fireEvent.click(screen.getByRole('button', { name: 'Check' }));
    expect(await screen.findByText(`${FAR}: it answers as it should`)).toBeInTheDocument();
    await waitFor(() => expect(screen.getByLabelText('This computer')).toBeEnabled());
    await fireEvent.click(screen.getByLabelText('This computer'));
    await screen.findByText('on this computer');
    expect(sent('/source').at(-1)).toEqual({ source: 'here', address: '' });
  });

  it('shows the address that was saved, not the typed one', async () => {
    answer = { ...answer, address: `${FAR}/` };
    await open();
    await typeServer(FAR);
    await waitFor(() => expect(sent('/source')).toEqual([{ source: 'elsewhere', address: `${FAR}/` }]));
    await waitFor(() => expect(screen.getByLabelText('Address of spectra')).toHaveValue(`${FAR}/`));
    expect(screen.getByRole('button', { name: 'Check' })).toBeInTheDocument();
  });

  it('asks before it uses a server that does not answer as the service does', async () => {
    answer = { address: FAR, state: 'fails', text: 'it refuses the connection' };
    await open();
    await typeServer(FAR);
    await fireEvent.click(await screen.findByRole('button', { name: 'Cancel' }));
    expect(sent('/source')).toEqual([]);
    await waitFor(() => expect(screen.getByRole('button', { name: 'Use This Server' })).toBeEnabled());
    await fireEvent.click(screen.getByRole('button', { name: 'Use This Server' }));
    await fireEvent.click(await screen.findByRole('button', { name: 'Use It' }));
    await waitFor(() => expect(sent('/source')).toEqual([{ source: 'elsewhere', address: FAR }]));
  });

  it('says why an address can not be one', async () => {
    answer = { error: 'the address of spectra must be a full web address' };
    await open();
    await typeServer('nowhere');
    expect(await screen.findByText('the address of spectra must be a full web address')).toBeInTheDocument();
    expect(sent('/source')).toEqual([]);
  });

  it('comes from the same server after it was off', async () => {
    service = { ...service, source: 'elsewhere', enabled: false, address: FAR };
    await open();
    const toggle = screen.getByRole('checkbox', { name: 'Service spectra on' });
    await fireEvent.click(toggle);
    expect(await screen.findByText(`Switched on, it comes from ${FAR} again.`)).toBeInTheDocument();
    await waitFor(() => expect(toggle).toBeEnabled());
    await fireEvent.click(toggle);
    await waitFor(() => expect(sent('/source')).toEqual([{ source: 'off', address: '' }, { source: 'elsewhere', address: FAR }]));
  });

  it('offers to stop a container the ELN does not use', async () => {
    service = { ...service, source: 'elsewhere', address: FAR, unused: true, runtime: { state: 'running' } };
    await open();
    expect(screen.getByText('its container here is not used')).toBeInTheDocument();
    await fireEvent.click(screen.getByRole('button', { name: 'Stop the Container' }));
    await waitFor(() => expect(sent('/source')).toEqual([{ source: 'elsewhere', address: FAR }]));
    await waitFor(() => expect(screen.queryByRole('button', { name: 'Stop the Container' })).toBeNull());
  });
});

describe('the settings file and the logs of a service', () => {
  it('are in its details, Restore only for the own copy', async () => {
    globalThis.fetch = vi.fn(() => Promise.resolve(new Response(JSON.stringify([{ ...spectra, file: 'config/spectra.yml' }]))));
    const on = { onopenlogs: vi.fn(), oneditconfig: vi.fn(), onrestoreconfig: vi.fn() };
    const file = { name: 'config/spectra.yml', kind: 'spectra', exists: false };
    const { rerender } = render(ServicesPanel, { switches: noSwitches(), instanceName: 'testinst', configs: [file], ...on });
    await details('spectra');
    await fireEvent.click(screen.getByRole('button', { name: 'Logs' }));
    expect(on.onopenlogs).toHaveBeenCalledWith('spectra');
    await fireEvent.click(screen.getByRole('button', { name: 'Edit Settings File' }));
    expect(on.oneditconfig).toHaveBeenCalledWith(file);
    expect(screen.queryByRole('button', { name: 'Restore Settings File' })).toBeNull();
    // a change of the file may have changed where the service comes from
    const reads = globalThis.fetch.mock.calls.length;
    await rerender({ configs: [{ ...file, exists: true }], fileRevision: 1 });
    await waitFor(() => expect(globalThis.fetch.mock.calls).toHaveLength(reads + 1));
    await fireEvent.click(await screen.findByRole('button', { name: 'Restore Settings File' }));
    expect(on.onrestoreconfig).toHaveBeenCalledWith({ ...file, exists: true });
  });
});

describe('service-versions helpers', () => {
  it('describes state, pin, options and outcomes', () => {
    expect(stateText({})).toBe('no container');
    expect(stateText({ state: 'running', health: 'starting' })).toBe('running, starting');
    expect(stateClass({ state: 'running', health: 'unhealthy' })).toBe('bad');
    expect(stateClass({ state: 'running' })).toBe('ok');
    expect(pinText({ pin: 'x', unsupported: true, image_why: 'unsupported' })).toBe('chosen for this instance, not a supported image');
    expect(pinText({ image: 'x', image_why: 'default' })).toBe('');
    expect(pinText({ image_why: 'known bad', image_reason: 'blank' })).toBe("used because the release's own image has a known problem: blank");
    expect(optionLabel({ image: 'i' })).toBe('i');
    expect(changeOutcome(true, { message: 'done', warnings: ['privileges not determined'] })).toEqual({
      ok: true,
      text: 'done privileges not determined'
    });
    expect(changeOutcome(false, { error: 'no' })).toEqual({ ok: false, text: 'no' });
  });

  it('builds the parcel request link and names its targets', () => {
    expect(parcelRequestUrl('my inst', '4.0.2')).toBe('/api/instances/my%20inst/parcel-request?eln_version=4.0.2');
    expect(parcelRequestUrl('a', '')).toBe('/api/instances/a/parcel-request');
    expect(parcelTargetLabel({ version: '4.0.2', upgrade: true })).toBe('ELN 4.0.2 (for parcel upgrade)');
    expect(parcelTargetLabel({ version: '4.0.0', upgrade: false })).toBe('ELN 4.0.0 (runs now: load its images again)');
  });
});
