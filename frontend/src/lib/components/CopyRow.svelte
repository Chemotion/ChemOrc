<script>
  // A value of a list to hand on, with a button that copies it. `what` names
  // it for the button and for what is said after copying.
  let { label, value, what, copy } = $props();
</script>

<dt>{label}</dt>
<dd class="copy-row">
  <code>{value}</code>
  <button type="button" class="btn btn-sm btn-neutral" aria-label={"Copy " + what} onclick={() => copy(value, what)}>Copy</button>
</dd>
