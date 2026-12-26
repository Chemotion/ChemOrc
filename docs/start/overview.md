# What chemOrc does

chemOrc installs, runs, backs up and upgrades [Chemotion ELN](https://chemotion.net) on a computer with
Docker, one instance or several. You use it through a dashboard in the browser or on the command line;
both do the same.

## The dashboard

`./chemOrc gui` starts it and opens your browser. It is there while you use it: it stops after 5 idle
minutes, and the ELN keeps running without it. [The dashboard](dashboard.md) describes each page.

| Page | What you do there |
| --- | --- |
| **Instance** | See how the ELN is doing. Start, stop, upgrade, patch, duplicate, restore or remove it; change its address, its settings file and its welcome message. |
| **Backups** | Take snapshots and archives, schedule them, keep them on another computer or in a bucket, encrypt them, restore them. |
| **Services** | Switch optional services on and off, get them from another server, and change their versions and settings files. |
| **Users** | Create, edit, unlock and delete users, and secure the ELN's default admin account. |
| **Logs**, **Consoles** | Read the logs, live. Open a shell, the Rails console or `psql` in the instance. |
| **Help** | Find the documentation and the helpdesk, and make a support bundle. |
| **All Instances** | See the state, services and backups of every instance in one table. |
| **Workspace File Explorer** | Look at and edit the files in chemOrc's folder. |
| **Plugins** | Set up the reverse proxy with HTTPS and sign-in, the dashboards for logs, visitors and the load of the computer, and alerts when a scheduled job fails. |
| **Isolated Installations (Beta)** | Carry the images to a computer without internet access. |
| **Advanced** | The history of chemOrc's files, the cleanup, the outgoing addresses and telemetry. |

![Plugins: reverse proxy, System Dashboard, log viewer, Network Dashboard and alerts](../images/dashboard-plugins.png)

![All Instances: one row for each instance, with what is wrong below it](../images/all-instances.png)

For a server without a screen, see [Remote access to the dashboard](remote-access.md).

## The command line

What acts on the chosen instance is under `instance`, what acts on the whole installation under `system`;
`on`, `off`, `restart`, `switch` and `gui` are at the top:

```text
general: cli-executable  <branch>  <group>  <command>  <flags>
         └─────┬──────┘  └──┬───┘  └──┬──┘  └───┬───┘  └──┬──┘
example:    chemOrc      instance  backup    prune    --force
```

Without a command, `./chemOrc --cli` shows a menu, and so does every group. In scripts, `-q` runs a command
without questions, and `--dry-run` shows what it would do. See
[How chemOrc works](concepts.md), [Using the command line](../reference/command-line.md) and the
[command reference](../cli/README.md).

## Compatibility with Chemotion ELN

| ELN version | Notes                                                                           |
| ----------- | ------------------------------------------------------------------------------- |
| 4.0.2       | Current and recommended; new instances and `instance upgrade` use it by default |
| other 4.x   | Managed; upgrade to 4.0.2 when you can                                          |
| below 4.0   | Not managed: such an instance can only be upgraded to 4.0.2                     |

There is no way back to ELN 3 through chemOrc, and scripts built on the REST API of ELN 3 need a newer
[ChemotionApi](https://github.com/Chemotion/ChemotionApi). See
[An instance on ELN 3](../instance/upgrading-the-eln.md#an-instance-on-eln-3).

## Where to go next

- [Installing chemOrc and making the first instance](install.md), with what it needs
- [Migrating from chemCLI](migrating-from-chemcli.md), when you have a chemCLI 0.2 folder
- [Setting up a reverse proxy](../computer/reverse-proxy.md), as soon as anyone else uses the ELN
- [Backups](../instance/backups.md), before there is data you would miss
