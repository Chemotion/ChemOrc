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
