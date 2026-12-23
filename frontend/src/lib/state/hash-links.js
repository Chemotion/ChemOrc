// Following the links into the page: `#backups` opens the Backups page and
// `#logs/<instance>/<service>` (lib/util/logs-link.js) the Logs page on that
// service, from a notice, a new tab or a bookmark. The hash is taken off the
// address once it is followed, so that the same link works again.
import { logsTarget } from "../util/logs-link.js";

const BACKUPS = "#backups";

export function createHashLinks({ isLoggedOut, isInstance, openBackups, openLogs, setError }) {
  const takeHashOff = () => window.history.replaceState({}, document.title, window.location.pathname + window.location.search);

  // follow opens the page the address's hash names; any other hash stays.
  return function follow() {
    // a link meets the login gate first: it is followed after the login
    if (isLoggedOut()) return;
    if (window.location.hash === BACKUPS) {
      takeHashOff();
      openBackups();
      return;
    }
    const target = logsTarget(window.location.hash);
    if (target === null) return;
    takeHashOff();
    if (target.instance && !isInstance(target.instance)) {
      setError(`The link names the instance ${target.instance}, which is not there.`);
      return;
    }
    openLogs(target);
  };
}
