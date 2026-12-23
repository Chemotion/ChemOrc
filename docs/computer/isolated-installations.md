# Isolated installations (air-gapped)

> **Avoid this if you can.** Running chemOrc on a machine without internet access is
> tedious and limited: no self-updates, no image pulls, every update carried over by
> hand as a parcel built by the *identical* chemOrc version, and several features don't
> work at all. Use a networked installation unless you truly cannot. If you go ahead,
> read this page in full first.

An isolated installation runs on a computer without internet access; this page and chemOrc call it
*air-gapped* too. Its Docker images come in parcels, built on a networked computer by the same
chemOrc version.

> **Beta.** The air-gap features, parcels included, are Beta: expect rough edges, and test a
> parcel on a spare instance before you rely on it.

An air-gapped installation contacts none of the internet addresses of chemOrc and Docker. The full
list of what a networked installation contacts, for a site that only has a strict firewall, is in
[Outgoing addresses](outgoing-addresses.md).

## What doesn't work

- **No self-update and no update check.** `system maintain update` refuses; replace the
  `chemOrc` executable by hand with one downloaded on a connected machine.
- **Updates only through parcels** built on a connected machine by the *same* chemOrc
  build (see below), best from a parcel request the air-gapped host writes.
- **Let's Encrypt certificates** (`system plugins proxy configure --ssl-type letsencrypt`) need the
  internet: chemOrc doesn't offer them and refuses the option. Use `self-signed` or `custom`.
- **The Apache + Shibboleth proxy** builds its image locally with `apt-get`, which needs
  the internet: `system plugins sign-in shibboleth idp` refuses (the plain Apache proxy works, and so
  does Shibboleth with [an Apache of your institution](shibboleth.md)).
- **No image is ever pulled.** chemOrc runs Docker with `--pull never` (`docker run`,
  `docker compose up`, which needs a Compose that knows `up --pull`) and refuses `pull`, so a
  command that needs an image missing from the local cache fails instead — for a
  helper image with a message naming it and the parcel. Commands that create
  containers (`instance new fresh`, `instance upgrade`, `instance maintain reset`) therefore only work
  with images already loaded; use `system maintain parcel import`/`upgrade`, which load the
  images first.
- **The compose file needs no network.** `instance new fresh` and `instance upgrade` use the
  compose file built into chemOrc by default (`--use embedded`, the first entry of the menu
  and of the dashboard's list), so nothing is downloaded for it. The other choices — a
  pinned compose file of another ELN version, or a URL of your own — need the network; a
  path to a compose file of your own works offline. A newer ELN than this chemOrc ships
  means a newer chemOrc first, carried over by hand.

- **The converter starts without the internet.** It would fetch three vocabulary files from
  `www.w3.org` at each start, and stop with an error behind a firewall that answers with a page
  of its own. chemOrc sends that one name nowhere in the converter's container, so it uses the
  same files from its image.
- **Patches from a repository are refused.** `instance settings patch add <repo-url> <sha>...`
  makes the container fetch the commits from the internet, so it fails. Add patches as
  files instead: `instance settings patch add <file|folder>` takes `git format-patch`
  files, and works without internet.
- **Roll-back works, with two conditions.** `instance backup restore` builds a new instance
  from a snapshot of the failed one. The snapshot must be a full one: it carries its own
  compose file, so nothing is downloaded. And the images of the old ELN version must still
  be in Docker. On an air-gapped installation `system maintain cleanup` never offers the
  images of the previous ELN release, but a manual `docker image prune` removes them. If
  they are gone, load them again with a parcel built for that ELN version.
- **Features of the ELN itself** that need the internet (for example looking up
  molecules or literature online) are not controlled by chemOrc. They fail or stay empty
  while the machine is offline. The ELN documentation at https://chemotion.net/docs
  says which features these are.
- **Telemetry never sends.** An air-gapped installation does not send the optional
  monthly report, even if you turned it on earlier.
- **Web addresses.** Always use HTTPS for `--address`. Inside a closed network, use a
  certificate from your own authority (`--ssl-type custom`) or a self-signed one
  (`--ssl-type self-signed`); neither needs the internet.

## Installing and updating with parcels (`system maintain parcel`)

If the machine running an ELN instance has no internet access, build a **parcel** —
a single file with the Docker images one instance needs — on a network-connected
machine, transfer it over (USB drive, internal file share, whatever you have), and use
it on the air-gapped side. Both machines must run the **same chemOrc version**.

### Request, export, carry, upgrade

The air-gapped host knows best what it needs, so let it say so: a **parcel request** is
a small YAML file that names the chemOrc version, the instance, its services that run
with their exact images (pins of `instance settings services version` included), the
target ELN version and the platform of the host's Docker engine (`linux/amd64` or
`linux/arm64`). It holds no secrets.

```bash
# 1. On the air-gapped machine: what does instance "myinst" need?
./chemOrc system maintain parcel request --name myinst --out myinst.parcel-request.yml

# 2. Carry myinst.parcel-request.yml to a connected machine (same chemOrc version), then:
./chemOrc system maintain parcel export --request myinst.parcel-request.yml --out myinst.parcel.tar.gz

# 3. Carry myinst.parcel.tar.gz and myinst.parcel.tar.gz.sha256 back, then on the air-gapped machine:
./chemOrc system maintain parcel upgrade myinst.parcel.tar.gz --name myinst
```

A running instance is turned off for the upgrade, once the parcel is verified and its images are
loaded (a parcel that fails the checks leaves the instance running). chemOrc asks before it does;
in quiet mode it does not ask. Before the upgrade it takes a full snapshot, your way back; if that
fails, nothing is upgraded. `--start` starts the instance again afterwards.

- **The target ELN version** is this chemOrc's own (what `parcel upgrade` installs) unless
  `--eln-version` names the version the instance runs now; such a parcel brings back the
  images the instance runs today, for `parcel load` (after a `docker image prune`, say).
  Run interactively, `request` asks for the instance, the version and the file name.
- **Exactly what the instance has**: an instance with only eln, worker, db and ketcher gets
  a request for those (and `dbupgrade`, which an upgrade runs once). A service that is off
  is left out. A pin the new release's service matrix still allows is kept; a pin outside
  the matrix (`--unsupported`) is not, because an upgrade drops it — carry its image
  with `parcel image` if you want it back afterwards.
- **`export --request`** refuses a request made by another chemOrc version (the message
  names both), pulls exactly the requested images and the helper images for the request's
  platform, and checks after each pull that the image really is for that platform.
- **The dashboard** offers the same file: *Isolated Installations (Beta)* → *This Computer (isolated)* →
  *Parcel request* → *Download parcel request*, handy when you reach an air-gapped host's dashboard through an SSH tunnel
  (`gui connect`): the file lands on your own computer, which may well have the network.

### The dashboard's page

The dashboard's *Isolated Installations (Beta)* page shows the same path from top to
bottom, in the order you take it. Each change of computer begins a new part: *This Computer* has buttons
for its steps, *Remote computer* shows the commands to run on the other one (its dashboard has the same
page). On a networked installation the parts are *Remote computer (isolated)* with steps 1 and 2, *This
Computer (networked)* with step 3 and *Remote computer (isolated)* with step 4; on an air-gapped one, *This
Computer (isolated)*, *Remote computer (networked)* and *This Computer (isolated)*. A line says which file
goes to which computer:

1. mark the isolated computer as air-gapped (`--airgap`, below);
2. write the parcel request there; carry it to the networked computer;
3. build the parcel on the networked computer; your browser downloads it; carry that file back;
4. use the parcel on the isolated computer: upgrade an instance, create one, or only load its images.

To build a parcel in the dashboard, pick the parcel request file, or choose a compose file, a version
or one image. Then press *Build and Download Parcel*. The build takes some minutes. The download then
starts by itself.

The finished parcel is not stored on the computer chemOrc runs on. chemOrc keeps only a temporary
file of the images in its folder. It packs the parcel while your browser downloads it. It removes the
temporary file after a complete download. If a download breaks off, use *Download again*. This works
for one hour after the last try, until you build another parcel or stop the dashboard. A parcel from
the dashboard has no `.sha256` file. The checksum inside it still detects a damaged parcel.

### A full parcel of a release (`export --use`)

Without a request, `export` bundles every image of a compose file, for any instance:

```bash
# On a connected machine: every image of this chemOrc's release, for linux/amd64
./chemOrc system maintain parcel export --use embedded --platform linux/amd64 --out eln-4.0.2.parcel.tar.gz

# On the air-gapped machine:
./chemOrc system maintain parcel import eln-4.0.2.parcel.tar.gz --name myinst --address https://chemotion.internal
./chemOrc system maintain parcel upgrade eln-4.0.2.parcel.tar.gz --name myinst   # to update an existing instance instead
```

A parcel is compressed. How much that saves depends on the connected machine's Docker: with its
older image store a parcel shrinks to about a third, with the newer one (containerd, the default of
new installations and of Docker Desktop) the images are compressed already and the size stays the
same. For a plain file, end its name with `.tar` or add `--format tar`. chemOrc reads both, whatever
the file is called.

`--platform` defaults to the platform of the connected machine's Docker engine: set it when
that machine differs from the air-gapped one (an ARM laptop exporting for an x86 server).
`import` needs a full parcel (a new instance runs every service); a parcel requested for
another instance usually lacks some images and is refused.

### What `import`, `upgrade` and `load` check

Before anything is loaded into Docker, in this order:

1. **The chemOrc version** in the parcel is this one.
2. **The checksums**: the images inside the parcel match its manifest, and, when
   `<parcel>.sha256` lies next to it, the whole file matches that.
3. **The platform** in the parcel is the platform of this host's Docker engine. A parcel
   built for another platform, or one without a platform, is refused.
4. **Every image needed** (`import` and `upgrade`): each image the new or upgraded
   instance will run is in the parcel or already on this host. The refusal names the
   services and images that are missing. `upgrade` also refuses a parcel requested for
   another ELN version than the one it installs.

A refusal changes nothing. `load` (below) checks 1–3 only: it names no instance.

Besides the images of the compose file or request, a parcel carries the two helper images
chemOrc runs itself: `busybox` (the instance's folder in a snapshot, `instance maintain files`,
`instance maintain remove`) and `restic/restic` (archives).

A parcel carries **only Docker images** — no compose file, no config. That is why **both
the exporting and importing chemOrc must be the exact same version**: the importing
side's built-in compose file supplies the image tags and service definitions, and it only
matches the parcel's contents when both binaries are identical builds.

`export` also writes `<parcel>.sha256` next to the parcel (the `sha256sum` format, so
`sha256sum -c eln-4.0.2.parcel.tar.gz.sha256` checks it by hand). Copy it along: the
checksum inside the parcel only proves the images match the parcel's own manifest; the
separate file is what catches a parcel that was damaged or swapped as a whole. `export`
refuses to overwrite an existing parcel or checksum file, and never removes the compose
file you pass to `--use`.

### One service's image (`parcel image`, `parcel load`)

To move one service to another image the service matrix allows
([Service versions](../instance/services.md#service-versions-and-rollback)), the image must already be on
the air-gapped host; chemOrc refuses the change otherwise and changes nothing. Carry it in a
parcel of that one image:

```bash
# on the connected machine (same chemOrc version; --platform as for export)
./chemOrc system maintain parcel image complat/chemotion:spectra-4.0.2 --out spectra.parcel
# on the air-gapped machine
./chemOrc system maintain parcel load spectra.parcel
./chemOrc instance settings services version spectra complat/chemotion:spectra-4.0.2
```

`load` verifies the parcel like `import` does and only loads its images. A rollback
(`services rollback`) needs the previous image on the host too; it usually still is.

### Not in any parcel: the proxy, Dozzle and the Shibboleth image

Parcels deliberately carry only what instances and chemOrc's own helpers run. These are
**not** included, and on an air-gapped host you move them by hand:

- the reverse proxy (`system plugins proxy`: nginx, Apache, Traefik, and certbot with
  them),
- the Dozzle log viewer (`system plugins dozzle`), the Network Dashboard (GoAccess,
  `system plugins goaccess`) and the System Dashboard (Glances, `system plugins glances`),
- the Apache + Shibboleth image, which chemOrc builds on the host itself from Debian
  packages (that needs the internet, so `sign-in shibboleth idp` refuses while
  air-gapped).

Find the image names in the compose files chemOrc wrote, in its work folder (the folder
with `chem_orc.yml`), on a machine where the companion is configured:

```bash
docker compose -f proxy/compose.yml config --images
docker compose -f dozzle/compose.yml config --images
```

The tags are pinned per chemOrc version, so a connected machine with the same chemOrc
version and the same proxy type lists the same images (the Shibboleth image is named after
the proxy's compose project, `chemorc-proxy-<installation id>-apache`; `docker image ls` shows it too).
Then move them, for the air-gapped host's platform:

```bash
# on the connected machine (one pull per image, with the air-gapped host's platform)
docker pull --platform linux/amd64 nginx:1.30.9-alpine
docker save -o proxy-images.tar nginx:1.30.9-alpine
# carry proxy-images.tar over, then on the air-gapped machine
docker load -i proxy-images.tar
```

(`nginx:1.30.9-alpine` stands for whatever `config --images` listed.) The Shibboleth
image can only come from a machine that built it: one that had the network when
Shibboleth was set up. To keep it across a `docker image prune`, save it
first (`docker save -o shib.tar <name>`) and `docker load -i shib.tar` it afterwards. On
another host, load it and give it the name that host's `proxy/compose.yml config --images`
shows (`docker tag <loaded name> <that name>`); Compose then uses it instead of building.

## ELN patches from the feed (`patch add --feed --from`)

An air-gapped installation never downloads the patch feed. To apply a feed patch, copy the
feed onto the machine: `index.yml` and the `.patch` files you need, in the same layout as on
the `patches` branch of chemOrc's repository (on a connected machine, a download of that
branch, or just these files):

```
feed/
  index.yml
  CP-2026-0001/v1.patch
  CP-2026-0002/v1.patch
```

Then give the folder (or the folder above its `patches/` folder) with `--from`:

```bash
./chemOrc instance settings patch available --from ./feed
./chemOrc instance settings patch add --feed CP-2026-0002 --from ./feed
```

chemOrc checks each file's sha256 against `index.yml` exactly as online, and keeps the copy
of `index.yml` as its cached list (when it is newer), so `available` and the revert guard
work afterwards without `--from`. Copy the files of every patch the one you apply requires;
`available` lists them.

## Marking an installation as air-gapped (`--airgap`)

For a machine that should **never** contact the outside world, pass `--airgap` once
on any command — including the very first one, before `chem_orc.yml` even exists:

```bash
./chemOrc --airgap system maintain parcel import eln-4.0.2.parcel.tar.gz --name myinst --address https://chemotion.internal
```

If no instance is selected yet, the imported one is selected, as with `instance new fresh`.

The first time, chemOrc warns that air-gapped installations are limited and points to
this page; run interactively it asks you to confirm (answering no leaves the
installation networked), with `--quiet` it only warns.

This persists `cli_state.airgap: true` to `chem_orc.yml` and applies to **every
future command on that installation from then on**, with or without the flag —
unlike `--quiet`/`--debug`/`--dry-run`, which only apply to the invocation that
passed them. An air-gapped installation refuses to download files, pull Docker
images, and check for or install CLI updates (`system maintain update` refuses outright;
update the executable by hand from a machine that has network access). Day-to-day
commands should go through `system maintain parcel import`/`upgrade` rather than
`instance new fresh`/`instance upgrade`, which fail on any image missing from the local
cache: Docker's own pull-if-missing is switched off (`--pull never`), so it can't
reach Docker Hub behind chemOrc's back either.

To undo it — say `--airgap` was passed on the wrong machine — pass it explicitly
as false once:

```bash
./chemOrc --airgap=false system check info
```
