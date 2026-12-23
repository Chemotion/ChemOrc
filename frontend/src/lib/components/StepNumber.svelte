<script>
  // The number of a step on a page whose steps run in order.
  let { n } = $props();
</script>

<span class="step-number" title={`Step ${n}`}>{n}</span>

<style>
  .step-number {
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
</style>
