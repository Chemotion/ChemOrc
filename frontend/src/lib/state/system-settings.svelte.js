// System-global Settings domain (reverse proxy, the web tools, stale
// Docker resource cleanup) extracted out of App.svelte's monolithic script.
// Owns its own reactive state via runes; toast/loading feedback is still
// routed back through the caller's `notify` callbacks since that messaging
// infra is shared across every domain and is owned by feedback.svelte.js.
import { ask } from "./ask.svelte.js";
import { reportError, errorText, streamResult, readJSON } from "../util/http-error.js";
import { restartInstance } from "../util/restart-instance.js";
import { createLoad } from "./load-state.svelte.js";
import { createWebTool } from "./web-tool.svelte.js";
import { createProxyCertificate } from "./proxy-certificate.svelte.js";
import { createShibbolethGuide } from "./shibboleth-guide.svelte.js";
import { createOidcGuide } from "./oidc-guide.svelte.js";
import { apiFetch, getJSON, instancePath, sendJSON, serverUrl } from "./api.js";

// onInstancesChanged runs after a change of the instances (a removal): the
// dashboard reads the list and the selection again.
// isReady: false until the page knows it is logged in; the cards that read
// themselves when shown wait for it (a read before the login would only be
// refused, and counted against the address).
export function createSettingsState({ notify, onInstancesChanged, isReady = () => true }) {
  let proxyStatus = $state("Unknown");
  let proxyType = $state("nginx");
  let proxyHttpPort = $state(80);
  let proxyHttpsPort = $state(443);
  // Traefik's dashboard port: empty keeps the one it has, else the next free one is taken
  let proxyDashboardPort = $state("");
  let proxyDashboardDefaultPort = $state(0);
  let proxySSLType = $state("none");
  // Prefilled with the address given before, if any (proxy status); there
  // is no default. The two texts explain what Let's Encrypt needs, the same
  // as in the CLI.
  let proxySSLEmail = $state("");
  const proxyCertificate = createProxyCertificate();
  let letsEncryptEmailHelp = $state("");
  let letsEncryptHostHelp = $state("");
  let customCertificateHelp = $state("");
  // the form starts from what is configured; what was typed since then, or
  // chosen in the onboarding, isn't overwritten by a later status
  let proxyFormLoaded = false;
  // RSA size of the SP key: the choices and the default come from the proxy
  // status; an existing key is kept whatever is chosen
  // the instances whose public address (PUBLIC_URL) the last configure made
  // the proxy's (from the configure response); running ones need a restart
  let proxiedInstances = $state([]);
  let restartInstances = $state([]);
  // what may keep an instance from a trusted certificate (same response)
  let proxyWarnings = $state([]);
  // from /api/system/proxy/status (core.Airgapped()): Shibboleth needs an
  // image built from downloaded packages, so it isn't offered then
  let airgapped = $state(false);
  // where the dashboard's server serves Traefik's dashboard (from the proxy
  // status; "" unless Traefik is the configured proxy)
  let traefikDashboardPath = $state("");
  // the type of the configured proxy ("" while there is none); it decides
  // which types the form offers
  let proxyConfiguredType = $state("");
  // what containers of your own need for Traefik: {network, label,
  // otherContainers}; null unless Traefik is the configured proxy
  let traefikShared = $state(null);
  // the proxy was removed and these instances keep its address until restarted
  let proxyRemovedRestart = $state(false);
  // the containers that are not chemOrc's and use Traefik, when Stop or
  // Remove waits for the typed word: {action: "stop"|"remove", names}
  let otherContainersAsk = $state(null);

  // The plugins that are web tools.
  const dozzle = createWebTool({ notify, name: "dozzle", title: "Dozzle", settings: { scopeChemOrc: true } });
  const goaccess = createWebTool({ notify, name: "goaccess", title: "Network Dashboard", settings: { anonymize: true } });
  const glances = createWebTool({ notify, name: "glances", title: "System Dashboard" });

  let staleResources = $state([]);
  const staleLoad = createLoad();
  let staleLoaded = $state(false);

  // Image cleanup (the CLI's `system maintain cleanup`): the
  // candidates from /api/system/cleanup/images; this
  // installation's are selected at first, the others not. Removal sends the
  // IDs selected, never "all".
  let imageCleanup = $state(null);
  let selectedImages = $state([]);
  const imagesLoad = createLoad();

  // Retired instances: the instances a restore replaced, from
  // /api/system/cleanup/retired, with the space removing each frees. Their
  // backups are kept when one is removed.
  let retiredCleanup = $state(null);
  const retiredLoad = createLoad();

  // Telemetry (the CLI's `system telemetry`): the state and the exact report
  // that would be sent, both from /api/system/telemetry.
  let telemetry = $state(null);
  let telemetryPreview = $state(null);
  let telemetryPrivacyUrl = $state("");
  const telemetryLoad = createLoad();
  let telemetryLoaded = $state(false);
  // The mailing list (the CLI's `system telemetry register`): only offered
  // when an address can be sent; the address typed is kept in the form only.
  let registerAvailable = $state(false);
  let registerEmail = $state("");

  const shibbolethGuide = createShibbolethGuide({
    notify,
    noteRestartInstances: (names) => {
      restartInstances = [...new Set([...restartInstances, ...names])];
      proxyRemovedRestart = false;
    },
    onProxyChanged: () => fetchProxyStatus()
  });

  const oidcGuide = createOidcGuide({ notify });

  let configuredProxyType = ""; // the proxy type of the last read
  const proxyLoad = createLoad();
  function fetchProxyStatus() {
    return proxyLoad.load(
      () => getJSON("/api/system/proxy/status"),
      (data) => {
        proxyStatus = data.status || "Unknown";
        airgapped = data.airgapped === true;
        // the form follows the server when it is first read, and again when
        // the server's proxy type changed (the Shibboleth guide turns Nginx
        // into Apache); otherwise what the user typed stays
        if (data.configured && (!proxyFormLoaded || data.configured.proxyType !== configuredProxyType)) {
          const c = data.configured;
          configuredProxyType = c.proxyType;
          proxyType = c.proxyType;
          proxyHttpPort = c.httpPort;
          if (c.httpsPort) proxyHttpsPort = c.httpsPort;
          proxyDashboardPort = c.dashboardPort || "";
          proxySSLType = c.sslType;
        }
        if (!data.configured) configuredProxyType = "";
        proxyConfiguredType = data.configured?.proxyType || "";
        traefikShared = proxyConfiguredType === "traefik" && data.shared ? { network: data.shared.network || "", label: data.shared.label || "", otherContainers: data.shared.otherContainers || [] } : null;
        proxyFormLoaded = true;
        proxyCertificate.current = data.certificate || null;
        traefikDashboardPath = data.dashboardPath || "";
        proxyDashboardDefaultPort = data.dashboardDefaultPort || 0;
        if (data.sslEmail && !proxySSLEmail) proxySSLEmail = data.sslEmail;
        letsEncryptEmailHelp = data.letsEncryptEmailHelp || "";
        letsEncryptHostHelp = data.letsEncryptHostHelp || "";
        customCertificateHelp = data.customCertificateHelp || "";
      }
    );
  }

  async function startProxy() {
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    try {
      const res = await apiFetch("/api/system/proxy/start", { method: "POST" });
      if (res.ok) {
        notify.setSuccess("Proxy started successfully");
        await fetchProxyStatus();
      } else {
        const data = await readJSON(res);
        reportError(res, data, notify.setError, "Failed to start proxy");
        if (data.wentBack) await fetchProxyStatus();
      }
    } catch (e) {
      notify.setError(e.message);
    } finally {
      notify.setLoading(false);
    }
  }

  // stopProxy stops the proxy. While containers that are not chemOrc's use
  // Traefik the server answers 409 with their names: the typed confirmation
  // is asked, and the request is repeated with force.
  async function stopProxy(force = false) {
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    try {
      const res = await apiFetch("/api/system/proxy/stop", force ? forceRequest : { method: "POST" });
      if (res.ok) {
        notify.setSuccess("Proxy stopped successfully");
        await fetchProxyStatus();
      } else {
        const data = await readJSON(res);
        if (!askOtherContainers("stop", res, data)) reportError(res, data, notify.setError, "Failed to stop proxy");
      }
    } catch (e) {
      notify.setError(e.message);
    } finally {
      notify.setLoading(false);
    }
  }

  const forceRequest = { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ force: true }) };

  // askOtherContainers: whether the answer is the 409 that asks for the
  // typed confirmation (and then it is asked).
  function askOtherContainers(action, res, data) {
    if (res.status !== 409 || data?.confirm !== "otherContainers") return false;
    otherContainersAsk = { action, names: Array.isArray(data.otherContainers) ? data.otherContainers : [] };
    return true;
  }

  // confirmOtherContainers repeats the request the user was asked about,
  // with force; cancelOtherContainers changes nothing.
  async function confirmOtherContainers() {
    const pending = otherContainersAsk;
    otherContainersAsk = null;
    if (!pending) return;
    if (pending.action === "stop") await stopProxy(true);
    else await removeProxy(true);
  }

  function cancelOtherContainers() {
    otherContainersAsk = null;
  }

  // removeProxy takes the proxy away (the CLI's `system plugins proxy
  // remove`) after the question; the instances that keep its address until
  // restarted are offered the restart like after a change of the type.
  async function removeProxy(force = false) {
    if (!force && !(await ask(
      "Take the reverse proxy away? The proxy stops and its folder is kept aside, with its certificates. Each instance gets its own address back once it is restarted. The Network Dashboard stops.",
      { action: "Remove Proxy", role: "delete", title: "Remove the Proxy" }
    ))) return;
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    try {
      const res = await apiFetch("/api/system/proxy/remove", force ? forceRequest : { method: "POST" });
      const data = await readJSON(res);
      if (res.ok) {
        proxiedInstances = [];
        proxyWarnings = [];
        restartInstances = Array.isArray(data.restartInstances) ? data.restartInstances : [];
        proxyRemovedRestart = restartInstances.length > 0;
        notify.setSuccess("The reverse proxy is gone; its folder is kept aside, with its certificates");
        await fetchProxyStatus();
        // the Network Dashboard stops with the proxy
        goaccess.fetchStatus();
      } else if (!askOtherContainers("remove", res, data)) {
        reportError(res, data, notify.setError, "Failed to remove the proxy");
      }
    } catch (e) {
      notify.setError(e.message);
    } finally {
      notify.setLoading(false);
    }
  }

  async function saveProxyConfig() {
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    proxiedInstances = [];
    proxyWarnings = [];
    try {
      const res = await sendJSON("/api/system/proxy/configure", "POST", {
        proxyType,
        httpPort: parseInt(proxyHttpPort) || 80,
        httpsPort: parseInt(proxyHttpsPort) || 443,
        dashboardPort: proxyType === "traefik" ? parseInt(proxyDashboardPort) || 0 : 0,
        ssl: proxySSLType !== "none",
        sslType: proxySSLType,
        sslEmail: proxySSLEmail,
        ...(proxySSLType === "custom" && proxyCertificate.chosen ? { certificate: proxyCertificate.body() } : {})
      });
      if (res.ok) {
        const data = await readJSON(res);
        proxyCertificate.clear();
        proxiedInstances = Array.isArray(data.proxiedInstances) ? data.proxiedInstances : [];
        // those of an earlier change that were not restarted still need it
        const toRestart = Array.isArray(data.restartInstances) ? data.restartInstances : [];
        if (toRestart.length > 0) {
          restartInstances = [...new Set([...restartInstances, ...toRestart])];
          proxyRemovedRestart = false;
          shibbolethGuide.noteProxyChange();
        }
        proxyWarnings = Array.isArray(data.warnings) ? data.warnings : [];
        notify.setSuccess(data.restarted ? "Proxy configuration saved, and the proxy restarted with it" : "Proxy configuration saved successfully");
        await fetchProxyStatus();
      } else {
        const data = await readJSON(res);
        reportError(res, data, notify.setError, "Failed to configure proxy");
        if (data.wentBack) await fetchProxyStatus();
      }
    } catch (e) {
      notify.setError(e.message);
    } finally {
      notify.setLoading(false);
    }
  }

  // restartRoutedInstances restarts, one after the other, the instances that
  // the proxy can't reach since it is new or of another type, as the CLI offers after
  // configure. Each one that came back leaves the list; a failure ends it, so
  // the button stays for the rest.
  async function restartRoutedInstances() {
    const names = [...restartInstances];
    if (names.length === 0) return;
    const question = `Restart ${names.join(", ")}? Each one is unavailable for a few minutes, and users who are working in it are interrupted.`;
    if (!(await ask(question, { action: "Restart", role: "stop", title: "Restart the Instances" }))) return;
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    let failed = "";
    let done = "";
    try {
      for (const name of names) {
        const failure = await restartInstance(name);
        if (failure) {
          failed = failure;
          break;
        }
        restartInstances = restartInstances.filter((n) => n !== name);
      }
      if (!failed) done = `Restarted ${names.join(", ")}`;
    } catch (e) {
      failed = e.message;
    } finally {
      notify.setLoading(false);
    }
    // reading the dashboard again clears the messages: say what happened after
    await onInstancesChanged?.();
    if (failed) notify.setError(failed);
    else if (done) notify.setSuccess(done);
  }

  function fetchStaleResources() {
    return staleLoad.load(
      () => getJSON("/api/system/cleanup/stale"),
      (data) => {
        staleResources = data ?? [];
        staleLoaded = true;
      }
    );
  }

  // scanStale: the one Scan of the cleanup's stale Docker resources, which
  // reads the containers, volumes and networks and the unused images. Each
  // reports its own failure.
  function scanStale() {
    return Promise.all([fetchStaleResources(), fetchImageCandidates()]);
  }

  // staleSummary: what a prune removes, named for the confirmation.
  function staleSummary(list) {
    const count = (type) => list.filter((r) => r.Type === type).length;
    const parts = [];
    const containers = count("container");
    const volumes = count("volume");
    const networks = count("network");
    if (containers) parts.push(`${containers} container${containers === 1 ? "" : "s"}`);
    if (volumes) parts.push(`${volumes} volume${volumes === 1 ? "" : "s"} (their data is deleted and cannot be restored)`);
    if (networks) parts.push(`${networks} network${networks === 1 ? "" : "s"}`);
    return parts.join(", ");
  }

  async function pruneStaleResources() {
    const shown = staleResources;
    if (!(await ask(`Remove ${staleSummary(shown)}? Nothing else is touched.`, { action: "Remove", role: "delete", title: "Remove Stale Resources" }))) return;
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    try {
      const res = await apiFetch("/api/system/cleanup/prune", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        // only what was shown: a resource that became stale since is not removed
        body: JSON.stringify({ ids: shown.map((r) => r.ID) })
      });
      const data = await readJSON(res);
      if (res.ok) {
        notify.setSuccess(data.message || "Stale resources pruned successfully");
        await fetchStaleResources();
      } else {
        reportError(res, data, notify.setError, "Failed to prune stale resources");
      }
    } catch (e) {
      notify.setError(e.message);
    } finally {
      notify.setLoading(false);
    }
  }

  function fetchImageCandidates() {
    return imagesLoad.load(
      () => getJSON("/api/system/cleanup/images"),
      (data) => {
        imageCleanup = data;
        selectedImages = (data.tracked || []).map((c) => c.id);
      }
    );
  }

  function fetchRetiredInstances() {
    return retiredLoad.load(
      () => getJSON("/api/system/cleanup/retired"),
      (data) => {
        retiredCleanup = data;
      }
    );
  }

  async function removeRetiredInstance(givenName) {
    if (!(await ask(`Remove the retired instance ${givenName}? Its backups are kept.`, { action: "Remove", role: "delete", title: "Remove Retired Instance" }))) return;
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    try {
      const res = await apiFetch(`${instancePath(givenName)}?force=true`, { method: "DELETE" });
      if (res.ok) {
        // the removal is a stream: its result is the closing status line
        const result = streamResult(await res.text());
        if (result && result.status === "success") {
          if (onInstancesChanged) await onInstancesChanged();
          notify.setSuccess(`Removed the retired instance ${givenName}.`);
        } else {
          notify.setError(
            result ? errorText({ cancelled: result.cancelled, error: result.message }, `Failed to remove ${givenName}`) : `The removal of ${givenName} ended without a result; check the log.`
          );
        }
      } else {
        reportError(res, await readJSON(res), notify.setError, `Failed to remove ${givenName}`);
      }
    } catch (e) {
      notify.setError(e.message);
    } finally {
      notify.setLoading(false);
    }
    await fetchRetiredInstances();
  }

  function toggleImage(id) {
    selectedImages = selectedImages.includes(id) ? selectedImages.filter((x) => x !== id) : [...selectedImages, id];
  }

  // untrackedSelected: how many selected images this installation didn't use.
  function untrackedSelected() {
    const untracked = (imageCleanup?.untracked || []).map((c) => c.id);
    return selectedImages.filter((id) => untracked.includes(id)).length;
  }

  // The warning before the final yes when an image this installation didn't
  // use is selected (the CLI's wording); "" when there is none.
  function imageWarning() {
    const n = untrackedSelected();
    if (n === 0) return "";
    return `${n} of these were not used by this installation — another chemOrc folder or chemCLI on this computer may need them and would download them again; no container uses them now.`;
  }

  async function removeSelectedImages() {
    const ids = [...selectedImages];
    if (ids.length === 0) return;
    const warning = imageWarning();
    const question = `Remove ${ids.length} image(s)?` + (warning ? `\n\n${warning}` : "");
    if (!(await ask(question, { action: "Remove", role: "delete", title: "Remove Images" }))) return;
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    try {
      const res = await sendJSON("/api/system/cleanup/images/remove", "POST", { ids });
      const data = await readJSON(res);
      if (res.ok) {
        const failed = (data.removed || []).filter((r) => r.error).length;
        const done = (data.removed || []).length - failed;
        notify.setSuccess(`Removed ${done} image(s)` + (failed ? `; ${failed} not removed (see chem_orc.log)` : ""));
        await fetchImageCandidates();
      } else {
        reportError(res, data, notify.setError, "Failed to remove the images");
      }
    } catch (e) {
      notify.setError(e.message);
    } finally {
      notify.setLoading(false);
    }
  }

  function fetchTelemetry() {
    return telemetryLoad.load(
      () => getJSON("/api/system/telemetry"),
      (data) => {
        telemetry = data.state || null;
        telemetryPreview = data.preview || null;
        telemetryPrivacyUrl = data.privacyUrl || "";
        registerAvailable = data.registerAvailable === true;
        telemetryLoaded = true;
      }
    );
  }

  async function setTelemetry(action, success, failure) {
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    try {
      const res = await apiFetch(`/api/system/telemetry/${action}`, { method: "POST" });
      const data = await readJSON(res);
      if (res.ok) {
        notify.setSuccess(success(data));
        await fetchTelemetry();
      } else {
        reportError(res, data, notify.setError, failure);
      }
    } catch (e) {
      notify.setError(e.message);
    } finally {
      notify.setLoading(false);
    }
  }

  function enableTelemetry() {
    return setTelemetry("enable", () => "Telemetry is on", "Failed to enable telemetry");
  }

  function disableTelemetry() {
    return setTelemetry(
      "disable",
      (data) =>
        data.noticeDelivered
          ? "Telemetry is off; the withdrawal notice was delivered"
          : "Telemetry is off; the withdrawal notice could not be delivered",
      "Failed to disable telemetry"
    );
  }

  // registerForMailingList sends the address in the form, alone; a failed
  // delivery is said, not thrown. The form is emptied once it was sent.
  async function registerForMailingList() {
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    try {
      const res = await sendJSON("/api/system/telemetry/register", "POST", { email: registerEmail.trim() });
      const data = await readJSON(res);
      if (!res.ok) {
        reportError(res, data, notify.setError, "Failed to register for the mailing list");
      } else if (data.sent) {
        registerEmail = "";
        notify.setSuccess("Thank you. The address was sent; it will be added to the Chemotion ELN mailing list");
      } else if (data.dryRun) {
        notify.setSuccess("Dry run: the address would be sent; nothing was sent");
      } else {
        notify.setError("The address could not be sent; please try again later");
      }
    } catch (e) {
      notify.setError(e.message);
    } finally {
      notify.setLoading(false);
    }
  }

  function fetchWebTools() {
    dozzle.fetchStatus();
    goaccess.fetchStatus();
    glances.fetchStatus();
  }

  // what the sidebar's Tools and the Plugins page show
  function fetchTools() {
    fetchProxyStatus();
    fetchWebTools();
  }

  function fetchAll() {
    fetchTools();
    fetchStaleResources();
    fetchTelemetry();
  }

  // reset drops what the signed-in session typed or read that is private:
  // reset: the session ended; nothing read or typed here stays, and the next
  // login reads it all again
  function reset() {
    for (const load of [proxyLoad, staleLoad, imagesLoad, retiredLoad, telemetryLoad]) load.reset();
    for (const tool of [dozzle, goaccess, glances]) tool.reset();
    proxyStatus = "Unknown";
    proxyType = "nginx";
    proxyHttpPort = 80;
    proxyHttpsPort = 443;
    proxyDashboardPort = "";
    proxyDashboardDefaultPort = 0;
    proxySSLType = "none";
    proxySSLEmail = "";
    proxiedInstances = [];
    restartInstances = [];
    proxyWarnings = [];
    airgapped = false;
    traefikDashboardPath = "";
    proxyConfiguredType = "";
    configuredProxyType = "";
    traefikShared = null;
    proxyRemovedRestart = false;
    staleResources = [];
    staleLoaded = false;
    imageCleanup = null;
    selectedImages = [];
    retiredCleanup = null;
    telemetry = null;
    telemetryPreview = null;
    telemetryLoaded = false;
    registerAvailable = false;
    proxyCertificate.clear();
    shibbolethGuide.forget();
    oidcGuide.forget();
    proxyFormLoaded = false;
    otherContainersAsk = null;
    registerEmail = "";
  }

  return {
    reset,
    get proxyStatus() {
      return proxyStatus;
    },
    get proxyType() {
      return proxyType;
    },
    set proxyType(v) {
      proxyType = v;
    },
    get proxyHttpPort() {
      return proxyHttpPort;
    },
    set proxyHttpPort(v) {
      proxyHttpPort = v;
    },
    get proxyHttpsPort() {
      return proxyHttpsPort;
    },
    set proxyHttpsPort(v) {
      proxyHttpsPort = v;
    },
    get proxyDashboardPort() {
      return proxyDashboardPort;
    },
    set proxyDashboardPort(v) {
      proxyDashboardPort = v;
    },
    get proxyDashboardDefaultPort() {
      return proxyDashboardDefaultPort;
    },
    get proxySSLType() {
      return proxySSLType;
    },
    set proxySSLType(v) {
      proxySSLType = v;
    },
    get letsEncryptEmailHelp() {
      return letsEncryptEmailHelp;
    },
    get letsEncryptHostHelp() {
      return letsEncryptHostHelp;
    },
    get customCertificateHelp() {
      return customCertificateHelp;
    },
    get proxyWarnings() {
      return proxyWarnings;
    },
    proxyCertificate,
    get proxySSLEmail() {
      return proxySSLEmail;
    },
    set proxySSLEmail(v) {
      proxySSLEmail = v;
    },
    get airgapped() {
      return airgapped;
    },
    get proxiedInstances() {
      return proxiedInstances;
    },
    get restartInstances() {
      return restartInstances;
    },
    // the instances the guided Shibboleth setup found to restart (the proxy
    // became another type); restartRoutedInstances restarts them
    noteRestartInstances(names) {
      restartInstances = names;
      proxyRemovedRestart = false;
    },
    get proxyRemovedRestart() {
      return proxyRemovedRestart;
    },
    get proxyConfigured() {
      return proxyConfiguredType !== "";
    },
    // the type of the configured proxy, "" when none is
    get proxyConfiguredType() {
      return proxyConfiguredType;
    },
    // the types the form may switch to from the configured one: no proxy
    // yet, any; nginx, any (Traefik and Apache replace it); Traefik and
    // Apache, only themselves (remove the proxy first)
    get proxyTypeChoices() {
      return proxyConfiguredType === "traefik" || proxyConfiguredType === "apache" ? [proxyConfiguredType] : ["nginx", "traefik", "apache"];
    },
    get traefikShared() {
      return traefikShared;
    },
    get otherContainersAsk() {
      return otherContainersAsk;
    },
    confirmOtherContainers,
    cancelOtherContainers,
    removeProxy,
    get shibbolethGuide() {
      return shibbolethGuide;
    },
    get oidcGuide() {
      return oidcGuide;
    },
    dozzle,
    goaccess,
    glances,
    // The link to Traefik's dashboard while Traefik is the configured proxy.
    get traefikDashboardUrl() {
      return traefikDashboardPath ? serverUrl(traefikDashboardPath) : "";
    },
    get staleResources() {
      return staleResources;
    },
    get staleLoaded() {
      return staleLoaded;
    },
    get ready() {
      return isReady();
    },
    get telemetryLoaded() {
      return telemetryLoaded;
    },
    get proxyLoading() {
      return proxyLoad.loading;
    },
    get proxyError() {
      return proxyLoad.error;
    },
    get loadingStale() {
      return staleLoad.loading;
    },
    get staleError() {
      return staleLoad.error;
    },
    get retiredCleanup() {
      return retiredCleanup;
    },
    get loadingRetired() {
      return retiredLoad.loading;
    },
    get retiredError() {
      return retiredLoad.error;
    },
    fetchRetiredInstances,
    removeRetiredInstance,
    get imageCleanup() {
      return imageCleanup;
    },
    get selectedImages() {
      return selectedImages;
    },
    get loadingImages() {
      return imagesLoad.loading;
    },
    get imagesError() {
      return imagesLoad.error;
    },
    get telemetry() {
      return telemetry;
    },
    get telemetryPreview() {
      return telemetryPreview;
    },
    get telemetryPrivacyUrl() {
      return telemetryPrivacyUrl;
    },
    get loadingTelemetry() {
      return telemetryLoad.loading;
    },
    get telemetryError() {
      return telemetryLoad.error;
    },
    get registerAvailable() {
      return registerAvailable;
    },
    get registerEmail() {
      return registerEmail;
    },
    set registerEmail(v) {
      registerEmail = v;
    },
    fetchAll,
    fetchProxyStatus,
    startProxy,
    stopProxy,
    saveProxyConfig,
    restartRoutedInstances,
    fetchTools,
    fetchStaleResources,
    pruneStaleResources,
    fetchImageCandidates,
    scanStale,
    toggleImage,
    imageWarning,
    removeSelectedImages,
    fetchTelemetry,
    enableTelemetry,
    disableTelemetry,
    registerForMailingList
  };
}
