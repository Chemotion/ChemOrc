<script>
  import { onMount, untrack } from "svelte";
  import AskDialog from "./lib/components/AskDialog.svelte";
  import { fieldMessages } from "./lib/util/field-messages.js";
  import { createRecoverSite } from "./lib/state/recover-site.svelte.js";
  import { createOperationProgress } from "./lib/state/operation-progress.svelte.js";
  import { createOperationWatch } from "./lib/state/operation-watch.svelte.js";
  import Dialogs from "./lib/components/Dialogs.svelte";
  import BlockingOverlays from "./lib/components/BlockingOverlays.svelte";
  import { createLogsPage } from "./lib/state/logs-page.svelte.js";
  import { createHashLinks } from "./lib/state/hash-links.js";
  import { createAdminFollowUp } from "./lib/state/admin-follow-up.js";
  import { createInstanceSetup } from "./lib/state/instance-setup.svelte.js";
  import InstanceSetupNotice from "./lib/components/InstanceSetupNotice.svelte";
  import { readJSON } from "./lib/util/http-error.js";
  import GettingStartedView from "./lib/views/GettingStartedView.svelte";
  import InstanceView from "./lib/views/InstanceView.svelte";
  import BackupsPage from "./lib/views/BackupsPage.svelte";
  import ServicesPage from "./lib/views/ServicesPage.svelte";
  import UsersView from "./lib/views/UsersView.svelte";
  import HelpView from "./lib/views/HelpView.svelte";
  import Notices from "./lib/components/Notices.svelte";
  import LogsView from "./lib/views/LogsView.svelte";
  import TerminalView from "./lib/views/TerminalView.svelte";
  import WorkspaceExplorer from "./lib/components/WorkspaceExplorer.svelte";
  import PluginsView from "./lib/views/PluginsView.svelte";
  import Rail from "./lib/components/Rail.svelte";
  import AdvancedView from "./lib/views/AdvancedView.svelte";
  import { asking } from "./lib/state/ask.svelte.js";
  import AirgapView from "./lib/views/AirgapView.svelte";
  import {
    apiToken as storeApiToken,
    loggedOut as storeLoggedOut,
    workspaceFiles as storeWorkspaceFiles,
    workspaceFilesLoading as storeWorkspaceFilesLoading,
    loading as storeLoading,
    successMessage as storeSuccessMessage,
    errorMessage as storeErrorMessage,
    instances as storeInstances,
    selectedInstance as storeSelectedInstance,
    selectedInstanceStatus as storeSelectedInstanceStatus
  } from "./lib/state/app-state.js";
  import { createFeedback } from "./lib/state/feedback.svelte.js";
  import { createHostInfo } from "./lib/state/host-info.svelte.js";
  import { createCredentialsNotice } from "./lib/state/credentials-notice.svelte.js";
  import { createDialogs } from "./lib/state/dialogs.svelte.js";
  import { createCommandLog } from "./lib/state/command-log.svelte.js";
  import { createInstanceAreas } from "./lib/state/instance-areas.svelte.js";
  import { createSelectedInstance } from "./lib/state/selected-instance.svelte.js";
  import { createInstanceForms } from "./lib/state/instance-forms.svelte.js";
  import { createSettingsState } from "./lib/state/system-settings.svelte.js";
  import { createSystemToolsState } from "./lib/state/system-tools.svelte.js";
  import { createChemOrcUpdateState } from "./lib/state/chemorc-update.svelte.js";
  import { createOnboardingState } from "./lib/state/onboarding.svelte.js";
  import { createWorkspaceState } from "./lib/state/workspace.svelte.js";
  import { createUsersState } from "./lib/state/users.svelte.js";
  import { createInstanceActionsController } from "./lib/state/instance-actions.js";
  import { createBackupsState } from "./lib/state/backups.svelte.js";
  import { createServiceSwitches } from "./lib/state/service-switches.svelte.js";
  import { createSessionController } from "./lib/state/session.js";
  import { installPageFetch } from "./lib/util/page-fetch.js";
  import LoginGate from "./lib/components/LoginGate.svelte";

  const BACKEND_URL = ""; // using relative path because of Vite proxy configuration

  // API Token retrieval and fetch/websocket interception
  let apiToken = $state("");
  // "connected" | "reconnecting" | "logged-out" — see lib/state/session.js for the
  // transition rules. Kept as a local $state (not moved into session.js)
  // because App.svelte's own markup branches on it directly.
  let connectionState = $state("connected");
  // set once the first call was answered without a 401
  let dashboardStarted = $state(false);
  // why the page asks for a token again, when the address's own code failed
  let loginNotice = $state("");

  // Application State
  let instances = $state([]);

  const feedback = createFeedback();
  const { notify } = feedback;

  // The host: its details and the notices about it
  const host = createHostInfo({ backendUrl: BACKEND_URL, onRead: () => chemOrcUpdate.load() });
  const credentialsNotice = createCredentialsNotice({
    backendUrl: BACKEND_URL,
    host,
    notify,
    isLoggedOut: () => connectionState === "logged-out"
  });

  // UI theme (design shell's dark/light toggle). Both palettes ship in
  // design-tokens.css; the toggle stamps data-theme on <html>.
  let uiTheme = $state("dark");
  try {
    uiTheme = localStorage.getItem("chemorc-theme") || "dark";
  } catch (e) {
    /* no storage (SSR/tests): stay dark */
  }
  $effect(() => {
    if (typeof document !== "undefined") {
      document.documentElement.dataset.theme = uiTheme;
      try {
        localStorage.setItem("chemorc-theme", uiTheme);
      } catch (e) {
        /* ignore */
      }
    }
  });

  // Single-operation model: the backend runs one mutating operation at a time
  // (409 otherwise). While one runs, the whole interface is blocked by an
  // overlay (or by the execution-log modal for streaming operations).
  const operations = createOperationWatch({
    backendUrl: BACKEND_URL,
    onRemoteFinished: () => initDashboard(),
    onBackgroundJob: followJob
  });
  // what the operation the page waits for is doing
  const operationProgress = createOperationProgress({ backendUrl: BACKEND_URL });
  $effect(() => {
    if (!operations.running) return;
    operationProgress.start();
    return () => operationProgress.stop();
  });

  // Sync to global stores
  $effect(() => {
    $storeApiToken = apiToken;
  });
  $effect(() => {
    $storeLoggedOut = connectionState === "logged-out";
  });
  $effect(() => {
    $storeLoading = feedback.loading;
  });
  $effect(() => {
    $storeSuccessMessage = feedback.success;
  });
  $effect(() => {
    $storeErrorMessage = feedback.error;
  });
  $effect(() => {
    $storeInstances = instances;
  });
  $effect(() => {
    $storeSelectedInstance = selected.name;
  });
  $effect(() => {
    $storeSelectedInstanceStatus = selected.status;
  });

  // the admin accounts given with new instances
  const adminFollowUp = createAdminFollowUp({ backendUrl: BACKEND_URL, notify });

  // The download of the images of an instance just created, followed on its
  // own: when it ends the instance's status is read again.
  const instanceSetup = createInstanceSetup({
    backendUrl: BACKEND_URL,
    onAdminPending: adminFollowUp.noteAsked,
    onFinished: async (name, state, admin) => {
      await selected.fetchStatus(name);
      if (state !== "none") return; // a failed download: Retry
      // one asked for over the API can have been started with its setup
      const done = `The images of ${name} are downloaded${instanceSetup.start ? "" : "; it is ready to be started with Start"}.`;
      adminFollowUp.setupEnded(name, admin, done);
    }
  });
  $effect(() => {
    const name = selected.name;
    untrack(() => {
      instanceSetup.watch(name);
      serviceSwitches.reset(); // noted for the instance shown before
    });
  });

  // Navigation & Page State: the page of the rail that is shown (start, instance,
  // users, logs, terminal, workspace, plugins, advanced)
  let currentPage = $state("instance");

  const sessionController = createSessionController({
    backendUrl: BACKEND_URL,
    onTokenChange: (v) => (apiToken = v),
    onConnectionStateChange: (v) => {
      connectionState = v;
      if (v === "logged-out") clearSessionData();
    },
    getConnectionState: () => connectionState
  });

  // The session ended: the open dialogs close and what the signed-in pages
  // read is dropped, so none of it stays in memory or in the page behind the
  // login. The next login reads it all again (initDashboard).
  function clearSessionData() {
    asking.current?.answer(undefined);
    dialogs.closeAll();
    commandLog.reset();
    forms.reset();
    serviceSwitches.reset();
    areas.reset();
    recoverSite.close();
    settingsState.reset();
    backupsState.resetForLogout();
    systemToolsState.reset();
    chemOrcUpdate.reset();
    onboardingState.reset();
    instanceSetup.reset();
    adminFollowUp.reset();
    host.reset();
    logsPage.reset();
    operations.reset();
    feedback.clear();
    startPageChosen = false;
    workspaceState.reset();
    selected.leave();
    instances = [];
    dashboardStarted = false; // the next login starts the dashboard again
  }

  // Settings domain (reverse proxy, Dozzle, telemetry, cleanup) — state and
  // actions live in lib/state/system-settings.svelte.js; App only wires shared toast/loading
  // feedback through, since that infra is still owned here across all domains.
  const settingsState = createSettingsState({
    backendUrl: BACKEND_URL,
    onInstancesChanged: () => initDashboard(),
    isReady: () => dashboardStarted,
    notify
  });

  // Updating chemOrc itself (the footer's button)
  const chemOrcUpdate = createChemOrcUpdateState({ backendUrl: BACKEND_URL });

  // System tools (history of chemOrc's files, support bundle, parcels)
  const systemToolsState = createSystemToolsState({
    backendUrl: BACKEND_URL,
    onInstancesChanged: () => initDashboard(),
    notify: {
      ...notify,
      // the credentials file changed: its notice asks for a new copy
      setCredentials: (credentials) => host.patch({ credentials })
    }
  });

  // The "Getting started" page, there until the first instance exists
  const onboardingState = createOnboardingState({
    backendUrl: BACKEND_URL,
    notify,
    onAnswered: () => settingsState.fetchTools() // the sidebar's Tools
  });
  let showGettingStarted = $derived((instances.length === 0 || onboardingState.active) && onboardingState.visible);
  let startPageChosen = false;

  // chooseStartPage opens "Getting started" on the first load of an
  // installation without an instance, and leaves it once there is one.
  async function chooseStartPage() {
    if (instances.length > 0) {
      // the onboarding that made the instance goes on until it is finished
      if (currentPage === "start" && !onboardingState.active) currentPage = "instance";
    } else {
      await onboardingState.fetchOnboarding();
      if (!startPageChosen && onboardingState.visible) currentPage = "start";
    }
    startPageChosen = true;
  }

  // finishOnboarding leaves the "Getting started" page for the instance it made.
  function finishOnboarding() {
    onboardingState.finish();
    navigateTo("instance");
  }

  // createInstance makes the instance that the New instance dialog describes.
  function createInstance(form) {
    forms.fillNewInstance(form);
    // the first instance, made from the "Getting started" page: that page
    // goes on with the optional steps while the images are downloaded
    const onboarding = currentPage === "start" && instances.length === 0;
    if (onboarding) onboardingState.begin();
    instanceActions.createInstance().then(() => {
      if (onboarding && instances.length === 0) onboardingState.finish();
    });
  }

  // setUpProxy opens the Plugins page's Reverse Proxy form with the type
  // the onboarding chose.
  function setUpProxy(type) {
    settingsState.proxyType = type;
    navigateTo("plugins");
  }

  // the type of the console shown: 'shell', 'railsc', 'psql'
  let activeConsoleType = $state("shell");

  const workspaceState = createWorkspaceState({
    backendUrl: BACKEND_URL,
    notify
  });

  const usersState = createUsersState({
    backendUrl: BACKEND_URL,
    notify
  });

  // Rebuilding the instances of a whole site from backups (recover-site.svelte.js):
  // afterwards the list is read again and a rebuilt instance is selected
  const recoverSite = createRecoverSite({
    backendUrl: BACKEND_URL,
    afterRecovered: async (rebuilt) => {
      await initDashboard();
      if (rebuilt.length > 0 && instances.includes(rebuilt[0]) && selected.name !== rebuilt[0]) await selected.select(rebuilt[0]);
    }
  });

  const dialogs = createDialogs({ isLoading: () => feedback.loading, workspace: workspaceState, recoverSite });
  const areas = createInstanceAreas({ backendUrl: BACKEND_URL, notify, dialogs, getSelectedInstance: () => selected.name });
  const commandLog = createCommandLog({ dialogs, notify });
  const forms = createInstanceForms({
    dialogs,
    getSelectedInstance: () => selected.name,
    loadSnapshots: (stamp) => instanceActions.loadRestoreSnapshots(stamp)
  });

  // Instance lifecycle domain (start/stop/reset/create/remove, the restores,
  // duplicate/upgrade): lib/state/instance-actions.js
  const instanceActions = createInstanceActionsController({
    backendUrl: BACKEND_URL,
    notify: commandLog.notify,
    bindings: {
      getSelectedInstance: () => selected.name,
      setSelectedInstance: (v) => (selected.name = v),
      getSelectedInstanceStatus: () => selected.status,
      getCurrentPage: () => currentPage,
      noteAdminAsked: adminFollowUp.noteAsked,
      ...commandLog.bindings,
      ...forms.bindings
    },
    callbacks: {
      fetchInstanceStatus: (name) => selected.fetchStatus(name),
      initDashboard: () => initDashboard(),
      refreshInstances: () => refreshInstances(),
      watchSetup: (name) => instanceSetup.watch(name),
      afterStart: adminFollowUp.afterStart,
      fetchUsers: (name) => usersState.fetchUsers(name),
      resetUsersForInstanceSwitch: () => usersState.resetForInstanceSwitch(),
      // a snapshot was taken: the archives stay as they are
      refreshBackupsList: () => backupsState.fetchBackupsList({ keepMessages: true, kind: "snapshot" })
    }
  });

  // what was switched on the Services page and waits for a restart
  const serviceSwitches = createServiceSwitches({
    backendUrl: BACKEND_URL,
    notify,
    getInstance: () => selected.name,
    restart: () => instanceActions.performAction("restart")
  });

  // leaving goes on with what leaves the page shown, unless the user stays for
  // the services switched there.
  function leaving(go) {
    if (!serviceSwitches.pending) return go();
    return serviceSwitches.mayLeave().then((may) => may && go());
  }
  function warnBeforeUnload(event) {
    if (serviceSwitches.pending) event.preventDefault();
  }

  // Backup Manager domain — runes module; BackupsView (a runes child) reads
  // it directly, so unlike instance-actions.js above, this state can safely
  // live in the module itself. See backups.svelte.js's doc comment.
  const backupsState = createBackupsState({
    backendUrl: BACKEND_URL,
    notify,
    getSelectedInstance: () => selected.name,
    getCurrentPage: () => currentPage,
    onArchiveLocationChanged: () => selected.fetchStatus(selected.name),
    onPlaceChanged: () => systemToolsState.fetchKeptLogins()
  });

  const logsPage = createLogsPage({ openPage: () => navigateTo("logs") });
  const followHash = createHashLinks({
    isLoggedOut: () => connectionState === "logged-out",
    isInstance: (name) => name === selected.name || instances.includes(name),
    openBackups: () => navigateTo("backups"),
    openLogs: (target) => logsPage.openLinked(target, selected.name),
    setError: notify.setError
  });

  const selected = createSelectedInstance({
    backendUrl: BACKEND_URL,
    notify,
    areas,
    users: usersState,
    backups: backupsState,
    getCurrentPage: () => currentPage,
    refreshInstances,
    onSwitched: logsPage.followSelected // the Logs page too shows the new one
  });

  // Polling intervals
  let statusPollInterval;

  // Initialize. The onMount callback itself must not be async: Svelte only
  // runs a cleanup function returned synchronously, and an async callback
  // returns a Promise, so the poll interval was never cleared on unmount.
  let unmounted = false;
  // undoes the window.fetch wrapper installed by initialize() (page-fetch.js); without it
  // every mount (a test render, a hot reload) wrapped the previous wrapper
  let restoreFetch = () => {};
  onMount(() => {
    unmounted = false;
    initialize();
    const stopFieldMessages = fieldMessages();
    window.addEventListener("hashchange", followHash);
    return () => {
      window.removeEventListener("hashchange", followHash);
      unmounted = true;
      stopFieldMessages();
      feedback.stop();
      clearInterval(statusPollInterval);
      operations.stop();
      onboardingState.reset();
      instanceSetup.stop();
      adminFollowUp.reset();
      chemOrcUpdate.reset();
      restoreFetch();
    };
  });

  async function initialize() {
    // Try to read it from URL query parameter 'token'
    const urlParams = new URLSearchParams(window.location.search);
    const urlToken = urlParams.get("token");
    if (urlToken) {
      const exchanged = await sessionController.exchangeToken(urlToken);
      if (!exchanged) {
        const status = sessionController.exchangeStatus();
        if (sessionController.exchangeError()) loginNotice = sessionController.exchangeError();
        else if (status === 429) loginNotice = "Too many failed attempts from this address. Wait a little and try again.";
        else if (status !== 0) loginNotice = "The address's one-time code was not accepted. Enter the token the terminal shows.";
      }
      // Clean up the URL to hide the token
      const cleanUrl = window.location.pathname + window.location.hash;
      window.history.replaceState({}, document.title, cleanUrl);
    }

    if (unmounted) return;
    restoreFetch = installPageFetch({
      backendUrl: BACKEND_URL,
      session: sessionController,
      getToken: () => apiToken,
      getConnectionState: () => connectionState,
      operations,
      setError: notify.setError
    });

    await startDashboard();
    if (unmounted) return; // left while initialising: don't start polling

    statusPollInterval = setInterval(async () => {
      // pause polling while an operation runs — it would only queue behind
      // the single-operation gate and confuse the picture
      if (operations.running) return;
      if (connectionState === "connected") {
        if (selected.name) {
          await selected.fetchStatus(selected.name);
        }
        // keep the host-diagnostics footer live (parity with CLI `info --watch`)
        await host.fetchInfo();
      } else if (connectionState === "reconnecting") {
        await checkBackendConnection();
      }
    }, 10000);
  }

  // startDashboard reads the page for a session, at the start and after a
  // login, and looks for an operation that runs already.
  async function startDashboard() {
    await initDashboard();
    if (connectionState === "connected" && dashboardStarted) await operations.watch();
  }

  // followJob shows a background job of the server where it belongs. Its end
  // reads only what it changed, so what is open or typed on the page stays.
  function followJob(kind, name) {
    if (kind === "onboarding") onboardingState.fetchOnboarding();
    else if (kind === "admin") {
      adminFollowUp.noteAsked(name);
      adminFollowUp.afterStart(name);
    } else if (!(instanceSetup.active && instanceSetup.name === name)) instanceSetup.watch(name);
  }

  async function checkBackendConnection() {
    try {
      const res = await fetch(`${BACKEND_URL}/api/instances`);
      if (res.ok) {
        await initDashboard();
      }
    } catch (e) {
      // connectivity state itself is tracked centrally by the fetch wrapper
    }
  }

  // refreshInstances reads the instance list again, leaving everything else
  // (messages, the selection) as it is: after a creation failed or a switch
  // named an instance that isn't there, the picker must stop offering it.
  async function refreshInstances() {
    try {
      const res = await fetch(`${BACKEND_URL}/api/instances`);
      if (res.ok) {
        instances = (await readJSON(res)) || [];
        await chooseStartPage();
      }
    } catch (e) {
      // connectivity is tracked centrally by the fetch wrapper
    }
  }

  async function initDashboard() {
    notify.setLoading(true);
    feedback.clear();
    try {
      // Test connection & load instances
      const res = await fetch(`${BACKEND_URL}/api/instances`);
      // Not logged in: the other calls would all be refused too, and the
      // server counts each refusal against the address. The login gate takes
      // over; its login runs this again.
      if (res.status === 401) return;
      // rate-limited: the rest of the start-up reads would be refused too and
      // counted again
      if (res.status === 429) {
        feedback.error = "The server is limiting the requests from this address. Wait a little and reload the page.";
        return;
      }
      dashboardStarted = true;
      if (res.ok) {
        instances = (await readJSON(res)) || [];
        // the instance shown is gone (the last one was removed): nothing of it stays
        if (selected.name && !instances.includes(selected.name)) {
          selected.leave();
        }

        // Fetch selected instance name from backend
        const selRes = await fetch(
          `${BACKEND_URL}/api/instances/selected/name`,
        );
        let alreadyActive = false;
        let initial = "";
        if (selRes.ok) {
          const selData = await readJSON(selRes);
          initial = selData.selected;
          // the backend just told us this instance is already active — no
          // need to switch to it again
          alreadyActive = !!initial;
        } else if (instances.length > 0) {
          initial = instances[0];
        }

        // select sets the name once the backend switched
        if (initial) {
          await selected.select(initial, alreadyActive);
        }
      } else {
        feedback.error = "Failed to fetch instances from backend.";
      }

      await chooseStartPage();
      followHash();
      // the Instance page's installation block shows the kept logins
      if (currentPage === "instance") {
        systemToolsState.fetchKeptLogins();
      }
      settingsState.fetchTools(); // the sidebar's Tools
      // Load host info
      await host.fetchInfo();
      // Load workspace files
      await workspaceState.fetchWorkspaceFiles();
    } catch (e) {
      feedback.error =
        "Could not connect to the API server. Please make sure the backend server is running.";
      console.error(e);
    } finally {
      notify.setLoading(false);
    }
  }

  // Try again of an area of the Instance page
  function readAgain(area) {
    if (area === "status") selected.fetchStatus(selected.name);
    else areas.read[area]?.(selected.name);
  }

  // The Logs page stays readable while a start that waited long runs, which
  // is what the hint on the waiting screen points to.
  const logsWhileWaiting = $derived(currentPage === "logs" && Boolean(operationProgress.now.logsHint));

  // Escape closes the topmost open dialog
  function handleKeydown(event) {
    if (event.key !== "Escape") return;
    // logged out, only the login is on offer: nothing behind it is closed
    if (connectionState === "logged-out") return;
    dialogs.closeTop();
  }

  function navigateTo(page) {
    if (page === currentPage) openPage(page);
    else leaving(() => openPage(page));
  }

  function openPage(page) {
    currentPage = page;
    logsPage.pageOpened();
    feedback.clear();
    settingsState.fetchTools(); // the sidebar shows them on every page
    if (page === "start") {
      onboardingState.fetchOnboarding(); // a plugin may be set up meanwhile
    } else if (page === "backups") {
      if (selected.name) {
        backupsState.fetchBackupsList();
        backupsState.fetchBackupSchedule();
        backupsState.fetchBackupEncryption();
        backupsState.fetchPlaces();
        backupsState.fetchBackupRetention();
        backupsState.fetchAllInstancesSchedule();
      }
    } else if (page === "instance") {
      systemToolsState.fetchKeptLogins();
    } else if (page === "users") {
      if (selected.name && selected.status === "Up") {
        usersState.fetchUsers(selected.name);
      }
    } else if (page === "workspace") {
      workspaceState.fetchWorkspaceFiles();
    } else if (page === "airgap") {
      settingsState.fetchProxyStatus(); // says whether this installation is air-gapped
    } else if (page === "advanced") {
      settingsState.fetchStaleResources();
      settingsState.fetchTelemetry();
    }
    // the Logs page reads its logs itself when it opens; the Consoles page
    // embeds its own consoles (TerminalView), which keep running while
    // other pages are shown
  }
</script>

<svelte:window on:keydown={handleKeydown} on:beforeunload={warnBeforeUnload} />

<AskDialog />

<!-- logged out, the messages of the session are gone with it -->
{#if connectionState !== "logged-out"}
<Notices {feedback} {host} credentials={credentialsNotice} onOpenReference={logsPage.openReference} />
{/if}

<LoginGate session={sessionController} {connectionState} notice={loginNotice} onLogin={() => {
  loginNotice = "";
  startDashboard();
}} />

<BlockingOverlays
  updating={chemOrcUpdate.updating}
  {connectionState}
  {operations}
  progress={operationProgress.now}
  commandLogOpen={dialogs.open.commandLog}
  {logsWhileWaiting}
/>

<div class="app-shell">
  <Rail
    {currentPage}
    {showGettingStarted}
    selectedInstance={selected.name}
    {instances}
    onSelectInstance={(name) => leaving(() => selected.select(name))}
    onNewInstance={() => leaving(() => (dialogs.open.newInstance = true))}
    {settingsState}
    systemInfo={host.info}
    systemInfoError={host.error}
    {chemOrcUpdate}
    bind:uiTheme
    {navigateTo}
    fetchSystemInfo={host.fetchInfo}
    onLogout={() => leaving(() => sessionController.logout(apiToken))}
  />

  <!-- Main column: the scrollable content -->
  <div class="main-col">
  <main class="scroll-region">

    {#if currentPage !== 'start'}<InstanceSetupNotice setup={instanceSetup} />{/if}

    {#if currentPage === 'start'}
      <GettingStartedView
        onboarding={onboardingState}
        settings={settingsState}
        instanceName={instances.length > 0 ? selected.name : ""}
        setup={instanceSetup}
        onNewInstance={() => (dialogs.open.newInstance = true)}
        onSetUpProxy={setUpProxy}
        onRecoverSite={() => recoverSite.open()}
        onFinish={finishOnboarding}
      />
    {:else if currentPage === 'instance'}
      <InstanceView
        services={areas.services}
        envFile={areas.envFile}
        fetches={areas.fetches}
        on:retry={(e) => readAgain(e.detail.area)}
        privileges={areas.privileges}
        health={areas.health}
        networks={areas.networks}
        address={areas.address}
        addressRouting={areas.routing}
        proxyType={settingsState.proxyConfiguredType}
        tools={systemToolsState}
        on:newInstance={() => (dialogs.open.newInstance = true)}
        on:openBackups={() => navigateTo("backups")}
        on:performAction={(e) => instanceActions.performAction(e.detail.action)}
        on:pingInstance={() => instanceActions.pingInstance()}
        on:openServices={() => navigateTo("services")}
        on:setPrivileges={(e) => areas.setPrivileges(e.detail.level)}
        on:setNetworks={(e) => areas.setNetworks(e.detail.mode)}
        on:setAddress={(e) => areas.setAddress(e.detail.address)}
        on:setProxyRouting={(e) => areas.setProxyRouting(e.detail.routed)}
        on:openConfigEditor={(e) => areas.openFile(e.detail.name, e.detail.kind)}
        on:confirmDeleteConfig={(e) => areas.servicesConfigs.confirmDeleteConfig(e.detail.name)}
        on:openDuplicateModal={forms.openDuplicate}
        on:openRollbackModal={() => forms.openRestoreWizard()}
        on:openUpgradeModal={forms.openUpgrade}
        on:openPatchModal={() => (dialogs.open.patch = true)}
        on:resetVolumeConfirm={forms.openReset}
        on:removeInstanceConfirm={forms.openRemove}
      />
    {:else if currentPage === 'backups'}
      <BackupsPage
        backups={backupsState}
        onOpenRestoreBackupModal={forms.openRestoreBackup}
        onOpenRecoverSite={() => recoverSite.open()}
        onExecuteRestoreArchive={forms.openRestoreWizard}
        onRestoreSnapshot={(stamp) => forms.openRestoreWizard("", null, stamp)}
        onTriggerPortionBackup={(type) => instanceActions.triggerPortionBackup(type)}
        onNewInstance={() => (dialogs.open.newInstance = true)}
      />
    {:else if currentPage === 'services'}
      <ServicesPage
        switches={serviceSwitches}
        configs={areas.configs}
        fileRevision={areas.fileRevision}
        onchanged={() => areas.read.services(selected.name)}
        onopenlogs={(service) => logsPage.openService(service)}
        oneditconfig={(config) => areas.openFile(config.name, config.kind)}
        onrestoreconfig={(config) => areas.servicesConfigs.confirmDeleteConfig(config.name)}
        onNewInstance={() => (dialogs.open.newInstance = true)}
      />
    {:else if currentPage === 'users'}
      <UsersView
        users={usersState}
        statusLoading={!areas.fetches.status}
        onOpenNewUserModal={() => (dialogs.open.newUser = true)}
        onConfirmDeleteUser={() => (dialogs.open.deleteUser = true)}
        onConfirmResetTwoFactor={() => (dialogs.open.resetTwoFactor = true)}
        onNewInstance={() => (dialogs.open.newInstance = true)}
      />
    {:else if currentPage === 'logs'}
      <LogsView
        selectedInstance={logsPage.instance || selected.name}
        services={logsPage.servicesOf(areas.services)}
        {BACKEND_URL}
        bind:service={logsPage.service}
        bind:reference={logsPage.reference}
        onNewInstance={() => (dialogs.open.newInstance = true)}
      />
    {:else if currentPage === 'workspace'}
      <WorkspaceExplorer
        workspaceFiles={$storeWorkspaceFiles}
        workspaceFilesLoading={$storeWorkspaceFilesLoading}
        {BACKEND_URL}
        loading={feedback.loading}
        on:uploadStart={() => {
          notify.setLoading(true);
          feedback.clear();
        }}
        on:uploadSuccess={(e) => {
          notify.setLoading(false);
          feedback.success = e.detail.message;
          workspaceState.fetchWorkspaceFiles();
        }}
        on:uploadError={(e) => {
          notify.setLoading(false);
          if (e.detail.error) feedback.error = e.detail.error;
        }}
        on:openFile={(e) => {
          workspaceState.openWorkspaceFile(e.detail.path);
        }}
        on:retry={() => workspaceState.fetchWorkspaceFiles()}
      />
    {:else if currentPage === 'plugins'}
      <PluginsView settings={settingsState} certificateWarnings={host.info?.certificateWarnings ?? []} />
    {:else if currentPage === 'airgap'}
      <AirgapView settings={settingsState} tools={systemToolsState} />
    {:else if currentPage === 'help'}
      <HelpView tools={systemToolsState} instanceNames={instances} />
    {:else if currentPage === 'advanced'}
      <AdvancedView settings={settingsState} tools={systemToolsState} />
    {/if}
    <!-- always mounted: leaving the Consoles page hides its consoles but
         doesn't end them -->
    <TerminalView
      bind:activeConsoleType
      {BACKEND_URL}
      visible={currentPage === 'terminal'}
      loggedOut={connectionState === "logged-out"}
      onNewInstance={() => (dialogs.open.newInstance = true)}
    />
  </main>
  </div>
</div>

<Dialogs
  backendUrl={BACKEND_URL}
  {dialogs}
  {feedback}
  {commandLog}
  commandLogHidden={logsWhileWaiting}
  {operationProgress}
  {forms}
  {selected}
  {areas}
  {instanceActions}
  users={usersState}
  workspace={workspaceState}
  {recoverSite}
  {host}
  proxyType={settingsState.proxyConfiguredType}
  onCreateInstance={createInstance}
/>
