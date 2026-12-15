<script>
  import { onMount } from "svelte";
  import AskDialog from "./lib/components/AskDialog.svelte";
  import { fieldMessages } from "./lib/util/field-messages.js";
  import ConfigEditorModal from "./lib/components/modals/ConfigEditorModal.svelte";
  import PatchModal from "./lib/components/modals/PatchModal.svelte";
  import ServicesPanel from "./lib/components/ServicesPanel.svelte";
  import WorkspaceFileModal from "./lib/components/modals/WorkspaceFileModal.svelte";
  import NewInstanceModal from "./lib/components/modals/NewInstanceModal.svelte";
  import NewUserModal from "./lib/components/modals/NewUserModal.svelte";
  import RecoverSiteModal from "./lib/components/modals/RecoverSiteModal.svelte";
  import { createRecoverSite } from "./lib/state/recover-site.svelte.js";
  import { nextLoadingCount } from "./lib/util/loading.js";
  import { CANCEL_PULL_PATH, createOperationProgress } from "./lib/state/operation-progress.svelte.js";
  import OperationProgress from "./lib/components/OperationProgress.svelte";
  import { errorText, isBusyAnswer } from "./lib/util/http-error.js";
  import GettingStartedView from "./lib/views/GettingStartedView.svelte";
  import InstanceView from "./lib/views/InstanceView.svelte";
  import UsersView from "./lib/views/UsersView.svelte";
  import ErrorText from "./lib/components/ErrorText.svelte";
  import LogsView from "./lib/views/LogsView.svelte";
  import TerminalView from "./lib/views/TerminalView.svelte";
  import WorkspaceExplorer from "./lib/components/WorkspaceExplorer.svelte";
  import PluginsView from "./lib/views/PluginsView.svelte";
  import Rail from "./lib/components/Rail.svelte";
  import CommandLogModal from "./lib/components/modals/CommandLogModal.svelte";
  import ResetConfirmModal from "./lib/components/modals/ResetConfirmModal.svelte";
  import RemoveInstanceModal from "./lib/components/modals/RemoveInstanceModal.svelte";
  import ResetTwoFactorModal from "./lib/components/modals/ResetTwoFactorModal.svelte";
  import DeleteUserModal from "./lib/components/modals/DeleteUserModal.svelte";
  import ConfigDeleteModal from "./lib/components/modals/ConfigDeleteModal.svelte";
  import ConfigRestartModal from "./lib/components/modals/ConfigRestartModal.svelte";
  import PrivilegesRestartModal from "./lib/components/modals/PrivilegesRestartModal.svelte";
  import AddressRestartModal from "./lib/components/modals/AddressRestartModal.svelte";
  import NetworksRestartModal from "./lib/components/modals/NetworksRestartModal.svelte";
  import DuplicateInstanceModal from "./lib/components/modals/DuplicateInstanceModal.svelte";
  import RestoreWizardModal from "./lib/components/modals/RestoreWizardModal.svelte";
  import UpgradeInstanceModal from "./lib/components/modals/UpgradeInstanceModal.svelte";
  import RestoreBackupModal from "./lib/components/modals/RestoreBackupModal.svelte";
  import AdvancedView from "./lib/views/AdvancedView.svelte";
  import {
    apiToken as storeApiToken,
    workspaceFiles as storeWorkspaceFiles,
    workspaceFilesLoading as storeWorkspaceFilesLoading,
    loading as storeLoading,
    successMessage as storeSuccessMessage,
    errorMessage as storeErrorMessage,
    instances as storeInstances,
    selectedInstance as storeSelectedInstance,
    selectedInstanceStatus as storeSelectedInstanceStatus,
    selectedInstanceUpgradeRequired as storeSelectedInstanceUpgradeRequired,
    selectedInstanceRetired as storeSelectedInstanceRetired,
    selectedInstanceBackupFreshness as storeSelectedInstanceBackupFreshness,
    selectedInstancePatchFeed as storeSelectedInstancePatchFeed
  } from "./lib/state/app-state.js";
  import { createSettingsState } from "./lib/state/system-settings.svelte.js";
  import { createSystemToolsState } from "./lib/state/system-tools.svelte.js";
  import { createOnboardingState } from "./lib/state/onboarding.svelte.js";
  import { createWorkspaceState } from "./lib/state/workspace.svelte.js";
  import { createUsersState } from "./lib/state/users.svelte.js";
  import { createServicesConfigsController, buildServiceConfigRows, configKindForFilename } from "./lib/state/services-configs.js";
  import { createPrivilegesController } from "./lib/state/privileges.js";
  import { createHealthController } from "./lib/util/health.js";
  import { createNetworksController } from "./lib/state/networks.js";
  import { createAddressController } from "./lib/util/address.js";
  import { createInstanceActionsController } from "./lib/state/instance-actions.js";
  import { createBackupsState } from "./lib/state/backups.svelte.js";
  import { createSessionController } from "./lib/state/session.js";
  import { withApiHeaders } from "./lib/util/api-headers.js";
  import {
    CLIENT_LOG_PATH,
    createClientErrorReporter,
    failedCallDetails,
    installErrorListeners,
    isReportUrl,
    shouldReportStatus,
  } from "./lib/util/client-errors.js";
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

  // Application State
  let instances = $state([]);
  let selectedInstance = $state("");
  let selectedInstanceStatus = $state("Unknown");
  let systemInfo = $state(null);
  // why the host details could not be read ("" when they could, or not yet asked)
  let systemInfoError = $state("");
  // the red line of the patch feed: critical patches an instance lacks;
  // hidden for this page once dismissed, back on the next load
  let criticalDismissed = $state(false);
  let certificatesDismissed = $state(false);

  // Loading & Feedback
  // loading tracks in-flight work: every setLoading(true) adds one, every
  // setLoading(false) takes one off, so buttons stay disabled until the last
  // request ends (see lib/util/loading.js).
  let loadingCount = $state(0);
  let loading = $derived(loadingCount > 0);
  const setLoading = (v) => (loadingCount = nextLoadingCount(loadingCount, v));
  let successMessage = $state("");
  let errorMessage = $state("");
  let showTerminalLogs = $state(false);
  let terminalOutput = $state([]);
  // outcome of the command in the log overlay; kept apart from errorMessage,
  // which the toast clears after 5 s (the footer then read "completed
  // successfully" for a failed command)
  let terminalCommandFailed = $state(false);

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
  let mutationsInFlight = 0;
  let operationInProgress = $state(false); // a mutating request from THIS tab is running
  let remoteOperation = $state(""); // operation discovered via /api/operations/current (other tab/session)
  // what the operation the page waits for is doing
  const operationProgress = createOperationProgress({ backendUrl: BACKEND_URL });
  const waitingForOperation = $derived(operationInProgress || !!remoteOperation);
  $effect(() => {
    if (!waitingForOperation) return;
    operationProgress.start();
    return () => operationProgress.stop();
  });
  let remoteOperationWatchActive = false; // checkRemoteOperation's recurring poll is already running

  // Sync to global stores
  $effect(() => {
    $storeApiToken = apiToken;
  });
  $effect(() => {
    $storeLoading = loading;
  });
  $effect(() => {
    $storeSuccessMessage = successMessage;
  });
  $effect(() => {
    $storeErrorMessage = errorMessage;
  });
  $effect(() => {
    $storeInstances = instances;
  });
  $effect(() => {
    $storeSelectedInstance = selectedInstance;
  });
  $effect(() => {
    $storeSelectedInstanceStatus = selectedInstanceStatus;
  });

  // Modals & Forms State
  let showNewInstanceModal = $state(false);
  let showNewUserModal = $state(false);
  let showResetConfirmModal = $state(false);
  let showRemoveInstanceConfirmModal = $state(false);
  // destructive-op safeguards (parity with the CLI): retype the instance name
  // to confirm; optional dry-run preview; explicit force on remove
  let destructiveConfirmText = $state("");
  let destructiveDryRun = $state(false);
  let removeForce = $state(false);
  let showDeleteUserConfirmModal = $state(false);
  let showResetTwoFactorModal = $state(false);

  // Form Fields - New Instance. Not read by App's own markup (NewInstanceModal
  // owns its own form UI and dispatches a "create" event; these are only
  // written from that event and read by instance-actions.js's closures), so
  // plain `let` is correct here — no markup or effect depends on them directly.
  let newInstanceName = "";
  let newInstanceAddress = "http://localhost";
  let newInstancePort = "";
  let newInstanceUse = "embedded";

  // The fetch state ({loading, error}) of each area the Instance page shows,
  // by area name (services, configs, privileges, networks, address, status)
  let fetchStates = $state({});
  const setFetchState = (area, st) => (fetchStates = { ...fetchStates, [area]: st });
  // the config editor's own fetch ({loading, error}), shown inside it
  let configFetch = $state({ loading: false, error: "" });

  // Services State
  let services = $state([]);
  // Privileges (GET /api/instances/:name/privileges): null until read
  let privileges = $state(null);
  // Services, background jobs and disk (GET /api/instances/:name/health)
  let health = $state(null);
  let showPrivilegesRestartModal = $state(false);
  // Networks (GET /api/instances/:name/networks): null until read
  let networks = $state(null);
  let showNetworksRestartModal = $state(false);
  // Address (GET /api/instances/:name/address): "" until read
  let address = $state("");
  let showAddressRestartModal = $state(false);

  // Navigation & Page State: the page of the rail that is shown (start, instance,
  // users, logs, terminal, workspace, plugins, advanced)
  let currentPage = $state("instance");

  const sessionController = createSessionController({
    backendUrl: BACKEND_URL,
    onTokenChange: (v) => (apiToken = v),
    onConnectionStateChange: (v) => (connectionState = v),
    getConnectionState: () => connectionState
  });

  // Settings domain (reverse proxy, Dozzle, telemetry, cleanup) — state and
  // actions live in lib/state/system-settings.svelte.js; App only wires shared toast/loading
  // feedback through, since that infra is still owned here across all domains.
  const settingsState = createSettingsState({
    backendUrl: BACKEND_URL,
    onInstancesChanged: () => initDashboard(),
    isReady: () => dashboardStarted,
    notify: {
      setLoading,
      setError: (msg) => (errorMessage = msg),
      setSuccess: (msg) => (successMessage = msg)
    }
  });

  // System tools (history of chemOrc's files, support bundle, parcels)
  const systemToolsState = createSystemToolsState({
    backendUrl: BACKEND_URL,
    notify: {
      setLoading,
      setError: (msg) => (errorMessage = msg),
      setSuccess: (msg) => (successMessage = msg)
    }
  });

  // The "Getting started" page, there until the first instance exists
  const onboardingState = createOnboardingState({
    backendUrl: BACKEND_URL,
    notify: {
      setLoading,
      setError: (msg) => (errorMessage = msg),
      setSuccess: (msg) => (successMessage = msg)
    },
    onAnswered: () => settingsState.fetchTools() // the sidebar's Tools
  });
  let showGettingStarted = $derived(instances.length === 0 && onboardingState.visible);
  let startPageChosen = false;

  // chooseStartPage opens "Getting started" on the first load of an
  // installation without an instance, and leaves it once there is one.
  async function chooseStartPage() {
    if (instances.length > 0) {
      if (currentPage === "start") currentPage = "instance";
    } else {
      await onboardingState.fetchOnboarding();
      if (!startPageChosen && onboardingState.visible) currentPage = "start";
    }
    startPageChosen = true;
  }

  // setUpProxy opens the Plugins page's Reverse Proxy form with the type
  // the onboarding chose.
  function setUpProxy(type) {
    settingsState.proxyType = type;
    navigateTo("plugins");
  }

  // New Modals/Forms State
  let showDuplicateModal = $state(false);
  let showRollbackModal = $state(false);
  let showUpgradeModal = $state(false);
  let showPatchModal = $state(false);
  let showServicesPanel = $state(false);
  let showRestoreBackupModal = $state(false);

  let duplicateName = $state("");
  let rollbackName = $state("");
  // the complete snapshots of the instance (null while loading) and the
  // chosen one's stamp; the newest is preselected, as in the CLI
  let rollbackSnapshots = $state(null);
  let rollbackSnapshotsError = $state("");
  let rollbackSnapshot = $state("");
  // the restore wizard (restore by replacement): its step (1 source, 2
  // choices, 3 result), the choices (defaults as in the CLI) and the result
  let restoreStep = $state(1);
  let restoreTakeName = $state(true);
  let restoreNameWarned = $state(false);
  let restoreMoveBackups = $state(true);
  let restoreMoveSchedules = $state(true);
  let restoreRemoveRetired = $state(false);
  let restoreArchiveId = $state("");
  let restoreResult = $state(null);
  let upgradeUse = $state("embedded");
  let upgradeAction = $state("all"); // all | prepare | upgrade-only | pull-only (CLI parity)
  let upgradeStartAfter = $state(false);
  // the "all" action takes a snapshot first unless this is off (CLI: --no-backup)
  let upgradeTakeSnapshot = $state(true);

  // For PTY terminal
  let activeConsoleType = $state("shell"); // 'shell', 'railsc', 'psql'


  // Configs State
  let configs = $state([]);
  let showConfigEditorModal = $state(false);
  let selectedConfigName = $state("");
  let showConfigDeleteConfirmModal = $state(false);
  // Structured config editing (the files the API lists with a `kind` — see
  // services-configs.js's configKindForFilename): the current kind's
  // key/value map, and whether to offer a restart after a change that
  // actually altered the rendered file while the instance was running.
  let structuredConfigData = $state({});
  let structuredImageKeys = $state(null);
  let structuredImageSections = $state(null);
  let structuredSections = $state(null);
  let showConfigRestartConfirmModal = $state(false);

  const workspaceState = createWorkspaceState({
    backendUrl: BACKEND_URL,
    notify: {
      setLoading,
      setError: (msg) => (errorMessage = msg),
      setSuccess: (msg) => (successMessage = msg)
    }
  });

  const usersState = createUsersState({
    backendUrl: BACKEND_URL,
    notify: {
      setLoading,
      setError: (msg) => (errorMessage = msg),
      setSuccess: (msg) => (successMessage = msg)
    }
  });

  const healthController = createHealthController({
    backendUrl: BACKEND_URL,
    bindings: { setHealth: (v) => (health = v), setFetchState }
  });

  const privilegesController = createPrivilegesController({
    backendUrl: BACKEND_URL,
    notify: {
      setLoading,
      setError: (msg) => (errorMessage = msg),
      setSuccess: (msg) => (successMessage = msg)
    },
    bindings: { setPrivileges: (v) => (privileges = v), setFetchState }
  });

  // setPrivileges switches the privileges and offers a restart when the
  // running instance needs one; a failed switch reads the state again, so
  // the switch shows what is true.
  async function setPrivileges(level) {
    const res = await privilegesController.setPrivileges(selectedInstance, level);
    if (!res) {
      await privilegesController.fetchPrivileges(selectedInstance);
    } else if (res.restartNeeded) {
      showPrivilegesRestartModal = true;
    }
  }

  const networksController = createNetworksController({
    backendUrl: BACKEND_URL,
    notify: {
      setLoading,
      setError: (msg) => (errorMessage = msg),
      setSuccess: (msg) => (successMessage = msg)
    },
    bindings: { setNetworks: (v) => (networks = v), setFetchState }
  });

  // setNetworks switches the networks and offers a restart when the running
  // instance needs one; a failed switch reads the setting again.
  async function setNetworks(mode) {
    const res = await networksController.setNetworks(selectedInstance, mode);
    if (!res) {
      await networksController.fetchNetworks(selectedInstance);
    } else if (res.restartNeeded) {
      showNetworksRestartModal = true;
    }
  }

  const addressController = createAddressController({
    backendUrl: BACKEND_URL,
    notify: {
      setLoading,
      setError: (msg) => (errorMessage = msg),
      setSuccess: (msg) => (successMessage = msg)
    },
    bindings: { setAddress: (v) => (address = v), setFetchState }
  });

  // setAddress changes the address and offers a restart when the running
  // instance needs one; a failed change reads the address again.
  async function setAddress(value) {
    const res = await addressController.setAddress(selectedInstance, value);
    if (!res) {
      await addressController.fetchAddress(selectedInstance);
    } else if (res.restartNeeded) {
      showAddressRestartModal = true;
    }
  }

  const servicesConfigsController = createServicesConfigsController({
    backendUrl: BACKEND_URL,
    notify: {
      setLoading,
      setError: (msg) => (errorMessage = msg),
      setSuccess: (msg) => (successMessage = msg)
    },
    bindings: {
      setFetchState,
      setConfigFetch: (v) => (configFetch = v),
      setServices: (v) => (services = v),
      setConfigs: (v) => (configs = v),
      setSelectedConfigName: (v) => (selectedConfigName = v),
      setShowConfigEditorModal: (v) => (showConfigEditorModal = v),
      setShowConfigDeleteConfirmModal: (v) => (showConfigDeleteConfirmModal = v),
      setStructuredConfigData: (v) => (structuredConfigData = v),
      setStructuredImageKeys: (v) => (structuredImageKeys = v),
      setStructuredImageSections: (v) => (structuredImageSections = v),
      setStructuredSections: (v) => (structuredSections = v)
    }
  });

  // Instance lifecycle domain (start/stop/reset/create/remove, volume +
  // external restore, duplicate/rollback/upgrade/restore-from-backup) —
  // logic lives in lib/state/instance-actions.js; every field it touches stays a
  // local `let` here because App's own markup (instance select, every
  // confirm/duplicate/rollback/upgrade modal, the terminal overlay)
  // reads them directly. See instance-actions.js's doc comment for why.
  const instanceActions = createInstanceActionsController({
    backendUrl: BACKEND_URL,
    notify: {
      setLoading,
      setError: (msg) => {
        errorMessage = msg;
        if (msg && showTerminalLogs) terminalCommandFailed = true;
      },
      setSuccess: (msg) => (successMessage = msg)
    },
    bindings: {
      getSelectedInstance: () => selectedInstance,
      setSelectedInstance: (v) => (selectedInstance = v),
      getSelectedInstanceStatus: () => selectedInstanceStatus,
      getCurrentPage: () => currentPage,
      getTerminalOutput: () => terminalOutput,
      setTerminalOutput: (v) => (terminalOutput = v),
      setShowTerminalLogs: (v) => {
        if (v) terminalCommandFailed = false; // a new command
        showTerminalLogs = v;
      },
      getDestructiveDryRun: () => destructiveDryRun,
      getRemoveForce: () => removeForce,
      setShowResetConfirmModal: (v) => (showResetConfirmModal = v),
      setShowRemoveInstanceConfirmModal: (v) => (showRemoveInstanceConfirmModal = v),
      getNewInstanceForm: () => ({
        name: newInstanceName,
        address: newInstanceAddress,
        port: newInstancePort,
        use: newInstanceUse
      }),
      resetNewInstanceForm: () => {
        newInstanceName = "";
        newInstanceAddress = "http://localhost";
        newInstancePort = "";
        newInstanceUse = "embedded";
      },
      setShowNewInstanceModal: (v) => (showNewInstanceModal = v),
      getRestoreInstanceForm: () => ({
        givenName: restoreGivenName,
        accessAddress: restoreAccessAddress,
        port: restorePort,
        folderFile: restoreExternalFile,
        dbFile: restoreDBFile,
        dataFile: restoreDataFile
      }),
      setShowRestoreBackupModal: (v) => (showRestoreBackupModal = v),
      getDuplicateName: () => duplicateName,
      setShowDuplicateModal: (v) => (showDuplicateModal = v),
      getRollbackName: () => rollbackName,
      setRollbackSnapshots: (v) => (rollbackSnapshots = v),
      setRollbackSnapshotsError: (v) => (rollbackSnapshotsError = v),
      getRollbackSnapshot: () => rollbackSnapshot,
      setRollbackSnapshot: (v) => (rollbackSnapshot = v),
      setShowRollbackModal: (v) => (showRollbackModal = v),
      getRestoreOptions: () => ({
        takeName: restoreTakeName,
        newName: rollbackName.trim(),
        moveBackups: restoreMoveBackups,
        moveSchedules: restoreMoveSchedules,
        removeRetired: restoreRemoveRetired,
        archiveId: restoreArchiveId
      }),
      setRestoreResult: (v) => {
        restoreResult = v;
        restoreStep = 3;
      },
      getUpgradeForm: () => ({ use: upgradeUse, action: upgradeAction, startAfter: upgradeStartAfter, noBackup: upgradeAction === "all" && !upgradeTakeSnapshot }),
      setShowUpgradeModal: (v) => (showUpgradeModal = v)
    },
    callbacks: {
      fetchInstanceStatus,
      initDashboard: () => initDashboard(),
      refreshInstances: () => refreshInstances(),
      fetchUsers: (name) => usersState.fetchUsers(name),
      resetUsersForInstanceSwitch: () => usersState.resetForInstanceSwitch()
    }
  });

  // Backup Manager domain — runes module; BackupsView (a runes child) reads
  // it directly, so unlike instance-actions.js above, this state can safely
  // live in the module itself. See backups.svelte.js's doc comment.
  const backupsState = createBackupsState({
    backendUrl: BACKEND_URL,
    notify: {
      setLoading,
      setError: (msg) => (errorMessage = msg),
      setSuccess: (msg) => (successMessage = msg)
    },
    getSelectedInstance: () => selectedInstance,
    getCurrentPage: () => currentPage,
    onArchiveLocationChanged: () => fetchInstanceStatus(selectedInstance)
  });

  // Rebuilding the instances of a whole site from backups (recover-site.svelte.js):
  // afterwards the list is read again and a rebuilt instance is selected
  const recoverSite = createRecoverSite({
    backendUrl: BACKEND_URL,
    afterRecovered: async (rebuilt) => {
      await initDashboard();
      if (rebuilt.length > 0 && instances.includes(rebuilt[0]) && selectedInstance !== rebuilt[0]) await selectInstance(rebuilt[0]);
    }
  });

  // the service the Logs page shows ("all" for every service)
  let logsService = $state("all");

  let mergedItems = $derived(buildServiceConfigRows(services, configs));

  // Polling intervals
  let statusPollInterval;

  // Initialize. The onMount callback itself must not be async: Svelte only
  // runs a cleanup function returned synchronously, and an async callback
  // returns a Promise, so the poll interval was never cleared on unmount.
  let unmounted = false;
  // undoes the window.fetch wrapper installed by initialize(); without it
  // every mount (a test render, a hot reload) wrapped the previous wrapper
  let restoreFetch = () => {};
  onMount(() => {
    unmounted = false;
    initialize();
    const stopFieldMessages = fieldMessages();
    return () => {
      unmounted = true;
      stopFieldMessages();
      clearInterval(statusPollInterval);
      clearTimeout(remoteOperationTimer);
      restoreFetch();
    };
  });

  function isOwnApiUrl(url) {
    try {
      const u = new URL(url, window.location.href);
      return u.origin === window.location.origin && u.pathname.startsWith("/api/");
    } catch (e) {
      return false;
    }
  }

  async function initialize() {
    // Try to read it from URL query parameter 'token'
    const urlParams = new URLSearchParams(window.location.search);
    const urlToken = urlParams.get("token");
    if (urlToken) {
      await sessionController.exchangeToken(urlToken);
      // Clean up the URL to hide the token
      const cleanUrl = window.location.pathname + window.location.hash;
      window.history.replaceState({}, document.title, cleanUrl);
    }

    // Intercept window.fetch to automatically append Authorization header if apiToken is available,
    // and (regardless of apiToken) to track this tab's own mutating requests for the blocking
    // overlay below. Not gated on apiToken: a reload after the initial token exchange has no
    // apiToken (the ?token= param is stripped from the URL right after exchange, see above) but
    // is still authenticated via the httpOnly session cookie — the server falls back to the
    // cookie whenever the Bearer token is empty/absent (api/api.go), so installing this
    // unconditionally is safe and is required for the mutation-tracking half to work post-reload.
    if (unmounted) return;
    if (window.fetch) {
      const originalFetch = window.fetch;
      // Errors of this page go to the server's log (lib/util/client-errors.js).
      // The report is sent with the original fetch: the wrapper below never
      // sees it, so a failing report can't report itself.
      const clientErrors = createClientErrorReporter({
        send: (payload) => originalFetch(`${BACKEND_URL}${CLIENT_LOG_PATH}`, withApiHeaders({
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify(payload)
        }, apiToken))
      });
      const removeErrorListeners = installErrorListeners(window, clientErrors.report);
      const wrappedFetch = function(input, init) {
        init = init || {};
        const url = typeof input === "string" ? input : (input && input.url) || "";
        // chemOrc's own API only: no header or session id goes to another origin
        // or to a tool's page whose path merely contains /api/
        const isApi = isOwnApiUrl(url);
        if (isApi) {
          // the server's CSRF guard wants the GUI request header on every
          // state-changing call (see lib/util/api-headers.js)
          init = withApiHeaders(init, apiToken);
        }

        const method = ((init && init.method) || "GET").toUpperCase();
        const isAuthExchange = url.includes("/api/auth/exchange");
        // Track mutating requests so the UI can block while one runs, and
        // surface the backend's single-operation 409 as a readable message.
        // GET requests are exempt from that gate (see api/api.go) — they
        // never receive a 409 from it — so only non-GET calls are tracked
        // here. Cross-tab detection of an operation already running
        // elsewhere is handled separately by checkRemoteOperation() polling
        // the exempt /api/operations/current endpoint.
        const isMutating = method !== "GET" && method !== "OPTIONS" &&
          isApi && !isAuthExchange && !url.includes(CANCEL_PULL_PATH);

        const p = originalFetch(input, init);

        // A failed API call is reported with the server's reference for it.
        // Not the report itself, nor the login exchange; not a network
        // failure while the page already knows the server is unreachable.
        if (isApi && !isAuthExchange && !isReportUrl(url)) {
          const page = window.location.pathname;
          p.then(
            (res) => {
              if (shouldReportStatus(res.status)) clientErrors.report({ ...failedCallDetails({ method, url, res }), page });
            },
            (error) => {
              if (init.signal?.aborted) return; // stopped by the page itself
              if (connectionState === "connected") clientErrors.report({ ...failedCallDetails({ method, url, error }), page });
            }
          );
        }

        // Centralized connection-liveness tracking (lib/state/session.js): every
        // /api/ call, mutating or not, feeds the reconnect/logout state
        // machine — a network-level failure on a plain status-poll GET is
        // just as much "the server is gone" as one on a mutating request.
        if (isApi && !isAuthExchange) {
          p.then(
            (res) => {
              if (res.status === 401) {
                sessionController.handleUnauthorized();
              } else {
                sessionController.markReachable();
              }
            },
            // a request the page itself aborted says nothing about the server
            () => { if (!init.signal?.aborted) sessionController.markUnreachable(); }
          );
        }

        if (!isMutating) {
          return p;
        }
        mutationsInFlight += 1;
        operationInProgress = true;
        const finish = () => {
          mutationsInFlight = Math.max(0, mutationsInFlight - 1);
          operationInProgress = mutationsInFlight > 0;
        };
        p.then((res) => {
          if (res.status === 409) {
            res.clone().json().then((d) => {
              // only the single-operation gate's answer means busy; any other
              // 409 (a retired instance, a patch change that needs the admin's
              // agreement, an unsupported request) is the caller's to show
              if (!isBusyAnswer(d)) return;
              errorMessage = d && d.operation
                ? `Another operation is already running (${d.title || d.operation}). Please wait for it to finish.`
                : "Another operation is already running. Please wait for it to finish.";
            }).catch(() => {});
            finish();
            // A 409 only tells us "busy right now" — jumpstart the authoritative
            // watch loop (unless it's already running) so the blocking overlay
            // picks up the operation label and the UI auto-refreshes once it ends.
            if (!remoteOperationWatchActive) {
              checkRemoteOperation();
            }
            return;
          }
          // The operation is only over once the response body has been fully
          // produced — streamed docker output can run for minutes after the
          // headers arrive. Reading a clone in parallel detects completion
          // without disturbing the caller's own stream reader.
          try {
            const clone = res.clone();
            if (clone.body && clone.body.pipeTo) {
              clone.body.pipeTo(new WritableStream()).then(finish, finish);
            } else {
              finish();
            }
          } catch (e) {
            finish();
          }
        }, finish);
        return p;
      };
      window.fetch = wrappedFetch;
      restoreFetch = () => {
        removeErrorListeners();
        // only if nothing re-wrapped it since
        if (window.fetch === wrappedFetch) window.fetch = originalFetch;
      };
    }

    await initDashboard();
    if (connectionState === "connected") await checkRemoteOperation();
    if (unmounted) return; // left while initialising: don't start polling

    statusPollInterval = setInterval(async () => {
      // pause polling while an operation runs — it would only queue behind
      // the single-operation gate and confuse the picture
      if (operationInProgress || remoteOperation) return;
      if (connectionState === "connected") {
        if (selectedInstance) {
          await fetchInstanceStatus(selectedInstance);
        }
        // keep the host-diagnostics footer live (parity with CLI `info --watch`)
        await fetchSystemInfo();
      } else if (connectionState === "reconnecting") {
        await checkBackendConnection();
      }
    }, 10000);
  }

  // checkRemoteOperation discovers an operation started by another tab or an
  // earlier session (e.g. after a page reload mid-upgrade) and blocks the UI
  // until it completes. It is the authoritative watcher: /api/operations/current
  // is exempt from the single-operation gate, so it always answers accurately
  // (unlike a quiet 409 from the fetch wrapper above, which only ever tells us
  // "busy right now" — that's why the 409 handler jumpstarts this loop).
  let remoteOperationTimer;
  async function checkRemoteOperation() {
    if (unmounted) return;
    remoteOperationWatchActive = true;
    try {
      const res = await fetch(`${BACKEND_URL}/api/operations/current`);
      if (!res.ok) {
        remoteOperation = "";
        remoteOperationWatchActive = false;
        return;
      }
      const data = await res.json();
      if (data.active && mutationsInFlight === 0) {
        remoteOperation = data.title || data.operation || "operation";
        remoteOperationTimer = setTimeout(checkRemoteOperation, 3000);
      } else {
        remoteOperationWatchActive = false;
        if (remoteOperation) {
          // the remote operation just finished: unblock and refresh everything
          remoteOperation = "";
          await initDashboard();
        } else {
          remoteOperation = "";
        }
      }
    } catch (e) {
      remoteOperation = "";
      remoteOperationWatchActive = false;
    }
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
        instances = (await res.json()) || [];
        await chooseStartPage();
      }
    } catch (e) {
      // connectivity is tracked centrally by the fetch wrapper
    }
  }

  async function initDashboard() {
    setLoading(true);
    errorMessage = "";
    successMessage = "";
    try {
      // Test connection & load instances
      const res = await fetch(`${BACKEND_URL}/api/instances`);
      // Not logged in: the other calls would all be refused too, and the
      // server counts each refusal against the address. The login gate takes
      // over; its login runs this again.
      if (res.status === 401) return;
      dashboardStarted = true;
      if (res.ok) {
        instances = (await res.json()) || [];
        // the instance shown is gone (the last one was removed): nothing of it stays
        if (selectedInstance && !instances.includes(selectedInstance)) {
          usersState.resetForInstanceSwitch();
          backupsState.resetForInstanceSwitch();
          resetInstanceData();
          selectedInstance = "";
        }

        // Fetch selected instance name from backend
        const selRes = await fetch(
          `${BACKEND_URL}/api/instances/selected/name`,
        );
        let alreadyActive = false;
        let initial = "";
        if (selRes.ok) {
          const selData = await selRes.json();
          initial = selData.selected;
          // the backend just told us this instance is already active — no
          // need to switch to it again
          alreadyActive = !!initial;
        } else if (instances.length > 0) {
          initial = instances[0];
        }

        // selectInstance sets selectedInstance once the backend switched
        if (initial) {
          await selectInstance(initial, alreadyActive);
        }
      } else {
        errorMessage = "Failed to fetch instances from backend.";
      }

      await chooseStartPage();
      // the Instance page's installation block shows the telemetry state
      if (currentPage === "instance") settingsState.fetchTelemetry();
      settingsState.fetchTools(); // the sidebar's Tools
      // Load host info
      await fetchSystemInfo();
      // Load workspace files
      await workspaceState.fetchWorkspaceFiles();
    } catch (e) {
      errorMessage =
        "Could not connect to the API server. Please make sure the backend server is running.";
      console.error(e);
    } finally {
      setLoading(false);
    }
  }

  // Opens the restore wizard, from a snapshot or (archiveId) an archive.
  function openRestoreWizard(archiveId) {
    rollbackName = "";
    restoreStep = 1;
    restoreTakeName = true;
    restoreNameWarned = false;
    restoreMoveBackups = true;
    restoreMoveSchedules = true;
    restoreRemoveRetired = false;
    restoreArchiveId = archiveId || "";
    restoreResult = null;
    showRollbackModal = true;
    if (!restoreArchiveId) instanceActions.loadRestoreSnapshots();
  }

  let healthReadAt = 0;

  // Fetch Instance Status
  async function fetchInstanceStatus(name) {
    try {
      const res = await fetch(`${BACKEND_URL}/api/instances/${name}`);
      // an answer for an instance no longer selected is dropped
      if (name !== selectedInstance) return;
      if (res.ok) {
        const data = await res.json();
        if (name !== selectedInstance) return;
        // a poll each minute, and at once when the instance goes up or down
        if (data.status !== selectedInstanceStatus || Date.now() - healthReadAt > 60000) {
          healthReadAt = Date.now();
          healthController.fetchHealth(name);
        }
        selectedInstanceStatus = data.status;
        // set when its ELN is below the minimum: the dashboard then offers
        // only upgrade, stop, backups and remove
        storeSelectedInstanceUpgradeRequired.set(data.upgradeRequired || "");
        storeSelectedInstanceRetired.set(data.retired || null);
        storeSelectedInstanceBackupFreshness.set(data.backupFreshness || null);
        storeSelectedInstancePatchFeed.set(data.patchFeed || null);
        setFetchState("status", { loading: false, error: "" });
      } else if (selectedInstanceStatus === "Unknown") {
        // a status that was never read says so; a poll that fails later keeps
        // the last status
        let data = null;
        try {
          data = await res.json();
        } catch (e) {
          data = null;
        }
        setFetchState("status", { loading: false, error: errorText(data, `The request failed (HTTP ${res.status}).`) });
      }
    } catch (e) {
      console.error(e);
      if (name === selectedInstance && selectedInstanceStatus === "Unknown") {
        setFetchState("status", { loading: false, error: e.message });
      }
    }
  }

  // Try again of an area of the Instance page
  function retryInstanceFetch(area) {
    const name = selectedInstance;
    if (area === "services") servicesConfigsController.fetchServices(name);
    else if (area === "configs") servicesConfigsController.fetchConfigs(name);
    else if (area === "health") healthController.fetchHealth(name);
    else if (area === "privileges") privilegesController.fetchPrivileges(name);
    else if (area === "networks") networksController.fetchNetworks(name);
    else if (area === "address") addressController.fetchAddress(name);
    else if (area === "status") fetchInstanceStatus(name);
  }

  // Another instance was selected: what was read for the former one goes, and
  // its answers still on their way are dropped.
  function resetInstanceData() {
    for (const c of [servicesConfigsController, healthController, privilegesController, networksController, addressController]) c.reset();
    services = [];
    configs = [];
    health = null;
    privileges = null;
    networks = null;
    address = "";
    fetchStates = {};
    showConfigEditorModal = false;
    storeSelectedInstanceUpgradeRequired.set("");
    storeSelectedInstanceRetired.set(null);
    storeSelectedInstanceBackupFreshness.set(null);
    storeSelectedInstancePatchFeed.set(null);
    selectedInstanceStatus = "Unknown";
  }

  // Select/Switch Instance. `alreadyActive` skips the backend POST /switch
  // call — used on initial page load, where /api/instances/selected/name
  // already told us this instance is the one the backend has active.
  // Without this, every page load/reload re-switched the backend to the
  // SAME instance it was already on: a wasted config write (chem_orc.yml
  // gets re-read, re-indented, and re-written) plus a confusing "Instance
  // being managed switched to X" log line on every reload, not just on an
  // actual switch.
  //
  // A failed switch leaves the dashboard on the instance it showed (the
  // backend still manages that one) and shows the error. Returns whether
  // the dashboard switched.
  // switchRun numbers the switches: one that was overtaken by a later one stops
  // reading, so its answers never land in the instance chosen last.
  let switchRun = 0;
  async function selectInstance(name, alreadyActive = false) {
    errorMessage = "";
    successMessage = "";

    setLoading(true);
    let switched = false;
    try {
      if (!alreadyActive) {
        const res = await fetch(`${BACKEND_URL}/api/instances/${name}/switch`, {
          method: "POST",
        });
        if (!res.ok) {
          // a 409 is already shown by the fetch wrapper
          if (res.status === 409) return false;
          let reason = `HTTP ${res.status}`;
          try {
            const data = await res.json();
            if (data && data.error) reason = errorText(data, reason);
          } catch (e) {
            // not JSON: keep the status
          }
          // a 400 says the name isn't an instance (any more): the list is stale
          if (res.status === 400) await refreshInstances();
          errorMessage = `Could not switch to ${name}: ${reason}`;
          return false;
        }
      }
      usersState.resetForInstanceSwitch();
      backupsState.resetForInstanceSwitch();
      resetInstanceData();
      const run = ++switchRun;
      selectedInstance = name;
      switched = true;
      await fetchInstanceStatus(name);
      if (run !== switchRun) return switched; // another instance was chosen meanwhile
      // Only actually fetch the user list if the User Manager is the active
      // page. GET .../users runs a full `rails runner` boot (multi-second,
      // seen in practice) and has no reason to run in the background on
      // every instance switch when nobody's looking at the Users page.
      if (selectedInstanceStatus === "Up" && currentPage === "users") {
        await usersState.fetchUsers(name);
        if (run !== switchRun) return switched; // another instance was chosen meanwhile
      }
      await servicesConfigsController.fetchServices(name);
      if (run !== switchRun) return switched; // another instance was chosen meanwhile
      await servicesConfigsController.fetchConfigs(name);
      if (run !== switchRun) return switched; // another instance was chosen meanwhile
      await privilegesController.fetchPrivileges(name);
      if (run !== switchRun) return switched; // another instance was chosen meanwhile
      await networksController.fetchNetworks(name);
      if (run !== switchRun) return switched; // another instance was chosen meanwhile
      await addressController.fetchAddress(name);
      if (run !== switchRun) return switched; // another instance was chosen meanwhile
      if (currentPage === "instance") {
        await backupsState.fetchBackupsList();
        if (run !== switchRun) return switched; // another instance was chosen meanwhile
        await backupsState.fetchBackupSchedule();
        if (run !== switchRun) return switched; // another instance was chosen meanwhile
        backupsState.fetchBackupEncryption();
        backupsState.archiveLocation.fetchPlace();
        backupsState.fetchBackupRetention();
        await backupsState.fetchAllInstancesSchedule();
        if (run !== switchRun) return switched; // another instance was chosen meanwhile
      }
    } catch (e) {
      errorMessage = "Error switching instance: " + e.message;
    } finally {
      setLoading(false);
    }
    return switched;
  }

  // Fetch Host Info
  async function fetchSystemInfo() {
    try {
      const res = await fetch(`${BACKEND_URL}/api/system/info`);
      if (!res.ok) {
        let body = null;
        try {
          body = await res.json();
        } catch (e) {
          body = null;
        }
        systemInfoError = errorText(body, `The request failed (HTTP ${res.status}).`);
      }
      if (res.ok) {
        systemInfoError = "";
        systemInfo = await res.json();
        // failed scheduled jobs, the GitHub notice and services moved off a
        // known-bad image are shown as notices of their own (below)
      }
    } catch (e) {
      console.error(e);
      systemInfoError = e.message;
    }
  }

  // A service's Logs button opens the Logs page with that service chosen.
  function openLogsViewer(serviceName) {
    logsService = serviceName || "all";
    navigateTo("logs");
  }



  let successTimeout;
  $effect(() => {
    if (successMessage) {
      if (successTimeout) clearTimeout(successTimeout);
      successTimeout = setTimeout(() => {
        successMessage = "";
      }, 5000);
    }
  });

  // An error stays until it is dismissed or the next action replaces it; only
  // a success message times out.

  // The notices of the host (failed scheduled jobs, the GitHub notice, services
  // moved off a known-bad image) are not errors of an action: they sit beside
  // the error message, and the server forgets the first and last only when
  // the user dismisses them. The GitHub notice, which the server keeps while
  // it holds, is dismissed for this page (the text dismissed is remembered).
  let githubNoticeDismissed = $state("");
  async function dismissHostNotice(kind) {
    if (kind === "github") {
      githubNoticeDismissed = systemInfo?.githubNotice || "";
      return;
    }
    try {
      if (kind === "cron") {
        await fetch(`${BACKEND_URL}/api/system/cron-failures/clear`, { method: "POST" });
        systemInfo = { ...systemInfo, cronFailures: [] };
      } else {
        await fetch(`${BACKEND_URL}/api/system/known-bad-images/clear`, { method: "POST" });
        systemInfo = { ...systemInfo, knownBadImages: [] };
      }
    } catch (e) {
      console.error(e);
    }
  }

  // Escape closes the topmost open modal, the way its close button would.
  // A modal that can't be closed right now (its close button is hidden or
  // disabled: the command log and the new-instance form while their command
  // runs, the workspace file while it is being edited) stays open, and so
  // does everything below it.
  function handleKeydown(event) {
    if (event.key !== "Escape") return;
    // logged out, only the login is on offer: nothing behind it is closed
    if (connectionState === "logged-out") return;
    // topmost first: the command log, then later-in-the-page modals (they
    // render on top), confirms before the editor they belong to
    const modals = [
      {
        open: showTerminalLogs || showNewInstanceModal,
        closable: !loading,
        close: () => {
          showTerminalLogs = false;
          showNewInstanceModal = false;
        }
      },
      { open: showRestoreBackupModal, closable: true, close: () => (showRestoreBackupModal = false) },
      { open: showUpgradeModal, closable: true, close: () => (showUpgradeModal = false) },
      { open: showRollbackModal, closable: true, close: () => (showRollbackModal = false) },
      { open: showDuplicateModal, closable: true, close: () => (showDuplicateModal = false) },
      {
        open: workspaceState.showWorkspaceFileModal,
        closable: !workspaceState.workspaceFileEditing,
        close: () => workspaceState.closeWorkspaceFileModal()
      },
      // can be open on top of the config editor (a structured save keeps
      // the editor open, the restart offer sits above it)
      { open: showConfigRestartConfirmModal, closable: true, close: () => (showConfigRestartConfirmModal = false) },
      { open: showPrivilegesRestartModal, closable: true, close: () => (showPrivilegesRestartModal = false) },
      { open: showNetworksRestartModal, closable: true, close: () => (showNetworksRestartModal = false) },
      { open: showAddressRestartModal, closable: true, close: () => (showAddressRestartModal = false) },
      { open: showConfigDeleteConfirmModal, closable: true, close: () => (showConfigDeleteConfirmModal = false) },
      { open: showPatchModal, closable: true, close: () => (showPatchModal = false) },
      { open: showServicesPanel, closable: true, close: () => (showServicesPanel = false) },
      { open: showConfigEditorModal, closable: true, close: () => (showConfigEditorModal = false) },
      { open: showResetTwoFactorModal, closable: true, close: () => (showResetTwoFactorModal = false) },
      { open: showDeleteUserConfirmModal, closable: true, close: () => (showDeleteUserConfirmModal = false) },
      { open: showRemoveInstanceConfirmModal, closable: true, close: () => (showRemoveInstanceConfirmModal = false) },
      { open: showResetConfirmModal, closable: true, close: () => (showResetConfirmModal = false) },
      { open: showNewUserModal, closable: true, close: () => (showNewUserModal = false) },
      { open: recoverSite.state.open, closable: !recoverSite.state.working, close: () => recoverSite.close() }
    ];
    const top = modals.find((m) => m.open);
    if (top && top.closable) top.close();
  }

  // the error reference chemOrc's own log is opened on (see ErrorText)
  let logReference = $state("");
  function openLogReference(ref) {
    logReference = ref;
    navigateTo("logs");
  }

  function navigateTo(page) {
    currentPage = page;
    errorMessage = "";
    successMessage = "";
    settingsState.fetchTools(); // the sidebar shows them on every page
    if (page === "start") {
      onboardingState.fetchOnboarding(); // a plugin may be set up meanwhile
    } else if (page === "instance") {
      if (selectedInstance) {
        backupsState.fetchBackupsList();
        backupsState.fetchBackupSchedule();
        backupsState.fetchBackupEncryption();
        backupsState.archiveLocation.fetchPlace();
        backupsState.fetchBackupRetention();
        backupsState.fetchAllInstancesSchedule();
      }
      settingsState.fetchTelemetry();
    } else if (page === "users") {
      if (selectedInstance && selectedInstanceStatus === "Up") {
        usersState.fetchUsers(selectedInstance);
      }
    } else if (page === "workspace") {
      workspaceState.fetchWorkspaceFiles();
    } else if (page === "advanced") {
      settingsState.fetchStaleResources();
    }
    // the Logs page reads its logs itself when it opens; the Consoles page
    // embeds its own consoles (TerminalView), which keep running while
    // other pages are shown
  }

  // Restore fields
  let restoreGivenName = $state("");
  let restoreAccessAddress = $state("http://localhost");
  let restorePort = $state("");
  let restoreExternalFile = $state("");
  let restoreDBFile = $state("");
  let restoreDataFile = $state("");

</script>

<svelte:window on:keydown={handleKeydown} />

<AskDialog />

<!-- logged out, the messages of the session are gone with it -->
{#if connectionState !== "logged-out"}
<div class="floating-toasts">
  {#if successMessage}
    <div class="alert alert-success floating-alert">
      <span class="alert-icon">✓</span>
      <div class="alert-content">{successMessage}</div>
      <button class="alert-close" aria-label="Dismiss" on:click={() => (successMessage = "")}
        >&times;</button
      >
    </div>
  {/if}

  {#if systemInfo?.criticalPatches?.length && !criticalDismissed}
    <div class="alert alert-danger critical-patches" role="alert">
      <span class="alert-icon">⚠</span>
      <div class="alert-content">
        {#each systemInfo.criticalPatches as c (c.instance + c.id)}
          <div>
            <strong>CRITICAL patch {c.id} for <span class="instance-name">{c.instance}</span>:</strong> {c.subject}. Apply it under the instance's Patches.
          </div>
        {/each}
      </div>
      <button class="alert-close" aria-label="Dismiss" on:click={() => (criticalDismissed = true)}>&times;</button>
    </div>
  {/if}

  {#if systemInfo?.certificateWarnings?.length && !certificatesDismissed}
    <div
      class="alert certificate-warnings {systemInfo.certificateWarnings.some((w) => w.expired) ? 'alert-danger' : 'alert-warning'}"
      role="alert"
    >
      <span class="alert-icon">⚠</span>
      <div class="alert-content">
        {#each systemInfo.certificateWarnings as w (w.message)}
          <div>{w.message}</div>
        {/each}
      </div>
      <button class="alert-close" aria-label="Dismiss" on:click={() => (certificatesDismissed = true)}>&times;</button>
    </div>
  {/if}

  {#if systemInfo?.cronFailures?.length}
    <div class="alert alert-danger floating-alert" data-testid="notice-cron">
      <span class="alert-icon">⚠</span>
      <div class="alert-content"><ErrorText text={systemInfo.cronFailures.join(" ")} onOpenReference={openLogReference} /></div>
      <button class="alert-close" aria-label="Dismiss" on:click={() => dismissHostNotice("cron")}>&times;</button>
    </div>
  {/if}

  {#if systemInfo?.githubNotice && systemInfo.githubNotice !== githubNoticeDismissed}
    <div class="alert alert-danger floating-alert" data-testid="notice-github">
      <span class="alert-icon">⚠</span>
      <div class="alert-content">{systemInfo.githubNotice}</div>
      <button class="alert-close" aria-label="Dismiss" on:click={() => dismissHostNotice("github")}>&times;</button>
    </div>
  {/if}

  {#if systemInfo?.knownBadImages?.length}
    <div class="alert alert-danger floating-alert" data-testid="notice-images">
      <span class="alert-icon">⚠</span>
      <div class="alert-content">{systemInfo.knownBadImages.join(" ")}</div>
      <button class="alert-close" aria-label="Dismiss" on:click={() => dismissHostNotice("images")}>&times;</button>
    </div>
  {/if}

  {#if errorMessage}
    <div class="alert alert-danger floating-alert">
      <span class="alert-icon">⚠</span>
      <div class="alert-content"><ErrorText text={errorMessage} onOpenReference={openLogReference} /></div>
      <button class="alert-close" aria-label="Dismiss" on:click={() => (errorMessage = "")}
        >&times;</button
      >
    </div>
  {/if}
</div>
{/if}

<LoginGate session={sessionController} {connectionState} onLogin={initDashboard} />

{#if connectionState === "reconnecting"}
  <div class="offline-overlay">
    <div class="offline-card">
      <div class="offline-icon">
        <svg
          viewBox="0 0 24 24"
          width="48"
          height="48"
          fill="none"
          stroke="currentColor"
          stroke-width="2.5"
        >
          <!-- broken plug/cable: chemOrc talks to a local backend over a wired
               connection, not wifi, so "no signal" would be a misleading icon here -->
          <path d="M9 2v4"></path>
          <path d="M15 2v4"></path>
          <path d="M6 8h12v4a6 6 0 0 1-6 6 6 6 0 0 1-6-6V8Z"></path>
          <path d="M12 18v4"></path>
          <line x1="1" y1="1" x2="23" y2="23"></line>
        </svg>
      </div>
      <h2>Connection Failed</h2>
      <p>
        Waiting on backend. Make sure it is turned on i.e. run <code
          >./chemOrc gui</code
        >. Reconnecting...
      </p>
      <div class="reconnect-spinner"></div>
    </div>
  </div>
{/if}

<!-- Single-operation blocking overlay: shown while a mutating operation runs
     without its own modal (streaming operations show the execution-log modal
     instead), or when another tab/session holds the operation gate. -->
{#if connectionState !== "logged-out" && ((operationInProgress && !showTerminalLogs) || remoteOperation)}
  <div class="offline-overlay" role="alert" aria-busy="true">
    <div class="offline-card" class:operation-card={operationProgress.now.lines.length > 0}>
      <h2>{(!remoteOperation && operationProgress.now.title) || "Operation in progress"}</h2>
      <p>
        {#if remoteOperation}
          Another session is running: <code>{remoteOperation}</code>
        {:else}
          Please wait — the interface is blocked until this is finished.
        {/if}
      </p>
      <OperationProgress progress={operationProgress.now} />
      <div class="reconnect-spinner"></div>
    </div>
  </div>
{/if}

<div class="app-shell">
  <Rail
    {currentPage}
    {showGettingStarted}
    {selectedInstance}
    {settingsState}
    {systemInfo}
    {systemInfoError}
    bind:uiTheme
    {navigateTo}
    {fetchSystemInfo}
    onLogout={() => sessionController.logout(apiToken)}
  />

  <!-- Main column: top bar + scrollable content -->
  <div class="main-col">
    <div class="topbar">
      <div class="topbar-left">
        {#if instances.length > 0}
          <label class="inst-chip">
            <span class="chip-eyebrow">instance</span>
            <select
              aria-label="Selected instance"
              class="instance-name"
              value={selectedInstance}
              on:change={async (e) => {
                const picker = e.currentTarget;
                // a failed switch keeps the old instance: show it again
                if (!(await selectInstance(picker.value))) picker.value = selectedInstance;
              }}
            >
              <option value="" disabled>-- choose --</option>
              {#each instances as name}
                <option value={name}>{name}</option>
              {/each}
            </select>
          </label>
          <button class="chip-btn btn-start" on:click={() => (showNewInstanceModal = true)}
            >+ New</button
          >
        {/if}
      </div>
    </div>

  <main class="scroll-region">

    {#if currentPage === 'start'}
      <GettingStartedView
        onboarding={onboardingState}
        settings={settingsState}
        onNewInstance={() => (showNewInstanceModal = true)}
        onSetUpProxy={setUpProxy}
        onRecoverSite={() => recoverSite.open()}
      />
    {:else if currentPage === 'instance'}
      <InstanceView
        {mergedItems}
        fetches={fetchStates}
        on:retry={(e) => retryInstanceFetch(e.detail.area)}
        {privileges}
        {health}
        {networks}
        {address}
        backups={backupsState}
        settings={settingsState}
        tools={systemToolsState}
        onOpenRestoreBackupModal={() => {
          restoreGivenName = selectedInstance;
          restoreAccessAddress = "http://localhost";
          restorePort = "";
          restoreExternalFile = "";
          restoreDBFile = "";
          restoreDataFile = "";
          showRestoreBackupModal = true;
        }}
        onOpenRecoverSite={() => recoverSite.open()}
        onExecuteRestoreArchive={(id) => openRestoreWizard(id)}
        on:newInstance={() => (showNewInstanceModal = true)}
        on:performAction={(e) => instanceActions.performAction(e.detail.action)}
        on:pingInstance={() => instanceActions.pingInstance()}
        on:openLogsViewer={(e) => openLogsViewer(e.detail.service)}
        on:toggleService={(e) => servicesConfigsController.toggleService(selectedInstance, e.detail.service)}
        on:setPrivileges={(e) => setPrivileges(e.detail.level)}
        on:setNetworks={(e) => setNetworks(e.detail.mode)}
        on:setAddress={(e) => setAddress(e.detail.address)}
        on:openConfigEditor={(e) => servicesConfigsController.openConfigEditor(selectedInstance, e.detail.name, e.detail.kind)}
        on:confirmDeleteConfig={(e) => servicesConfigsController.confirmDeleteConfig(e.detail.name)}
        on:triggerPortionBackup={(e) => instanceActions.triggerPortionBackup(e.detail.type)}
        on:openDuplicateModal={() => {
          duplicateName = selectedInstance + "-copy";
          showDuplicateModal = true;
        }}
        on:openRollbackModal={() => openRestoreWizard("")}
        on:openUpgradeModal={() => {
          upgradeUse = "embedded";
          upgradeAction = "all";
          upgradeStartAfter = false;
          upgradeTakeSnapshot = true;
          showUpgradeModal = true;
        }}
        on:openPatchModal={() => (showPatchModal = true)}
        on:openServicesPanel={() => (showServicesPanel = true)}
        on:resetVolumeConfirm={() => {
          destructiveConfirmText = "";
          destructiveDryRun = false;
          showResetConfirmModal = true;
        }}
        on:removeInstanceConfirm={() => {
          destructiveConfirmText = "";
          destructiveDryRun = false;
          removeForce = false;
          showRemoveInstanceConfirmModal = true;
        }}
      />
    {:else if currentPage === 'users'}
      <UsersView
        users={usersState}
        statusLoading={!fetchStates.status}
        onOpenNewUserModal={() => (showNewUserModal = true)}
        onConfirmDeleteUser={() => (showDeleteUserConfirmModal = true)}
        onConfirmResetTwoFactor={() => (showResetTwoFactorModal = true)}
        onNewInstance={() => (showNewInstanceModal = true)}
      />
    {:else if currentPage === 'logs'}
      <LogsView
        {selectedInstance}
        {services}
        {BACKEND_URL}
        bind:service={logsService}
        bind:reference={logReference}
        onNewInstance={() => (showNewInstanceModal = true)}
      />
    {:else if currentPage === 'workspace'}
      <WorkspaceExplorer
        workspaceFiles={$storeWorkspaceFiles}
        workspaceFilesLoading={$storeWorkspaceFilesLoading}
        {BACKEND_URL}
        {loading}
        on:uploadStart={() => {
          setLoading(true);
          errorMessage = "";
          successMessage = "";
        }}
        on:uploadSuccess={(e) => {
          setLoading(false);
          successMessage = e.detail.message;
          workspaceState.fetchWorkspaceFiles();
        }}
        on:uploadError={(e) => {
          setLoading(false);
          if (e.detail.error) errorMessage = e.detail.error;
        }}
        on:openFile={(e) => {
          workspaceState.openWorkspaceFile(e.detail.path);
        }}
        on:retry={() => workspaceState.fetchWorkspaceFiles()}
      />
    {:else if currentPage === 'plugins'}
      <PluginsView settings={settingsState} tools={systemToolsState} certificateWarnings={systemInfo?.certificateWarnings ?? []} />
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
      onNewInstance={() => (showNewInstanceModal = true)}
    />
  </main>
  </div>
</div>

<!-- Modal Dialogs -->

<!-- New Instance Modal -->
<NewInstanceModal
  show={showNewInstanceModal}
  {loading}
  progress={operationProgress.now}
  {showTerminalLogs}
  {terminalOutput}
  on:close={() => {
    showNewInstanceModal = false;
    showTerminalLogs = false;
  }}
  on:create={(e) => {
    newInstanceName = e.detail.name;
    newInstanceAddress = e.detail.address;
    newInstancePort = e.detail.port;
    newInstanceUse = e.detail.use;
    instanceActions.createInstance();
  }}
/>

<CommandLogModal
  {errorMessage}
  {loading}
  {operationProgress}
  {showNewInstanceModal}
  bind:showTerminalLogs
  {terminalCommandFailed}
  {terminalOutput}
/>

<!-- New User Modal -->
<NewUserModal
  show={showNewUserModal}
  {loading}
  on:close={() => (showNewUserModal = false)}
  on:create={(e) => {
    showNewUserModal = false;
    usersState.createUser(selectedInstance, e.detail);
  }}
/>

<ResetConfirmModal
  bind:destructiveConfirmText
  bind:destructiveDryRun
  {instanceActions}
  {selectedInstance}
  bind:showResetConfirmModal
/>

<RemoveInstanceModal
  bind:destructiveConfirmText
  bind:destructiveDryRun
  {instanceActions}
  bind:removeForce
  {selectedInstance}
  bind:showRemoveInstanceConfirmModal
/>

<ResetTwoFactorModal
  {selectedInstance}
  bind:showResetTwoFactorModal
  {usersState}
/>

<DeleteUserModal
  {selectedInstance}
  bind:showDeleteUserConfirmModal
  {usersState}
/>


<!-- Configuration Editor Modal -->
<ConfigEditorModal
  show={showConfigEditorModal}
  {selectedInstance}
  {selectedConfigName}
  {configs}
  {loading}
  {structuredConfigData}
  {structuredImageKeys}
  {structuredImageSections}
  {structuredSections}
  backendUrl={BACKEND_URL}
  fetchState={configFetch}
  on:retry={() => servicesConfigsController.openConfigEditor(selectedInstance, selectedConfigName, configKindForFilename(configs, selectedConfigName))}
  on:close={() => {
    servicesConfigsController.cancelConfigOpen();
    showConfigEditorModal = false;
  }}
  on:saveStructuredKey={async (e) => {
    const res = await servicesConfigsController.setStructuredConfigValue(
      selectedInstance,
      e.detail.kind,
      e.detail.key,
      e.detail.value,
      e.detail.section
    );
    if (res && res.changed && res.wasRunning) {
      showConfigRestartConfirmModal = true;
    }
  }}
  on:envSaved={async (e) => {
    await servicesConfigsController.refreshStructuredConfig(selectedInstance, e.detail.kind);
    if (e.detail.changed && e.detail.wasRunning) {
      showConfigRestartConfirmModal = true;
    }
  }}
  on:deleteStructuredKey={async (e) => {
    const res = await servicesConfigsController.deleteStructuredConfigKey(
      selectedInstance,
      e.detail.kind,
      e.detail.key,
      e.detail.section
    );
    if (res && res.changed && res.wasRunning) {
      showConfigRestartConfirmModal = true;
    }
  }}
/>

<!-- Patches (the image's chemotion patch command) -->
<PatchModal
  show={showPatchModal}
  instanceName={selectedInstance}
  onclose={() => (showPatchModal = false)}
  onchanged={() => fetchInstanceStatus(selectedInstance)}
/>

<!-- Services: versions, pins, rollback (instance settings services) -->
<ServicesPanel
  show={showServicesPanel}
  instanceName={selectedInstance}
  onclose={() => (showServicesPanel = false)}
  onchanged={() => servicesConfigsController.fetchServices(selectedInstance)}
/>

<ConfigDeleteModal
  {selectedConfigName}
  {selectedInstance}
  {servicesConfigsController}
  bind:showConfigDeleteConfirmModal
  bind:showConfigRestartConfirmModal
/>

<ConfigRestartModal
  {instanceActions}
  {selectedConfigName}
  {selectedInstance}
  bind:showConfigEditorModal
  bind:showConfigRestartConfirmModal
/>

<PrivilegesRestartModal
  {instanceActions}
  {selectedInstance}
  bind:showPrivilegesRestartModal
/>

<AddressRestartModal
  {instanceActions}
  {selectedInstance}
  bind:showAddressRestartModal
/>

<NetworksRestartModal
  {instanceActions}
  {selectedInstance}
  bind:showNetworksRestartModal
/>

<!-- Workspace File Editor Modal -->
<WorkspaceFileModal workspace={workspaceState} {loading} />

<DuplicateInstanceModal
  bind:duplicateName
  {instanceActions}
  {loading}
  {selectedInstance}
  bind:showDuplicateModal
/>

<RestoreWizardModal
  {instanceActions}
  {loading}
  {restoreArchiveId}
  bind:restoreMoveBackups
  bind:restoreMoveSchedules
  bind:restoreNameWarned
  bind:restoreRemoveRetired
  {restoreResult}
  bind:restoreStep
  bind:restoreTakeName
  bind:rollbackName
  bind:rollbackSnapshot
  {rollbackSnapshots}
  {rollbackSnapshotsError}
  {selectedInstance}
  bind:showRollbackModal
/>

<UpgradeInstanceModal
  {instanceActions}
  {loading}
  {selectedInstance}
  bind:showUpgradeModal
  bind:upgradeAction
  bind:upgradeStartAfter
  bind:upgradeTakeSnapshot
  bind:upgradeUse
/>

<RecoverSiteModal recover={recoverSite} />

<RestoreBackupModal
  {instanceActions}
  {loading}
  bind:restoreAccessAddress
  bind:restoreDBFile
  bind:restoreDataFile
  bind:restoreExternalFile
  bind:restoreGivenName
  bind:restorePort
  bind:showRestoreBackupModal
/>


<style>
  .offline-overlay {
    position: fixed;
    top: 0;
    left: 0;
    width: 100vw;
    height: 100vh;
    background-color: rgba(15, 23, 42, 0.65);
    backdrop-filter: blur(6px);
    z-index: 999999;
    display: flex;
    align-items: center;
    justify-content: center;
    animation: fadeInOverlay 0.3s ease-out forwards;
  }

  .offline-card {
    background-color: var(--bg-secondary);
    border: 1px solid var(--border-color);
    border-radius: var(--radius-lg, 12px);
    padding: 32px 40px;
    text-align: center;
    box-shadow: 0 25px 50px -12px rgba(0, 0, 0, 0.5);
    max-width: 420px;
    width: 90%;
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 20px;
    color: var(--text-primary, #f8fafc);
  }

  .offline-icon {
    color: var(--color-danger);
    animation: pulseIcon 2s infinite;
  }

  .operation-card {
    max-width: 720px;
  }

  .offline-card h2 {
    margin: 0;
    font-size: 22px;
    font-weight: 600;
    color: var(--text-primary);
  }

  .offline-card p {
    margin: 0;
    font-size: 14px;
    line-height: 1.5;
    color: var(--text-muted);
  }

  .offline-card p code {
    background-color: var(--bg-primary, rgba(0, 0, 0, 0.2));
    padding: 2px 6px;
    border-radius: 4px;
    font-family: monospace;
    font-size: 13px;
    color: var(--color-warning, #f59e0b);
  }

  .reconnect-spinner {
    width: 24px;
    height: 24px;
    border: 3px solid rgba(255, 255, 255, 0.1);
    border-top: 3px solid var(--color-primary);
    border-radius: 50%;
    animation: spin 1s linear infinite;
    margin-top: 8px;
  }

  @keyframes fadeInOverlay {
    from {
      opacity: 0;
    }
    to {
      opacity: 1;
    }
  }

  @keyframes pulseIcon {
    0%,
    100% {
      transform: scale(1);
      opacity: 1;
    }
    50% {
      transform: scale(1.1);
      opacity: 0.8;
    }
  }

  @keyframes spin {
    0% {
      transform: rotate(0deg);
    }
    100% {
      transform: rotate(360deg);
    }
  }
</style>
