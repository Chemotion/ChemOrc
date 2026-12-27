# Design decisions

Why chemOrc is built the way it is. Each entry says what was decided, the reason, and what it
costs. How a thing works in detail is in the [developer guide](developer-guide.md); what
you can do with it is in the [pages for users](../index.md).

Read the entry before you change something that it covers. A decision can be changed, but then on
purpose, and together with its entry here.

- [What chemOrc is](#what-chemorc-is)
- [Instances and their files](#instances-and-their-files)
- [ELN versions, services and patches](#eln-versions-services-and-patches)
- [Backups and restores](#backups-and-restores)
- [The command line](#the-command-line)
- [The dashboard](#the-dashboard)
- [Networking and plugins](#networking-and-plugins)
- [Security](#security)
- [Privacy](#privacy)
- [Errors, logs and code](#errors-logs-and-code)

## What chemOrc is

### One program, nothing to install beside it

chemOrc is a single executable. The dashboard, the compose file of the ELN and all templates are
inside it. The only requirement is Docker.

**Why:** the people who run an ELN are often chemists with a server, not system administrators. Every
further dependency is one more thing that can be missing or outdated.
**Cost:** a larger file, and a new release of chemOrc for a new template.

### No service in the background

chemOrc runs when somebody calls it and then ends. Docker brings the instances back after a reboot;
the system's own scheduler (cron, or the Task Scheduler on Windows) starts scheduled jobs. The
dashboard is a program you start, and it stops by itself when nobody uses it (`gui headless`, for
use from another computer, runs until it is stopped).

**Why:** a permanent service with control over Docker would be a permanent target, and would need
updates, monitoring and an installer for each system.
**Cost:** chemOrc notices problems only when it runs. Failures of scheduled jobs are therefore
remembered and reported at the next start.

### One core, two front ends

All logic is in `engine`. The command line and the dashboard's API only collect input and show results.
Every feature is in both, or the [parity table](parity.md)
says why it is not.

**Why:** two implementations drift apart, and the difference shows when something is at stake, such as
a restore.

### chemOrc acts on what it ships

At run time chemOrc uses its embedded files and the files of its own releases, never the source
repositories of other projects. Tools for developers read those when a release is prepared.

**Why:** a change in somebody else's repository must not change what happens on a user's server.
**Cost:** somebody has to prepare a release to pass news on.

## Instances and their files

### Three compose files per instance

| File | Owner |
| --- | --- |
| `compose.yml` | The ELN release. Kept as released |
| `compose.orc.yml` | chemOrc. Written again whenever a setting changes |
| `compose.override.yml` | The administrator. chemOrc never changes it, and it has the last word |

**Why:** with one shared file, every upgrade has to guess which lines are whose. With an owner for each
file, an upgrade replaces the release's file, chemOrc can correct its own at any time, and changes made by
hand survive both.
**Cost:** three files to read to understand the result; `docker compose config` shows it in one piece.

### Every compose call names its files

chemOrc lists the files in each call and refuses to run an instance without `compose.orc.yml`.

**Why:** Compose picks up files by name if it isn't told. An instance that starts without chemOrc's
part gets other keys and volumes, and that can destroy two-factor sign-in for every user.

### An identity for each installation

Every installation has a key, and everything it creates in Docker carries a label with the key's id.

**Why:** several installations can share a computer. Cleaning up by name patterns would touch
the neighbour's containers. With the label, chemOrc removes only its own.
**Cost:** the key has to survive damage and moves, so it is stored in several places and repaired
from them.

### Uninstalling removes everything except backups

What chemOrc created, it removes: containers, networks, volumes, scheduled jobs, its own files. Backups
and archives stay, and with them the credentials file that opens them. So does the empty crontab lock file in the user's cache folder
(`chemorc/crontab.lock`), which other work folders of the same user use too.

**Why:** people try a tool more readily if they can get rid of it. Research data is the exception,
because deleting it can't be undone.

## ELN versions, services and patches

### ELN 4 and newer only

An older instance can be upgraded, turned off, backed up, listed and removed. Nothing else.

**Why:** supporting two generations would double every path and every test, and keep old, no longer
maintained versions in use.
**Cost:** no way back to ELN 3 through chemOrc. The snapshot taken before the upgrade holds the old
state.

### The ELN version follows chemOrc

chemOrc installs the ELN versions it was made and tested for. For a newer ELN it asks you to update
chemOrc first. A compose file of your own is still accepted.

**Why:** a tool that installs whatever is newest fails on the day an ELN release changes its services,
and it fails at the user's. Releases of chemOrc carry the knowledge about the ELN they belong to.
**Cost:** a new ELN needs a new chemOrc before chemOrc's users get it.

### A matrix instead of exceptions in the code

Which image versions belong to an ELN release, and which are known to be bad, is data
(`payload/matrix.yml`), not code.

**Why:** a broken image is replaced by editing a table and releasing it. Special cases in the code stay
forever and nobody dares to remove them.

### No images are built on users' computers

Only released images with exact versions are used. The one exception is Apache with Shibboleth,
because no maintained image contains both.

**Why:** a locally built image exists once. Nobody else can reproduce its faults, and it doesn't
get security updates.
**Cost:** a fix in an image has to be released first.

### Patches go through the ELN's own mechanism

Fixes to the ELN's code between releases use the ELN's `chemotion patch`. Nothing is applied without
being asked for, and a snapshot comes first. A missing critical patch is announced until it is applied.

**Why:** the image's own record says what is applied. chemOrc keeps no second list that could disagree.

### Settings are stored as differences

chemOrc stores the keys an administrator changed, not whole configuration files, and puts them into
the files of the installed release.

**Why:** whole copies hide what a new release adds. Differences carry over.
**Cost:** a key that a release removes or renames has no effect any more until somebody adjusts it.

### Minimal privileges and separate networks are optional

Both exist as a switch for each instance and are off by default.

**Why:** they are determined by measuring the released images, and an administrator's own additions may
need more. A safe default that breaks working instances gets switched off for good.

## Backups and restores

### A snapshot is complete or it is none

A snapshot contains the database, the data, the instance's folder, its settings and its keys. Only
such a set can be restored. Each file is read through to its end when it is made.

**Why:** a backup usually turns out to be incomplete when it is needed. Without the keys, for
example, a restored ELN 4 switches off two-factor sign-in for everyone. `pg_dump` can fail while the
script around it reports success, so the result is checked, not the exit code.
**Cost:** snapshots take more time and space than a dump of the database.

### A restore never overwrites

A restore makes a new instance, which takes over the address, name, backups and schedules of the old one.
The old one stays, turned off. If a step fails, everything goes back to how it was.

**Why:** somebody who restores already has a problem. Until the new instance runs, the old one is the only
thing that certainly exists.
**Cost:** for a while the data needs twice the space.

### One way to restore

Restoring a backup, going back after a failed upgrade, and restoring from an archive are the same code.

**Why:** the path for emergencies is rarely used. One shared path is tested three times as often.

### Upgrades take a snapshot first

Also in scripts. `--no-backup` switches it off, on purpose and visibly.

**Why:** database migrations can't be undone.

### Two kinds of backup

Snapshots are plain files that can be opened without chemOrc. Archives are incremental, encrypted and made with
restic, also in a bucket or on another server.

**Why:** they answer different questions: "yesterday's state, quickly" and "a year of states, away from
this computer". One format for both would do both worse.

### Pruning follows the calendar

Weeks and months are those of the calendar, not counted back from today, and the newest usable
backup is never removed.

**Why:** counted back, the borders move every day, and each run removes the very backup that was about
to become the week's or month's. In the end nothing old is left.

### Encryption of snapshots is off by default

**Why:** with encryption, a lost key means lost data, for good. That is a decision for the
administrator, with the warning in front of them. Archives are always encrypted, because
they are made to leave the computer; their password is in the credentials file only, so keep a copy
of that file.

### Large files are streamed

Dumps, archives and uploads pass through in pieces and are never held in memory as a whole.

**Why:** an ELN's data is easily larger than the memory of the server it runs on.

## The command line

### Grouped by what it acts on

`instance` acts on one instance, `system` on the installation. Menus have few entries, and
only `on`, `off`, `restart`, `switch` and `gui` are at the top.

**Why:** a flat list had grown until nobody found anything.
**Cost:** commands of chemCLI 0.2 moved. The old names aren't kept, because two names for one thing
would have to be explained forever.

### Subcommands say what to do, flags give the input

A flag never changes what a command is. Whatever a question asks for can be given as a flag.

**Why:** the same command works for people and for scripts.

### Quiet mode prints nothing

With `-q`, everything goes to `logs/chem_orc.log`, errors too, and the exit code gives the result. Where a
person would be asked, the command fails and names the flag it needs.

**Why:** output in a scheduled job becomes an e-mail or gets lost, and a script that has to read text
breaks with the next wording. A command that silently does nothing would be worst.

### Some things need a person

Uninstalling and removing images refuse to run without a terminal.

**Why:** there is no good reason to do them in a script, and a wrong variable in one would
remove an institution's notebook.

### Menu colours have a meaning

Blue looks, green upgrades, yellow changes, red deletes. `--accessible` adds signs and other colours.

**Why:** the dangerous entry should be visible before it is read; but colour alone excludes people.

## The dashboard

### On this computer only

By default the dashboard listens on `127.0.0.1`, and any other address needs a token of your own
choice. From elsewhere it is reached through SSH
(`gui headless` on the server, `gui connect` on your computer).

**Why:** whoever controls the dashboard controls Docker, and with it the server. SSH already solves
encryption, keys and access, and every server has it.
**Cost:** one command more than opening an address.

### A token of four words, for each start

chemOrc makes the token at random when the dashboard starts. It ends with the dashboard, after a
day at the latest.

**Why:** a stored password would have to be reset, rotated and protected. Four words can be read from
one screen and typed on another.

### One change at a time

While a change runs, the dashboard shows it and refuses a second one. While the dashboard is open,
commands that change the configuration are refused, and the other way round.

**Why:** two upgrades or a backup during a removal have no correct result. Merging two sets of changes
would be guesswork; waiting is not.

### Deleting asks for the name

**Why:** a click on "Yes" is a habit. Typing the instance's name is not.

## Networking and plugins

### Behind a proxy, the instance's port is closed

An instance served by chemOrc's proxy publishes its own port on the server's loopback address only.

**Why:** otherwise everybody could go around HTTPS and the sign-in by using the port.

### One network for each instance and the proxy

**Why:** on a shared network, the containers of one instance could reach those of another.

### chemOrc writes the proxy's files as a whole

Changes made there by hand are lost. Sites with needs of their own run
[their own proxy](../computer/own-reverse-proxy.md).

**Why:** the proxy's files follow from the instances and change with them. Merging with changes made by
hand would fail at the worst moment, when a certificate or address changes.

### The plugins' pages go through the dashboard

The log viewer and the statistics pages listen on loopback and are served behind the dashboard's
sign-in.

**Why:** they show logs, visitors and processes. Each with a password of its own would mean several
weak doors in place of one good one.

### TLS 1.2 and newer

**Why:** every browser that the ELN supports can do it. An option for older versions would
only be used by mistake.

## Security

### Secrets stay off the command line

Passwords of storage and archives, and backup keys, come from files, questions or the environment.
chemOrc doesn't put them into the arguments of the programs it starts, and doesn't log them.

**Why:** every user of a computer can see the arguments of running programs, and logs are sent to
helpers.
**Exceptions:** `--password` for ELN users and `--token` exist because scripts need them.
Their help names the safer way where there is one.

### No shell between chemOrc and Docker

Names, addresses and passwords are passed as separate arguments.

**Why:** then no input can become a command, and nothing depends on correct quoting.

### Existing keys stay

A better algorithm applies to new keys. Existing ones are kept until the administrator replaces
them.

**Why:** keys are known elsewhere: at an identity provider, in a browser, in an old backup. A silent
change breaks those.

### Post-quantum methods only together with classical ones

**Why:** recorded traffic and stored backups can be decrypted later, so starting early helps. The
new methods are young; in a hybrid, a fault in one leaves the other.

### Secrets are removed before a helper sees them

The support bundle leaves out or blanks passwords and keys; personal data is included only on
request.

**Why:** help must not cost the asker their security, and nobody checks a hundred files by hand.

## Privacy

### Telemetry only after a yes

It is off until somebody agrees, counts instead of listing people, and can show the exact report
before it is sent. While an installation is marked as air-gapped, nothing is sent, whatever was answered before.

**Why:** the team needs to know which versions are in use. It doesn't need to know who uses them.

### The mailing list is separate

An e-mail address is sent alone and not linked to an installation.

**Why:** otherwise the list would turn anonymous numbers into names.

## Errors, logs and code

### Core returns errors

Functions in `engine` return an error and never end the program. It is logged once, where it is handled.

**Why:** the dashboard serves many requests; one failing function must not end it. Logged at each level,
one fault looks like five.

### Decisions are logged with their reason

When chemOrc chooses (a port, a version, skipping a step), the log says what it chose and why. Each
run and each failed action has a reference that leads to its lines.

**Why:** problems happen on computers that the developers can't see. The log is all there is.

### A dry run writes nothing

`--dry-run` covers files as well as Docker.

**Why:** a preview that changes a file is not one.

### Values have one home

Addresses, image versions, names and defaults are constants in `core/constants.go`, and the
dashboard asks the API for them. A test refuses them elsewhere.

**Why:** a version that is written in two places is wrong in one of them after the next update.

### Rules are tests

What the project promises about its own code and documentation is checked by tests in
`internal/guards`: constants in one place, output only through one function, documented commands
that exist.

**Why:** rules that only stand in a document are forgotten.
