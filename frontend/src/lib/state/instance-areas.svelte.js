// What the Instance page shows of the selected instance, area by area:
// services, configuration files (with the one open in the editor), health,
// privileges, networks and address. Each area is read, tried again and dropped
// on its own; a change that needs a restart opens its restart offer.
import { createAddressController } from "../util/address.js";
import { createHealthController } from "../util/health.js";
import { createNetworksController } from "./networks.js";
import { createPrivilegesController } from "./privileges.js";
import { ENV_FILE, WELCOME_FILE, configKindForFilename, createServicesConfigsController } from "./services-configs.js";

const NO_ROUTING = { routed: false, noProxy: false };

export function createInstanceAreas({ notify, dialogs, getSelectedInstance }) {
  let services = $state([]);
  let configs = $state([]);
  let fileRevision = $state(0); // counts the changes of the files
  let health = $state(null); // the ones that are null: until read
  let privileges = $state(null);
  let networks = $state(null);
  let address = $state(""); // "" until read
  // whether chemOrc's reverse proxy routes the instance, or it is kept out on
  // purpose
  let routing = $state(NO_ROUTING);
  // the fetch state ({loading, error}) of each area, by its name
  let fetches = $state({});
  const setFetchState = (area, state) => (fetches = { ...fetches, [area]: state });

  // The file open in the editor, edited key by key: the key/value map of its
  // kind, the image's own keys, its two sections, and the editor's own fetch
  // ({loading, error}), which is shown inside it
  const closedFile = () => ({ name: "", data: {}, imageKeys: null, imageSections: null, sections: null, fetch: { loading: false, error: "" } });
  const file = $state(closedFile());

  const servicesConfigs = createServicesConfigsController({
    notify,
    bindings: {
      setFetchState,
      setServices: (v) => (services = v),
      setConfigs: (v) => (configs = v),
      filesChanged: () => (fileRevision += 1),
      setConfigFetch: (v) => (file.fetch = v),
      setSelectedConfigName: (v) => (file.name = v),
      setStructuredConfigData: (v) => (file.data = v),
      setStructuredImageKeys: (v) => (file.imageKeys = v),
      setStructuredImageSections: (v) => (file.imageSections = v),
      setStructuredSections: (v) => (file.sections = v),
      setShowConfigEditorModal: (show) => (dialogs.open.configEditor = show),
      setShowConfigDeleteConfirmModal: (show) => (dialogs.open.configDelete = show)
    }
  });
  const healthController = createHealthController({ bindings: { setHealth: (v) => (health = v), setFetchState } });
  const privilegesController = createPrivilegesController({ notify, bindings: { setPrivileges: (v) => (privileges = v), setFetchState } });
  const networksController = createNetworksController({ notify, bindings: { setNetworks: (v) => (networks = v), setFetchState } });
  const addressController = createAddressController({
    notify,
    bindings: { setAddress: (v) => (address = v), setRouting: (v) => (routing = v), setFetchState }
  });

  // Reads one area of an instance, by the name its fetch state has.
  const read = {
    services: servicesConfigs.fetchServices,
    configs: servicesConfigs.fetchConfigs,
    health: healthController.fetchHealth,
    privileges: privilegesController.fetchPrivileges,
    networks: networksController.fetchNetworks,
    address: addressController.fetchAddress
  };

  // change makes a change of an area and offers a restart when the running
  // instance needs one; after a failed one the area is read again, so the page
  // shows what is true.
  async function change(area, offer, request) {
    const result = await request(getSelectedInstance());
    if (!result) await read[area](getSelectedInstance());
    else if (result.restartNeeded) dialogs.open[offer] = true;
  }

  function offerConfigRestart(result) {
    if (result && result.changed && result.wasRunning) dialogs.open.configRestart = true;
  }

  return {
    get services() {
      return services;
    },
    get configs() {
      return configs;
    },
    // the .env among the files, which belongs to no service
    get envFile() {
      return configs.find((c) => c.name === ENV_FILE) ?? null;
    },
    get welcomeFile() {
      return configs.find((c) => c.name === WELCOME_FILE) ?? null;
    },
    get fileRevision() {
      return fileRevision;
    },
    get health() {
      return health;
    },
    get privileges() {
      return privileges;
    },
    get networks() {
      return networks;
    },
    get address() {
      return address;
    },
    get routing() {
      return routing;
    },
    get fetches() {
      return fetches;
    },
    file,
    servicesConfigs,
    setFetchState,
    read,

    // readAll reads the areas one after the other, for as long as isCurrent
    // says that the instance is still the one chosen; the health is read with
    // the status (selected-instance.svelte.js).
    async readAll(name, isCurrent) {
      for (const area of ["services", "configs", "privileges", "networks", "address"]) {
        await read[area](name);
        if (!isCurrent()) return;
      }
    },

    setPrivileges: (level) => change("privileges", "privilegesRestart", (name) => privilegesController.setPrivileges(name, level)),
    setNetworks: (mode) => change("networks", "networksRestart", (name) => networksController.setNetworks(name, mode)),
    setAddress: (value) => change("address", "addressRestart", (name) => addressController.setAddress(name, value)),
    // whether the reverse proxy routes the instance
    setProxyRouting: (routed) => change("address", "addressRestart", (name) => addressController.setProxyRouting(name, routed)),

    openFile: (name, kind) => servicesConfigs.openConfigEditor(getSelectedInstance(), name, kind),
    readFileAgain: () => servicesConfigs.openConfigEditor(getSelectedInstance(), file.name, configKindForFilename(configs, file.name)),
    closeFile() {
      servicesConfigs.cancelConfigOpen();
      dialogs.open.configEditor = false;
    },
    async saveKey({ kind, key, value, section }) {
      offerConfigRestart(await servicesConfigs.setStructuredConfigValue(getSelectedInstance(), kind, key, value, section));
    },
    async deleteKey({ kind, key, section }) {
      offerConfigRestart(await servicesConfigs.deleteStructuredConfigKey(getSelectedInstance(), kind, key, section));
    },
    // the form of the .env settings has saved by itself
    async envSaved(result) {
      await Promise.all([servicesConfigs.refreshStructuredConfig(getSelectedInstance(), result.kind), read.configs(getSelectedInstance())]);
      offerConfigRestart(result);
    },

    // drop: another instance is selected; what was read goes, and answers
    // still on their way are dropped.
    drop() {
      for (const c of [servicesConfigs, healthController, privilegesController, networksController, addressController]) c.reset();
      services = [];
      configs = [];
      health = null;
      privileges = null;
      networks = null;
      address = "";
      routing = NO_ROUTING;
      fetches = {};
      dialogs.open.configEditor = false;
      dialogs.open.welcomeMessage = false;
    },
    // reset: the session ended; the file of the editor may hold passwords
    reset() {
      Object.assign(file, closedFile());
    }
  };
}
