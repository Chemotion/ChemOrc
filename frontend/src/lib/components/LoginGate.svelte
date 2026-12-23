<script>
  import { modal } from "../util/modal.js";
  let { session, connectionState, onLogin, notice = "" } = $props();

  let tokenInput = $state("");
  let submitting = $state(false);
  let error = $state("");

  // Tokens are four hyphen-joined words (e.g. "acid-zoom-crane-jolt"); typing
  // or pasting them with spaces instead of hyphens is the natural mistake, so
  // normalize as the user types rather than rejecting the input.
  function handleInput(e) {
    tokenInput = e.target.value.replace(/ /g, "-");
  }

  async function handleSubmit(e) {
    e.preventDefault();
    if (!tokenInput.trim() || submitting) return;
    submitting = true;
    error = "";
    const ok = await session.exchangeToken(tokenInput.trim());
    submitting = false;
    if (ok) {
      tokenInput = "";
      onLogin?.();
    } else {
      error = session.exchangeError?.() ||
        (session.exchangeStatus?.() === 429
          ? "Too many failed attempts from this address. Wait a little and try again."
          : "Invalid or expired token.");
    }
  }
</script>

{#if connectionState === "logged-out"}
  <div class="login-gate-backdrop">
    <div class="modal-card login-gate-card" use:modal>
      <div class="modal-header">
        <h2>Log In</h2>
      </div>
      <form class="login-gate-body" onsubmit={handleSubmit}>
        <p>Enter your four-word access token to continue.</p>
        <input
          type="text"
          class="login-gate-input"
          value={tokenInput}
          oninput={handleInput}
          placeholder="word-word-word-word"
          autocomplete="off"
          autocapitalize="off"
          spellcheck="false"
          disabled={submitting}
        />
        {#if error || notice}
          <p class="login-gate-error">{error || notice}</p>
        {/if}
        <button type="submit" class="btn btn-start" disabled={submitting || !tokenInput.trim()}>
          {submitting ? "Logging in..." : "Log In"}
        </button>
      </form>
    </div>
  </div>
{/if}

<style>
  .login-gate-backdrop {
    position: fixed;
    inset: 0;
    z-index: 2000;
    display: flex;
    align-items: center;
    justify-content: center;
    background-color: rgba(10, 12, 18, 0.92);
    backdrop-filter: grayscale(1) blur(3px);
  }

  .login-gate-card {
    max-width: 420px;
    width: 90%;
  }

  .login-gate-body {
    display: flex;
    flex-direction: column;
    gap: 12px;
    padding: 24px;
  }

  .login-gate-body p {
    margin: 0;
    font-size: 14px;
    color: var(--text-muted, #a0aec0);
  }

  .login-gate-input {
    width: 100%;
    padding: 10px 12px;
    border-radius: 6px;
    background: var(--bg-tertiary, #2d3748);
    border: 1px solid var(--border-color, #4a5568);
    color: var(--text-color, #fff);
    font-family: monospace;
    font-size: 15px;
    text-align: center;
  }

  .login-gate-error {
    color: var(--color-danger, #e53e3e) !important;
    font-size: 13px !important;
  }
</style>
