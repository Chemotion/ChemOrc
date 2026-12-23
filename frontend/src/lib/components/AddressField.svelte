<script>
  // A text field for a web address that checks it while it is typed: after
  // a pause of ADDRESS_CHECK_DELAY_MS the server's check runs and the reason
  // shows under the field when the address is invalid. `valid` tells the
  // form: true when the newest text passed (or the check could not be made),
  // false when it was refused, empty, or only the prefix so far, and while
  // the newest text is being checked.
  import { ADDRESS_CHECK_DELAY_MS, addressUntouched, askAddress } from "../util/address-check.js";

  let {
    id,
    value = $bindable(),
    valid = $bindable(false),
    reason = $bindable(""),
    // the newest checked text has a host name the reverse proxy can route
    publicHost = $bindable(false),
    placeholder = "",
    disabled = false,
    required = false,
    // the address in use now: not checked again (changing it to itself is no change)
    current = "",
    ariaLabel = undefined,
    class: className = ""
  } = $props();

  let timer;
  let run = 0;
  let controller = null;

  // a newer text, or the field going away, ends the pause and the request
  // that is on its way: its answer must not reach the form
  function cancel() {
    run += 1;
    clearTimeout(timer);
    controller?.abort();
    controller = null;
  }

  $effect(() => {
    const text = value;
    cancel();
    const mine = run;
    reason = "";
    valid = false;
    publicHost = false;
    if (addressUntouched(text) || (current && text.trim() === current)) return cancel;
    timer = setTimeout(async () => {
      controller = new AbortController();
      const answer = await askAddress(text.trim(), controller.signal);
      if (mine !== run) return;
      valid = answer.ok;
      reason = answer.reason;
      publicHost = answer.ok && answer.publicHost;
    }, ADDRESS_CHECK_DELAY_MS);
    return cancel;
  });
</script>

<input
  {id}
  class={className}
  type="text"
  bind:value
  {placeholder}
  {disabled}
  {required}
  aria-label={ariaLabel}
  aria-invalid={reason ? "true" : undefined}
  aria-describedby={reason ? `${id}-reason` : undefined}
  autocomplete="off"
  spellcheck="false"
/>
{#if reason}
  <span id="{id}-reason" class="danger-text" role="alert" style="font-size: 12px;">{reason}</span>
{/if}
