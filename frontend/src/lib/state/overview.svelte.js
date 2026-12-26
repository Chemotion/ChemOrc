// Every instance at a glance (the All Instances page): one request for the
// list, then the health of each running instance, a few at a time, because it
// asks the containers and other servers. Read again each minute while shown.
import { getJSON, instancePath } from "./api.js";
import { BY_NAME, nextSort } from "../util/overview.js";
import { createLoad } from "./load-state.svelte.js";

const AT_ONCE = 4;
export const READ_EVERY = 60000; // ms

// isPaused: whether to skip the reading each minute for now (logged out, no
// connection, an operation runs)
export function createOverview({ isPaused = () => false } = {}) {
  let instances = $state([]);
  let readAt = $state(null); // when the list was read, null before
  let health = $state({}); // by instance: {data, error}; none until read
  let sort = $state(BY_NAME); // kept while other pages are open
  let reading = $state(0); // healths still to come
  const list = createLoad();
  let run = 0;
  let timer;

  async function readHealth(mine, names) {
    const rest = [...names];
    reading = rest.length;
    const worker = async () => {
      while (rest.length > 0 && mine === run) {
        const name = rest.shift();
        let result;
        try {
          result = { data: await getJSON(instancePath(name, "health")), error: "" };
        } catch (e) {
          result = { data: null, error: e.message };
        }
        if (mine !== run) return;
        health[name] = result;
        reading -= 1;
      }
    };
    await Promise.all(Array.from({ length: AT_ONCE }, worker));
  }

  // an instance that must be upgraded first refuses to say its health
  const upNames = () => instances.filter((i) => i.status === "Up" && !i.upgradeRequired).map((i) => i.name);

  function stop() {
    run += 1;
    clearTimeout(timer);
    list.reset();
    reading = 0;
  }

  async function read() {
    const mine = ++run;
    clearTimeout(timer);
    reading = 0;
    const ok = await list.load(
      () => getJSON("/api/system/overview"),
      (data) => {
        instances = data || [];
        readAt = new Date();
        const up = upNames();
        for (const name of Object.keys(health)) if (!up.includes(name)) delete health[name];
      }
    );
    if (ok) await readHealth(mine, upNames());
    if (mine === run) timer = setTimeout(tick, READ_EVERY);
  }

  function tick() {
    if (isPaused()) timer = setTimeout(tick, READ_EVERY);
    else read();
  }

  return {
    get instances() {
      return instances;
    },
    get health() {
      return health;
    },
    get readAt() {
      return readAt;
    },
    get loading() {
      return list.loading || reading > 0;
    },
    get error() {
      return list.error;
    },
    get sort() {
      return sort;
    },
    sortBy(key) {
      sort = nextSort(sort, key);
    },
    read,
    // stop: the page is left; answers still on their way are dropped
    stop,
    // reset: the session ended; nothing of what was read stays
    reset() {
      stop();
      instances = [];
      health = {};
      readAt = null;
      sort = BY_NAME;
    }
  };
}
