# HTTPS with Let's Encrypt, or with your own certificate

HTTPS keeps passwords and research data private on their way between the browser and the server.
chemOrc's [reverse proxy](reverse-proxy.md) provides it. You choose where the certificate comes from:

| SSL mode | Take it when |
| --- | --- |
| **Let's Encrypt** | The server has a public host name and can be reached from the internet. Free, and renewed automatically. |
| **User-provided certificate** (custom) | Your institution gives you a certificate. |
| **Self-signed** | You are only trying things out. Browsers warn about it. |
| **None (HTTP only)** | Only for `localhost`. |

Set up the reverse proxy first ([Setting up a reverse proxy](reverse-proxy.md)), or do both in one
form on the **Plugins** page.

## With Let's Encrypt

**Before you start**

- **A public host name for each instance**: the full name of the server on the internet, such as
  `eln.chem.example.org`. Not `localhost`, not an IP address, not a short name like `eln`. It must
  already point to the server in DNS.
- **Access from the internet.** Let's Encrypt connects to the server on port 80 (nginx and Apache) or
  port 443 (Traefik). If the proxy listens on another port, forward that one to it.
- **Your own e-mail address**, or your team's. Let's Encrypt writes to it about your certificates, for
  example when one has to be revoked. It is not sent to the Chemotion team.
- This needs internet access, so it is not offered on an air-gapped installation (Beta).

**Steps**

1. Open the **Plugins** page and the reverse proxy's form.
2. Under *SSL Setup Mode*, choose *Let's Encrypt (renews automatically)*, and enter your e-mail address.
3. Save and start the proxy. Each instance gets a certificate of its own. Until it has one, the instance
   is served with a self-signed certificate.
4. Give each instance an `https://` address with its public host name (see
   [Setting up a reverse proxy](reverse-proxy.md#giving-an-instance-its-address)).

chemOrc refuses to set this up when no instance has a public host name, and warns about each one that has
none or that DNS does not know yet.

With nginx and Apache, a container of its own (certbot) gets the certificates: it starts half a minute after the
proxy, looks after every host separately, checks for renewals every 12 hours and tries again an hour after a
failure. If a host has no certificate after some minutes, its log says why: `docker logs <proxy>-certbot`, or
[Dozzle](dashboards.md#log-viewer-dozzle). Traefik gets them itself, and its own log says why.

![The reverse proxy form with Let's Encrypt chosen](../images/reverse-proxy-letsencrypt.png)

> ### On the command line
>
> ```bash
> ./chemOrc system plugins proxy configure --type nginx --ssl-type letsencrypt --ssl-email you@example.org
> ./chemOrc system plugins proxy start
> ./chemOrc instance settings address https://eln.example.org
> ```

## With your own certificate

**Before you start.** You need up to three files, as text (PEM):

| File | What it is |
| --- | --- |
| The certificate | It has to name every host name the proxy serves, or have a wildcard that covers them. |
| Its private key | Without a password. Not needed when it is in the certificate's file. |
| The intermediate certificates ("chain") | Not needed when they are in the certificate's file. |

Other formats have to be converted first: `openssl x509 -inform der -in cert.cer -out cert.pem`, and for `.p12`
or `.pfx` files `openssl pkcs12 -in file.p12 -nodes -out all.pem`, which gives one file with everything. Delete
that file afterwards: it holds the key.

**Steps**

1. Open the **Plugins** page and the reverse proxy's form.
2. Under *SSL Setup Mode*, choose *User-provided Certificate (Custom)* and choose the files.
3. Save. chemOrc checks the files before it changes anything. It refuses a key that does not belong to
   the certificate, a key with a password and an expired certificate. It warns about a host name that is
   not covered, a missing intermediate certificate and an end within 60 days.
4. chemOrc puts the certificates in the order web servers need and keeps its own copy, `proxy/ssl/cert.pem` and
   `proxy/ssl/key.pem`, readable by you only. The proxy reads them when it restarts, which chemOrc offers (the
   dashboard and `-q` do it by themselves).

**To replace the certificate** before it ends, do the same with the new files. chemOrc warns you 60 days
before the end.

> ### On the command line
>
> ```bash
> ./chemOrc system plugins proxy configure --type nginx --ssl-type custom --ssl-cert eln.pem --ssl-key eln.key --ssl-chain chain.pem
> ```
>
> Without flags the command asks for everything, the files too.

More about certificates and the algorithms behind them: [Security](../reference/security.md).
