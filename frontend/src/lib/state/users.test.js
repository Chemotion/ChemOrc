import { describe, it, expect, vi, afterEach } from "vitest";
import { createUsersState, filterByQuery, filterInactive, formatDaysSinceLogin, normalizeUsers } from "./users.svelte.js";

// An email is a path segment. Unencoded, a valid address with "%" in it
// (allowed by core.EmailValidate) was percent-decoded by the server into a
// different address: "a%41b@example.org" arrived as "aAb@example.org".
describe("createUsersState paths", () => {
  const origFetch = globalThis.fetch;
  afterEach(() => {
    globalThis.fetch = origFetch;
  });

  it("encodes the email in every user path", async () => {
    const urls = [];
    globalThis.fetch = vi.fn((url) => {
      urls.push(url);
      return Promise.resolve(new Response(url.endsWith("/users") ? "[]" : "{}", { status: 200 }));
    });
    const notify = { setLoading() {}, setError() {}, setSuccess() {} };
    const users = createUsersState({ backendUrl: "", notify });

    await users.selectUser("testinst", "a%41b+tag@example.org");
    await users.unlockUser("testinst");
    await users.resetTwoFactor("testinst");
    await users.deleteUser("testinst");

    const segment = "/users/" + encodeURIComponent("a%41b+tag@example.org");
    expect(urls.length).toBeGreaterThanOrEqual(4);
    for (const url of urls.filter((u) => u.includes("/users/"))) {
      expect(url).toContain(segment);
    }
    expect(urls.filter((u) => u.includes("/users/")).length).toBeGreaterThanOrEqual(4);
  });
});

describe("reset two-factor sign-in", () => {
  const origFetch = globalThis.fetch;
  afterEach(() => {
    globalThis.fetch = origFetch;
  });

  it("posts to the reset route and shows the message of the API", async () => {
    const calls = [];
    globalThis.fetch = vi.fn((url, opts) => {
      calls.push([url, opts?.method]);
      const body = url.endsWith("/reset-2fa") ? { message: "Two-factor sign-in of X is off." } : {};
      return Promise.resolve(new Response(JSON.stringify(body), { status: 200 }));
    });
    const shown = [];
    const notify = { setLoading() {}, setError() {}, setSuccess: (m) => shown.push(m) };
    const users = createUsersState({ backendUrl: "", notify });
    await users.selectUser("testinst", "jane@example.org");
    await users.resetTwoFactor("testinst");
    expect(calls).toContainEqual(["/api/instances/testinst/users/jane%40example.org/reset-2fa", "POST"]);
    expect(shown).toContain("Two-factor sign-in of X is off.");
  });

  it("shows an error when the reset fails", async () => {
    globalThis.fetch = vi.fn(() => Promise.resolve(new Response(JSON.stringify({ error: "boom" }), { status: 500 })));
    const errors = [];
    const users = createUsersState({ backendUrl: "", notify: { setLoading() {}, setError: (m) => errors.push(m), setSuccess() {} } });
    await users.resetTwoFactor("testinst");
    expect(errors.filter(Boolean).length).toBeGreaterThan(0);
  });
});

describe("user statistics", () => {
  const rows = normalizeUsers([
    { email: "recent@example.org", abbreviation: "RR", days_since_login: 1, used_space: "1.0 KiB", allocated_space: "no limit" },
    { email: "edge@example.org", days_since_login: 30 },
    { email: "never@example.org", abbreviation: null, days_since_login: null, used_space: "not set", allocated_space: "not set" },
    { email: "  " }
  ]);

  it("fills missing columns and drops empty emails", () => {
    expect(rows.map((r) => r.email)).toEqual(["recent@example.org", "edge@example.org", "never@example.org"]);
    expect(rows[1].abbreviation).toBe("");
    expect(rows[1].used_space).toBe("n/a");
  });

  it("keeps bare email strings working", () => {
    expect(normalizeUsers(["a@example.org"])[0].email).toBe("a@example.org");
    expect(normalizeUsers(null)).toEqual([]);
  });

  it("shows never for a user who never signed in", () => {
    expect(formatDaysSinceLogin(null)).toBe("never");
    expect(formatDaysSinceLogin(0)).toBe("0");
  });

  it("filters by inactivity, counting never-signed-in users", () => {
    expect(filterInactive(rows, 30).map((r) => r.email)).toEqual(["edge@example.org", "never@example.org"]);
    expect(filterInactive(rows, 0)).toHaveLength(3);
    expect(filterInactive(rows, "abc")).toHaveLength(3);
  });

  it("fetchUsers fills the rows and the inactive filter applies", async () => {
    const orig = globalThis.fetch;
    globalThis.fetch = vi.fn(() => Promise.resolve(new Response(JSON.stringify(rows), { status: 200 })));
    try {
      const st = createUsersState({ backendUrl: "", notify: {} });
      await st.fetchUsers("testinst");
      expect(st.users).toEqual(["recent@example.org", "edge@example.org", "never@example.org"]);
      st.inactiveDays = 7;
      expect(st.rows.map((r) => r.email)).toEqual(["edge@example.org", "never@example.org"]);
    } finally {
      globalThis.fetch = orig;
    }
  });
});

describe("finding users", () => {
  const rows = normalizeUsers([
    { email: "jane@example.org", abbreviation: "JD", name: "Jane Doe" },
    { email: "john@example.org", abbreviation: "jd", name: "John Doe" },
    { email: "kim@example.org", abbreviation: "KL", name: "Kim Lee" }
  ]);

  it("keeps the name from the list", () => {
    expect(rows[0].name).toBe("Jane Doe");
    expect(normalizeUsers(["a@example.org"])[0].name).toBe("");
  });

  it("finds by name, email or abbreviation, in any case", () => {
    expect(filterByQuery(rows, "doe").map((r) => r.email)).toEqual(["jane@example.org", "john@example.org"]);
    expect(filterByQuery(rows, "KIM@").map((r) => r.email)).toEqual(["kim@example.org"]);
    expect(filterByQuery(rows, "kl").map((r) => r.email)).toEqual(["kim@example.org"]);
    expect(filterByQuery(rows, "  ")).toHaveLength(3);
    expect(filterByQuery(rows, null)).toHaveLength(3);
    expect(filterByQuery(rows, "nobody")).toEqual([]);
  });

  it("the state filters the list and names the selected user for the delete question", async () => {
    const orig = globalThis.fetch;
    globalThis.fetch = vi.fn((url) => Promise.resolve(new Response(url.endsWith("/users") ? JSON.stringify(rows) : "{}", { status: 200 })));
    try {
      const st = createUsersState({ backendUrl: "", notify: { setLoading() {}, setError() {}, setSuccess() {} } });
      await st.fetchUsers("testinst");
      st.query = "jd";
      expect(st.found.map((r) => r.email)).toEqual(["jane@example.org", "john@example.org"]);
      expect(st.users).toHaveLength(3);
      await st.selectUser("testinst", "jane@example.org");
      expect(st.selectedUser).toEqual({ email: "jane@example.org", abbreviation: "JD", name: "Jane Doe" });
      st.resetForInstanceSwitch();
      expect(st.query).toBe("");
    } finally {
      globalThis.fetch = orig;
    }
  });
});

describe('the default admin account', () => {
  const rows = (abbreviation) => [
    { email: 'eln-admin@kit.edu', abbreviation, name: 'ELN Admin', defaultAdmin: abbreviation === 'ADM' },
    { email: 'a@example.org', abbreviation: 'AA', name: 'A A' }
  ];
  const make = (answers) => {
    const calls = [];
    globalThis.fetch = vi.fn((url, init) => {
      calls.push([url, init && init.method]);
      const answer = answers(url, init);
      return Promise.resolve({ ok: answer.ok !== false, status: answer.ok === false ? 400 : 200, json: () => Promise.resolve(answer.body) });
    });
    const notify = { setLoading: vi.fn(), setError: vi.fn(), setSuccess: vi.fn() };
    return { state: createUsersState({ backendUrl: '', notify }), notify, calls };
  };

  it('is the account the server marks', async () => {
    const a = make(() => ({ body: rows('ADM') }));
    expect(a.state.defaultAdmin).toBeNull();
    await a.state.fetchUsers('inst');
    expect(a.state.defaultAdmin.email).toBe('eln-admin@kit.edu');
    const b = make(() => ({ body: rows('SH') }));
    await b.state.fetchUsers('inst');
    expect(b.state.defaultAdmin).toBeNull();
  });

  it('is changed with the user update request, then the list is read again', async () => {
    let secured = false;
    const m = make((url, init) => {
      if (init && init.method === 'PUT') {
        secured = true;
        return { body: { message: 'ok' } };
      }
      return { body: rows(secured ? 'SH' : 'ADM') };
    });
    await m.state.fetchUsers('inst');
    const done = await m.state.secureAdmin('inst', { newEmail: 'sam@example.org', firstname: 'Sam', lastname: 'H', password: 'pw-long-enough' });
    expect(done).toBe(true);
    const put = m.calls.find(([, method]) => method === 'PUT');
    expect(put[0]).toBe('/api/instances/inst/users/eln-admin%40kit.edu');
    expect(JSON.parse(globalThis.fetch.mock.calls.find(([, i]) => i && i.method === 'PUT')[1].body)).toEqual({ newEmail: 'sam@example.org', firstname: 'Sam', lastname: 'H', password: 'pw-long-enough' });
    expect(m.state.defaultAdmin).toBeNull();
  });

  it('reports a refused change and keeps the default admin', async () => {
    const m = make((url, init) => (init && init.method === 'PUT' ? { ok: false, body: { error: 'password is invalid: too short' } } : { body: rows('ADM') }));
    await m.state.fetchUsers('inst');
    expect(await m.state.secureAdmin('inst', { firstname: 'S', lastname: 'H', password: 'x' })).toBe(false);
    expect(m.notify.setError).toHaveBeenLastCalledWith(expect.stringContaining('too short'));
    expect(m.state.defaultAdmin).not.toBeNull();
  });

  it('does nothing while no account is marked as the default admin', async () => {
    const m = make(() => ({ body: rows('SH') }));
    await m.state.fetchUsers('inst');
    expect(await m.state.secureAdmin('inst', { newEmail: 'x@example.org', firstname: 'S', lastname: 'H', password: 'pw' })).toBe(false);
    expect(m.calls.some(([, method]) => method === 'PUT')).toBe(false);
  });

  it('follows the account with its new address when it was the one looked at', async () => {
    let secured = false;
    const m = make((url, init) => {
      if (init && init.method === 'PUT') {
        secured = true;
        return { body: { message: 'ok' } };
      }
      if (url.includes('/users/')) return { body: { email: secured ? 'sam@example.org' : 'eln-admin@kit.edu' } };
      return { body: rows(secured ? 'SH' : 'ADM') };
    });
    await m.state.fetchUsers('inst');
    await m.state.selectUser('inst', 'eln-admin@kit.edu');
    expect(m.state.selectedUserEmail).toBe('eln-admin@kit.edu');
    await m.state.secureAdmin('inst', { newEmail: 'sam@example.org', firstname: 'Sam', lastname: 'H', password: 'pw-long-enough' });
    expect(m.state.selectedUserEmail).toBe('sam@example.org');
  });
});
