# Alerts: a message when a scheduled job fails

chemOrc remembers a scheduled job that failed and says so at its next start and in the dashboard. If nobody looks
there for weeks, nobody notices that the backups stopped. Alerts reach you elsewhere: by e-mail, through a webhook
(a chat such as Slack, Mattermost or Rocket.Chat, or a program of your own), or both. They are off until you set
them up.

## Setting them up

On the **Plugins** page, open **Alerts**:

- **By e-mail:** the recipients, the sender, your mail server with its encryption and port, and the user name and
  password if the server wants them. If an ELN here already sends e-mails, **Use the E-mail Settings of** *that
  instance* fills in everything but the recipients, and you change what you want different. Press **Save E-mail
  Settings**.
- **Through a webhook:** paste the address your chat gave you and press **Save Webhook**.

Then press **Send a Test Alert** and check that it arrives.

![The Alerts card with e-mail set up, the form for a webhook and Send a Test Alert](../images/alerts.png)

> **On the command line:**
>
> ```bash
> ./chemOrc system plugins alerts mail      # asks for everything
> ./chemOrc system plugins alerts webhook
> ./chemOrc system plugins alerts test
> ./chemOrc system plugins alerts status
> ./chemOrc system plugins alerts remove mail
> ```
>
> In a script, secrets come from files:
>
> ```bash
> ./chemOrc -q system plugins alerts mail --to admin@example.org --from chemorc@example.org --host smtp.example.org --username chemorc --password-file mail-password.txt
> ./chemOrc -q system plugins alerts mail --settings-of main --to admin@example.org   # the mail server main's ELN uses
> ./chemOrc -q system plugins alerts webhook --url-file webhook.txt
> ```

## What you get, and when

- **When a scheduled job fails**: a snapshot, an archive, a clean-up of old backups, the daily check. The message
  names the job, the instance, the time, the reason and the reference that finds the lines in chemOrc's log, and
  the name and the folder of the computer.
- **Once a day while it keeps failing.** If you open chemOrc or dismiss the notice in the dashboard in between, the next
  failure is told again.
- **When it works again**, if you had an alert about it and nobody dismissed the notice meanwhile.

A command you run yourself never sends an alert.

**What alerts can't tell you:** a computer that is off, has no network, or whose schedule doesn't run sends nothing.
The dashboard and `instance check backups` show backups that are overdue.

If the mail server refuses one of the recipients, the others still get the alert, and the log names the refused one.
An alert that can't be delivered is written to chemOrc's log, and tried again when the job fails the next time. It
never changes the result of the job. An [isolated installation](isolated-installations.md) sends no alerts.

## Where the secrets are

The password of the mail account and the address of the webhook are kept in `chem_orc.credentials`
(keep a copy of it, see [Keep a copy of the credentials file](../instance/backups.md#keep-a-copy-of-the-credentials-file)); everything else is in
`chem_orc.yml`. Neither is ever shown again. Stored mail passwords go only to the server they were
given for: another server or user name needs the password again.

Settings taken from an ELN are a copy, its mail password included. If you change them in the ELN later, take them
over again here. Unlike the ELN, the alerts always check the mail server's certificate, and never sign in without
encryption; the test alert tells you if your server can't do that.

With STARTTLS or TLS, chemOrc checks the mail server's certificate and never falls back to an unencrypted
connection. *None* is for a server in your own network that takes mail without a sign-in.

## The webhook's message

A `POST` with JSON. Chats show `text`; the other fields are for programs:

```json
{
  "event": "job-failed",
  "title": "chemOrc: instance backup snapshot of main failed",
  "text": "…",
  "job": "instance backup snapshot",
  "instance": "main",
  "time": "2026-12-23T02:00:07+01:00",
  "reference": "6e5e83d6/1f0c2a9b",
  "reason": "…",
  "computer": "eln-server",
  "folder": "/srv/chemorc"
}
```

`event` is `job-failed`, `job-works` or `test`. Any answer from 200 to 299 counts as delivered; redirects are not
followed.
