<script>
  import { modal } from "../../util/modal.js";
  import { createEventDispatcher } from "svelte";

  const dispatch = createEventDispatcher();

  export let show = false;
  export let loading = false;

  let newUserEmail = "";
  let newUserFirstname = "";
  let newUserLastname = "";
  let newUserAbbreviation = "";
  let newUserPassword = "";
  let newUserType = "Person";

  // closed: nothing typed stays, the password least of all
  $: if (!show) {
    newUserEmail = "";
    newUserFirstname = "";
    newUserLastname = "";
    newUserAbbreviation = "";
    newUserPassword = "";
    newUserType = "Person";
  }

  function handleSubmit() {
    if (!newUserEmail.trim() || !newUserPassword) return;
    dispatch("create", {
      email: newUserEmail.trim(),
      firstname: newUserFirstname.trim(),
      lastname: newUserLastname.trim(),
      abbreviation: newUserAbbreviation.trim(),
      type: newUserType,
      password: newUserPassword
    });
  }

  function handleClose() {
    dispatch("close");
  }
</script>

{#if show}
  <div class="modal-backdrop">
    <div class="modal-card" use:modal>
      <div class="modal-header">
        <h2>Register New Account</h2>
        <button class="modal-close" aria-label="Close dialog" on:click={handleClose}>&times;</button>
      </div>
      <form on:submit|preventDefault={handleSubmit}>
        <div class="modal-body">
          <div class="form-group">
            <label for="new-user-email">Email Address</label>
            <input
              id="new-user-email"
              type="email"
              bind:value={newUserEmail}
              placeholder="user@example.org"
              required
            />
          </div>
          <div class="form-row">
            <div class="form-group">
              <label for="new-user-first">First Name</label>
              <input
                id="new-user-first"
                type="text"
                bind:value={newUserFirstname}
                placeholder="John"
                required
              />
            </div>
            <div class="form-group">
              <label for="new-user-last">Last Name</label>
              <input
                id="new-user-last"
                type="text"
                bind:value={newUserLastname}
                placeholder="Doe"
                required
              />
            </div>
          </div>
          <div class="form-row">
            <div class="form-group">
              <label for="new-user-abbrev">Abbreviation</label>
              <input
                id="new-user-abbrev"
                type="text"
                bind:value={newUserAbbreviation}
                placeholder="JD"
                required
              />
            </div>
            <div class="form-group">
              <label for="new-user-type">Account Type</label>
              <select id="new-user-type" bind:value={newUserType}>
                <option value="Person">Person (Default)</option>
                <option value="Admin">Admin</option>
              </select>
            </div>
          </div>
          <div class="form-group">
            <label for="new-user-pass">Password</label>
            <input
              id="new-user-pass"
              type="password"
              bind:value={newUserPassword}
              placeholder="••••••••"
              required
            />
          </div>
        </div>
        <div class="modal-footer">
          <button
            type="button"
            class="btn btn-neutral"
            on:click={handleClose}>Cancel</button
          >
          <button type="submit" class="btn btn-save" disabled={loading}
            >Create Account</button
          >
        </div>
      </form>
    </div>
  </div>
{/if}
