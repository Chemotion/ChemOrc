# Remote access to the dashboard

The dashboard listens on the computer it runs on only (`127.0.0.1`, port 24366). To use chemOrc on a
server that has no screen, you reach its dashboard from your own computer. The safe way is an **SSH
tunnel**: no port is opened to the network, and the connection is encrypted by SSH.

**Before you start**

- You can sign in to the server with `ssh` (a key or an SSH agent is best; see
  [SSH keys in Security](../reference/security.md#ssh-keys)).
- chemOrc is on the server. On your own computer you need only `ssh`, not Docker: `gui connect` makes no identity key and asks no telemetry question.

## Over SSH: the safe way

1. **On the server**, start the dashboard without a browser: `./chemOrc gui headless`. It prints the exact
   line to use on your computer, with the server's name and the token.
2. **On your computer**, run that line: `./chemOrc gui connect <server or ssh alias> --ssh-user <user>`.
   It opens the tunnel and your browser.
3. Work in the dashboard. Its other tools (the log viewer, Network Dashboard, System Dashboard, Traefik
   dashboard) come through the same tunnel.
4. **Ctrl-C** on your computer closes the tunnel only. The server keeps running, for the next time. Stop
   it with **Logout** in the dashboard, or with Ctrl-C where it runs.

**`gui headless` ends with its terminal.** When you close the SSH session you started it in, the dashboard stops.
To leave it running, start it inside `tmux` or `screen`. `gui connect` ends with its terminal too, and closes the tunnel.

A lost connection is repaired by itself: `gui connect` says "Connection lost; reconnecting..." and tries
again with growing pauses, on the same local port, so your browser session goes on.

A headless dashboard never stops from being idle, and its token ends after 24 hours, so restart it then.

> ### On the command line
>
> ```bash
> ./chemOrc gui headless                                              # on the server
> ./chemOrc gui connect <server or ssh alias> --ssh-user <user>       # on your computer
> ./chemOrc gui connect <server> --ssh-user <user> --ssh-port 2222 --local-port 24366
> ```
>
> `--ssh-port`, `--local-port`, `--remote-gui-port` and `--token` are optional.

## Without a tunnel: `--insecure`

If you cannot use SSH, the dashboard can listen on all network addresses. **It is then served
unencrypted: the token travels in clear text.** Use this only on a network you trust, and prefer an SSH
tunnel. It needs a token of your own, at least 16 characters.

1. Choose a token, and give it through the environment so that other users cannot read it in the process
   list.
2. Start the dashboard with `--insecure`. chemOrc warns when it starts this way.
3. In your browser, open `http://<server>:24366/` and enter the token.

> ### On the command line
>
> ```bash
> export CHEMORC_SERVER_TOKEN=<a secret of 16 or more characters>
> ./chemOrc gui --insecure
> ```
>
> `--token <secret>` does the same, but every user of the machine can read it in the process list.
> `--port` chooses another port.

## Good to know

- `gui headless` prints a line that names the server by its host name, not by an IP address: the first address of
  a machine behind a jump host is often one your computer can't reach. Use whatever name or SSH alias works from
  your computer.
- chemOrc uses your system's `ssh` with its defaults and never chooses SSH algorithms. For which keys to use, see
  [Security](../reference/security.md#ssh-keys).
- A dead link is found within about 30 seconds. The pauses between new tries grow from 1 to at most 30 seconds.
  A reconnection never asks for a password: it needs a key or an agent (`ssh -o BatchMode=yes` works).
- Only the dashboard's port goes through the tunnel. The tools under **Tools** come with it, because the dashboard
  serves them on its own address; also those you start after you connected.

More about the token and the sign-in: [The dashboard](dashboard.md#the-token--login-flow).
