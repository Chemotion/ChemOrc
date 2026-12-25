<script>
  import StepNumber from "../StepNumber.svelte";
  import { errorText, readAnswer } from "../../util/http-error.js";
  import { modal } from "../../util/modal.js";
  import ComposeSourcePicker from "../ComposeSourcePicker.svelte";
  import AddressField from "../AddressField.svelte";
  import { ADDRESS_PREFIX } from "../../util/address-check.js";
  import { apiFetch } from "../../state/api.js";

  let {
    show = false,
    loading = false,
    // the address of an instance reached only from this machine, as the server
    // names it (system info); with web access off the form sends no address and
    // the server uses it
    localAddress = "",
    // the admin account every new ELN comes with ({email}, as the
    // server names it): the admin account asked for here must differ from it
    defaultAdmin = { email: "" },
    // the type of chemOrc's reverse proxy when one is configured, else "": the
    // form then asks whether the instance goes through it
    proxyType = "",
    onclose,
    oncreate
  } = $props();

  let newInstanceName = $state("");
  let newInstanceAddress = $state(ADDRESS_PREFIX);
  let newInstanceAddressOk = $state(false);
  // on: the instance gets the web address typed below; off: this machine only
  let webAccess = $state(true);
  // the address typed has a public host name (the server's check says so):
  // only such an address goes through the reverse proxy
  let addressPublic = $state(false);
  // through the reverse proxy (default), or at its own port
  let throughProxy = $state(true);
  let newInstancePort = $state("");
  // the compose file ("use"): from ComposeSourcePicker, "embedded" by default
  let newInstanceUse = $state("embedded");
  // the extra options: the optional services (all installed unless unticked)
  let optionalServices = $state.raw([]);
  let skipped = $state.raw({});
  let optionalLoaded = false;
  let optionalLoading = $state(false);
  let optionalError = $state("");
  // the ELN's admin account instead of the default one, set up after the
  // instance's first start from the dashboard; all empty: the default one
  // stays (the Users page then offers to secure it)
  let adminEmail = $state("");
  let adminFirstname = $state("");
  let adminLastname = $state("");
  let adminPassword = $state("");

  async function loadOptionalServices() {
    optionalError = "";
    optionalLoading = true;
    try {
      const res = await apiFetch("/api/system/optional-services");
      const data = await readAnswer(res);
      if (!res.ok) {
        optionalError = errorText(data, `The request failed (HTTP ${res.status}).`);
        return;
      }
      optionalServices = data || [];
      optionalLoaded = true; // a failed read is tried again on the next opening
    } catch (e) {
      optionalError = e.message;
    } finally {
      optionalLoading = false;
    }
  }

  // read when the extra options are first opened
  function extrasToggled(e) {
    if (e.currentTarget.open && !optionalLoaded) loadOptionalServices();
  }

  // closed: the next opening starts empty
  $effect.pre(() => {
    if (show) return;
    newInstanceName = "";
    newInstanceAddress = ADDRESS_PREFIX;
    webAccess = true;
    throughProxy = true;
    newInstancePort = "";
    newInstanceUse = "embedded";
    skipped = {};
    adminEmail = "";
    adminFirstname = "";
    adminLastname = "";
    adminPassword = "";
    optionalLoaded = false; // read again when next opened (also after a new session)
  });

  let addressReady = $derived(!webAccess || newInstanceAddressOk);
  let proxyApplies = $derived(!!proxyType && webAccess && addressPublic);
  // the numbers of the form's steps: the proxy's only when it is shown
  let steps = $derived(proxyType ? { name: 1, proxy: 2, admin: 3, extra: 4 } : { name: 1, proxy: 0, admin: 2, extra: 3 });

  // the admin account is used when anything of it is typed; then it must be
  // complete, as the Users page's card checks it
  let adminGiven = $derived([adminEmail, adminFirstname, adminLastname, adminPassword].some((v) => v.trim() !== ""));
  let adminProblem = $derived(
    !adminGiven
      ? ""
      : !/^[^\s@]+@[^\s@]+$/.test(adminEmail.trim())
        ? "Give a valid e-mail address."
        : adminEmail.trim().toLowerCase() === (defaultAdmin?.email || "").toLowerCase()
          ? "Give an e-mail address other than the default one."
          : adminFirstname.trim() === "" || adminLastname.trim() === ""
            ? "Give the first and the last name."
            : adminPassword === ""
              ? "Give a password."
              : ""
  );

  function handleSubmit() {
    if (loading || !newInstanceName.trim() || !addressReady || adminProblem) return;
    oncreate?.({
      admin: adminGiven
        ? {
            email: adminEmail.trim(),
            firstname: adminFirstname.trim(),
            lastname: adminLastname.trim(),
            password: adminPassword
          }
        : null,
      name: newInstanceName.trim(),
      address: webAccess ? newInstanceAddress.trim() : "",
      port: newInstancePort,
      use: newInstanceUse,
      skipServices: optionalServices.filter((svc) => skipped[svc.name]).map((svc) => svc.name),
      proxy: !(proxyApplies && !throughProxy)
    });
  }

  function handleClose() {
    onclose?.();
  }
</script>

{#if show}
  <div class="modal-backdrop">
    <div class="modal-card" use:modal>
      <div class="modal-header">
        <h2>Configure New Instance</h2>
        {#if !loading}
          <button
            class="modal-close" aria-label="Close dialog"
            onclick={handleClose}>&times;</button
          >
        {/if}
      </div>
      <form
        onsubmit={(e) => {
          e.preventDefault();
          handleSubmit();
        }}
      >
        <div class="modal-body">
          <section class="step" aria-labelledby="new-inst-step-name">
            <h3 id="new-inst-step-name" class="step-title"><StepNumber n={steps.name} />Name and address</h3>
            <div class="form-group">
              <label for="new-inst-name">Instance Name</label>
              <input
                id="new-inst-name"
                type="text"
                bind:value={newInstanceName}
                placeholder="e.g. production-eln"
                required
              />
            </div>
            <div class="form-group">
              <div class="address-label">
                <label for="new-inst-addr">{webAccess ? "Web Access Address" : "Local Access Address"}</label>
                <label class="switch" title="Off: the instance is reached only from this machine">
                  <input id="new-inst-web-access" type="checkbox" bind:checked={webAccess} aria-label="Web access" />
                  <span class="slider"></span>
                </label>
              </div>
              {#if webAccess}
                <AddressField
                  id="new-inst-addr"
                  bind:value={newInstanceAddress}
                  bind:valid={newInstanceAddressOk}
                  bind:publicHost={addressPublic}
                  placeholder="e.g. https://eln.example.org"
                  required
                />
              {:else}
                <input id="new-inst-addr" type="text" value={localAddress} placeholder="this machine only" disabled />
              {/if}
            </div>
          </section>
          {#if proxyType}
            <section class="step" aria-labelledby="new-inst-step-proxy" data-testid="new-inst-proxy">
              <h3 id="new-inst-step-proxy" class="step-title"><StepNumber n={steps.proxy} />Reverse proxy</h3>
              {#if proxyApplies}
                <label class="check">
                  <input type="checkbox" bind:checked={throughProxy} />
                  <span>Reach it through the reverse proxy ({proxyType})</span>
                </label>
                <p class="hint">{throughProxy ? "The proxy serves it at its host name." : "Off: it is reached at its own port, at the address above."}</p>
              {:else}
                <p class="hint">Only an address with a public host name of its own goes through the proxy; this instance is reached at its own port.</p>
              {/if}
            </section>
          {/if}
          <section class="step">
            <details class="admin-account">
              <summary class="step-title"><StepNumber n={steps.admin} />Admin account (optional)</summary>
              <p class="hint">
                Replaces the default admin{defaultAdmin?.email ? ` (${defaultAdmin.email}, publicly known password)` : ""} after your first Start here; kept only in this dashboard's memory until then, so a restart of the dashboard loses it (the Users page then offers to secure the account).
              </p>
              <div class="admin-grid">
                <div class="form-group wide">
                  <label for="new-inst-admin-email">Admin e-mail address</label>
                  <input id="new-inst-admin-email" type="email" bind:value={adminEmail} autocomplete="off" />
                </div>
                <div class="form-group">
                  <label for="new-inst-admin-firstname">Admin first name</label>
                  <input id="new-inst-admin-firstname" type="text" bind:value={adminFirstname} autocomplete="off" />
                </div>
                <div class="form-group">
                  <label for="new-inst-admin-lastname">Admin last name</label>
                  <input id="new-inst-admin-lastname" type="text" bind:value={adminLastname} autocomplete="off" />
                </div>
                <div class="form-group wide">
                  <label for="new-inst-admin-password">Admin password</label>
                  <input id="new-inst-admin-password" type="password" bind:value={adminPassword} autocomplete="new-password" />
                </div>
              </div>
              {#if adminProblem}<p class="hint admin-problem" role="status">{adminProblem}</p>{/if}
            </details>
          </section>
          <section class="step">
          <details class="extra-options" ontoggle={extrasToggled}>
            <summary class="step-title"><StepNumber n={steps.extra} />Extra options</summary>
            <ComposeSourcePicker purpose="new" bind:value={newInstanceUse} />
            <div class="form-group">
              <label for="new-inst-port">Port</label>
              <input
                id="new-inst-port"
                type="number"
                bind:value={newInstancePort}
                placeholder="a free one is picked when empty"
                min="1"
                max="65535"
              />
            </div>
            <fieldset class="form-group optional-services">
              <legend>Optional services</legend>
              <p class="hint">The ELN, its worker and its database are always installed. Services you untick are not installed and their images are not downloaded; you can switch them on later under Services.</p>
              {#if optionalError}
                <p class="hint" role="alert">
                  <span class="danger-text">The optional services could not be listed: {optionalError}</span>
                  <button type="button" class="btn btn-neutral btn-sm" onclick={loadOptionalServices}>Try again</button>
                </p>
              {:else if optionalLoading}
                <p class="hint" role="status" aria-live="polite">Loading…</p>
              {/if}
              {#each optionalServices as svc (svc.name)}
                <label class="check">
                  <input type="checkbox" checked={!skipped[svc.name]} onchange={(e) => (skipped = { ...skipped, [svc.name]: !e.currentTarget.checked })} />
                  <span><strong>{svc.name}</strong> &ndash; {svc.purpose}</span>
                </label>
              {/each}
            </fieldset>
          </details>
          </section>
        </div>
        <div class="modal-footer">
          <button
            type="button"
            class="btn btn-neutral"
            onclick={handleClose}>Cancel</button
          >
          <button type="submit" class="btn btn-start" disabled={loading || !addressReady || !!adminProblem}
            >Create</button
          >
        </div>
      </form>
    </div>
  </div>
{/if}

<style>
  .step {
    border-top: 1px solid var(--border-color);
    padding-top: 8px;
    margin-top: 8px;
  }
  .step:first-of-type {
    border-top: 0;
    margin-top: 0;
    padding-top: 0;
  }
  .step-title {
    display: flex;
    align-items: center;
    gap: 10px;
    margin: 0 0 6px;
    font: 600 15px var(--font-body);
    color: var(--dc-ink);
  }
  .admin-grid {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 0 12px;
  }
  .admin-grid .wide {
    grid-column: 1 / -1;
  }
  .address-label {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
  }
  .step :global(.form-group) {
    margin-bottom: 12px;
  }
  summary.step-title {
    cursor: pointer;
  }
  .hint,
  .extra-options :global(.compose-source-help) {
    font-size: 12px;
    color: var(--text-secondary);
    margin: 0 0 8px;
  }
  .optional-services {
    border: 0;
    padding: 0;
    margin: 0;
  }
  /* as the labels of the fields above it (.form-group label) */
  .optional-services legend {
    padding: 0;
    margin-bottom: 6px;
    font-size: 13px;
    font-weight: 500;
    color: var(--text-muted);
  }
  .check {
    display: flex;
    gap: 8px;
    align-items: flex-start;
    margin: 4px 0;
    font-size: 13px;
  }
</style>
