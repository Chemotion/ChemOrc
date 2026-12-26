# Running an instance

## Start, stop, restart

```bash
./chemOrc on         # start the selected instance
./chemOrc off         # stop it
./chemOrc restart     # stop then start
```

`on` on an instance that is already running makes sure all of its services are up. For
example, after an interrupted start it starts the ones that were left behind. It restarts a
running service only if its configuration changed since it was started.

Stopping can take up to two minutes. chemOrc gives the database that long to shut down
cleanly. Docker's usual 10 seconds is too short for a large database, and a database
that is killed mid-shutdown skips its maintenance on the next start. The same limit
applies whenever chemOrc stops an instance and keeps its data: before an upgrade, a
reset, a restore, or a service restart after a patch.

## After a reboot: no service needed

You don't need to set up chemOrc as a system service (for example a systemd unit) to get
your ELN back after a reboot. It comes back by itself, as long as **Docker starts at boot**:

- chemOrc is a tool, not a background program. It runs when you call it, does its job and
  exits. The ELN runs in Docker containers, and Docker keeps them going.
- Every service of an instance is created with Docker's restart rule `unless-stopped`. When
  the host boots and Docker starts, Docker starts every instance that was running before, by
  itself. The reverse proxy and the log viewer (Dozzle) use `always`.
- An instance you stopped with `./chemOrc off` stays stopped after a reboot. That is on
  purpose: a reboot never starts something you switched off.

Check that Docker starts at boot with `./chemOrc system check info` ("Docker starts at boot"). If it
doesn't:

- Linux: `sudo systemctl enable docker`
- Docker Desktop: enable "Start Docker Desktop when you sign in".

Things that must happen at a set time are scheduled jobs, not a running chemOrc: scheduled
backups (`instance backup schedule`), the daily check of the installation's identity, and
telemetry if you switched it on. The host's scheduler starts chemOrc, chemOrc does the job and
exits, and the result is in `logs/chem_orc.log`. A job that fails is shown the next time you run
chemOrc or open the dashboard. On Linux and macOS the scheduler is cron (`crontab -l` lists
the jobs); on Windows it is the Task Scheduler (see [Scheduled jobs on Windows](backups.md#scheduled-jobs-on-windows)).
Uninstalling chemOrc removes them.

Why no daemon: a program that runs all the time would add nothing Docker and cron don't
already do, and it would be one more thing that can hang, needs updates and holds rights on
the host. Don't run the dashboard (`chemOrc gui`) as a service either: start it when you need
it, and it stops when it is idle.

## Multiple instances

```bash
./chemOrc system instances                       # list all instances
./chemOrc switch staging             # change which instance is "selected"
./chemOrc instance new fresh --name staging --address http://localhost --use embedded
./chemOrc instance maintain remove --name staging      # stop, delete containers/volumes/folder, forget it
./chemOrc instance new duplicate local --name staging-copy   # snapshot + restore the selected instance into a new one, on this host; then asks "Start the new instance now?" (--start: without asking, also in quiet mode)
./chemOrc instance new duplicate remote myserver.example.org --remote-address https://staging.example.org
                                                    # snapshot the selected instance, ship it over SSH, and restore it into
                                                    # a new instance on another host running chemOrc (SSH access required);
                                                    # the copy uses the source's compose file (same ELN version). Add
                                                    # --remote-dir ~/chemorc --remote-cli ./chemOrc if chemOrc on that host
                                                    # isn't in the SSH user's home or PATH; --ssh-user/--ssh-port as needed
./chemOrc instance new from-backup --db <set>.sql.gz --name recovered
                                                    # restore a snapshot set into a brand-new instance; the set's data, folder,
                                                    # settings and keys are found next to the dump (or name them: --data,
                                                    # --folder, --settings, --secrets). To restore an existing instance:
                                                    # instance backup restore
./chemOrc instance new from-backup --scan /mnt/old-site
                                                    # rebuild the instances whose backups were copied from another machine,
                                                    # each under its own name and address
./chemOrc instance maintain files in ./license.yml shared/pullin/config/license.yml   # copy a file from the host into an instance
./chemOrc instance maintain files out shared/pullin/config/license.yml ./license.yml  # copy a file out of an instance to the host
```

Restoring, and moving to a new machine, are in [Restoring a backup](restoring.md).

You can act on a non-selected instance for one command without switching, using
`-i/--selected-instance`:

```bash
./chemOrc instance check status -i staging
```

**All of them at a glance:** the dashboard's *All Instances* page has one row for each instance, with its state,
containers, active users (signed in within the last six months), optional services and newest backups. A click on a
column's heading sorts by it. What is wrong stands below the row, and **Only what needs
attention** hides the others. A click opens the instance, its services or its backups.

![All Instances: one row for each instance, with what is wrong below it](../images/all-instances.png)

```bash
./chemOrc instance check status --all
```

## The address of an instance

To change the address an instance is reached at, run `./chemOrc instance settings address https://eln.example.org`: it saves the address in `chem_orc.yml` and in the instance's `PUBLIC_URL`, and asks whether to restart a running instance (`--restart` does so without asking). Without the address on the command line it asks for it: the answer starts as `https://`, which you may delete, and an entry that is no address (no `http://` or `https://`, no host name, a bad port) is refused with the reason and asked again; `instance new fresh` asks for its web address the same way. The dashboard has the same under **Address** on the instance's page (an address field and **Change**); it offers the restart too.
