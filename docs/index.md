# chemOrc documentation

`chemOrc` is the Docker orchestration tool for [Chemotion ELN](https://chemotion.net) —
a Cobra CLI plus an optional local web dashboard for installing, running, backing up,
and upgrading one or more Chemotion ELN instances on a machine.

## Guides

- **[User guide](user-guide.md)** — installation, core concepts, everyday CLI
  workflows (instances, backups/restore, upgrades, users, services), and the web
  dashboard's login flow. Start here if you're running chemOrc.
- **[Air-gapped installations](airgapped.md)** — running chemOrc without internet access:
  parcels, `--airgap`, and what doesn't work. Discouraged; read it before going that way.
- **[Outgoing addresses](outgoing-addresses.md)** — every internet address the ELN, its services, the
  users' browsers, chemOrc and Docker contact, for a site with a strict firewall, and how to test them.
- **[Security](security.md)** — what chemOrc encrypts and with which algorithms: the
  reverse proxy's TLS (hybrid post-quantum key exchange), certificates, the Shibboleth SP
  key, SSH (and which keys to use), the installation identity, telemetry and backups.
- **[Your own reverse proxy](own-reverse-proxy.md)** — what an instance needs from an nginx or
  Apache you already run, and Shibboleth sign-in with your own Apache.
- **[Shibboleth sign-in](shibboleth.md)** — signing in with the institution's account through
  chemOrc's own Apache or one your institution runs: setting it up, registering with the identity provider, accounts,
  upkeep, and troubleshooting.
- **[OpenID Connect sign-in](oidc.md)** — signing in with an account at another service (OpenID
  Connect): what to ask the provider for, setting it up in the dashboard or on the command line,
  testing, switching off, and troubleshooting. Works with any reverse proxy.
- **[Telemetry](privacy-telemetry.md)** — what chemOrc reports if you agree, and your rights.
- **[Developer guide](developer-guide.md)** — architecture and design reference for
  `engine` (business logic) and the parts of `api` (the GUI's HTTP backend) that are
  load-bearing for understanding it: configuration/state handling, compose-file
  generation, the instance lifecycle, the backup/restore/archive subsystems, the GUI
  server's auth/session/idle-shutdown design, and testing conventions. Start here if
  you're modifying chemOrc itself.
- **[Release checklist](release-checklist.md)** — for maintainers: what to do for a new ELN
  release, for every chemOrc release, and regularly (vulnerability checks).
- **[Design decisions](design-decisions.md)** — why chemOrc is built the way it is: each
  decision with its reason and what it costs. Read it before you change something fundamental.
- **[Control flow](control-flow.md)** — how chemOrc starts up, how `gui connect` reaches a
  remote dashboard through SSH, and how a duplicate to another host talks to the chemOrc there.
- **[CLI command reference](cli/README.md)** — the exhaustive, generated per-command
  flag reference, produced directly from the tool via Cobra's own documentation
  generator (`github.com/spf13/cobra/doc`). Start at
  [`cli/chemOrc.md`](cli/chemOrc.md).

## Also in this repository

- `README.md` (repository root) — project overview and compatibility table.
- `CHANGELOG.md` — user-facing release notes.
