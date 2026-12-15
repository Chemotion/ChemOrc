<script>
  // The support bundle (`system maintain support-bundle`).
  let { tools } = $props();
</script>

<!-- Support bundle (system maintain support-bundle) -->
<div class="panel" style="padding: 20px;" data-testid="support-bundle-panel">
  <div class="panel-header" style="margin-bottom: 16px; border-bottom: 1px solid var(--border-color, #2d3748); padding-bottom: 10px; display: flex; justify-content: space-between; align-items: center;">
    <h3 style="margin: 0; font-size: 18px; font-weight: 600;">Support Bundle</h3>
  </div>
  <p style="font-size: 14px; margin-top: 0; color: var(--text-muted, #a0aec0);">
    One archive with what someone helping with a problem needs: chemOrc's log and configuration, each instance's
    compose files, the last lines of each container's log, Docker's information, the free disk space and the proxy's
    configuration. Passwords, tokens and keys are replaced. Look through it before you share it.
  </p>
  <label class="check top" style="margin-bottom: 12px;">
    <input type="checkbox" aria-label="Include the ELN's own log files" bind:checked={tools.supportBundlePII} />
    <span>
      Also include the last lines of the ELN's own log files. They hold your users' personal data (names, e-mail and IP
      addresses, what they did): share the bundle only as your data-protection rules allow.
    </span>
  </label>
  <a class="btn btn-neutral" href={tools.supportBundleHref()} download>Download the Support Bundle</a>
</div>
