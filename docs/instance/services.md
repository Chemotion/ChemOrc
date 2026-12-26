# Services of an instance

Besides the ELN itself (`eln`, `worker` and `db`, which are always on) an instance has optional services:
`spectra` (with `msconvert`), `converter`, `ketchersvc`, `indigo_service` and `pdftext`. For each of them you
choose where the ELN gets it:

- from **this computer**: the instance runs a container for it. This is how a new instance starts;
- from **another server**, whose address you give, for example a spectra service your institution runs for
  several ELNs. The instance then runs no container for it;
- **not at all**: the service is off. The ELN is told so, and doesn't try to reach it.

Turning a service off saves resources, and tells you what stops working without it, for example "spectra is
off: spectra viewing, NMR prediction and raw MS files (msconvert goes with it) stop working". `pdftext` is the
one service the ELN can do without: while it is off, the ELN reads safety data sheets with a program of its own.
chemOrc remembers the address of another server while the service is off, and goes back to it when you turn
the service on again.

**In the dashboard**, open the **Services** page. It has a line for each service: what it is for, where it
comes from, and its switch. Click a line to open it: there you choose **This computer** or **Another server**,
change the version, open the logs and edit the service's settings file. While the instance runs, a click on a
switch or another choice of server is only noted: the switch turns yellow, and a second click takes it back.
Then choose, at the top right:

- **Restart ELN to Apply Changes** makes all the noted changes and restarts the instance once;
- **Discard Changes** drops them.

If you leave the page before, chemOrc asks which of the two you want; **Go Back** keeps you on the page. While
the instance is off, a change acts at once and counts from the next start.

![The Services page: spectra opened, coming from another server, and pdftext off](../images/services-page.png)

**On the command line**:

```bash
./chemOrc instance settings services list                  # where each service comes from, its image and state
./chemOrc instance settings services disable ketchersvc    # stops and removes its container now
./chemOrc instance settings services enable ketchersvc
./chemOrc instance settings services address spectra https://spectra.example.org   # from another server
./chemOrc instance settings services address spectra here  # from this computer again
```

Restart the instance afterwards: the ELN reads the addresses of its services when it starts.

### A service from another server

- **chemOrc asks the server first** whether it is the service you mean, and tells you what it answered. Each
  service is asked in its own way: `spectra`, `converter`, `indigo_service` and `pdftext` have a page for it,
  and `ketchersvc` gets a tiny molecule to draw. The question comes from the ELN's own container, because the
  ELN has to reach the server; so the instance has to run. You can use an address that didn't answer, after
  a question.
- **The address starts with `http://` or `https://`**, for example `https://spectra.example.org`. chemOrc adds
  a `/` at its end if there is none, and `render/` for `ketchersvc`, whose address ends in `/render/`. What it
  shows afterwards is the address it saved. An address with a user name or a password in it is refused.
  One you wrote into the settings file yourself loses them when you switch the service off, and chemOrc says so.
- **Your files go to that server.** The ELN sends it what the service works on: spectra, structures or safety
  data sheets. Use a server you trust, over `https`.
- **The converter's profiles don't move with it.** The converter turns a file into a spectrum only if a profile
  tells it how to read that kind of file, and each converter keeps its own profiles. Those of this computer are in
  the instance's folder, in `services/converter/profiles`, and in every full snapshot. They stay there while the ELN uses
  another server, but only the profiles on that server count then.
- `instance check status` and the *Health* line of the Instance page ask these servers too, and say when one
  doesn't work. They use the address exactly as the ELN has it: one you wrote into the settings file yourself
  without its `https://` or its last `/` is reported, not completed.
- **An address you wrote into the settings file yourself** is seen as well. If the instance's own container
  still runs beside it, for nothing, the Services page says so and offers **Stop the Container**, and `services
  list` names the command. chemOrc doesn't stop it by itself.

If an image of your ELN release turns out to be broken, a chemOrc update can replace it with
a working one: the next time you run chemOrc it tells you once which service changed and
offers to restart the instance (quiet mode just applies it at the next start). The dashboard
shows the same notice once when it starts.

## Service versions and rollback

Each ELN release comes with one image per service. chemOrc ships a **service matrix** that
says, per ELN release, which other images a service may run as well (a newer spectra that works
with ELN 4.0.2, say, or the one before). You can move one service to such an image without a
full ELN upgrade, and back:

```bash
./chemOrc instance settings services list                        # image, product version, allowed images (newer/older), why another image runs, state
./chemOrc instance settings services version spectra 1.7.0       # by product or tag version, or by image
./chemOrc instance settings services version spectra complat/chemotion:spectra-4.0.2
./chemOrc instance settings services rollback spectra            # back to the image it ran before
```

- **What a change does**: chemOrc keeps the image the service ran as `previous_image` in
  `chem_orc.yml`, writes the new one into `compose.orc.yml`, pulls only that image, recreates
  only that service (if the instance runs) and waits until it is healthy (or, without a
  healthcheck, keeps running) for up to 3 minutes. If it doesn't get there, chemOrc **goes back
  to the previous image on its own**, restarts the service on it and tells you so; nothing else
  of the instance is touched. A stopped instance gets the change at its next start.
- **`eln` and `worker` never go back on their own**: a new ELN image may change the database
  when it starts. chemOrc waits while it does (see [A long first start](upgrading-the-eln.md#a-long-first-start)).
  If they don't get healthy after that, it says so and leaves them on the new image. The way
  back is the snapshot (next point).
- **Snapshot**: before `eln` and `worker` get another image, chemOrc takes a full snapshot, and
  changes nothing if that fails. `instance backup restore <stamp>` brings back the image and the
  database as they were. The other services hold no data, so they get no snapshot.
- **What moves together**: `eln` and `worker` share one image and always change together.
  `db` and `dbupgrade` hold the data format and change only with a full ELN upgrade
  (`instance upgrade`). The other services (spectra, msconvert, converter, ketchersvc,
  indigo_service, pdftext) change on their own.
- **Outside the matrix**: an image the matrix doesn't list is refused. Interactively, chemOrc
  asks whether to pin it anyway as *unsupported*; in quiet mode pass `--unsupported`. Such a pin
  is logged and warned about at every start, and a full ELN upgrade drops it. `eln`/`worker` and
  `db`/`dbupgrade` never take an unsupported pin.
- **Minimal privileges**: the privilege sets were determined for the release's own images. A
  pinned image keeps the set of the image it replaces, and chemOrc warns "privileges not
  determined for this image; re-run privilege determination". If the service misbehaves,
  switch to standard privileges or give it a `cap_add` of its own in `compose.override.yml`.
- **Air-gapped**: chemOrc does not pull; the image must already be on the host, or the change
  is refused before anything changes. Bring it with a parcel of that one image:
  `system maintain parcel image <image> --out spectra.parcel` on a connected machine running
  the same chemOrc version, then `system maintain parcel load spectra.parcel` on the air-gapped
  one (see [Isolated installations](../computer/isolated-installations.md)).
- **The dashboard**: a service on the **Services** page opens for its image; it can change its version
  and roll back there. A service with another allowed image has a list to choose it from,
  and **Change** appears once you pick one. **Enable unsupported images** (top right) turns
  the list into a field that takes any image, with the allowed ones as suggestions; it is off
  again at your next visit, and `eln`/`worker` keep their list.

## Minimal privileges (`instance settings privileges`)

By default every service runs with the Linux privileges its image comes with
(**standard**). **minimal** takes away what the services don't need: each service drops
every Linux capability, may not gain new ones (`no-new-privileges`), and gets back only
the few it was found to need with the images chemOrc installs (the database, for example,
needs to switch to its `postgres` user, and the ELN needs to read your files in
`shared/pullin/` and to empty the folders of local data collectors). Nothing else changes: the
ELN works as before.
Switch it on when you want less exposure, for example after a vulnerability in one of the
images is disclosed and you can't upgrade yet.

```bash
./chemOrc instance settings privileges minimal              # asks whether to restart a running instance
./chemOrc instance settings privileges standard             # back to the images' own settings
./chemOrc -q instance settings privileges minimal --restart # scripted, restarting it
```

The dashboard has the same switch on the instance's page. `instance check status` says which
one is in force. Containers take the change when they are created again, so restart a running
instance (chemOrc asks; `--restart` does it without asking).

minimal is recorded in `chem_orc.yml`; chemOrc writes each service's `cap_drop: [ALL]`,
`cap_add` and `security_opt: ["no-new-privileges:true"]` into the instance's
`compose.orc.yml`, for the services that are on (switching a service off or on takes its
keys with it). standard takes them out again.

Your `compose.override.yml` has the final say. Docker Compose does not replace these three
lists with yours: it **adds** your entries to chemOrc's (without repeating one). So:

```yaml
services:
  converter:
    cap_add: [CHOWN]             # one more capability: added to chemOrc's
  indigo_service:
    cap_drop: !reset []          # keep the image's capabilities (empties chemOrc's [ALL])
  ketchersvc:
    security_opt: !override []   # lift no-new-privileges (replaces chemOrc's list)
  db:
    cap_add: !override [DAC_OVERRIDE, SETGID, SETUID, CHOWN]   # exactly these
```

A plain list only adds; to take something away, tag the key `!override` (your list replaces
chemOrc's) or `!reset []` (empties it). `instance check status` (and the dashboard) names your
own keys of those services and warns what they take away.

If you take a capability away that a service needs, `instance check status` warns: some
services fail without a sign (the database upgrade step, for example, then finishes
without doing its work).

## Per-link networks (`instance settings networks`)

By default all services of an instance share one network, as the ELN release's
`compose.yml` sets them up (**shared**): any service can reach any other, and every one can
reach the internet. **per-link** is opt-in: each pair of services that talk to each other
gets a network of its own, so a service reaches only the services it needs:

| network | members | internet |
| --- | --- | --- |
| `egress-eln-worker` | eln, worker | yes (look-ups, mail, data collectors; eln's port) |
| `link-eln-worker-db` | eln, worker, db | no |
| `link-eln-worker-ketchersvc` | eln, worker, ketchersvc | no |
| `link-eln-worker-indigo_service` | eln, worker, indigo_service | no |
| `link-eln-worker-spectra` | eln, worker, spectra | yes (spectra's NMR prediction asks NMRShiftDB) |
| `link-eln-worker-converter` | eln, worker, converter | yes (the converter fetches ontology terms) |
| `link-eln-worker-pdftext` | eln, worker, pdftext | no |
| `link-spectra-msconvert` | spectra, msconvert | no |

The database upgrade step (`dbupgrade`) gets no network at all. A service you turn off leaves
its links; eln keeps its network with chemOrc's proxy. Switch it on when you want a
compromised companion service (a converter or renderer with a disclosed vulnerability, say) to
reach as little as possible; the ELN works as before.

```bash
./chemOrc instance settings networks per-link             # asks whether to restart a running instance
./chemOrc instance settings networks shared               # back to the one network (the default)
./chemOrc -q instance settings networks per-link --restart # scripted, restarting it
```

The dashboard has the same switch on the instance's page. Containers join their new networks
when they are created again, so restart a running instance (chemOrc asks; `--restart` does it
without asking); the start then removes the networks the instance no longer uses. A rollback,
a restore into a new instance and a duplicate keep the setting of the instance they come from.

Before you switch it on:

- **Docker's address pools.** A per-link instance uses eight networks instead of one. Docker's
  default address pools hold about 30 networks on a host; with several per-link instances, give
  Docker more in its `daemon.json` (`"default-address-pools": [{"base": "10.200.0.0/16",
  "size": 24}]`, then restart Docker) or Compose fails with "all predefined address pools have
  been fully subnetted".
- **Your `compose.override.yml`.** A service's `networks:` tagged `!override` or `!reset`, a
  `network_mode:`, or a top-level `networks: !override` there would undo the links: per-link is
  refused until you take them away. A plain `networks:` list for a service adds those networks
  to its links; that works, but the service is then less isolated (chemOrc says so).

**NMRium** — an interactive NMR spectrum viewer — is built into ELN 4: the image serves it
from the instance itself, so there is nothing to enable or register. It checks that it is
opened from the instance's own address, which the ELN takes from `PUBLIC_URL`; keep that right
(chemOrc does, behind its proxy).
