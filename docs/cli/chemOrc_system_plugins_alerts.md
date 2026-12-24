## chemOrc system plugins alerts

Tell an administrator when a scheduled job fails, by e-mail or through a webhook (off until set up)

### Synopsis

Send a message when a scheduled job of chemOrc fails (a backup, its clean-up, the daily check), by e-mail, through a webhook, or both. A job that keeps failing is told about once a day, and when it works again that is told too. The message holds the job, the instance, the time, the reason, and the name and folder of this computer. An air-gapped installation sends nothing. A computer that is off, or whose schedule does not run, can't send an alert.

```
chemOrc system plugins alerts [flags]
```

### Options

```
  -h, --help[=true|false]   help for alerts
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

* [chemOrc system plugins](chemOrc_system_plugins.md)	 - The reverse proxy, the log viewer, the Network and the System Dashboard, how users sign in, and alerts about failed jobs
* [chemOrc system plugins alerts mail](chemOrc_system_plugins_alerts_mail.md)	 - Send alerts about failed scheduled jobs by e-mail
* [chemOrc system plugins alerts remove](chemOrc_system_plugins_alerts_remove.md)	 - Stop the alerts by e-mail or through the webhook, and forget the password or the address
* [chemOrc system plugins alerts status](chemOrc_system_plugins_alerts_status.md)	 - Show where alerts about failed scheduled jobs go
* [chemOrc system plugins alerts test](chemOrc_system_plugins_alerts_test.md)	 - Send a test alert by every way that is set up
* [chemOrc system plugins alerts webhook](chemOrc_system_plugins_alerts_webhook.md)	 - Post alerts about failed scheduled jobs to a chat (Slack, Mattermost, Rocket.Chat) or another program

