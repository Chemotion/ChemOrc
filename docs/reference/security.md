# Security

What chemOrc protects, with which algorithms, and what you can do to keep it that way.

chemOrc's rule for cryptography:

- **Hybrid post-quantum where it exists.** A hybrid combines a post-quantum algorithm (ML-KEM,
  ML-DSA) with a classical one (X25519, Ed25519). It stays secure as long as either half
  holds, so it protects against a future quantum computer without betting on the new
  algorithm alone.
- **Classical algorithms stay what everyone expects.** Elliptic curves (P-256, P-384, Ed25519)
  and RSA would all fall to a large quantum computer, so a larger curve buys no protection
  against one. chemOrc keeps P-256 for its certificates (what certbot and most CAs use) and
  doesn't force a change on anything that works; moving to P-384 later is a one-line change
  in chemOrc.
- **Symmetric cryptography is already fine.** AES-256 and scrypt keep their strength against
  quantum computers.
- **Nothing is left to chance.** chemOrc writes the TLS settings of its reverse proxy out in
  full, so a new image version can't change them quietly. It never chooses SSH algorithms:
  OpenSSH's own defaults are better maintained than any list chemOrc could pin.

## What each part uses

| Part | What it protects | Algorithms | Post-quantum? |
| --- | --- | --- | --- |
| Reverse proxy TLS: nginx, Apache (also with Shibboleth), Traefik | the connection between browsers and the ELN | TLS 1.2 and 1.3 only (TLS 1.0 and 1.1 are refused); key exchange X25519MLKEM768, then X25519, P-256, P-384 | **Hybrid** key exchange with every browser that offers it (current Chrome, Firefox, Edge, Safari); classical otherwise |
| Proxy certificate, self-signed (`--ssl-type self-signed`, and the stand-in for a missing custom certificate) | the server's identity | ECDSA P-256, valid one year | Classical |
| Let's Encrypt certificates (`--ssl-type letsencrypt`; certbot for nginx and Apache, Traefik's own ACME client) | the server's identity | certbot: ECDSA P-256 (its default); Traefik: Traefik's default (RSA 4096) | Classical (no post-quantum certificates exist yet in the public web PKI) |
| Custom certificate (`--ssl-type custom`) | the server's identity | whatever your certificate has | yours to choose |
| Shibboleth service provider key | signed requests to the IdP, assertions encrypted to the SP | RSA, 3072 bits by default (`--key-bits 4096` for a new key) | Classical (IdPs require RSA) |
| SSH: `gui connect`, `instance new duplicate remote` | tunnels and copies to another host | your system's `ssh`/`scp` with OpenSSH's defaults; chemOrc sets none | **Hybrid** key exchange (`mlkem768x25519-sha256` or `sntrup761x25519-sha512`) when both sides run a recent OpenSSH; signatures depend on your keys (see below) |
| Installation identity | the installation's id; signs telemetry reports | ML-DSA-44 + Ed25519 (`mldsa44-ed25519`) | **Hybrid** |
| Telemetry (only when you turn it on) | that a report is genuine | the installation key's signature (both halves for a hybrid), sent over HTTPS | **Hybrid** signature with a hybrid key; the HTTPS connection is hybrid where the receiver offers it |
| Restic archives (`instance backup archive`) | the archived instance | restic's own: AES-256 (CTR) with Poly1305-AES, key from the password by scrypt | Quantum-safe (symmetric) |
| Snapshot sets (`instance backup`) | the set's files | off by default: private files (mode 0600, folders 0700; on Windows the work folder's permissions, see [Files that hold secrets](#files-that-hold-secrets)); with `instance backup encryption on`: age, to a hybrid ML-KEM-768 + X25519 key | Hybrid post-quantum (when switched on) |

## Docker as root

On Linux, Docker Engine normally runs as root. Root inside a container is then root on the
machine: whoever takes over a container, for example through a flaw in a web application,
can take over the machine. Docker's [rootless mode](https://docs.docker.com/engine/security/rootless/)
runs the engine and its containers as an ordinary user, which closes that door. Docker
Desktop (Windows, macOS) runs containers in a virtual machine and is not affected.

chemOrc therefore refuses to act on a rootful engine unless you accepted the risk:

- `--accept-rootful-docker` accepts it, and chemOrc remembers that in `chem_orc.yml` (like
  `--airgap`); `--accept-rootful-docker=false` takes it back. In the dashboard, the box "I
  understand the risk" under the system details does the same.
- Without it, an interactive run asks once ("I understand the risk") and remembers a yes. A
  quiet run (`-q`) does not ask: it refuses, and says why in the log only. The takeover of a
  chemCLI folder asks the same question first, and without a yes takes nothing over.
- With it, every run says so in one line (in the dashboard: the system details, with the link
  to Docker's guide); a quiet run writes it to the log only.
- A dry run (`--dry-run`) goes on and says that the real run would be refused.
- Rootless engines, Docker Desktop and an engine that cannot be asked are not refused and not
  warned of.

To switch to rootless mode, follow Docker's guide: https://docs.docker.com/engine/security/rootless/

## TLS of the reverse proxy

chemOrc writes the same policy into every proxy it configures:

- **nginx**: `ssl_protocols TLSv1.2 TLSv1.3;` and `ssl_ecdh_curve X25519MLKEM768:X25519:secp256r1:secp384r1;`
  at the top of `proxy/nginx.conf`.
- **Apache** (the plain image and the Shibboleth image): `SSLProtocol -all +TLSv1.2 +TLSv1.3` and
  `SSLOpenSSLConfCmd Groups X25519MLKEM768:X25519:secp256r1:secp384r1` at the top of `proxy/httpd.conf`.
- **Traefik**: `tls.options.default` in `proxy/traefik_dynamic/dynamic.yml` with
  `minVersion: VersionTLS12` and `curvePreferences` X25519MLKEM768, X25519, secp256r1, secp384r1.

All three images chemOrc uses run a TLS library that knows the hybrid group (OpenSSL 3.5 for
nginx and both Apache images, Go's TLS for Traefik). Browsers without it fall back to X25519,
P-256 or P-384; very old clients that speak only TLS 1.0 or 1.1 can no longer connect.

To check a running proxy from another computer, with OpenSSL 3.5 or newer (`openssl
version`):

```bash
openssl s_client -connect eln.example.org:443 -groups X25519MLKEM768 </dev/null 2>/dev/null | grep -i "negotiated\|group"
openssl s_client -connect eln.example.org:443 -tls1_1 </dev/null    # must fail
```

When the connection uses the hybrid, OpenSSL reports `Negotiated TLS1.3 group: X25519MLKEM768`.
Your browser's developer tools (Security tab) show the same.

## The Content-Security-Policy of the proxy

chemOrc's nginx and Apache proxies send a Content-Security-Policy (`ProxyContentSecurityPolicy` in
the code); Traefik sends none. A browser applies it on top of the ELN's own policy, so it is
written to take away nothing the ELN's pages need: images from the ELN, from `data:` and `blob:`
URLs and over HTTPS (structures and reaction schemes are images from `data:` URLs), the ELN's own
requests and a few services its pages use, and frames from the ELN (NMRium). Running a proxy of
your own: see [Your own reverse proxy](../computer/own-reverse-proxy.md#a-content-security-policy-at-the-proxy).

## Certificates

chemOrc makes ECDSA P-256 keys for its self-signed certificate and asks certbot for ECDSA
P-256 (certbot's own default); Traefik's ACME client keeps its default. Traefik with
`--ssl-type self-signed` serves chemOrc's certificate, as nginx and Apache do.

**Expiry.** chemOrc warns about the proxy's certificates in the dashboard (a banner, and the Reverse
Proxy card), on interactive commands, in `system check info`, and in the daily check's log:

- **A custom certificate** from 60 days before its end. You replace it; chemOrc never touches it.
- **The Shibboleth SP certificate** from 60 days before its end. Replacing it means registering
  the new SP metadata with the IdP again.
- **chemOrc's own self-signed certificate** (valid one year) from 60 days before its end, too, if
  the proxy has run untouched that long: configuring, refreshing or starting it makes a new one.
- **Let's Encrypt certificates** with less than 20 days left. They are renewed 30 days before their
  end, so this means that renewing fails. A host that is still without its first certificate after
  a day is named as well (with nginx and Apache).

A certificate that has ended is reported as expired, as an error.

**One custom certificate serves every instance**, so it must name the host name of each one, or
have a wildcard that covers them. chemOrc names the instances it does not cover.

**Existing certificates are not replaced** when you update chemOrc; they keep their key until
they are renewed or made again. A custom certificate is yours: chemOrc serves it as you give
it (ECDSA P-256 or P-384, or RSA 2048+, are all fine).

The protection against a future quantum computer comes from the hybrid key exchange above,
not from the certificate's curve: a recorded session can't be decrypted later, whatever key
the certificate has.

`system plugins proxy configure` writes the key of the certificate in use to logs/chem_orc.log
(e.g. `ECDSA P-256`, kept until renewed); the key itself is never logged.

## Shibboleth service provider key

The service provider (SP) signs its requests with RSA and the IdP encrypts its answers to the
SP's RSA key, so this key stays RSA. A new key has 3072 bits (what Shibboleth's own key
generator makes); `--key-bits 4096` makes the next new key 4096 bits. The setting
is stored with the proxy's other settings.

An existing SP key is kept when you change the setting, because a new key has to be registered
with the IdP again (`https://<host>/Shibboleth.sso/Metadata`). chemOrc says so when the key
and the setting differ. To change the key: delete `sp-cert.pem` and `sp-key.pem` in `proxy/`,
run `system plugins sign-in shibboleth idp` again, and send the new metadata to your IdP. The
[Shibboleth guide](../computer/shibboleth.md#10-keeping-it-running) has the steps.

With an Apache of your institution, the key is made there, with the commands chemOrc shows.

**Who may say who signs in.** At one address (`/users/auth/shibboleth/callback`) the ELN believes the
headers of the request, without any proof. So only an Apache whose `mod_shib` guards this address may
pass it on:

- chemOrc's nginx, Traefik and plain Apache refuse it.
- chemOrc switches the sign-in on behind an Apache of your institution only after it saw that Apache
  send a request without a session to the IdP.
- The ELN's own port is open on this machine only, when the Apache runs here. When it runs on another
  machine or in a container, your firewall has to limit the port to that Apache.
- `system plugins sign-in shibboleth check` tries a request with made-up names, and looks for an open
  port. Run it after every change of your Apache.

## SSH keys

chemOrc never chooses SSH algorithms: it runs your system's `ssh` and `scp` without any
algorithm options, so it uses OpenSSH's defaults and your `~/.ssh/config`. What you can do:

- **Keep OpenSSH up to date** on both sides. OpenSSH 9.0 and newer use a hybrid post-quantum key
  exchange by default (`sntrup761x25519-sha512`, from 10.0 `mlkem768x25519-sha256`); `ssh -v`
  shows it in the `kex: algorithm:` line. That protects what goes through the tunnels and the
  remote duplicate against recording now and decrypting later.
- **Use a hybrid key where both sides support it**: `ssh-mldsa44-ed25519` (`ssh -Q key` lists
  the key types your ssh knows; on the server, `sudo sshd -T | grep -i pubkeyaccepted`).
- **Otherwise, your Ed25519 or ECDSA key is fine.** New OpenSSH releases make ECDSA P-384 keys
  by default; there is no need to replace a working Ed25519 key for that.

> **A hybrid key fails against older servers.** An OpenSSH that doesn't know the key type
> (for example OpenSSH 9.6 on Ubuntu 24.04) refuses it, and `gui connect` or
> `instance new duplicate remote` then fail to log in. Keep a classical key (Ed25519 or
> ECDSA) for those servers, as a second `IdentityFile` in `~/.ssh/config` or for that host.

## The web plugins and Traefik's dashboard

Neither has a sign-in of its own as chemOrc runs them: Traefik's dashboard runs with
`--api.insecure=true` on its own entrypoint, and Dozzle without authentication. Both are
published on `127.0.0.1` only (Traefik's dashboard on its configured port, 24370 unless chosen otherwise, Dozzle on its own),
so nothing on the network reaches them directly. From elsewhere they are reachable only through
chemOrc's dashboard, which serves them at `/traefik/` and `/dozzle/` behind its own sign-in
(the pairing token or the session it was exchanged for, as for its API), or through an SSH
tunnel you open yourself (`ssh -L`, see [Dashboards](../computer/dashboards.md)).

Dozzle only shows logs. Mounting the Docker socket read-only doesn't limit what a program can ask
of Docker, so chemOrc also turns off everything in Dozzle that acts on a container: its shell, its
start/stop actions and its MCP endpoint. Dozzle sends no usage statistics and looks up neither
its own releases nor newer images; its version comes with chemOrc.

The Network Dashboard (GoAccess, `system plugins goaccess`) shows who visited the ELN: addresses and
the pages they opened. It leaves out the last part of each address unless you configure it with
`--full-addresses`. It keeps its figures for a year in the folder `goaccess`, which only the user who
runs chemOrc can read. Its container runs as that user, with a read-only file system and without
any capability, and can read the proxy's log folder and nothing else of chemOrc's. Its port
on `127.0.0.1` answers chemOrc's dashboard only: a web page open in a browser on the same machine is
refused. chemOrc's own dashboard shows it at `/goaccess/`, behind its sign-in. The proxy's own log
(`proxy/logs/access.log`) holds full addresses in any case.

The System Dashboard (Glances, `system plugins glances`) shows everything that happens on the machine,
so set it up only if everyone who can sign in to chemOrc's dashboard may see that:

- It shows **all processes with their command lines**, which can hold passwords.
- It has the **Docker socket**, for the containers. Whoever takes over its container has full
  control of the machine, as with Dozzle.
- On Linux it has the machine's network and, read-only, all its file systems, for the figures. It
  shows no files.

Its container runs as root, with a read-only file system of its own and one capability
(`SYS_PTRACE`, to read other users' processes). Glances looks up no updates and no public address.
Its port on `127.0.0.1` has no password: other people with an account on the server can read the
figures there. The dashboard passes on reading requests, and two others that change nothing on
the machine: more details about one process, and clearing Glances' own list of warnings. The state
of the disks' hardware (SMART) is left out, because that needs full access to the disks.

Dozzle's page has a cloud symbol for its maker's online service, which chemOrc can't switch off.
Nothing goes there unless someone links an account. Don't link one: the ELN's logs hold personal
data.

The dashboard forwards to these fixed loopback ports and nothing else; it removes its own
credentials (the session cookie, the `Authorization` header and `?token=`) before a request
goes on, and doesn't let a tool set its session cookie. Anyone signed in to the dashboard
can use them all, and anyone who can sign in to the dashboard can already manage every instance.
Anyone with a shell on the host can reach the loopback ports directly.

## Files that hold secrets

`chem_orc.yml`, the installation key's copy, the instances' settings and the snapshot sets can
hold keys and passwords. On Linux and macOS chemOrc writes them with mode 0600 (folders 0700),
so only your user can read them. On Windows they take the permissions of the work folder, as
every file there does. Inside your user folder (Documents, Downloads and so on) only you, SYSTEM
and the administrators can read them. A work folder elsewhere, such as `C:\chemorc`, may be
readable by every user of the computer: give it the same permissions, or keep chemOrc in your user
folder.

## The installation key

Every work folder has an identity key (see [Telemetry](privacy-telemetry.md)). Its id labels the
containers, volumes and networks chemOrc creates and names the reverse proxy, and with
telemetry on, the key signs the monthly report. The private part never leaves your machine; it
is kept in `chem_orc.yml`, a private copy next to it, and your backups. The dashboard's file
explorer shows `chem_orc.yml` with its keys and passwords replaced, like the support bundle, and
doesn't save it.

- The key is a hybrid, ML-DSA-44 + Ed25519 (`mldsa44-ed25519`). A signature is valid only
  when both halves verify, so it holds as long as either algorithm does.
- `system telemetry status` shows the key's algorithm. The key itself is never written to
  `logs/chem_orc.log`.

### The installation's identity

On its first run in a work folder (or when it takes a chemCLI folder over) chemOrc makes a
random **installation key**, whose id (32 hex characters) identifies this installation. It
is not derived from your host name, user name or hardware, and it is sent nowhere unless you
turn [telemetry](privacy-telemetry.md) on. chemOrc uses it locally:

- **Labels.** Every container, volume and network chemOrc creates carries
  `net.chemotion.orc.installation=<id>`. Existing instances get it at their next start
  (`on`/`restart`). A volume that already exists keeps the labels it was made with (Docker
  can't change them), so a volume made without the label carries no installation id.
- **Cleanup.** `system maintain cleanup` removes only stale resources that carry this
  installation's id (or an earlier id of it, see below). Stale-looking resources with another
  installation's id, or none, are listed as "not this installation's" and never removed: another
  chemOrc work folder on the same host keeps its resources. Remove those by hand with `docker`
  if you are sure they are leftovers.
- **The proxy's names.** chemOrc's reverse proxy (its compose project, containers and
  networks) is named `chemorc-proxy-<first 8 characters of the id>`, so moving the work folder
  doesn't rename it. When the id changes (a recovered site takes over its old identity, say),
  chemOrc stops the proxy under its old name and starts it under the new one the next time it
  writes the proxy's files.

The key is kept in `chem_orc.yml` (section `installation`), in a private copy
`.chemorc-installation` next to it, in every snapshot and in every restic archive. chemOrc
checks the copies at every run and, once the folder holds an instance, once a day (a cron job
running the hidden `system maintain check-installation`, added when the first instance is made
and removed by uninstall; a folder you only explore gets no scheduled job; on Windows it is a
Task Scheduler task) and repairs a missing or
damaged copy from the others, logging what it did. If every copy is lost, it makes a new key
and keeps the old id (read from the labels of your containers, volumes and networks) in
`installation.previous_ids`, so cleanup still treats those resources as this installation's;
telemetry, if on, then reports as a new installation. When you restore the first instance of
an empty work folder from another installation's snapshot (`instance new from-backup`, also
with `--scan`), chemOrc offers to take over that installation's identity, so a site recovered
after a disaster keeps it; quiet mode does only with `--adopt-installation`.

## Checked updates

`system maintain update` and the dashboard's update button compare the program they download
with the SHA-256 and the size GitHub publishes for that file of the release (the `digest` and
`size` of the asset in GitHub's releases API). They put the program in place only when both
match. If GitHub gives no SHA-256 for the file, the file is not part of the release, or the
download differs, the download is removed, the running chemOrc stays as it was, and the message
says why and points to the releases page.

To check by hand, read the digest from the release page, or with
`gh release view <tag> -R Chemotion/ChemOrc --json assets`, and compare it with
`sha256sum chemOrc`.

## ELN patches from the feed

chemOrc reads the ELN patch feed from the `patches` branch of its own GitHub repository,
over HTTPS (`raw.githubusercontent.com`), and checks that each patch file's sha256 matches
the list (`index.yml`) before it applies it. That checks integrity, not authenticity: the
files are not signed. It is the same trust chemOrc already gives its own self-update and
its list of ELN releases, which it also downloads over HTTPS alone.

What stands behind the branch is its protection on GitHub:

- only the repository's administrators can push to it, directly; there are no pull requests
  to it, and the administrator who publishes runs the feed check (`patchfeed -check`, with
  `-eln` against the ELN's release tags) before pushing;
- nobody can delete it or rewrite its history (no force push), administrators included.

chemOrc never applies a feed patch on its own: you choose each one, and every change takes
a snapshot first. A patch file whose sha256 does not match is refused and logged. Signing
the binaries, the release list and the patch list with one offline maintainer key is
planned for 3.1.

## Backups

> **Encrypted backups can only be restored with their key. If the key is lost, the backups are
> lost — nobody, including the chemOrc developers, can recover them. Keep a copy of the key
> somewhere safe, apart from the backups.**

This holds for both kinds of backup:

- **Restic archives** are always encrypted by restic (AES-256, key from the archive password by
  scrypt). The password is the key. It is only in `chem_orc.credentials` (below): without it the
  archive can't be opened, so keep a copy of that file apart from every copy of the archive.
- **Snapshot sets** are not encrypted unless you switch it on, per instance:
  `instance backup encryption on`. Without encryption chemOrc makes them readable by you only,
  and they hold secrets (the ELN's keys, the installation key): keep every
  copy as private as the instance itself. See
  [Backups off this machine](../instance/backups.md#backups-off-this-machine).

### The credentials file

Everything that opens the backups is in one file of the work folder, `chem_orc.credentials`
(YAML, mode 0600): per instance, the remote places of its snapshots and archives with their
logins and key file, its archive password and its backup keys. No other place keeps a copy.

- It is written whole (a new file renamed over the old one) under a lock of its own; a damaged
  file is never written over, and a file of a newer format is not changed.
- No snapshot, archive, duplicate, parcel, support bundle, log or history of chemOrc's files
  holds it; the file explorers list it with a lock and show only how to see it in a terminal.
- restic and age get its secrets only through short-lived private files and environment files,
  never on a command line or in a log.
- The dashboard downloads a copy (an authenticated request, as an attachment that no cache
  keeps, never logged), and the CLI writes one (`system maintain credentials copy`).
  chemOrc records which version a copy was made of, a short hash, never a secret, and shows a
  notice until a copy of the current version is kept.
- Removing an instance together with its backups keeps its remote places and logins in the file
  (under `<name>.removed-<date>`), since chemOrc deletes nothing at a remote place, and the
  archive password and backup keys that archives or encrypted snapshots in folders chosen for
  them need, since a removal never touches those folders. `system
  maintain credentials forget` drops such an entry on request, after a warning that the
  backups at those places can then no longer be opened; it refuses an instance's entry and one
  whose backups are kept in a folder here, and logs the key it dropped, never a secret. The dashboard
  has the same list and button; the list shows kinds of places, locations without logins and counts.
- Uninstalling chemOrc keeps the file, like the backups.
- SSH host keys of SFTP servers are not secret and stay in `archive-known-hosts` beside the
  backups. The OTP key stays in the instance's `.env` and each snapshot set's `.secrets.env`.

### Encrypted snapshot sets

- Switching on makes one key for the instance. Every file of a new set is encrypted with
  [age](https://age-encryption.org) and ends in `.age`. A small plain `*.manifest.yml` beside
  them says the set is encrypted and names its key id.
- The algorithm is age's hybrid post-quantum key (ML-KEM-768 + X25519, public keys start with
  `age1pq1`). The data itself is encrypted with ChaCha20-Poly1305, which is quantum-safe.
- Only the public key is needed to make a snapshot. It is in `chem_orc.yml` and in each manifest.
- The secret key is kept in `chem_orc.credentials`, **not** in `backup/`: a copy of the backup
  folder alone can't be decrypted. Keep a copy of `chem_orc.credentials` in a safe place of its
  own. `instance backup encryption key export` writes the key alone to a file.
- Switching off affects new sets only. A new key (`on --new-key`) re-encrypts nothing: older
  sets keep their key, and `backup list` shows each set's key id.
- The secret key leaves the machine through chemOrc's dashboard or API only inside the download
  of `chem_orc.credentials`; otherwise they show the key id and whether the key is stored. A key file given for a restore
  (`--key-file`, or a path entered in the dashboard) is used for that run only and not stored.
- No log line carries a key. As a second guard, any age secret key that reached a log line
  would be written as `AGE-SECRET-KEY-<redacted>`.

#### Recovery without chemOrc

Each `.age` file can be decrypted with the standalone `age` tool (version 1.3.0 or newer):

```
age -d -i <key file> <set>.sql.gz.age > <set>.sql.gz
```

The key file is the output of `instance backup encryption key export`, or the key's lines
(from `AGE-SECRET-KEY-` on) under `backup_keys` in a copy of `chem_orc.credentials`, saved to a
private file of their own.
