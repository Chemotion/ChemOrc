import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';
import { describe, it, expect, beforeEach, vi } from 'vitest';
import ServicesPanel from './ServicesPanel.svelte';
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
const db = { name: 'db', enabled: true, image: 'pg', default_image: 'pg', movable: false, options: [], runtime: { state: 'running' } };
const eln = { ...spectra, name: 'eln', image: 'c:eln', default_image: 'c:eln', product: '', moves_with: ['eln', 'worker'], options: [], runtime: {} };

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
    render(ServicesPanel, { show: true, instanceName: 'testinst' });
    await waitFor(() => expect(screen.getByText('c:spectra-4.0.1')).toBeInTheDocument());
    expect(screen.getByText('chem-spectra-app 1.6.0')).toBeInTheDocument();
    expect(screen.getAllByText('without it: spectra viewing stops working').length).toBeGreaterThan(0);
    expect(screen.getByText('running, healthy')).toBeInTheDocument();
    expect(screen.getByRole('option', { name: 'c:spectra-4.1.0 (chem-spectra-app 1.7.0, newer)' })).toBeInTheDocument();
    expect(screen.getByText('only with a full ELN upgrade')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Change eln + worker' })).toBeInTheDocument();
  });

  it('changes the version of one service and reports the result', async () => {
    const onchanged = vi.fn();
    render(ServicesPanel, { show: true, instanceName: 'testinst', onchanged });
    const select = await screen.findByRole('combobox', { name: 'Version of spectra' });
    await fireEvent.change(select, { target: { value: 'c:spectra-4.1.0' } });
    const buttons = screen.getAllByRole('button', { name: 'Change' });
    await fireEvent.click(buttons[buttons.length - 1]);
    await waitFor(() => expect(screen.getByText(/now runs c:spectra-4.1.0 and is healthy/)).toBeInTheDocument());
    const call = fetchSpy.mock.calls.find(([u]) => u.endsWith('/spectra/version'));
    expect(JSON.parse(call[1].body)).toEqual({ target: 'c:spectra-4.1.0', unsupported: false });
    expect(onchanged).toHaveBeenCalled();
  });

  it('offers rollback only with a previous image and shows an automatic rollback', async () => {
    list = [{ ...spectra, previous_image: 'c:spectra-4.0.0' }];
    render(ServicesPanel, { show: true, instanceName: 'testinst' });
    await fireEvent.click(await screen.findByRole('button', { name: 'Roll back' }));
    await waitFor(() => expect(screen.getByText(/rolled back to c:spectra-4.0.1/)).toBeInTheDocument());
  });

  it('hides the parcel request when its targets can not be read', async () => {
    render(ServicesPanel, { show: true, instanceName: 'testinst' });
    await screen.findByText('c:spectra-4.0.1');
    expect(screen.queryByRole('link', { name: 'Download parcel request' })).toBeNull();
  });

  it('offers the parcel request for each target ELN version', async () => {
    const plain = fetchSpy;
    fetchSpy = globalThis.fetch = vi.fn((url) => {
      if (url.endsWith('/parcel-request/targets'))
        return reply({ targets: [{ version: '4.0.2', upgrade: true }, { version: '4.0.0', upgrade: false }] });
      return plain(url);
    });
    render(ServicesPanel, { show: true, instanceName: 'testinst' });
    const link = await screen.findByRole('link', { name: 'Download parcel request' });
    expect(link.getAttribute('href')).toBe('/api/instances/testinst/parcel-request?eln_version=4.0.2');
    const select = screen.getByRole('combobox', { name: 'ELN version of the parcel request' });
    expect(screen.getByRole('option', { name: 'ELN 4.0.0 (runs now: load its images again)' })).toBeInTheDocument();
    await fireEvent.change(select, { target: { value: '4.0.0' } });
    await waitFor(() => expect(link.getAttribute('href')).toBe('/api/instances/testinst/parcel-request?eln_version=4.0.0'));
  });
});

describe('ServicesPanel buttons', () => {
  it('Close asks the page to close it, and Refresh reads the services again', async () => {
    const reply = (data) => Promise.resolve({ ok: true, status: 200, json: () => Promise.resolve(data) });
    const fetchSpy = (globalThis.fetch = vi.fn((url) => (url.endsWith('/services') ? reply([db]) : reply({ targets: [] }))));
    const onclose = vi.fn();
    render(ServicesPanel, { show: true, instanceName: 'testinst', onclose });
    await screen.findByText('pg');
    const reads = () => fetchSpy.mock.calls.filter(([u]) => u.endsWith('/services')).length;
    expect(reads()).toBe(1);
    await fireEvent.click(screen.getByRole('button', { name: 'Refresh' }));
    await waitFor(() => expect(reads()).toBe(2));
    expect(onclose).not.toHaveBeenCalled();
    await fireEvent.click(screen.getByRole('button', { name: 'Close' }));
    expect(onclose).toHaveBeenCalledTimes(1);
  });
});

describe('service-versions helpers', () => {
  it('describes state, pin, options and outcomes', () => {
    expect(stateText({})).toBe('no container');
    expect(stateText({ state: 'running', health: 'starting' })).toBe('running, starting');
    expect(stateClass({ state: 'running', health: 'unhealthy' })).toBe('bad');
    expect(stateClass({ state: 'running' })).toBe('ok');
    expect(pinText({ pin: 'x', unsupported: true, image_why: 'unsupported' })).toBe('pinned, unsupported; unsupported');
    expect(pinText({ image_why: 'known bad', image_reason: 'blank' })).toBe('follows the matrix; known bad: blank');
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
