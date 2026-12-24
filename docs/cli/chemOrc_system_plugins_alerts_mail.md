## chemOrc system plugins alerts mail

Send alerts about failed scheduled jobs by e-mail

### Synopsis

Send alerts by e-mail through a mail server of your choice. Without flags it asks. The password is asked for hidden or read from a file (--password-file), and kept in chem_orc.credentials. A stored password is kept as long as the server and the user name stay the same. --settings-of copies the server, the sender, the user name and the password from an instance's ELN (its .env); the other flags change what you want different. Later changes in the ELN are not followed.

```
chemOrc system plugins alerts mail [flags]
```

### Options

```
      --from string            The sender's e-mail address
  -h, --help[=true|false]      help for mail
      --host string            The mail server, for example smtp.example.org
      --password-file string   File that holds the password of the user name
      --port int               The mail server's port (default: 587 with starttls and none, 465 with tls)
      --security string        The encryption: starttls (default), tls or none
      --settings-of string     Start from the e-mail settings of this instance's ELN
      --to string              The e-mail addresses the alerts go to, with commas between them
      --username string        The user name at the mail server, if it needs one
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

