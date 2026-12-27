// What the Logs page shows: the service chosen, an error reference of
// chemOrc's own log, and the instance when it is another than the selected
// one. Only a link (hash-links.js) names another instance, which is looked at
// without switching to it: a switch is refused while an operation runs, which
// is when such a link is offered.
// openPage(then) opens the page, now or later, and calls then after that.
export function createLogsPage({ openPage }) {
  let service = $state("all"); // "all" for every service
  let instance = $state(""); // "" follows the selected instance
  // the service the link named: another instance's services are not known
  // here, so the list offers the one the link named, whatever is chosen
  let linkedService = $state("");
  // the error reference chemOrc's own log is opened on (see ErrorText)
  let reference = $state("");

  function openService(name) {
    // once the page is open, see openLinked
    openPage(() => {
      service = name || "all";
    });
  }

  return {
    get service() {
      return service;
    },
    set service(name) {
      service = name;
    },
    get reference() {
      return reference;
    },
    set reference(ref) {
      reference = ref;
    },
    get instance() {
      return instance;
    },
    // the services to choose from, given those of the selected instance
    servicesOf(selected) {
      if (!instance) return selected;
      return linkedService ? [{ name: linkedService }] : [];
    },
    openService,
    openReference(ref) {
      openPage(() => {
        reference = ref;
      });
    },
    // openLinked: target is {instance, service}, see logsTarget
    openLinked(target, selectedInstance) {
      // once the page is open, which may wait for the user's answer about
      // what isn't saved on the page left (or never come)
      openPage(() => {
        service = target.service || "all";
        instance = target.instance !== selectedInstance ? target.instance : "";
        linkedService = service === "all" ? "" : service;
      });
    },
    // pageOpened: only a link shows another instance's logs
    pageOpened() {
      instance = "";
    },
    // followSelected: another instance was selected
    followSelected() {
      instance = "";
      linkedService = "";
    },
    // reset: the session ended
    reset() {
      instance = "";
      linkedService = "";
      service = "all";
      reference = "";
    }
  };
}
