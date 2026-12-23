# Running Chemotion ELN behind your own reverse proxy

chemOrc can run a reverse proxy for you (`chemOrc system plugins proxy`: nginx, Traefik or
Apache, optionally with Shibboleth sign-in). Many sites already have a web server in front of
their services, with their own certificates, single sign-on and rules. This guide is for them:
what a Chemotion ELN instance managed by chemOrc needs from **your** proxy, with working nginx and
Apache examples, and how to add Shibboleth sign-in with your own Apache.

Use either chemOrc's proxy or your own for an instance, not both on the same ports.

## 1. What the instance needs

Each instance publishes the ELN on one host port (the `ports:` entry of `services.eln` in
`instances/<name>-<id>/compose.yml`, e.g. `4000:4000`). Your proxy forwards to that port.

| Need | Why | nginx | Apache |
| --- | --- | --- | --- |
| The instance's address is your public URL | The ELN builds every link, e-mail and redirect from `PUBLIC_URL`; the built-in NMRium viewer only accepts being opened from that host; ChemDesktop relies on it | — | — |
| The browser's host name reaches the ELN | Links and redirects use it | `proxy_set_header Host $host;` (with the port if it is not 443: `$host:8443`) | `ProxyPreserveHost On` |
| The ELN learns the browser used HTTPS | Otherwise it redirects to `http://…` after sign-in (a 400 on an HTTPS port) | `proxy_set_header X-Forwarded-Proto $scheme;` | `RequestHeader set X-Forwarded-Proto "https"` in the HTTPS vhost |
| The client address | Logs, rate limits | `proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;` | added by `mod_proxy` |
| Large uploads | Attachments and spectra are often large; nginx refuses bodies over 1 MiB unless told otherwise | `client_max_body_size 1g;` | default (1 GiB since 2.4.53) |
| Frames from the ELN's own origin | NMRium runs inside the ELN in a frame | if you send a Content-Security-Policy: `frame-src 'self'` | same |
| Pictures from `data:` URLs | The ELN shows structures and reaction schemes as images from `data:` URLs | if you send a Content-Security-Policy: `img-src 'self' data: blob: https:` | same |

The ELN does not use WebSockets; no `Upgrade` forwarding is needed.

### A Content-Security-Policy at the proxy

The ELN sends a Content-Security-Policy of its own. A browser that gets a second one from the
proxy applies **both**: a load must pass each of them. So a proxy policy can only take things
away. If your proxy sends one, it must allow at least:

- `img-src 'self' data: blob: https:`: structures, reaction schemes and the graphs on a sample's
  QC tab are images from `data:` URLs. Without `data:`, those panels stay blank.
- `connect-src 'self'`: the ELN's pages fetch from the ELN itself.
- `frame-src 'self'`: NMRium runs in a frame from the ELN.

Or send none and leave the policy to the ELN. chemOrc's own nginx and Apache proxies send one
that allows all of the above; its Traefik sends none.

To check after a change: open a reaction, point at a sample's structure (its pop-up), and open a
sample's QC tab. Blank panels and a "Content-Security-Policy" error in the browser's console mean
the proxy's `img-src` lacks `data:`.

### Setting the public address

Give the instance its public address when you create it, without a port if your proxy listens
on 443:

```bash
./chemOrc instance new fresh --name main --address https://eln.example.org
```

chemOrc then sets the instance's `PUBLIC_URL` to `https://eln.example.org`.

For an **existing** instance, change the address with a command:

```bash
./chemOrc instance settings address https://eln.example.org -i main
```

It saves the address in `chem_orc.yml` and sets `PUBLIC_URL` in the instance's
`compose.orc.yml`, and offers to restart the instance if it is running (`--restart`
does so without asking). Don't edit those two files by hand: your own additions go in the
instance's `compose.override.yml`, which chemOrc never rewrites.

### Keep the ELN port off the network

With a proxy in front, nobody should reach the ELN's own port directly (it would bypass your
TLS and single sign-on). chemOrc's own proxy does this by itself (the port is published on
`127.0.0.1` only while it routes the instance); with your own proxy you do it. Use Docker Engine
28.3.3 or newer (chemOrc requires it): older Engines let other hosts on the same network reach
loopback-bound ports, or opened them after a firewalld reload (CVE-2025-54388).
If the proxy runs on the same host, publish the port on loopback only:
in `instances/<name>-<id>/compose.yml` change `- 4000:4000` to `- 127.0.0.1:4000:4000`, then
`chemOrc restart -i <name>`. Upgrades keep the bind address. Otherwise restrict the port with
your firewall to the proxy's address.

**Close the Shibboleth address unless your Apache guards it.** At
`/users/auth/shibboleth/callback` the ELN believes the headers of the request, without any proof. Once
Shibboleth is switched on in the ELN, anybody who gets a request there can sign in as anybody. So a
proxy that does no Shibboleth has to refuse this address (the examples below do), and nobody may
reach the ELN's own port.

## 2. nginx

```nginx
server {
    listen 80;
    server_name eln.example.org;
    return 301 https://$host$request_uri;
}

server {
    listen 443 ssl;
    server_name eln.example.org;
    ssl_certificate     /etc/ssl/eln.example.org/fullchain.pem;
    ssl_certificate_key /etc/ssl/eln.example.org/privkey.pem;

    client_max_body_size 1g;

    location ^~ /users/auth/shibboleth/callback { return 403; }

    location / {
        proxy_pass http://127.0.0.1:4000;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_read_timeout 300s;   # long exports and imports
    }
}
```

If nginx runs in a container, `127.0.0.1` is the container itself: use the host's address, or
`host.docker.internal` with `extra_hosts: ["host.docker.internal:host-gateway"]` (the port must
then be published on more than loopback). Better, put the proxy container on a network it
shares with the instance's `eln` and target `http://<alias>:4000`, as chemOrc's own proxy
does: one network per instance, external in both projects, joined by `eln` in the instance's
`compose.override.yml`.

nginx has no built-in SAML/Shibboleth support. For Shibboleth sign-in use Apache (section 4),
or the third-party `nginx-http-shibboleth` module with Shibboleth's FastCGI responders (not
covered here).

## 3. Apache

Modules: `proxy`, `proxy_http`, `headers`, `ssl`, `rewrite`.

```apache
<VirtualHost *:80>
    ServerName eln.example.org
    RewriteEngine On
    RewriteRule ^/?(.*) https://%{SERVER_NAME}/$1 [R,L]
</VirtualHost>

<VirtualHost *:443>
    ServerName eln.example.org
    SSLEngine on
    SSLCertificateFile    /etc/ssl/eln.example.org/fullchain.pem
    SSLCertificateKeyFile /etc/ssl/eln.example.org/privkey.pem

    ProxyPreserveHost On
    RequestHeader set X-Forwarded-Proto "https"
    ProxyTimeout 300

    <Location "/">
        ProxyPass        "http://127.0.0.1:4000/"
        ProxyPassReverse "http://127.0.0.1:4000/"
    </Location>

    # leave this out only for the Shibboleth lines of section 4
    <Location /users/auth/shibboleth/callback>
        Require all denied
    </Location>
</VirtualHost>
```

## 4. Shibboleth sign-in with your own Apache

**chemOrc makes the files for this and shows the commands**: choose your Apache with
`./chemOrc system plugins sign-in shibboleth apache own` (or `own-shibboleth` when it has Shibboleth
already). The [Shibboleth guide](shibboleth.md#with-an-apache-of-your-institution) leads through it,
with the request to your IdP, the accounts, the checks, and what to do when a sign-in fails. This
section explains what the files contain, for when you write them yourself.

The ELN signs users in through Shibboleth with `omniauth-shibboleth` in **header mode**: on
`/users/auth/shibboleth/callback` it reads the user's attributes from request headers that the
Shibboleth SP (`mod_shib` + `shibd`) sets. The flow (works with any SAML 2 IdP, e.g. your
institution's; chemOrc doesn't provide one): the browser opens the callback → the SP sends it to your IdP → after login the IdP
posts the assertion to `/Shibboleth.sso/SAML2/POST` → the SP starts a session and returns to the
callback with the attributes → the ELN signs the user in.

### 4.1 The SP

- **Key pair: RSA** (`shib-keygen` makes one). An ECDSA key does not work: the SP signs
  authentication requests with RSA-SHA256, and IdPs encrypt assertions to an RSA key.
- **Attributes**: the ELN reads `eppn` (the user's ID), `mail`, `givenName` and `sn`. The IdP must
  release them, and the SP's `attribute-map.xml` must map them — Debian's default
  `attribute-map.xml` has `mail`, `givenName` and `sn` **commented out**. Minimal map (SAML 2
  names):

  ```xml
  <Attributes xmlns="urn:mace:shibboleth:2.0:attribute-map" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">
      <Attribute name="urn:oid:1.3.6.1.4.1.5923.1.1.1.6" id="eppn">
          <AttributeDecoder xsi:type="ScopedAttributeDecoder"/>
      </Attribute>
      <Attribute name="urn:oid:0.9.2342.19200300.100.1.3" id="mail"/>
      <Attribute name="urn:oid:2.5.4.42" id="givenName"/>
      <Attribute name="urn:oid:2.5.4.4" id="sn"/>
  </Attributes>
  ```

  chemOrc's own map is in `payload/proxy/apache-shib/attribute-map.xml` (it adds the SAML 1
  names, `pairwise-id`, `subject-id` and `displayName`).
- **Entity ID and IdP**: in `shibboleth2.xml`, `ApplicationDefaults entityID="https://eln.example.org/shibboleth"`,
  `<SSO entityID="<your IdP's entity ID>">SAML2</SSO>` and a `MetadataProvider` for the IdP's
  metadata. Register the SP's metadata (`https://eln.example.org/Shibboleth.sso/Metadata`) with
  the IdP.
- **Several instances behind one SP**: one `<ApplicationOverride id="<instance>" entityID="https://<host>/shibboleth"/>`
  per instance host, and `ShibRequestSetting applicationId <instance>` in that host's vhost, so
  each instance is its own SP and sessions stay apart.

A complete `/etc/shibboleth/shibboleth2.xml` for the SP 3 of current distributions, for one
instance and one IdP (replace the three addresses):

```xml
<SPConfig xmlns="urn:mace:shibboleth:3.0:native:sp:config"
    xmlns:conf="urn:mace:shibboleth:3.0:native:sp:config" clockSkew="180">
    <UnixListener address="/run/shibboleth/shibd.sock"/>
    <ApplicationDefaults entityID="https://eln.example.org/shibboleth">
        <Sessions lifetime="28800" timeout="3600" relayState="ss:mem" checkAddress="false"
                  handlerSSL="true" cookieProps="https" redirectLimit="exact">
            <SSO entityID="https://idp.example.org/idp/shibboleth">SAML2</SSO>
            <Logout>SAML2 Local</Logout>
            <Handler type="MetadataGenerator" Location="/Metadata" signing="false"/>
            <Handler type="Status" Location="/Status" acl="127.0.0.1 ::1"/>
            <Handler type="Session" Location="/Session" showAttributeValues="false"/>
        </Sessions>
        <Errors supportContact="helpdesk@example.org"/>
        <MetadataProvider type="XML" url="https://idp.example.org/idp/shibboleth"
                          backingFilePath="idp-metadata.xml" reloadInterval="7200"/>
        <AttributeExtractor type="XML" validate="true" reloadChanges="false" path="attribute-map.xml"/>
        <AttributeFilter type="XML" validate="true" path="attribute-policy.xml"/>
        <CredentialResolver type="File" key="sp-key.pem" certificate="sp-cert.pem"/>
    </ApplicationDefaults>
    <SecurityPolicyProvider type="XML" validate="true" path="security-policy.xml"/>
    <ProtocolProvider type="XML" validate="true" reloadChanges="false" path="protocols.xml"/>
</SPConfig>
```

`shibd -t` checks the file. Make the key pair with `shib-keygen` (on Debian, its default file names
are `sp-signing-key.pem` and so on; use the names it wrote in `CredentialResolver`), and restart
`shibd` and Apache after a change.

With your own SP you can also do what chemOrc's proxy doesn't:

- **Several IdPs**: give `<SSO>` the address of a discovery service instead of one IdP
  (`<SSO discoveryProtocol="SAMLDS" discoveryURL="https://…">SAML2</SSO>`). The ELN finds accounts by
  e-mail address, so every IdP you accept can sign in any account. Accept only IdPs whose
  addresses you trust, and limit `mail` in `attribute-policy.xml` to each IdP's own domain.
- **Signed metadata**: add `<MetadataFilter type="Signature" certificate="…"/>` inside
  `MetadataProvider`.
- **Other attributes**: add them to `attribute-map.xml` and name them in the ELN's setting (4.3).

### 4.2 The vhost

Add to the HTTPS vhost of section 3, **after** the `<Location "/">` block (Apache merges
`<Location>` sections in order):

```apache
    # Shibboleth's own handler pages are served by the SP, not the ELN.
    <Location /Shibboleth.sso/>
        SetHandler shib
        ProxyPass !
    </Location>

    # Only the ELN's callback needs a session; the rest of the ELN keeps its own login.
    <Location /users/auth/shibboleth/callback>
        AuthType shibboleth
        ShibRequestSetting requireSession true
        ShibUseHeaders On
        Require shib-session
    </Location>
```

`ShibUseHeaders On` passes the attributes as headers, and `mod_shib` refuses requests that
already carry headers with attribute names, so a browser cannot forge them. Do not set those
headers anywhere else, and do not protect the whole site with `requireSession` (that would also
put the ELN's API and its own login behind Shibboleth).

### 4.3 The ELN

Shibboleth sign-in is off until you turn it on in the ELN's database (the `userProvider`
setting, read when the ELN starts). Do it only after the lines above are in place: without them,
anybody could sign in as any user. `./chemOrc system plugins sign-in shibboleth sign-in -i main` tests
that first. By hand:

```bash
./chemOrc instance maintain console rails -i main
```

```ruby
m = Matrice.find_or_initialize_by(name: 'userProvider')
m.configs = (m.configs || {}).merge('shibboleth' => { 'enable' => true })
m.save!
```

Then `./chemOrc restart -i main`. Optional keys in the same hash: `uid`, `email`, `first_name`,
`last_name` (the header names to read, defaults `eppn`, `mail`, `givenName`, `sn`), `label` and
`icon` (the sign-in button).

What happens at sign-in:

- **A known e-mail address**: the Shibboleth account is linked to that ELN user, who is signed in.
- **An unknown address**: the user lands on the ELN's registration page, filled in from the
  attributes, and registers there.

## 5. Checking your setup

```bash
# the ELN answers through the proxy and redirects to https
curl -sI https://eln.example.org/ | head -3
# large uploads pass the proxy (a 413 means the body limit is too low)
head -c 5000000 /dev/urandom > /tmp/5mb.bin
curl -s -o /dev/null -w '%{http_code}\n' -X POST --data-binary @/tmp/5mb.bin \
     -H 'Content-Type: application/octet-stream' https://eln.example.org/api/v1/attachments/upload_chunk
# Shibboleth: without a session the callback redirects to your IdP (302)
curl -s -o /dev/null -w '%{http_code} %{redirect_url}\n' https://eln.example.org/users/auth/shibboleth/callback
```

Any answer other than 413 to the upload means the body passed the proxy (the ELN itself
answers this dummy request with an error). Then sign in once in a browser, through Shibboleth
if you set it up, and run `./chemOrc system plugins sign-in shibboleth check -i main`, which also tries a
request with made-up names.
