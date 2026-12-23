# Dashboards: logs, visitors and how busy the computer is

chemOrc can run three small tools beside your instances. Each is set up on the **Plugins** page, or on the command
line, and opened from the dashboard under **Tools**.

## Log viewer (Dozzle)

`system plugins dozzle configure` writes Dozzle's compose project (one per installation, port
24367 unless you pick another, published on `127.0.0.1` only); `start` and `stop` run and remove it.
Dozzle comes ready to use: there is no setup wizard and no second password, and it can only show
logs, not open a terminal in a container or stop one. Besides Dozzle the project
holds a small log container, `chemorc-log-<id>` (the pinned busybox image), that follows
chemOrc's own `logs/chem_orc.log` through a read-only mount of the `logs/` folder of the work folder (so it keeps following the
log across its rotation). chemOrc's log therefore
shows in Dozzle beside your services' logs, with chemOrc's labels, and goes away with Dozzle
(`stop`, and `system maintain uninstall`).

The ELN's container in Dozzle has a link to the ELN's web address (the address you open it at, behind
chemOrc's proxy the proxy's); it follows a change of address when the containers are made again.

Dozzle serves its pages under `/dozzle/`, and chemOrc's dashboard serves it there on its own
address, behind the dashboard's sign-in: *Log Viewer (Dozzle)* on the dashboard's Plugins page shows
an **Open Dozzle** link (a new tab) while Dozzle runs, the same link locally, on a headless
server and through `gui connect`. A tab opened from the dashboard shares its sign-in; opened
without it, `/dozzle/` asks you to sign in to the dashboard first. On the machine Dozzle runs on
it also answers directly at `http://127.0.0.1:24367/dozzle/` (your port), which
`system plugins dozzle status` prints along with the dashboard's path. To reach it from another
machine without the dashboard, forward the port yourself: `ssh -L 24367:127.0.0.1:24367 <server>`,
then open `http://127.0.0.1:24367/dozzle/`.

## Network Dashboard (GoAccess)

The Network Dashboard shows how many people visit your instances, when, and which pages they
open. It reads the reverse proxy's log, with the program GoAccess.

```bash
./chemOrc system plugins goaccess configure   # port 24368, or the next free one
./chemOrc system plugins goaccess start
```

Open it from chemOrc's dashboard, at `/goaccess/`, behind the dashboard's sign-in; this works on a
headless server and through `gui connect` too. It has no address of its own.

It needs a reverse proxy before it can be set up, on the command line, in the dashboard and through
the API alike. Until there is one, its card on the *Plugins* page stays visible and says so. Once
set up it stays when you change the proxy or remove it for a while; its page then says that it is
waiting for the proxy's log. It works with nginx, Traefik and Apache alike.

It leaves out the last part of each visitor's address. `configure --full-addresses` keeps the full
address from then on (`--full-addresses=false` goes back). Its figures are kept for a year, over
restarts, in the folder `goaccess`.

## System Dashboard (Glances)

The System Dashboard shows how busy the machine is that runs your instances: its processor, memory,
disks and network, the running processes and containers, and its sensors (temperatures, battery). It
uses the program Glances.

```bash
./chemOrc system plugins glances configure   # port 24369, or the next free one
./chemOrc system plugins glances start
```

Open it from chemOrc's dashboard, at `/glances/`, behind the dashboard's sign-in; like the Network
Dashboard it has no address of its own. Press `h` on the page for its keys, for example to sort the
processes. In the list of disks, names begin with `/rootfs`: `/rootfs/home` is the machine's `/home`.

It only shows; nothing can be changed there. Everyone who can sign in to the dashboard sees how
the machine's programs were started, and that can contain a password. The state of the disks'
hardware (SMART) is left out, because it needs full access to the disks.

**With Docker Desktop** (Windows, macOS), the figures are those of the virtual machine that Docker
runs in, and there are none for the network. Under the disks, *chemOrc folder* is the disk that holds
chemOrc's folder, and *Docker data* the one that holds the instances' data.
