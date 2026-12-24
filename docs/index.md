# chemOrc documentation

chemOrc installs, runs, backs up and upgrades [Chemotion ELN](https://chemotion.net) on a computer with
Docker, through a dashboard in the browser or on the command line. New here? Read
[What chemOrc does](start/overview.md), then [install it](start/install.md).

## Guides

One page for each task. Most start in the dashboard and end with the same steps on the command line.

### Start

- **[What chemOrc does](start/overview.md)**: the dashboard, the command line, the ELN versions it manages.
- **[Installing chemOrc and making the first instance](start/install.md)**
- **[Migrating from chemCLI](start/migrating-from-chemcli.md)**: what it changes, and how to go back.
- **[The dashboard](start/dashboard.md)**: its pages, the token and the sign-in.
- **[Remote access to the dashboard](start/remote-access.md)**: of a server, over SSH.
- **[How chemOrc works](start/concepts.md)**: instances, the commands, the compose files.

### Your instance

- **[Running an instance](instance/instance.md)**: start and stop, reboots, several instances, the address.
- **[Backups](instance/backups.md)**: snapshots and archives, schedules, remote places, encryption.
- **[Restoring a backup](instance/restoring.md)**, also on a new machine.
- **[Upgrading the ELN](instance/upgrading-the-eln.md)**, and patches between releases.
- **[Services](instance/services.md)**: which run, their versions, their privileges and networks.
- **[Settings of the ELN](instance/eln-settings.md)**: accounts, e-mail, configuration files.
- **[Users](instance/users.md)**
- **[Status, logs and consoles](instance/logs-and-consoles.md)**, and what to do when something goes wrong.

### Your computer

- **[Reverse proxy](computer/reverse-proxy.md)**: nginx, Apache or Traefik, one host name for each instance.
- **[HTTPS](computer/https.md)**: with Let's Encrypt or your own certificate.
- **[Your own reverse proxy](computer/own-reverse-proxy.md)**: what an instance needs from an nginx or Apache you
  already run.
- **[Sign-in with the institution's account](computer/sign-in.md)**: which way to take; then
  [Shibboleth](computer/shibboleth.md) or [OpenID Connect](computer/oidc.md).
- **[Dashboards](computer/dashboards.md)**: logs, visitors, how busy the computer is.
- **[Alerts](computer/alerts.md)**: a message when a scheduled job fails.
- **[Updating, cleaning up and removing chemOrc](computer/maintenance.md)**, and the history of its files.
- **[Isolated installations](computer/isolated-installations.md)** (Beta): computers without internet access.
- **[Outgoing addresses](computer/outgoing-addresses.md)**: what a strict firewall has to let through.

## Reference

- **[Using the command line](reference/command-line.md)**: scripts, colours, `--accessible`, Tab.
- **[Command reference](cli/README.md)**: every command and flag, generated from the program.
- **[Security](reference/security.md)**: what is encrypted and how, the files that hold secrets, Docker as root.
- **[Telemetry](reference/privacy-telemetry.md)**: what chemOrc reports if you agree, and your rights.
- **[Changelog](https://github.com/Chemotion/ChemOrc/blob/main/CHANGELOG.md)**

## Developing chemOrc

- **[Developer guide](development/developer-guide.md)**: how it is built. Start here to change it.
- **[Design decisions](development/design-decisions.md)**: why it is built that way, and what each decision costs.
- **[Control flow](development/control-flow.md)**: starting up, `gui connect`, a duplicate to another host.
- **[Release checklist](development/release-checklist.md)**: a new ELN release, a chemOrc release, regular checks.
