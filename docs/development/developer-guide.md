# Developer guide

For everyone who changes chemOrc. It describes how the program is built, one subsystem per page; the reasons for
the big decisions are in [Design decisions](design-decisions.md).

| You work on | Page |
| --- | --- |
| Anything: the layers, the packages, running programs, errors, logging | [Architecture and conventions](architecture.md) |
| A build from source, the tests, the command reference | [Building, testing and releasing](building-and-testing.md) |
| The compose files, services, privileges, networks, the ELN's configuration files | [Compose files and services](compose-and-services.md) |
| Creating, upgrading, restoring and removing instances, users, backups | [Instances, users and backups](lifecycle-and-backups.md) |
| The dashboard's server or its page | [The dashboard: server and page](dashboard-server.md) |
| A command, a page or a route: what is in all three | [CLI, dashboard and API parity](parity.md) |
| The service matrix, the patch feed, the image history, the privilege sets | [Data that follows the ELN releases](eln-releases.md) |
| How it starts, `gui connect`, a duplicate to another host | [Control flow](control-flow.md) |
| A release | [Release checklist](release-checklist.md) |
| The end of the chemCLI takeover | [Removing the chemCLI takeover](removing-the-takeover.md) |
