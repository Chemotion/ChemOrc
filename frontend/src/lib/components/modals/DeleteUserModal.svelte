<script>
  import { modal } from "../../util/modal.js";

  let {
    selectedInstance,
    showDeleteUserConfirmModal = $bindable(),
    usersState,
  } = $props();
</script>

<!-- 5. Delete User Confirm Modal -->
{#if showDeleteUserConfirmModal}
  <div class="modal-backdrop">
    <div class="modal-card modal-danger" use:modal>
      <div class="modal-header">
        <h2>Confirm Delete</h2>
        <button
          class="modal-close" aria-label="Close dialog"
          on:click={() => (showDeleteUserConfirmModal = false)}>&times;</button
        >
      </div>
      <div class="modal-body">
        <p>
          Are you sure you want to permanently delete user <strong
            >{usersState.selectedUser.email}</strong
          >{#if usersState.selectedUser.name || usersState.selectedUser.abbreviation}
            ({[usersState.selectedUser.name, usersState.selectedUser.abbreviation && "abbreviation " + usersState.selectedUser.abbreviation].filter(Boolean).join(", ")}){/if}?
        </p>
        <p class="warning-text">
          This action is irreversible and will delete the user account from the
          instance database.
        </p>
      </div>
      <div class="modal-footer">
        <button
          type="button"
          class="btn btn-neutral"
          on:click={() => (showDeleteUserConfirmModal = false)}>Cancel</button
        >
        <button
          type="button"
          class="btn btn-delete"
          on:click={() => {
            showDeleteUserConfirmModal = false;
            usersState.deleteUser(selectedInstance);
          }}
          >Delete User</button
        >
      </div>
    </div>
  </div>
{/if}
