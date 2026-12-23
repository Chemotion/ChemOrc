import "@testing-library/jest-dom";
import { render, screen, fireEvent, waitFor } from "@testing-library/svelte";
import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import UsersView from "./UsersView.svelte";
import { createUsersState } from "../state/users.svelte.js";
import { selectedInstance, selectedInstanceStatus } from "../state/app-state.js";

const json = (data, status = 200) => Promise.resolve(new Response(JSON.stringify(data), { status }));
const defer = () => {
  let resolve;
  const promise = new Promise((r) => (resolve = r));
  return { promise, resolve };
};

describe("the Users page states", () => {
  const orig = globalThis.fetch;
  let users;
  beforeEach(() => {
    selectedInstance.set("inst");
    selectedInstanceStatus.set("Up");
    users = createUsersState({ backendUrl: "", notify: { setLoading() {}, setError() {}, setSuccess() {} } });
  });
  afterEach(() => (globalThis.fetch = orig));

  it("shows Loading… then the users", async () => {
    const d = defer();
    globalThis.fetch = vi.fn(() => d.promise);
    render(UsersView, { users });
    expect((await screen.findAllByText("Loading…")).length).toBeGreaterThan(0);
    expect(screen.queryByText("No users found.")).toBeNull();
    d.resolve(new Response(JSON.stringify([{ email: "a@example.org" }]), { status: 200 }));
    expect(await screen.findByRole("button", { name: /a@example.org/ })).toBeInTheDocument();
    expect(screen.queryByText("Loading…")).toBeNull();
  });

  it("says there are no users when the list is really empty", async () => {
    globalThis.fetch = vi.fn(() => json([]));
    render(UsersView, { users });
    expect((await screen.findAllByText("No users found.")).length).toBeGreaterThan(0);
  });

  it("shows a failure, not the empty sentence, and Try again loads it", async () => {
    let fail = true;
    globalThis.fetch = vi.fn(() => (fail ? json({ error: "rails down" }, 500) : json([{ email: "a@example.org" }])));
    render(UsersView, { users });
    expect((await screen.findAllByText(/The users could not be loaded\. rails down/)).length).toBeGreaterThan(0);
    expect(screen.queryByText("No users found.")).toBeNull();
    fail = false;
    await fireEvent.click(screen.getAllByRole("button", { name: "Try again" })[0]);
    expect(await screen.findByRole("button", { name: /a@example.org/ })).toBeInTheDocument();
  });

  it("shows Loading… in the details at once on a click, then the profile, and Try again after a failure", async () => {
    const d = defer();
    let mode = "slow";
    globalThis.fetch = vi.fn((url) => {
      if (url.endsWith("/users")) return json([{ email: "a@example.org" }]);
      if (mode === "slow") return d.promise;
      if (mode === "fail") return json({ error: "no" }, 500);
      return json({ firstname: "A", lastname: "B", abbreviation: "AB" });
    });
    render(UsersView, { users });
    await fireEvent.click(await screen.findByRole("button", { name: /a@example.org/ }));
    expect(await screen.findByRole("status")).toHaveTextContent("Loading…");
    mode = "fail";
    d.resolve(new Response(JSON.stringify({ error: "no" }), { status: 500 }));
    expect(await screen.findByText(/The user's details could not be loaded\. no/)).toBeInTheDocument();
    mode = "ok";
    await fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    await waitFor(() => expect(screen.getByLabelText("First Name")).toHaveValue("A"));
  });

  it("drops the answer of a former instance and its data", async () => {
    const d = defer();
    globalThis.fetch = vi.fn(() => d.promise);
    const p = users.fetchUsers("old");
    users.resetForInstanceSwitch();
    d.resolve(new Response(JSON.stringify([{ email: "old@example.org" }]), { status: 200 }));
    await p;
    expect(users.users).toEqual([]);
    expect(users.listLoaded).toBe(false);
  });

  it("keeps no typed password when another instance is selected or the update fails", async () => {
    globalThis.fetch = vi.fn((url, init) => {
      if (init?.method === "PUT") return json({ error: "too short" }, 400);
      if (url.endsWith("/users")) return json([{ email: "a@example.org" }]);
      return json({ firstname: "A", lastname: "B", abbreviation: "AB" });
    });
    render(UsersView, { users });
    await fireEvent.click(await screen.findByRole("button", { name: /a@example.org/ }));
    await waitFor(() => expect(screen.getByLabelText("First Name")).toHaveValue("A"));
    const password = () => document.getElementById("edit-password");
    await fireEvent.input(password(), { target: { value: "hunter2hunter2" } });
    expect(password()).toHaveValue("hunter2hunter2");
    await fireEvent.submit(password().closest("form"));
    await waitFor(() => expect(password()).toHaveValue(""));
    await fireEvent.input(password(), { target: { value: "typed-again" } });
    selectedInstance.set("other");
    await waitFor(() => expect(document.getElementById("edit-password")?.value ?? "").toBe(""));
  });
});
