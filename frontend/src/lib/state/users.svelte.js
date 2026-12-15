// Users domain (per-instance Rails user management), extracted out of
// App.svelte. `showNewUserModal`/`showDeleteUserConfirmModal` deliberately
// stay OUT of this module and remain local state in App.svelte: App's own
// markup passes them as `show` props to NewUserModal and renders the
// delete-confirm modal inline. `selectedInstance` is passed into every call as
// an argument rather than captured: this module has no business owning or
// reactively depending on instance-selection state.
import { reportError } from "../util/http-error.js";
import { createLoad, getJSON } from "./load-state.svelte.js";

// Mirror of core.InactiveUsers: users who did not sign in for at least `days`
// days; a user who never signed in (days_since_login null) counts. 0 or an
// invalid number keeps everyone.
export function filterInactive(rows, days) {
  const n = Number(days);
  if (!Number.isFinite(n) || n <= 0) return rows;
  return rows.filter((r) => r.days_since_login == null || r.days_since_login >= n);
}

// The users whose name, email address or abbreviation holds the text, in any
// case; empty text keeps everyone.
export function filterByQuery(rows, query) {
  const q = String(query ?? "").trim().toLowerCase();
  if (!q) return rows;
  return rows.filter((r) => [r.name, r.email, r.abbreviation].some((v) => String(v ?? "").toLowerCase().includes(q)));
}

export function formatDaysSinceLogin(days) {
  return days == null ? "never" : String(days);
}

// The users endpoint answers with objects (email, abbreviation,
// days_since_login, used_space, allocated_space); an old backend sent bare
// email strings, which are kept working.
export function normalizeUsers(data) {
  if (!Array.isArray(data)) return [];
  return data
    .map((u) => (typeof u === "string" ? { email: u } : u))
    .filter((u) => u && typeof u.email === "string" && u.email.trim() !== "")
    .map((u) => ({
      email: u.email,
      abbreviation: u.abbreviation ?? "",
      name: u.name ?? "",
      days_since_login: u.days_since_login ?? null,
      used_space: u.used_space ?? "n/a",
      allocated_space: u.allocated_space ?? "n/a"
    }));
}

export function createUsersState({ backendUrl, notify }) {
  let userRows = $state([]);
  let inactiveDays = $state(0);
  let users = $derived(userRows.map((r) => r.email));
  let filteredRows = $derived(filterInactive(userRows, inactiveDays));
  let query = $state("");
  let found = $derived(filterByQuery(userRows, query));
  let selectedUserEmail = $state("");
  let selectedUserDetails = $state(null);

  // The list and the open user's details are fetched separately; each has its
  // own loading/failed state for DataState. `listLoaded` tells "not asked yet"
  // from "asked, none there".
  const listLoad = createLoad();
  const detailLoad = createLoad();
  let listLoaded = $state(false);
  let detailsFor = "";

  function fetchUsers(instanceName) {
    return listLoad.load(
      () => getJSON(`${backendUrl}/api/instances/${instanceName}/users`),
      (data) => {
        userRows = normalizeUsers(data);
        listLoaded = true;
      }
    );
  }

  // Called wherever the instance-lifecycle domain (still in App.svelte)
  // switches/stops an instance and the previously-loaded user list/selection
  // is no longer valid for it. Answers still on their way are dropped.
  function resetForInstanceSwitch() {
    listLoad.reset();
    detailLoad.reset();
    listLoaded = false;
    detailsFor = "";
    userRows = [];
    inactiveDays = 0;
    query = "";
    selectedUserEmail = "";
    selectedUserDetails = null;
  }

  // keepMessages: the read follows a change, whose message stays on the page
  async function selectUser(instanceName, email, { keepMessages = false } = {}) {
    // another user's details never stay up as this one's; a refresh of the
    // same user keeps showing them
    if (detailsFor !== email) selectedUserDetails = null;
    selectedUserEmail = email;
    notify.setLoading(true);
    if (!keepMessages) {
      notify.setError("");
      notify.setSuccess("");
    }
    try {
      await detailLoad.load(
        () => getJSON(`${backendUrl}/api/instances/${instanceName}/users/${encodeURIComponent(email)}`),
        (data) => {
          selectedUserDetails = data;
          detailsFor = email;
        }
      );
    } finally {
      notify.setLoading(false);
    }
  }

  async function createUser(instanceName, details) {
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    try {
      const res = await fetch(`${backendUrl}/api/instances/${instanceName}/users`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(details)
      });
      const data = await res.json();
      if (res.ok) {
        notify.setSuccess(`User "${details.email}" created successfully.`);
        await fetchUsers(instanceName);
      } else {
        reportError(res, data, notify.setError, "Failed to create user");
      }
    } catch (e) {
      notify.setError("Request failed: " + e.message);
    } finally {
      notify.setLoading(false);
    }
  }

  async function updateUser(instanceName, { firstname, lastname, abbreviation, password }) {
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    try {
      const res = await fetch(`${backendUrl}/api/instances/${instanceName}/users/${encodeURIComponent(selectedUserEmail)}`, {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ firstname, lastname, abbreviation, password: password || undefined })
      });
      const data = await res.json();
      if (res.ok) {
        notify.setSuccess("User details updated successfully.");
        await selectUser(instanceName, selectedUserEmail, { keepMessages: true });
      } else {
        reportError(res, data, notify.setError, "Failed to update user");
      }
    } catch (e) {
      notify.setError("Update failed: " + e.message);
    } finally {
      notify.setLoading(false);
    }
  }

  async function unlockUser(instanceName) {
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    try {
      const res = await fetch(`${backendUrl}/api/instances/${instanceName}/users/${encodeURIComponent(selectedUserEmail)}/unlock`, {
        method: "POST"
      });
      const data = await res.json();
      if (res.ok) {
        notify.setSuccess("User account unlocked successfully.");
        await selectUser(instanceName, selectedUserEmail, { keepMessages: true });
      } else {
        reportError(res, data, notify.setError, "Failed to unlock user");
      }
    } catch (e) {
      notify.setError("Unlock failed: " + e.message);
    } finally {
      notify.setLoading(false);
    }
  }

  async function resetTwoFactor(instanceName) {
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    try {
      const res = await fetch(`${backendUrl}/api/instances/${instanceName}/users/${encodeURIComponent(selectedUserEmail)}/reset-2fa`, {
        method: "POST"
      });
      const data = await res.json();
      if (res.ok) {
        notify.setSuccess(data.message || "Two-factor sign-in is off.");
        await selectUser(instanceName, selectedUserEmail, { keepMessages: true });
      } else {
        reportError(res, data, notify.setError, "Failed to reset two-factor sign-in");
      }
    } catch (e) {
      notify.setError("Reset failed: " + e.message);
    } finally {
      notify.setLoading(false);
    }
  }

  async function deleteUser(instanceName) {
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    try {
      const res = await fetch(`${backendUrl}/api/instances/${instanceName}/users/${encodeURIComponent(selectedUserEmail)}`, {
        method: "DELETE"
      });
      const data = await res.json();
      if (res.ok) {
        notify.setSuccess(`User ${selectedUserEmail} deleted successfully.`);
        selectedUserEmail = "";
        selectedUserDetails = null;
        detailsFor = "";
        await fetchUsers(instanceName);
      } else {
        reportError(res, data, notify.setError, "Failed to delete user");
      }
    } catch (e) {
      notify.setError("Delete request failed: " + e.message);
    } finally {
      notify.setLoading(false);
    }
  }

  return {
    get users() {
      return users;
    },
    get rows() {
      return filteredRows;
    },
    get inactiveDays() {
      return inactiveDays;
    },
    set inactiveDays(v) {
      inactiveDays = v;
    },
    // the users the search text finds (all of them when it is empty)
    get found() {
      return found;
    },
    get query() {
      return query;
    },
    set query(v) {
      query = v;
    },
    // who is selected, as the delete question names them
    get selectedUser() {
      const row = userRows.find((r) => r.email === selectedUserEmail);
      return {
        email: selectedUserEmail,
        abbreviation: row?.abbreviation || selectedUserDetails?.abbreviation || "",
        name: row?.name || selectedUserDetails?.fullname || ""
      };
    },
    get selectedUserEmail() {
      return selectedUserEmail;
    },
    get selectedUserDetails() {
      return selectedUserDetails;
    },
    get listLoading() {
      return listLoad.loading;
    },
    get listError() {
      return listLoad.error;
    },
    get listLoaded() {
      return listLoaded;
    },
    get detailLoading() {
      return detailLoad.loading;
    },
    get detailError() {
      return detailLoad.error;
    },
    fetchUsers,
    resetForInstanceSwitch,
    selectUser,
    createUser,
    updateUser,
    unlockUser,
    resetTwoFactor,
    deleteUser
  };
}
