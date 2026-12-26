## chemOrc instance settings config set

Set one key of an ELN config file, or the welcome message

### Synopsis

Set one key of an ELN config file, starting from the instance's copy or the image's file. For .env, without --key, chemOrc asks about the ELN's settings (accounts, e-mail and others) group by group, explains each one and saves the answers together; a password you leave empty stays as it is. For welcome-message.md, the text (Markdown) on the ELN's start page, give a file with --file, or write it in the editor that opens; a running ELN shows it at once.

```
chemOrc instance settings config set [filename] [flags]
```

### Options

```
      --file string         File with the text for welcome-message.md (Markdown)
  -h, --help[=true|false]   help for set
      --key string          Dotted config key to set, for files edited key by key (e.g. chemspectra.url; write a dot inside a key part as \., a number picks a list entry)
  -n, --name string         Name of the instance
      --section string      Section of the file to change: shared (every environment) or production (only what the ELN runs as); without it chemOrc picks the one the ELN reads the key from
      --value string        Value to set --key to; text starting with [ or { is YAML (a list or a mapping)
```

### Options inherited from parent commands

```
      --accessible[=true|false]    accessible mode (sticky - persists to chem_orc.yml once passed; --accessible=false turns it off): a marker before each menu item for what it does, a colour-blind-safe palette, and plain prompts for screen readers. It turns on by itself, for that run only, on a terminal without colour (NO_COLOR, TERM=dumb)
      --airgap[=true|false]        mark this installation as air-gapped (sticky - persists to chem_orc.yml once passed, even on the very first run): chemOrc will refuse to contact the outside world on every future invocation, with or without this flag
      --cli[=true|false]           start with the text menu, not the dashboard (without a command, chemOrc opens the dashboard where a display exists, else the text menu; this flag stores the text menu, chemOrc gui the dashboard)
  -d, --debug[=true|false]         enable logging of debug messages
      --dry-run[=true|false]       show what commands would be executed without running them
  -q, --quiet[=true|false]         use chemOrc in scripted mode i.e. without an interactive prompt
  -i, --selected-instance string   select an existing instance of Chemotion ELN when starting chemOrc
```

### SEE ALSO

* [chemOrc instance settings config](chemOrc_instance_settings_config.md)	 - Manage configuration files for an instance

