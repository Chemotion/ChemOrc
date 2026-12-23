# Using the command line

Every command and flag is in the [command reference](../cli/README.md). This page has what holds for all of them.

## Menu colours and `--accessible`

In the interactive menus every item is shown in a colour that says what it does, so you
can tell a harmless look from a change before you pick it: **blue** items only look and
change nothing (status, logs, lists), **green** ones upgrade or update, **yellow** ones
change something, and **red** ones need your attention because they delete data or are
hard to undo (prune, restore, reset, remove, uninstall). `instance upgrade` is red too for an
instance below ELN 4, which has to be upgraded before chemOrc manages it. The command
lists of `--help` use the same colours on a terminal with colour. Quiet mode (`-q`)
prints nothing, so it has neither.

`--accessible` is for people who can't rely on colour or who use a screen reader. It puts a
marker before each item (`--` looks only, `++` upgrade or update, `??` changes, `!!`
attention), switches to a palette that stays apart for the common kinds of colour
blindness (blue `#0072B2`, bluish green `#009E73`, orange `#E69F00`, vermillion `#D55E00`),
and runs every prompt, choice and the progress spinner in plain mode, without redrawing the
screen. Passing it once stores it in `chem_orc.yml` (`cli_state.accessible`); it stays on
until you pass `--accessible=false`. On a terminal without colour (`NO_COLOR` set, `TERM=dumb`,
or no colour on stdout) chemOrc turns accessible mode on by itself, for that run only, and
does not store it.

## Completing commands with Tab

```bash
./chemOrc system completion enable
```

Open a new terminal afterwards. Then type `./chemOrc`, a space, `inst` and the Tab key: the word
becomes `instance`, and a second Tab lists what can follow: commands, flags (type `-` first), the names of your
instances and their services, and the choices of a flag.

It is switched on for your login shell; name another one if you use it: `enable bash`, `zsh`,
`fish` or `powershell`. It belongs to your user, so once is enough for all folders with a
chemOrc. The program must be called `chemOrc`.

`./chemOrc system completion disable` takes it away again: the script in your configuration folder
(`~/.config`) and the marked lines in your shell's start-up file. The rest of that file stays as it
is.

## In scripts: `--quiet`

Add `-q`/`--quiet` to run non-interactively (all required information must be
supplied via flags; interactive prompts are skipped and nothing is printed: chemOrc's
messages, errors included, and the output of the Docker commands it runs go only to
`logs/chem_orc.log`, one entry per line; check the exit code and the log):

```bash
./chemOrc -q instance new fresh --name second --address https://eln.example.org --use ../my/docker-compose.yml
./chemOrc -q instance backup snapshot
```

Confirmations in quiet mode: a command never quietly does nothing and still reports
success. Where the command line already says what to act on, that counts as the
confirmation (`-q instance backup snapshot` takes one). Where it doesn't, the command fails with a non-zero exit and the reason in
the log, naming the flag to add: `instance backup prune` and `system maintain cleanup` need
`--force` to delete anything in quiet mode, `instance backup restore` needs each of its
choices (`--take-name` or `--new-name`, `--move-backups` or `--keep-backups`, and so on),
and `instance new from-backup --scan` needs `--instances` and its answers.

Add `-d`/`--debug` to get a much more detailed log (useful when reporting a problem —
please check the resulting log file for anything sensitive, like usernames, before
sharing it). See [The log](../instance/logs-and-consoles.md#the-log).

Add `--dry-run` to any command to see exactly what container/filesystem operations it
would perform, without actually running them.
