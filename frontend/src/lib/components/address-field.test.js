import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';
import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import AddressFieldHarness from './AddressFieldHarness.test.svelte';
import { ADDRESS_CHECK_DELAY_MS, ADDRESS_PREFIX, addressUntouched, askAddress } from '../util/address-check.js';

const answer = (data, status = 200) => Promise.resolve({ ok: status < 300, status, json: () => Promise.resolve(data) });

describe('address check', () => {
  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  it('treats the empty field and the bare prefix as not typed yet', () => {
    expect(addressUntouched('')).toBe(true);
    expect(addressUntouched(ADDRESS_PREFIX)).toBe(true);
    expect(addressUntouched('http://')).toBe(true);
    expect(addressUntouched('https://eln.example.org')).toBe(false);
    expect(addressUntouched('eln')).toBe(false);
  });

  it('asks the server and returns its reason; a failed request does not count against the address', async () => {
    const fetchSpy = vi.fn(() => answer({ ok: false, reason: 'no host name' }));
    vi.stubGlobal('fetch', fetchSpy);
    expect(await askAddress('https://')).toEqual({ ok: false, reason: 'no host name', publicHost: false });
    vi.stubGlobal('fetch', vi.fn(() => answer({ ok: true, reason: '', publicHost: true })));
    expect(await askAddress('https://eln.example.org')).toEqual({ ok: true, reason: '', publicHost: true });
    vi.stubGlobal('fetch', fetchSpy);
    expect(fetchSpy).toHaveBeenCalledWith('/api/system/address-check', expect.objectContaining({ method: 'POST', body: JSON.stringify({ address: 'https://' }) }));
    vi.stubGlobal('fetch', vi.fn(() => answer({ error: 'x' }, 500)));
    expect(await askAddress('https://a.example.org')).toEqual({ ok: true, reason: '', publicHost: false });
    vi.stubGlobal('fetch', vi.fn(() => Promise.reject(new Error('offline'))));
    expect(await askAddress('https://a.example.org')).toEqual({ ok: true, reason: '', publicHost: false });
  });
});

describe('AddressField', () => {
  let fetchSpy;
  beforeEach(() => {
    fetchSpy = vi.fn((url, init) => {
      const { address } = JSON.parse(init.body);
      return answer(address.includes('bad') ? { ok: false, reason: 'The host name has a space.' } : { ok: true, reason: '' });
    });
    vi.stubGlobal('fetch', fetchSpy);
  });
  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  it('starts with the prefix, asks nothing for it, and is not valid yet', async () => {
    vi.useFakeTimers();
    render(AddressFieldHarness);
    expect(screen.getByLabelText('Web address')).toHaveValue('https://');
    await vi.advanceTimersByTimeAsync(ADDRESS_CHECK_DELAY_MS + 100);
    expect(fetchSpy).not.toHaveBeenCalled();
    expect(screen.getByTestId('valid')).toHaveTextContent('no');
  });

  it('checks once after the typing pauses, then shows the reason or accepts', async () => {
    render(AddressFieldHarness);
    const field = screen.getByLabelText('Web address');
    await fireEvent.input(field, { target: { value: 'https://b' } });
    await fireEvent.input(field, { target: { value: 'https://bad host' } });
    expect(fetchSpy).not.toHaveBeenCalled();
    expect(await screen.findByRole('alert')).toHaveTextContent('The host name has a space.');
    expect(fetchSpy).toHaveBeenCalledTimes(1);
    expect(screen.getByTestId('valid')).toHaveTextContent('no');
    await fireEvent.input(field, { target: { value: 'https://eln.example.org' } });
    await waitFor(() => expect(screen.getByTestId('valid')).toHaveTextContent('yes'));
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('stops the request that is on its way when the field goes away', async () => {
    let signal;
    vi.stubGlobal('fetch', vi.fn((url, init) => {
      signal = init.signal;
      return new Promise(() => {});
    }));
    const { unmount } = render(AddressFieldHarness);
    await fireEvent.input(screen.getByLabelText('Web address'), { target: { value: 'https://eln.example.org' } });
    await waitFor(() => expect(signal).toBeDefined());
    expect(signal.aborted).toBe(false);
    unmount();
    expect(signal.aborted).toBe(true);
  });
});
