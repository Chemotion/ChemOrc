## chemOrc system plugins alerts webhook

Post alerts about failed scheduled jobs to a chat (Slack, Mattermost, Rocket.Chat) or another program

### Synopsis

Post alerts as JSON to an address: an incoming webhook of Slack, Mattermost or Rocket.Chat, or a program of your own. The field `text` holds the message; `event`, `job`, `instance`, `time`, `reference`, `reason`, `computer` and `folder` are for programs. Whoever knows the address can post there, so it is asked for hidden or read from a file (--url-file), and kept in chem_orc.credentials.

```
chemOrc system plugins alerts webhook [flags]
```

### Options

```
  -h, --help[=true|false]   help for webhook
      --url-file string     File that holds the address of the webhook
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

* [chemOrc system plugins alerts](chemOrc_system_plugins_alerts.md)	 - Tell an administrator when a scheduled job fails, by e-mail or through a webhook (off until set up)

