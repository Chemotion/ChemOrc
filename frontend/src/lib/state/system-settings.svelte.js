// What the Plugins and the Advanced page show of this installation: the
// reverse proxy, the web tools and the guided sign-ins, the clean-up and
// telemetry, each a module of its own. The messages and the loading state go
// through the caller's `notify` (feedback.svelte.js).
import { createCleanup } from "./cleanup.svelte.js";
import { joinState } from "./join-state.js";
import { createOidcGuide } from "./oidc-guide.svelte.js";
import { createProxySettings } from "./proxy-settings.svelte.js";
import { createTelemetry } from "./telemetry.svelte.js";
import { createWebTool } from "./web-tool.svelte.js";

// onInstancesChanged runs after a change of the instances (a removal): the
// dashboard reads the list and the selection again.
// isReady: false until the page knows it is logged in; the cards that read
// themselves when shown wait for it (a read before the login would only be
// refused, and counted against the address).
export function createSettingsState({ notify, onInstancesChanged, isReady = () => true }) {
  // The plugins that are web tools.
  const dozzle = createWebTool({ notify, name: "dozzle", title: "Dozzle", settings: { scopeChemOrc: true } });
  const goaccess = createWebTool({ notify, name: "goaccess", title: "Network Dashboard", settings: { anonymize: true } });
  const glances = createWebTool({ notify, name: "glances", title: "System Dashboard" });

  const oidcGuide = createOidcGuide({ notify });

  // the Network Dashboard stops with the proxy
  const proxy = createProxySettings({ notify, onInstancesChanged, onRemoved: () => goaccess.fetchStatus() });
  const cleanup = createCleanup({ notify, onInstancesChanged });
  const telemetry = createTelemetry({ notify });

  function fetchWebTools() {
    dozzle.fetchStatus();
    goaccess.fetchStatus();
    glances.fetchStatus();
  }

  // what the sidebar's Tools and the Plugins page show
  function fetchTools() {
    proxy.view.fetchProxyStatus();
    fetchWebTools();
  }

  function fetchAll() {
    fetchTools();
    cleanup.view.fetchStaleResources();
    telemetry.view.fetchTelemetry();
  }

  // reset: the session ended; nothing read or typed here stays, and the next
  // login reads it all again
  function reset() {
    for (const part of [proxy, cleanup, telemetry, dozzle, goaccess, glances]) part.reset();
    oidcGuide.forget();
  }

  return joinState(proxy.view, cleanup.view, telemetry.view, {
    reset,
    get oidcGuide() {
      return oidcGuide;
    },
    dozzle,
    goaccess,
    glances,
    get ready() {
      return isReady();
    },
    fetchAll,
    fetchTools
  });
}
