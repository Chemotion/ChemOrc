# Telemetry: what chemOrc reports, and your rights

chemOrc can report, **only if you agree**, a few facts about your installation (counts, versions
and the addresses of your instances) to the chemOrc developers once a month. This page says exactly what is sent, why, how long it is
kept, and how you withdraw or have it removed. It is off by default; nothing is sent until
you turn it on.

- **Controller (Verantwortlicher):** Nicole Jung, Karlsruhe Institute of Technology (KIT)
- **Contact for questions, withdrawal and removal:** [nicole.jung@kit.edu](mailto:nicole.jung@kit.edu)

## What is sent

One report per month, as a JSON document. You can see the exact document that would be
sent now without sending anything (the preview leaves out your public key, shown as
`<redacted here>`, and the signature headers, which are added when the report is sent):

```bash
./chemOrc system telemetry preview
```

(The dashboard shows the same under *Advanced → Telemetry*.) It contains:

| Field | Meaning |
| --- | --- |
| `install_id`, `public_key` | Your installation's random identity (a key pair: ML-DSA-44 + Ed25519; the id is a hash of the public key, see [Security](security.md#the-installation-key)). chemOrc makes it on its first run, whether or not telemetry is on, because it also uses it locally: to label the Docker containers, volumes and networks it creates, so that cleanup removes only this installation's, and to name its reverse proxy. It is not derived from your host name, user name or hardware. The id and public key **leave your machine only in a report, so only while telemetry is on**; the private key never leaves your machine (it is kept in `chem_orc.yml`, in a private copy next to it, and in your own backups). It lets the receiver recognise reports of the same installation and check that they are genuine. |
| `chemorc_version` | The chemOrc version, e.g. `3.0.0`. |
| `os`, `arch` | The operating system and processor type, e.g. `linux`, `amd64`. |
| `reported_at`, `nonce` | The time of the report (UTC) and a random value, so that a report cannot be replayed. |
| `instances` | One entry per instance you manage: its ELN version (e.g. `4.0.2`), its `address`, the **number** of its users and the **number** of active users, each a number or `null`. |
| `address` (per instance) | The instance's web address as you configured it in chemOrc, reduced to scheme, host and port (e.g. `https://eln.example.org` or `http://localhost:4000`); never a path, query or login. It is collected to find out whether an instance can be reached from the internet or only inside a network or VPN: the receiver's operators may try to reach the address from their side for this. It is empty if chemOrc cannot read it. |
| `test_install` | Sent only by an installation its administrator marked as a test installation (for people testing chemOrc), as `true`, so that the receiver keeps it out of the statistics. Other reports leave it out. |

"Users" (`total_users`) are the people and admins the instance has, deleted users not counted;
"active users" (`active_users`) are the users of that instance who signed in within the last six
months. Both numbers are counted inside your instance's database and only the numbers leave it.
They are `null` for an instance that is not running at that moment: chemOrc never starts an
instance to count.

**Never sent:** instance names, host names (other than the one inside an instance's address), user names, e-mail addresses,
passwords, keys, file names, research data, or anything else from your instances. Your IP
address reaches the receiver as part of any internet connection; see below for what is done
with it.

## Why

To learn how many installations are in use, which ELN and chemOrc versions and platforms
are in use, how many people use them, and whether the instances are public or internal, so that the project can decide what to support
and show funders that the software is used. The data is used for these statistics only; the addresses only for the reachability check
described above.

## Legal basis

Your **consent** (Art. 6(1)(a) GDPR). You give it by turning telemetry on (`system
telemetry enable`, the question chemOrc asks before your first instance, or the dashboard)
and you can withdraw it at any time, without giving a reason. Not agreeing has no effect on
how chemOrc works. An air-gapped installation never sends anything, whatever its
settings.

## Who receives it, and how it is handled

- The report goes over HTTPS to a receiver run by the controller named above, behind the
  controller's web server. Nobody else receives it.
- The receiver stores, per installation: the identity and the facts above from the latest
  and from earlier reports (that is how trends over time are shown), and when the
  installation first reported and whether it withdrew.
- **IP addresses** are used only to limit abuse (how many new installations one address
  can register per day). They are kept in the receiver's memory and are **never written to
  disk**.
- The address of an instance is kept like the other facts, with the same retention (see
  "How long"). It is not published or passed on; the statistics shown to the project do not
  contain it.
- The statistics shown to the project (totals, version and platform shares, trends) are
  aggregates.

## How long

The reports are **kept indefinitely**, because the long-term trend is their purpose. This
includes the instances' addresses.
Withdrawing stops collection but deletes nothing; removal is a separate request (below).

## Your rights

- **Look before you agree, and at any time:** `system telemetry preview` shows what would be
  sent; `system telemetry status` shows whether it is on and when it last reported.
- **Withdraw:** `system telemetry disable` (or the dashboard) sends a short signed notice
  that you withdrew, turns telemetry off and removes the daily job. The notice is
  best-effort: if it cannot be delivered, telemetry is off all the same and nothing more
  is sent from your machine. Withdrawing **stops collection; it does not delete** what was
  received before.
- **Have it removed, and the other rights of the GDPR** (information, access,
  rectification, erasure, restriction, objection, complaint to a supervisory authority):
  write to the contact above and give the install id that `system telemetry status` shows.
  The data stored under that id is then deleted. The reports are tied to the id alone, so
  without it they cannot be found.
- **Turning it on again** later uses the same identity; the receiver then records that you
  agreed again.
- **A new identity.** If every copy of the key is lost (`chem_orc.yml`, its copy and your
  backups), chemOrc makes a new one; the receiver then sees a new installation. Restoring a
  site from another installation's backup can, if you agree when asked, take over that
  installation's identity instead.

## When it is sent

- chemOrc asks once, before your first instance, and again after each chemOrc upgrade
  while you have not agreed. The default answer is no. It never asks in quiet mode, on an
  air-gapped installation or in a script.
- Before it asks or sends, chemOrc checks that the receiver
  (`chemorc.telemetry.chemotion.net`) answers: a plain request that carries nothing about you or
  your installation. While it does not answer, chemOrc asks nothing and sends nothing, and a report
  that waits for it does not count as a failure.
- Nothing is reported before you have an instance.
- When on, a daily job (cron on Linux and macOS, the Task Scheduler on Windows) runs `system telemetry send`, which
  sends only when this month's report has not gone out, so a failed attempt is retried the
  next day. On Windows the first command of a month also sends it, in the background. After three
  failures in a row chemOrc says so once.

## In the dashboard and on the command line

The dashboard has it under **Advanced**, *Telemetry*.

```bash
./chemOrc system telemetry status    # on or off, the install id, when it last reported
./chemOrc system telemetry preview   # the exact report that would be sent now (sends nothing)
./chemOrc system telemetry enable    # agree; schedules the daily job (cron)
./chemOrc system telemetry disable   # withdraw: sends a notice, turns it off, removes the job
```

In quiet mode `enable` and `disable` work, and print nothing. A chemOrc built without a telemetry address sends
nothing, whatever the setting.

## Registering for the mailing list

Before your first instance, with the telemetry question, chemOrc asks whether you would like
to join the Chemotion ELN mailing list, and again after each chemOrc upgrade until an address
has been delivered. It is optional and the default answer is no. You
can also register later with `system telemetry register` (`--email <address>` in a script) or in the
dashboard under *Advanced → Telemetry*.

- **What is sent:** the e-mail address you type, and nothing else.
- **Not linked to anything:** the address is sent on its own, without the install id, the
  telemetry report or anything about your installation or instances, and the receiver keeps
  it apart from all of these. Registering works whether telemetry is on or off.
- **What for:** about once a month the receiver's operators add the addresses that came in to
  the Chemotion ELN mailing list.
- **Legal basis:** your consent (Art. 6(1)(a) GDPR), given by typing the address and sending
  it. You can withdraw it at any time by unsubscribing from the list.
- **How long:** once an address has been added to the list, it is deleted from the receiver.
- **Your IP address** reaches the receiver as with any connection, but it is not stored with
  the address.
- **Unsubscribing** goes through the mailing list itself, as for any mailing list.
- chemOrc itself does not keep the address: it is not written to `chem_orc.yml` or to the
  log. It notes only that an address was delivered, so that it stops asking.

An air-gapped installation is never asked and cannot register. If the address cannot be
delivered, chemOrc says so, and you can run `system telemetry register` again later or answer
the question after the next upgrade.

## Other connections chemOrc makes

Apart from telemetry, much of chemOrc depends on reaching **GitHub** (`github.com`,
`api.github.com`, `raw.githubusercontent.com` and GitHub's download servers), where chemOrc and
its files are published:

- the update check, once a day: is there a newer chemOrc or a newer ELN release;
- the list of patches for the ELN, once a day, and a patch's files when you apply it;
- installing and upgrading: the ELN's compose files, the list of service images for each ELN
  release, and the history of images chemOrc has used;
- updating chemOrc itself (`system maintain update`).

These requests carry no telemetry data, no installation id and nothing about your instances.
Like any web request, they reach GitHub with your IP address and the time; GitHub, Inc. handles
that under its own [privacy statement](https://docs.github.com/site-policy/privacy-policies/github-general-privacy-statement),
not under this page. Docker downloads the images themselves from their registries (Docker
Hub and others) in the same way, and a Let's Encrypt certificate, if you choose one, is
requested from Let's Encrypt.

Every request has a time limit, so an unreachable GitHub never leaves a command hanging. Without GitHub these functions don't work; the instances themselves keep running. To stop
the daily check, run `system maintain update --disable-autocheck`; to stop all of them, mark the
installation air-gapped (`--airgap`: chemOrc contacts nothing outside, and updates come as a parcel; see
[Isolated installations](../computer/isolated-installations.md)).

## Changes to this page

What is sent is defined by the chemOrc version you run, and `preview` always shows what
that version sends. This page is updated together with any change to it.
