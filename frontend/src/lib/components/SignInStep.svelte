<script>
  // One step of a sign-in guide: a folded part with its number, title and
  // state, and the server's text above the controls. guide: the guide's state;
  // scope: whose step it is; steps: the list it belongs to, now.
  import { STATE_SIGNS, STATE_WORDS } from "../state/sign-in-guide.svelte.js";

  let { guide, number, step, scope, steps, children } = $props();

  function toggled(event) {
    const now = event.currentTarget.open;
    if (now !== guide.isOpen(scope, steps, step.key)) guide.setOpen(scope, step.key, now);
  }
</script>

<details class="step" open={guide.isOpen(scope, steps, step.key)} ontoggle={toggled}>
  <summary>
    <span class="number" aria-hidden="true">{number}</span>
    <span class="step-title"><span class="visually-hidden">Step {number}: </span>{step.title}</span>
    <span class="state state-{step.state}"><span aria-hidden="true">{STATE_SIGNS[step.state]}</span> {STATE_WORDS[step.state]}</span>
  </summary>
  <div class="step-body">
    <p class="step-text">{step.text}</p>
    {@render children()}
  </div>
</details>

<style>
  .step { border: 1px solid var(--border-color); border-radius: var(--radius-md); background-color: var(--bg-primary); }
  .step > summary { display: flex; align-items: center; gap: 10px; padding: 12px 14px; }
  .step > summary::before { flex: none; margin-bottom: 0; }
  .number {
    flex: none;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 24px;
    height: 24px;
    border-radius: 50%;
    border: 1px solid var(--border-color);
    font-size: 13px;
    font-weight: 600;
  }
  .step-title { flex: 1; font-weight: 600; font-size: 14px; }
  .step-body { padding: 0 14px 14px 48px; display: flex; flex-direction: column; gap: 12px; }
  @media (max-width: 600px) {
    .step-body { padding-left: 14px; }
  }
</style>
