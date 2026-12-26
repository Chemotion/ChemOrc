# Status, logs and consoles, and when something goes wrong

```bash
./chemOrc instance check status                 # the status, then whether the instance answers a ping, then container resource usage
./chemOrc instance check status --all           # the state, health, optional services and backups of every instance
./chemOrc instance check logs                  # tail service logs (--follow, --service, --since, ...)
./chemOrc instance maintain console shell        # interactive shell in the eln container (also: bash, sh)
./chemOrc instance maintain console rails        # Rails console (also: railsc, ruby)
./chemOrc instance maintain console psql         # PostgreSQL console (also: postgres)
./chemOrc instance check log-dump               # all logs of the instance in one timestamped archive
```

`instance check status` also looks for trouble that "Up" does not show, and so does *Health* at the
top of the dashboard's Instance page:

- **Services**: one that is stopped, stops again and again, was restarted by Docker within the last
  hour, fails its health check, or ran out of memory, and what doesn't work without it.
- **Background jobs**: the ELN leaves imports, exports, mails and data collection to its worker. You see
  how many jobs run, wait and fail, a job that waits longer than 15 minutes, and one whose worker
  stopped. A failed job is tried again, with growing pauses, up to 25 times; then the ELN deletes it.
  The last error is shown without names and addresses. The full text is in the worker's log
  (`instance check logs --service worker`).
- **Disk space**: less than 10 GiB left for the database or the instances' folder.

It says too how many of the instance's users are active (signed in within the last six months), how many of the
optional services are on, and how many of them come from another server. For
several instances, the dashboard's *All Instances* page shows all this in one table.

## When something goes wrong

**The reference.** A command that fails ends with a line like

```
`chemOrc on` failed (reference 1a2b3c4d/5e6f7a); details in logs/chem_orc.log
```

The reference names the run (`1a2b3c4d`) and the operation that failed (`5e6f7a`). Quote it
when you ask for help. Every line the operation wrote carries it, so it finds them:
`grep 5e6f7a logs/chem_orc.log`, or `jq 'select(.op == "5e6f7a" or .parent_op == "5e6f7a")'
logs/chem_orc.log`; `grep 1a2b3c4d logs/chem_orc.log` shows the whole run. The dashboard shows the
reference of a failed request after its error message; click it (or press Enter on it) to open
the Logs page on that reference, with its lines loaded. A quiet run (`-q`) prints nothing,
not even this line: look for `"level":"error"` in the log.

**`compose.orc.yml can't be used`.** That file holds the instance's keys (those of the
database among them), so chemOrc never replaces one it can't read: a file that is not valid
YAML, is empty, holds only `null` or is not a mapping of keys. Nothing is changed, and the
message says what is wrong with the file, and in which line when it is a matter of YAML. Put
the file back into the instance's folder from one of its snapshots (the set's
`.compose.tar.gz` holds it), or correct it by hand. If the
[history of chemOrc's files](../computer/maintenance.md#history-of-chemorcs-files-system-history) is on, an earlier
entry holds it too. Don't delete the file: a new one would get new keys.

**Scheduled jobs.** Snapshots, archives and pruning that cron runs log one line each when
they end (`"job"`, `"result"`, `"ref"`). When one fails, the next time you run chemOrc
(not quietly), or open the dashboard, it tells you which job of which instance failed, when,
why and its reference, once. A later successful run of the same job forgets the failure.

**The support bundle.** Run

```bash
./chemOrc system maintain support-bundle
```

The dashboard's *Help → Support Bundle* downloads the same archive (the checkbox is `--with-pii`).

It writes `support-bundle-<installation id>-<time>.zip` in the current folder (`--output` names another
file; an existing file is never overwritten), readable by you only. It holds:

- `logs/chem_orc.log`, `logs/chem_orc.warn.log` and their rotated files (the compressed ones are
  added decompressed);
- `chem_orc.yml`;
- for each instance, its three compose files and what `docker compose config` makes of
  them, and the last 500 lines of each container's log;
- `docker version`, `docker info`, and the containers, networks and volumes of this
  installation;
- the free disk space in the work folder and the backups folder;
- for the reverse proxy, Dozzle and any other of chemOrc's plug-ins: its compose and
  configuration files (never its keys or certificates) and the last 500 lines of each of its
  containers' logs;
- `README.txt`, which lists all of this and whatever could not be collected.

The ELN's own log files are left out: they hold your users' personal data. When we ask for
them, add `--with-pii`:

```bash
./chemOrc system maintain support-bundle --with-pii
```

It adds the last 5000 lines of each of the ELN's log files (secrets still removed), names the
file `support-bundle-with-pii-<installation id>-<time>.zip` and says so in its `README.txt`. Share such a
bundle only as your data-protection rules allow, and delete it when it is no longer needed.

Passwords, tokens and keys are replaced by `<redacted>`; the ELN's own log files, which can
hold your users' data, are left out. Host names, e-mail addresses and folder names stay:
look through the bundle before you share it.

**More detail.** Run the failing command again with `--debug`: the log then also has the
`debug` and `trace` lines (prompts, queries, the output of every Docker command, every
dashboard request). They are removed when the file rotates, so make the bundle soon after.

**Where the log lives.** `logs/chem_orc.log` is in the `logs` folder of the work folder, the folder you run chemOrc
from; at 5 MiB it becomes `logs/chem_orc.log.1.gz` and the older files move up, 30 are kept (see
[Logs](#the-log)). To pick out the errors: `jq 'select(.level == "error")' logs/chem_orc.log`.

## The log

chemOrc writes one log, `logs/chem_orc.log`, in the folder you run it from; the CLI, the
dashboard and scheduled backups all write to it. Each line is a JSON object, so it can be
searched with `grep` or `jq`. The file is readable by your user only (it can hold host
names, e-mail addresses and paths; tokens and passwords are never written to it).

When the log reaches 5 MiB it is renamed to `logs/chem_orc.log.1.gz` (compressed with gzip) and a
new `logs/chem_orc.log` is started; the older files move up (`.1.gz` becomes `.2.gz`, and so on).
Up to 30 old files are kept, so the log never takes more than about 20 MiB of disk; the
oldest is deleted. Warnings and errors are also written to a small second file,
`logs/chem_orc.warn.log` (rotated at 2 MiB into `logs/chem_orc.warn.log.1.gz` …, 20 kept), which
therefore reaches back much further than the full log: look there first for something that
went wrong weeks ago. `zcat logs/chem_orc.log.1.gz` shows a compressed file.
`logs/.chem_orc.log.lock` is a small helper file that lets several chemOrc processes share the
logs safely. `system maintain uninstall` deletes all of them when you choose not to keep the log.

What is always written: one line at the start of each run with chemOrc's version, the
system, the Docker versions, the work folder, the modes in effect and the command line
(passwords and tokens replaced by `<redacted>`), when an action such as `on`, `upgrade` or `instance backup snapshot`
started and how it ended (with its duration), every Docker command that changes an
instance, configuration changes, warnings and errors, and failed dashboard logins. Every
line says which run wrote it (`run`, `pid`) and from where (`iface`: `cli`, `gui` for the
dashboard, `cron` for scheduled backups), and actions name their `instance`. An error is
written as data: a failed Docker command shows the command, its exit code and the first
20 and last 40 lines of its output under `error` (with "… N lines …" between when
there were more), so the first line of a Ruby trace is kept as well as its end. When the ELN
container is still starting, the users list and the other Rails-based commands say "the ELN
is still starting; try again in a minute" instead.

Cancelling a question (`Ctrl-C` or `Esc` at a selection or a yes/no prompt) is not a failure:
chemOrc says "Cancelled." and stops, with no error line and no entry in `logs/chem_orc.warn.log`.
The exit code is 130, the usual one after `Ctrl-C`, so a script can tell it from a failure (1);
choosing `exit` in a menu, or the end of the input, exits with 0.

`--debug` adds two more levels: `debug` (prompts and answers, the queries chemOrc makes)
and `trace` (every dashboard request, progress and status polling). Trace lines are noisy,
so they are removed from a file when it is rotated: the current `logs/chem_orc.log` has them,
`logs/chem_orc.log.1.gz` and older don't.

**Reading the log without `jq`.** `chemOrc system check log` prints the log as readable lines (time,
level, message and the key fields) and takes filters, all of which must match:

| Flag | Shows |
| --- | --- |
| `--run <id>` | the lines of one run (the first part of a reference) |
| `--op <id>` | the lines of one operation and those inside it; a whole reference `1a2b3c4d/5e6f7a` works too |
| `--instance <name>` | the lines about one instance |
| `--level <level>` | this level and above (`trace`, `debug`, `info`, `warn`, `error`) |
| `--since <when>` | newer lines: `90m`, `2h`, `3d`, or a time such as `2026-12-08 14:30` |
| `--json` | the lines as they were written, for `jq` and scripts |

For example `chemOrc system check log --level warn --since 7d`, or `chemOrc system check log --op
1a2b3c4d/5e6f7a` for the reference of a failed command (the dashboard's Logs page has the same
filter in its **Error reference** field). It reads the rotated, compressed files
too, and the warn file where it reaches back further than the full log. When nothing matches it
says "No log lines match." It only reads files, so it works when chemOrc cannot start normally:
without Docker, with a broken `chem_orc.yml`, or while the dashboard runs. Quiet mode prints
nothing, so it refuses there.

**Errors in the dashboard's page.** When the page itself fails (an uncaught error, a call to the
server that got an error or no answer) it tells the server, which writes a line with
`iface` `dashboard` into the log: a warning for a 4xx answer, an error otherwise. A failed call
carries the server's reference (`ref`), which finds the server's own lines for it:
`chemOrc system check log --run <run> --op <req>`. The reports are limited (a page stuck in an error
loop writes at most a few per minute), cut to a fixed size and cleaned of secrets and query
strings. Nothing leaves your machine.

Quiet runs (`-q`) print nothing: everything they report, errors included, is in the log.

