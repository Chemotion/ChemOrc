// Where the ELN gets its services, as decided on the Services page while the
// instance runs. A switch or another server there is only noted; "Restart ELN
// to Apply Changes" makes all of it with one restart, and "Discard Changes"
// drops it. Leaving the page meanwhile asks which of the two (mayLeave).
import { askChoice } from "./ask.svelte.js";
import { errorText, isBusyAnswer, readJSON } from "../util/http-error.js";
import { apiFetch, instancePath, sendJSON } from "./api.js";

export const APPLY_LABEL = "Restart ELN to Apply Changes";
export const DISCARD_LABEL = "Discard Changes";

// useOf is where the ELN gets a service now: its container ("here"), the
// server at address ("elsewhere"), or not at all ("off").
export const useOf = (service) => ({ source: service.source, address: service.source === "elsewhere" ? service.address : "" });
const same = (a, b) => a.source === b.source && a.address === b.address;

// flipped is what a click on the switch of a service makes of `use`: off, or
// where the ELN got the service before.
export function flipped(service, use = useOf(service)) {
  if (use.source !== "off") return { source: "off", address: "" };
  if (service.source !== "off") return useOf(service);
  return service.address ? { source: "elsewhere", address: service.address } : { source: "here", address: "" };
}

// getInstance names the instance shown; restart restarts it and resolves to
// whether that worked.
export function createServiceSwitches({ notify, getInstance, restart }) {
  // service -> {from, to}: the use when it was first changed, and as decided
  let noted = $state({});
  let written = false; // the decisions were sent, but the restart did not follow
  let working = $state(false);
  let revision = $state(0); // counts what may have changed the services

  const pending = $derived(Object.keys(noted).length > 0);

  // settle brings the noted services to their `side` ("to" or "from"), all of
  // them or none, and leaves alone what is there already.
  async function settle(side) {
    const instance = getInstance();
    const failed = (res, data, text) => {
      if (!(res.status === 409 && isBusyAnswer(data))) notify.setError(errorText(data, text));
      return false;
    };
    notify.setError("");
    notify.setSuccess("");
    notify.setLoading(true);
    try {
      const res = await apiFetch(instancePath(instance, "services"));
      const services = await readJSON(res);
      if (!res.ok) return failed(res, services, "The services could not be listed.");
      const now = Object.fromEntries((services || []).map((s) => [s.name, useOf(s)]));
      const changes = Object.entries(noted).filter(([name, note]) => now[name] && !same(now[name], note[side]));
      if (changes.length === 0) return true;
      // without an answer the changes may have been made all the same
      if (side === "to") written = true;
      const answer = await sendJSON(instancePath(instance, "services", "sources"), "POST", {
        services: Object.fromEntries(changes.map(([name, note]) => [name, note[side]]))
      });
      const data = await readJSON(answer);
      if (!answer.ok) {
        if (side === "to") written = false;
        return failed(answer, data, "The services could not be changed");
      }
      return true;
    } catch (e) {
      notify.setError("Request failed: " + e.message);
      return false;
    } finally {
      notify.setLoading(false);
    }
  }

  function reset() {
    noted = {};
    written = false;
  }

  // run does one of the two; what is noted stays when it did not work.
  async function run(steps) {
    if (working) return false;
    working = true;
    try {
      const done = await steps();
      if (done) reset();
      return done;
    } finally {
      working = false;
      revision += 1;
    }
  }

  const apply = () => run(async () => (await settle("to")) && (await restart()));
  // nothing was sent yet, as a rule: then there is nothing to take back
  const discard = () => run(async () => !written || (await settle("from")));

  return {
    get pending() {
      return pending;
    },
    get working() {
      return working;
    },
    get revision() {
      return revision;
    },
    // what is noted for a service ({source, address}), undefined for nothing
    noted: (service) => noted[service]?.to,

    // note keeps the decision about a service; one that is what the service
    // has already takes the former one back.
    note(service, to) {
      const from = noted[service.name]?.from ?? useOf(service);
      if (same(from, to) && same(useOf(service), to)) delete noted[service.name];
      else noted[service.name] = { from, to };
    },
    apply,
    discard,
    reset,

    // mayLeave says whether the page may be left, after asking what becomes of
    // the noted changes.
    async mayLeave() {
      if (!pending) return true;
      if (working) return false;
      const choice = await askChoice("You changed services, but the ELN was not restarted yet. The changes take effect with a restart.", {
        title: "Services Were Changed",
        cancel: "Go Back",
        choices: [
          { value: "discard", label: DISCARD_LABEL, role: "neutral" },
          { value: "apply", label: APPLY_LABEL, role: "apply" }
        ]
      });
      if (choice === "apply") return apply();
      if (choice === "discard") return discard();
      return false;
    }
  };
}
