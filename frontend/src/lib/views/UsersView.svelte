<script>
  import { selectedInstance, selectedInstanceStatus, loading } from "../state/app-state.js";
  import { formatDaysSinceLogin } from "../state/users.svelte.js";
  import NoInstance from "../components/NoInstance.svelte";
  import DataState from "../components/DataState.svelte";
  import InfoTip from "../components/InfoTip.svelte";

  let { users, statusLoading = false, onOpenNewUserModal, onConfirmDeleteUser, onConfirmResetTwoFactor, onNewInstance } = $props();

  let editUserFirstname = $state("");
  let editUserLastname = $state("");
  let editUserAbbreviation = $state("");
  let editUserPassword = $state("");

  $effect(() => {
    const details = users.selectedUserDetails;
    if (details) {
      editUserFirstname = details.firstname || "";
      editUserLastname = details.lastname || "";
      editUserAbbreviation = details.abbreviation || "";
      editUserPassword = "";
    }
  });

  // The list is read when the page opens; this covers the instance coming up
  // while the page is already open (nothing asked for it yet).
  $effect(() => {
    if ($selectedInstance && $selectedInstanceStatus === "Up" && !users.listLoaded && !users.listLoading && !users.listError) {
      users.fetchUsers($selectedInstance);
    }
  });
  const listBusy = $derived(users.listLoading || (!users.listLoaded && !users.listError));

  let secureEmail = $state("");
  let secureFirstname = $state("");
  let secureLastname = $state("");
  let securePassword = $state("");
  const secureReady = $derived(
    secureEmail.trim().includes("@") &&
      secureEmail.trim().toLowerCase() !== (users.defaultAdmin?.email || "").toLowerCase() &&
      secureFirstname.trim() !== "" &&
      secureLastname.trim() !== "" &&
      securePassword !== ""
  );
  async function secureAdmin() {
    const done = await users.secureAdmin($selectedInstance, {
      newEmail: secureEmail.trim(),
      firstname: secureFirstname.trim(),
      lastname: secureLastname.trim(),
      password: securePassword
    });
    // nothing typed stays, the password least of all
    securePassword = "";
    if (done) {
      secureEmail = "";
      secureFirstname = "";
      secureLastname = "";
    }
  }

  // Another instance, or none (the session ended): what was typed for one
  // never stays for the next.
  $effect(() => {
    $selectedInstance;
    secureEmail = "";
    secureFirstname = "";
    secureLastname = "";
    securePassword = "";
    editUserPassword = "";
  });

  async function handleSubmit() {
    const password = editUserPassword;
    // the password is not kept, whether or not the change worked
    editUserPassword = "";
    await users.updateUser($selectedInstance, {
      firstname: editUserFirstname,
      lastname: editUserLastname,
      abbreviation: editUserAbbreviation,
      password
    });
  }
</script>

<div class="page-layout" style="display: flex; flex-direction: column; gap: 24px;">
  <h2 style="margin: 0; font-size: 24px; font-weight: 600;">
    Users {#if $selectedInstance}of <span class="instance-name">{$selectedInstance}</span>{/if}
  </h2>

  {#if !$selectedInstance}
    <NoInstance purpose="to manage its users" {onNewInstance} />
  {:else if $selectedInstanceStatus === "Unknown" && statusLoading}
    <div class="panel" style="padding: 20px;"><div class="empty-state-sm" role="status" aria-live="polite">Loading…</div></div>
  {:else if $selectedInstanceStatus !== "Up"}
    <div class="panel" style="padding: 20px;">
      <div class="alert alert-warning" style="max-width: 500px; margin: 0 auto; text-align: center;">
        <strong>Instance must be running:</strong> To manage users, please start the instance <strong class="instance-name">{$selectedInstance}</strong> first.
      </div>
    </div>
  {:else}
    {#if users.defaultAdmin}
      <section class="panel" style="padding: 20px;" aria-labelledby="users-secure-admin" data-testid="secure-admin">
        <div class="panel-header" style="margin-bottom: 12px; border-bottom: 1px solid var(--border-color, #2d3748); padding-bottom: 10px; display: flex; align-items: center; gap: 8px;">
          <h3 id="users-secure-admin" style="margin: 0; font-size: 18px; font-weight: 600;">Secure the admin account</h3>
          <InfoTip
            label="Secure the admin account"
            text={`Every new ELN has an admin account, ${users.defaultAdmin.email}, with a password that is publicly known. Give it your own e-mail address and name and a password of your own; the new address takes effect at once. This card goes away once the account is changed.`}
          />
        </div>
        <p style="font-size: 13px; margin: 0 0 12px; color: var(--text-muted, #a0aec0);">This instance still has the ELN's default admin account. Change its details now.</p>
        <form
          style="display: flex; flex-direction: column; gap: 10px; max-width: 420px;"
          onsubmit={(e) => {
            e.preventDefault();
            if (secureReady) secureAdmin();
          }}
        >
          <div class="form-group">
            <label for="secure-email">E-mail address</label>
            <input id="secure-email" type="email" bind:value={secureEmail} autocomplete="off" disabled={$loading} />
          </div>
          <div class="form-group">
            <label for="secure-firstname">First name</label>
            <input id="secure-firstname" type="text" bind:value={secureFirstname} autocomplete="off" disabled={$loading} />
          </div>
          <div class="form-group">
            <label for="secure-lastname">Last name</label>
            <input id="secure-lastname" type="text" bind:value={secureLastname} autocomplete="off" disabled={$loading} />
          </div>
          <div class="form-group">
            <label for="secure-password">New password</label>
            <input id="secure-password" type="password" bind:value={securePassword} autocomplete="new-password" disabled={$loading} />
          </div>
          <button type="submit" class="btn btn-save" style="align-self: flex-start;" disabled={$loading || !secureReady}>Secure the account</button>
        </form>
      </section>
    {/if}

    <section class="panel" style="padding: 20px;" aria-labelledby="users-statistics" data-testid="users-statistics">
      <div class="panel-header" style="margin-bottom: 12px; border-bottom: 1px solid var(--border-color, #2d3748); padding-bottom: 10px; display: flex; align-items: center; justify-content: space-between; gap: 12px; flex-wrap: wrap;">
        <h3 id="users-statistics" style="margin: 0; font-size: 18px; font-weight: 600;">Statistics</h3>
        <label style="font-size: 12px; display: flex; align-items: center; gap: 6px;">
          Not signed in for at least
          <input
            type="number"
            min="0"
            style="width: 70px;"
            aria-label="inactive days"
            bind:value={users.inactiveDays}
          />
          days
        </label>
      </div>
      <DataState
        loading={listBusy}
        error={users.listError}
        empty={users.rows.length === 0}
        emptyText={users.users.length === 0 ? "No users found." : "No user has been away that long."}
        failedText="The users could not be loaded."
        onRetry={() => users.fetchUsers($selectedInstance)}
      >
        <table class="user-stats" style="width: 100%; font-size: 13px; border-collapse: collapse;">
          <thead>
            <tr style="text-align: left;">
              <th>Email</th><th>Abbreviation</th><th>Days since login</th><th>Used space</th><th>Allocated space</th>
            </tr>
          </thead>
          <tbody>
            {#each users.rows as row (row.email)}
              <tr>
                <td>{row.email}</td>
                <td>{row.abbreviation}</td>
                <td>{formatDaysSinceLogin(row.days_since_login)}</td>
                <td>{row.used_space}</td>
                <td>{row.allocated_space}</td>
              </tr>
            {/each}
          </tbody>
        </table>
      </DataState>
    </section>

    <section class="panel" style="padding: 20px;" aria-labelledby="users-management" data-testid="users-management">
      <div class="panel-header" style="margin-bottom: 16px; border-bottom: 1px solid var(--border-color, #2d3748); padding-bottom: 10px;">
        <h3 id="users-management" style="margin: 0; font-size: 18px; font-weight: 600;">Management</h3>
      </div>
    <div class="users-split" style="display: flex; gap: 24px; min-height: 400px;">
      <!-- User List Sidebar -->
      <div
        class="user-list-sidebar"
        style="width: 250px; border-right: 1px solid var(--border-color, #2d3748); padding-right: 20px; display: flex; flex-direction: column; gap: 12px; overflow-y: auto;"
      >
        <div
          style="display: flex; justify-content: space-between; align-items: center; margin-bottom: 8px;"
        >
          <h3
            style="font-size: 14px; font-weight: 600; color: var(--text-muted, #a0aec0); margin: 0;"
          >
            Users ({users.users.length})
          </h3>
          <button
            class="btn btn-save btn-sm"
            style="padding: 4px 8px; font-size: 11px;"
            onclick={() => onOpenNewUserModal?.()}
          >
            + Create User
          </button>
        </div>
        <input
          type="search"
          class="user-search"
          placeholder="Find by name, email or abbreviation"
          aria-label="Find by name, email or abbreviation"
          bind:value={users.query}
        />
        <DataState
          loading={listBusy}
          error={users.listError}
          empty={users.users.length === 0}
          emptyText="No users found."
          failedText="The users could not be loaded."
          onRetry={() => users.fetchUsers($selectedInstance)}
        >
          <ul
            class="user-list"
            style="list-style: none; padding: 0; margin: 0; display: flex; flex-direction: column; gap: 6px;"
          >
            {#each users.found as row (row.email)}
              <li>
                <button
                  class="user-item-btn"
                  class:active={users.selectedUserEmail === row.email}
                  onclick={() => users.selectUser($selectedInstance, row.email)}
                >
                  <div class="user-avatar">{row.email[0].toUpperCase()}</div>
                  <span class="user-email">{row.email}</span>
                  {#if row.abbreviation}
                    <span class="user-abbreviation" style="margin-left: 6px; font-size: 11px; opacity: 0.7;">{row.abbreviation}</span>
                  {/if}
                </button>
              </li>
            {/each}
          </ul>
          {#if users.found.length === 0}
            <p style="font-size: 12px; opacity: 0.7; margin: 0;">No user matches.</p>
          {/if}
        </DataState>
      </div>

      <!-- User Details & Form Body -->
      <div
        class="user-details-body"
        style="flex-grow: 1; padding-left: 4px; overflow-y: auto;"
      >
        {#if users.selectedUserEmail}
          <DataState
            loading={users.detailLoading}
            error={users.detailError}
            empty={!users.selectedUserDetails}
            emptyText="This user's details are not there."
            failedText="The user's details could not be loaded."
            onRetry={() => users.selectUser($selectedInstance, users.selectedUserEmail)}
          >
            <div
              class="details-header"
              style="display: flex; justify-content: space-between; align-items: center; margin-bottom: 16px;"
            >
              <h3 style="margin: 0; font-size: 16px;">User Profile</h3>
              <div class="header-actions" style="display: flex; gap: 8px;">
                <button class="btn btn-apply btn-sm" onclick={() => users.unlockUser($selectedInstance)}
                  >Unlock</button
                >
                <button
                  class="btn btn-apply btn-sm"
                  title="For a user who lost the phone"
                  onclick={() => onConfirmResetTwoFactor?.()}
                  >Reset 2FA</button
                >
                <button
                  class="btn btn-delete btn-sm"
                  onclick={() => onConfirmDeleteUser?.()}
                  >Delete</button
                >
              </div>
            </div>

            <form class="user-form" onsubmit={(e) => { e.preventDefault(); handleSubmit(); }}>
              <div class="form-row">
                <div class="form-group">
                  <label for="edit-firstname">First Name</label>
                  <input
                    id="edit-firstname"
                    type="text"
                    bind:value={editUserFirstname}
                    required
                  />
                </div>
                <div class="form-group">
                  <label for="edit-lastname">Last Name</label>
                  <input
                    id="edit-lastname"
                    type="text"
                    bind:value={editUserLastname}
                    required
                  />
                </div>
              </div>

              <div class="form-row">
                <div class="form-group">
                  <label for="edit-abbreviation">Abbreviation</label>
                  <input
                    id="edit-abbreviation"
                    type="text"
                    bind:value={editUserAbbreviation}
                    required
                  />
                </div>
                <div class="form-group">
                  <label for="edit-role">Role / Type</label>
                  <input
                    id="edit-role"
                    type="text"
                    value={users.selectedUserDetails.type || "Person"}
                    disabled
                    class="input-disabled"
                  />
                </div>
              </div>

              <div class="form-group">
                <label for="edit-password"
                  >New Password (leave empty to keep unchanged)</label
                >
                <input
                  id="edit-password"
                  type="password"
                  bind:value={editUserPassword}
                  placeholder="••••••••"
                />
              </div>

              <button
                type="submit"
                class="btn btn-save"
                style="margin-top: 8px;"
                disabled={$loading}
              >
                Save Changes
              </button>
            </form>
          </DataState>
        {:else}
          <div
            class="empty-state"
            style="height: 100%; display: flex; flex-direction: column; justify-content: center; align-items: center; opacity: 0.7;"
          >
            <svg
              viewBox="0 0 24 24"
              width="48"
              height="48"
              fill="none"
              stroke="currentColor"
              stroke-width="1.5"
              class="empty-icon"
              style="margin-bottom: 12px;"
            >
              <path
                d="M17 21v-2a4 4 0 00-4-4H5a4 4 0 00-4 4v2M9 11a4 4 0 100-8 4 4 0 000 8z"
              />
            </svg>
            <p>
              Select a user from the list to view or edit their profile details.
            </p>
          </div>
        {/if}
      </div>
    </div>
    </section>
  {/if}
</div>

<style>
  .user-stats th,
  .user-stats td {
    padding: 6px 8px;
    border-bottom: 1px solid var(--border-color);
  }
  .user-stats th {
    color: var(--text-muted);
    font-weight: 600;
  }
</style>
