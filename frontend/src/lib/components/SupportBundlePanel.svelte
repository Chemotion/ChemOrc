<script>
  // The support bundle (`system maintain support-bundle`).
  import InfoTip from "./InfoTip.svelte";

  // instanceNames: the bundle covers every instance, so the sentence about
  // personal data names them all
  let { tools, instanceNames = [] } = $props();

  const INCLUDED =
    "Always included: chemOrc's log and configuration, each instance's compose files, the last lines of each container's log, Docker's information, the free disk space and the configuration of the proxy and the dashboards. Passwords, tokens and keys are replaced.";
</script>

<!-- Support bundle (system maintain support-bundle) -->
<div class="panel" style="padding: 20px;" data-testid="support-bundle-panel">
  <div class="panel-header" style="margin-bottom: 16px; border-bottom: 1px solid var(--border-color, #2d3748); padding-bottom: 10px; display: flex; justify-content: space-between; align-items: center;">
    <h3 style="margin: 0; font-size: 18px; font-weight: 600;">Support Bundle</h3>
  </div>
  <p class="bundle-lede">
    One archive for whoever helps with a problem. Look through it before you share it.
    <InfoTip text={INCLUDED} label="what the support bundle includes" />
  </p>
  <label class="check top" style="margin-bottom: 12px;">
    <input type="checkbox" aria-label="Include the ELN's own log files" bind:checked={tools.supportBundlePII} />
    <span data-testid="support-bundle-pii">
      Also include the last lines of the {instanceNames.length === 0 ? "ELN" : instanceNames.length === 1 ? "instance " : "instances "}<!--
      -->{#each instanceNames as name, i (name)}{i === 0 ? "" : i === instanceNames.length - 1 ? " and " : ", "}<em>{name}</em>{/each}'s own
      log files (from the ELN container). This is <strong>highly advisable</strong>. However, they hold your users'
      personal data (names, e-mail and IP addresses, what they did): share the bundle only as your data-protection rules
      allow.
    </span>
  </label>
  <a class="btn btn-neutral" href={tools.supportBundleHref()} download>Download the Support Bundle</a>
</div>

<style>
  .bundle-lede {
    margin-top: 0;
    font-size: 14px;
    color: var(--text-muted, #a0aec0);
  }
</style>
