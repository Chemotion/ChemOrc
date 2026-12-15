<script>
  import { modal } from "../../util/modal.js";

  let {
    selectedInstance,
    showResetTwoFactorModal = $bindable(),
    usersState,
  } = $props();
</script>

<!-- Reset Two-Factor Sign-in Confirm Modal -->
{#if showResetTwoFactorModal}
  <div class="modal-backdrop">
    <div class="modal-card" use:modal>
      <div class="modal-header">
        <h2>Reset two-factor sign-in</h2>
        <button
          class="modal-close" aria-label="Close dialog"
          on:click={() => (showResetTwoFactorModal = false)}>&times;</button
        >
      </div>
      <div class="modal-body">
        <p>
          Switch off two-factor sign-in of <strong
            >{usersState.selectedUser.email}</strong
          >{#if usersState.selectedUser.name || usersState.selectedUser.abbreviation}
            ({[usersState.selectedUser.name, usersState.selectedUser.abbreviation && "abbreviation " + usersState.selectedUser.abbreviation].filter(Boolean).join(", ")}){/if}?
        </p>
        <p class="warning-text">
          First make sure the request really comes from that person: call
          them, or see them.
        </p>
        <p>
          The user then signs in with the password only, and can turn
          two-factor sign-in on again in the profile. The password does not
          change, and neither do API tokens or open sessions. If the phone
          was stolen rather than lost, change the password as well.
        </p>
      </div>
      <div class="modal-footer">
        <button
          type="button"
          class="btn btn-neutral"
          on:click={() => (showResetTwoFactorModal = false)}>Cancel</button
        >
        <button
          type="button"
          class="btn btn-apply"
          on:click={() => {
            showResetTwoFactorModal = false;
            usersState.resetTwoFactor(selectedInstance);
          }}
          >Reset two-factor sign-in</button
        >
      </div>
    </div>
  </div>
{/if}
