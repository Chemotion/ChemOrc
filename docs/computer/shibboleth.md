# Shibboleth sign-in

With Shibboleth, people sign in to the ELN with the account of their university or institute. This
needs an **Apache** in front of the ELN, with the Shibboleth service provider (SP). The other side is
your institution's identity provider (IdP), whose administrators have to register your SP. The last
step is a switch in the ELN.

chemOrc helps with three kinds of Apache:

| The browsers reach | What chemOrc does |
| --- | --- |
| **chemOrc's own Apache** | Everything on your side: it runs the Apache with the SP, one SP for each instance |
| **An Apache of your institution, without Shibboleth** | It makes the files and shows the commands. You put them in place ([section 3](#with-an-apache-of-your-institution)) |
| **An Apache of your institution that has Shibboleth already** | It makes the few lines for the ELN's address and shows where they belong |

Take the first unless your institution has a web server in front of its services anyway. nginx and
Traefik can't do Shibboleth.

- [The guided way](#the-guided-way)
1. [How it works](#1-how-it-works)
2. [Before you start](#2-before-you-start)
3. [Set up the Apache](#3-set-up-the-apache)
4. [Register the SP with your IdP](#4-register-the-sp-with-your-idp)
5. [Switch it on in the ELN](#5-switch-it-on-in-the-eln)
6. [Test it](#6-test-it)
7. [Who gets which account](#7-who-gets-which-account)
8. [Several instances](#8-several-instances)
9. [Federations](#9-federations)
10. [Keeping it running](#10-keeping-it-running)
11. [The files and settings](#11-the-files-and-settings)
12. [When something goes wrong](#12-when-something-goes-wrong)
13. [What it doesn't do](#13-what-it-doesnt-do)

## The guided way

The easiest way is the guide. It is a checklist that always shows where you are, worked out from what
is really there. This matters, because the IdP's administrators need days to register your instance:
close the guide and come back when they answer. First come the steps for the Apache, then three for
each instance:

1. **Choose the Apache the browsers reach**: one of the three above.
2. **Make it ready.** This depends on your choice:
   - *chemOrc's own*: prepare the reverse proxy (Apache with HTTPS, and a public address for each
     instance), then name your IdP. You give its metadata, the guide shows what it says (name, entity
     ID, sign-in address, certificates, warnings), and only then do you use it. This builds the Apache
     image, takes some minutes and restarts the proxy.
   - *your institution's, without Shibboleth*: name your IdP in the same way, then put the files into
     your Apache. The guide sees when your Apache answers as it should.
   - *your institution's, with Shibboleth*: put the lines into your Apache.
3. **Register the instance with the IdP**: the guide has the values, the metadata file to download
   and the text of the e-mail to the IdP's administrators. You note when you sent it and when they
   confirmed it.
4. **Switch the sign-in on in the ELN**: the button, its name, and which attributes the ELN uses.
   Then the instance restarts.
5. **Try it**: automatic checks, and what to do yourself in a private browser window.

**In the dashboard**: open **Plugins** and press **Set up Shibboleth sign-in** under
*Reverse Proxy Settings*, *Sign-in*.

**On the command line**: `./chemOrc system plugins sign-in shibboleth` shows the checklist and a menu
that starts with the next thing to do. The same steps are commands, for scripts too:

```bash
./chemOrc system plugins sign-in shibboleth status                  # the checklist
./chemOrc system plugins sign-in shibboleth apache chemorc         # or: own, own-shibboleth
./chemOrc system plugins sign-in shibboleth idp https://idp.example.org/idp/shibboleth --contact eln-support@example.org
./chemOrc system plugins sign-in shibboleth register -i main --save eln-sp-metadata.xml
./chemOrc system plugins sign-in shibboleth register -i main --state sent      # later: confirmed
./chemOrc system plugins sign-in shibboleth sign-in -i main --label "University of Example"
./chemOrc restart -i main
./chemOrc system plugins sign-in shibboleth check -i main            # not zero when a check fails
```

`idp` always shows what the metadata says first; with `-q` it goes on without asking. The rest of
this guide explains what the steps do, and the manual ways, for when you want to know more or the
guide can't be used.

## 1. How it works

| Word | Meaning here |
| --- | --- |
| **IdP**, identity provider | Your institution's sign-in page. It knows the users and their passwords. Any SAML 2 IdP works, not only Shibboleth's |
| **SP**, service provider | The part in the Apache that sends people to the IdP and checks its answer |
| **Metadata** | An XML file that describes an IdP or an SP: its name, its addresses, its certificate. Each side needs the other's |
| **Entity ID** | The unique name of an IdP or SP. It looks like a web address but need not open |
| **ACS**, assertion consumer service | The address of the SP to which the IdP's answer goes |
| **Attributes** | What the IdP tells about the user: an ID, the name, the e-mail address |

A sign-in goes like this:

1. The user clicks **Login with Shibboleth** on the ELN's start page. The browser opens
   `https://<host>/users/auth/shibboleth/callback`.
2. Apache protects this one address. Without a Shibboleth session, it sends the browser to your IdP.
3. The user signs in there. The IdP sends the browser back to the SP
   (`https://<host>/Shibboleth.sso/SAML2/POST`) with a signed answer that holds the attributes.
4. The SP checks the signature, starts a session, and returns the browser to the ELN's callback,
   now with the attributes as request headers.
5. The ELN looks for an account with that e-mail address and signs the user in, or shows its
   registration page.

Only the callback needs a Shibboleth session. The rest of the ELN, its API and its own sign-in with
a password work as before. Nobody can forge the attributes: Apache refuses a request to the
callback that already brings headers with these names.

**This makes the Apache the only guard.** The ELN believes the headers of every request that reaches
the callback. An Apache without the Shibboleth lines, another proxy that passes the address on, or an
open port of the ELN would let anybody sign in as any user. So chemOrc's other proxies refuse the
address; behind an Apache of your institution, chemOrc switches the sign-in on only after it saw that
Apache send a request without a session to the IdP; and the [checks](#6-test-it) try a forged request.

## 2. Before you start

You need:

- **A public address for each instance**, such as `https://eln.example.org`. An instance on
  `localhost` has none. The address is part of the SP's entity ID, so decide on
  it first: a change means registering again. To set it:

  ```bash
  ./chemOrc instance settings address https://eln.example.org -i main
  ```

- **HTTPS.** chemOrc's proxy can take its certificate from Let's Encrypt, or you bring your
  institution's. Without HTTPS the attributes and session cookies travel unencrypted, and most IdPs
  refuse an SP without it.
- **Internet access on the server**, for chemOrc's own Apache. chemOrc builds the Apache image on your server from Debian's
  packages, so this way doesn't work [air-gapped](isolated-installations.md); an Apache of your institution does. The image
  takes about 400 MB.
- **The right time.** The SP accepts a difference of at most 3 minutes between the server's
  clock and the IdP's. Use time synchronisation (NTP).
- **Your IdP's metadata**: an `https` address or a file. Ask the IdP's administrators. Ask for the
  metadata of *your IdP alone*, not of the whole federation (see [Federations](#9-federations)).

The server and the IdP don't talk to each other directly during a sign-in; everything goes through
the user's browser. An IdP that only answers inside your network is therefore fine, as long as the
users reach it. The only connection from the server is the one that fetches the metadata, when you
give an address.

What to ask the IdP's administrators at the start:

- Where is the metadata of the IdP, and what is its entity ID?
- How do we register an SP: do we send the metadata, its address, or fill in a form?
- Can you release the four attributes in [section 4](#the-attributes) to our SP?
- Is there a test account?

## 3. Set up the Apache

### With chemOrc's own Apache

Set up the reverse proxy with Apache and HTTPS, in the dashboard (**Plugins**, *Reverse Proxy
Settings*) or with a command. With certificates from Let's Encrypt (its conditions are in the
[HTTPS with Let's Encrypt](https.md#with-lets-encrypt)):

```bash
./chemOrc system plugins proxy configure -q --type apache \
    --ssl-type letsencrypt --ssl-email you@example.org
```

With [your institution's certificate](https.md#with-your-own-certificate):

```bash
./chemOrc system plugins proxy configure -q --type apache \
    --ssl-type custom --ssl-cert eln.pem --ssl-key eln.key --ssl-chain chain.pem
```

Then name your IdP, which switches Shibboleth on, builds the image, and starts the proxy again:

```bash
./chemOrc system plugins proxy start
./chemOrc restart -i main
./chemOrc system plugins sign-in shibboleth idp https://idp.example.org/idp/shibboleth \
    --contact eln-support@example.org
```

The restart of the instance closes its own port to other computers, so that nobody gets around the
proxy, and tells the ELN its public address. If the proxy was nginx before, `idp` changes it
to Apache and keeps its ports and the kind of certificate. chemOrc doesn't change a Traefik proxy to
Apache: remove it first (`system plugins proxy remove`) and set the proxy up again with Apache.

| Option of `idp` | Meaning |
| --- | --- |
| address or file | The IdP's metadata: an `https` address, or a file on the server |
| `--contact` | The e-mail address that the error pages name when a sign-in fails. Use one that is read at your institution; without it, the pages name nobody |
| `--key-bits` | Size of the SP's key when chemOrc makes one: 3072 (default) or 4096. Only for chemOrc's own Apache |
| `--off` | Takes Shibboleth off again |

What you leave out stays as it was. Changing the proxy's ports or certificate later keeps Shibboleth;
its type can't be changed. For nginx or Traefik, take Shibboleth off, remove the proxy and set it up anew.

### With an Apache of your institution

chemOrc never changes this Apache and needs no administrator rights on it. It writes files into the
folder `shibboleth/` next to `chem_orc.yml`, and shows the commands that put them in place. You, or the
people who run the Apache, run them.

**Before you start**: give each instance its `https` address, and make sure that chemOrc's own reverse
proxy is not set up: the instances can follow only one of the two. If it is, stop it and move its
folder away:

```bash
./chemOrc system plugins proxy stop
mv proxy proxy-old
```

**1. Say which Apache it is.**

```bash
./chemOrc system plugins sign-in shibboleth apache own              # without Shibboleth so far
./chemOrc system plugins sign-in shibboleth apache own-shibboleth   # has Shibboleth already
```

Choose `own` only if no other website uses Shibboleth on that Apache: its file `shibboleth2.xml`
replaces the one there.

Add `--elsewhere` when the Apache runs on another machine or in a container. This decides who can
reach the ELN's port:

| The Apache runs | The ELN's port |
| --- | --- |
| on this machine | is open on this machine only, after the instance's next restart |
| elsewhere (`--elsewhere`) | stays open on the network, as the Apache needs it. **Limit it in your firewall to that Apache.** Whoever else reaches the port can sign in as any user |

**2. Name your IdP** (only for `own`). This makes the files:

```bash
./chemOrc system plugins sign-in shibboleth idp https://idp.example.org/idp/shibboleth --contact eln-support@example.org
```

| File | What it is |
| --- | --- |
| `INSTALL.txt` | The commands, for Debian and Ubuntu and for Red Hat and its relatives |
| `<host>.conf` | The lines for the virtual host of one instance |
| `shibboleth2.xml` | The SP: the entity ID of each instance, the IdP, the sessions (only `own`) |
| `attribute-map.xml` | Which attributes are passed on, and under which names (only `own`) |
| `idp-metadata.xml` | The IdP's metadata, if you gave a file (only `own`) |

**3. Put them in place.** `INSTALL.txt` has the commands with the right paths;
`./chemOrc system plugins sign-in shibboleth apache --show` prints them again. On Debian they do this:

1. install `libapache2-mod-shib`,
2. keep a copy of `/etc/shibboleth` as `/etc/shibboleth.before-chemorc`,
3. make the SP's key pair with `shib-keygen`, unless there is one (the key stays on that machine),
4. copy the files to `/etc/shibboleth` and `/etc/apache2/chemorc`, and switch on the modules,
5. check both configurations and restart `shibd` and Apache.

On Red Hat and its relatives, Shibboleth comes from the packages of the
[Shibboleth project](https://shibboleth.net/downloads/service-provider/); the rest is the same with
other folder names.

One step is by hand: the **include line** in the HTTPS virtual host of the instance, after
`<Location "/">`:

```apache
    Include /etc/apache2/chemorc/eln.example.org.conf
```

If your Apache has no virtual host for the address yet, `INSTALL.txt` has a whole one; put in the paths
of your certificate. [Your own reverse proxy](own-reverse-proxy.md) explains its lines.

**4. See that it works.** The guide's checklist turns to *Done* when the Apache answers. Or ask it:

```bash
./chemOrc system plugins sign-in shibboleth status
```

It says the reason when the Apache isn't ready. For an Apache elsewhere, this server has to reach it at
the instance's address and trust its certificate.

**Do it again after changes.** chemOrc makes the files again when an instance is added, removed or gets
another address, or when you name another IdP. It says so; copy the files again and restart.

**With `own-shibboleth`**, your SP keeps its entity ID, its IdP and its attributes; chemOrc reads the
entity ID from the metadata your Apache serves. The lines use the SP's default application. If the
instance has an `ApplicationOverride` of its own, name its ID:

```bash
./chemOrc system plugins sign-in shibboleth app-id eln -i main
```

The SP has to pass on at least the user's e-mail address, under any name you like: you name it when you
[switch the sign-in on](#5-switch-it-on-in-the-eln). Your SP may accept several IdPs, through a
discovery service. Then every one of them can sign in any account, so limit `mail` in
`attribute-policy.xml` to each IdP's own domain.

### Address or file?

| | Address | File |
| --- | --- | --- |
| Updates | The SP fetches it again every 2 hours and keeps the last copy if that fails | You replace the file yourself, see [section 10](#the-idps-metadata-changes) |
| Needs | The server reaches the address | The file stays where it is: the proxy reads it from there |
| Safety | `https` only; plain `http` is refused | Get it in a way you trust |

The metadata contains the certificate with which the SP recognises the IdP's answers. Whoever can
change the metadata can sign in as anyone. chemOrc doesn't check a signature on the metadata itself,
so the source has to be trustworthy.

### Look at the SP

```bash
curl -s https://eln.example.org/Shibboleth.sso/Metadata | grep entityID
```

This prints a line with `entityID="https://eln.example.org/shibboleth"` (with `own-shibboleth`, the one
of your SP). With a self-signed certificate, add `-k`.

## 4. Register the SP with your IdP

Download the SP's metadata, one file for each instance, always from the instance's public address
(the addresses in it are made from the one you open):

```bash
curl -s -o eln-sp-metadata.xml https://eln.example.org/Shibboleth.sso/Metadata
```

The file starts with a comment that calls it "example metadata only": the SP writes that into every
file it makes, as a reminder to check the content. Compare the entity ID and the addresses with the
table below, then send the file to the IdP's administrators or upload it where they tell you. If they
have a form instead, these are the values:

| Field | Value |
| --- | --- |
| Entity ID (also: audience, identifier) | `https://eln.example.org/shibboleth` |
| ACS address (also: reply URL) | `https://eln.example.org/Shibboleth.sso/SAML2/POST` |
| ACS binding | HTTP-POST |
| Certificate, for signing and encryption | `proxy/sp-cert.pem`; with your own Apache `/etc/shibboleth/sp-cert.pem` |
| Does the SP sign its requests? | Yes, when the IdP's metadata asks for it, with RSA-SHA256 |
| Name ID | Any; the ELN doesn't use it |

If the HTTPS port isn't 443, the ACS address includes the port
(`https://eln.example.org:8443/Shibboleth.sso/SAML2/POST`); the entity ID never does.

`sp-cert.pem` may be given to anyone. **Never** send `sp-key.pem`: it is the secret half.

With `own-shibboleth`, your SP decides about these values; `register` shows the ones it answers with.

### The attributes

Ask for these four to be released to your SP:

| Attribute | SAML 2 name | What the ELN does with it |
| --- | --- | --- |
| `mail` | `urn:oid:0.9.2342.19200300.100.1.3` | **Finds the account.** Without it nobody can sign in to an existing one |
| `eppn` (eduPersonPrincipalName) | `urn:oid:1.3.6.1.4.1.5923.1.1.1.6` | Stored with the account as the user's ID at the IdP |
| `givenName` | `urn:oid:2.5.4.42` | First name on the registration page |
| `sn` (surname) | `urn:oid:2.5.4.4` | Last name on the registration page |

Details that matter:

- **The names have to be these**, as URIs (name format `urn:oasis:names:tc:SAML:2.0:attrname-format:uri`).
  An IdP that sends `email` or `firstName` has to map them to these names. The proxy also
  understands the old SAML 1 names (`urn:mace:dir:attribute-def:mail` and so on), and
  `displayName`, which the ELN doesn't use.
- **One e-mail address per user.** With two, the ELN gets `a@example.org;b@example.org`, which
  matches no account.
- **`eppn` has the form `user@example.org`**, and the part after the `@` (the scope) has to be
  listed in the IdP's metadata as `shibmd:Scope`. Otherwise the SP drops the value. The sign-in
  still works through the e-mail address, but the ELN stores no ID.
- **An IdP without `eppn`** may release one of its successors, which the proxy passes on too:
  `pairwise-id` (`urn:oasis:names:tc:SAML:attribute:pairwise-id`, a different value for each service)
  or `subject-id` (`urn:oasis:names:tc:SAML:attribute:subject-id`, the same everywhere). Tell the ELN
  to use it as `uid` (section 5). The rule about the scope applies to them as well.
- Other attributes (groups, entitlements) are not passed on.

The guide has the text of an e-mail for the IdP's administrators, with these values and attributes
in it. Without the guide, send them the metadata file and name the four attributes.

## 5. Switch it on in the ELN

The ELN shows its Shibboleth button only after you switch it on, once for each instance.

The guide's step *Switch the sign-in on in the ELN* and this command do it for you:

```bash
./chemOrc system plugins sign-in shibboleth sign-in -i main --label "University of Example"
./chemOrc restart -i main
```

Behind an Apache of your institution, chemOrc first asks that Apache for the ELN's Shibboleth address,
and refuses to switch the sign-in on when it doesn't lead to the IdP. Keep this order when you do it by
hand, too: first the lines in the Apache, then the switch. Manually:

**In the browser**: sign in to the ELN as its administrator and open **UI features**. In the row
`userProvider`, press the button **Edit JSON** and add the `shibboleth` part:

```json
{
  "shibboleth": {
    "enable": true,
    "label": "University of Example"
  }
}
```

**Or with commands**:

```bash
./chemOrc instance maintain console rails -i main
```

```ruby
m = Matrice.find_or_initialize_by(name: 'userProvider')
m.configs = (m.configs || {}).merge('shibboleth' => { 'enable' => true, 'label' => 'University of Example' })
m.save!
```

Both ways keep other sign-in options that are already there, if you leave them in the JSON.

**Then restart the instance**: the ELN reads this setting only when it starts.

```bash
./chemOrc restart -i main
```

The keys:

| Key | Default | Meaning |
| --- | --- | --- |
| `enable` | — | Has to be `true`, without quotes |
| `label` | `Shibboleth` | The name on the button: "Login with …" |
| `icon` | none | A picture instead of the label. Leave it out: the ELN's image contains none |
| `uid` | `eppn` | The attribute stored as the user's ID |
| `email` | `mail` | The attribute with the e-mail address |
| `first_name` | `givenName` | The attribute with the first name |
| `last_name` | `sn` | The attribute with the last name |

The last four have to name attributes the Apache passes on: `eppn`, `pairwise-id`, `subject-id`,
`mail`, `givenName`, `sn` or `displayName`. If your IdP doesn't release `eppn`, set `uid` to
`pairwise-id`, `subject-id` or `mail`. With `own-shibboleth`, they are the names (ids) in the
`attribute-map.xml` of your SP.

## 6. Test it

```bash
./chemOrc system plugins sign-in shibboleth check -i main
```

| Check | What it finds |
| --- | --- |
| The IdP's metadata | It can be read, is still valid, and has a certificate (not with `own-shibboleth`) |
| The Apache's Shibboleth service | It answers for this instance |
| The button in the ELN | The running ELN shows it |
| The way to the IdP | A click on the button leads there |
| Made-up names | A request that only claims to be signed in doesn't reach the ELN. **If this fails, switch the sign-in off at once** (`sign-in --off`, then restart) |
| The ELN's own port | With an Apache on this machine: nobody else reaches it. With one elsewhere, chemOrc can only remind you of the firewall |

Run it again after every change of an Apache of your own.

Without a browser, the callback has to lead to your IdP:

```bash
curl -s -o /dev/null -w '%{http_code} %{redirect_url}\n' https://eln.example.org/users/auth/shibboleth/callback
```

The answer is `302` and an address of your IdP. Then, in a private browser window:

1. Open the ELN. The button **Login with …** is on the start page.
2. Click it and sign in at the IdP.
3. If the ELN has an account with your e-mail address, you are in it now. Otherwise you see the
   registration page with your name and address filled in.
4. Open `https://eln.example.org/Shibboleth.sso/Session` in the same window. It lists the attributes
   that arrived (the names and the number of values, not the values themselves). `mail`, `eppn`,
   `givenName` and `sn` should be there, each with 1 value.

Test an existing account *and* a new one before you tell your users.

## 7. Who gets which account

**The e-mail address decides.** The ELN compares the IdP's `mail` with the addresses of its
accounts; upper and lower case make no difference.

| At the sign-in | What happens |
| --- | --- |
| An account has this address | The user is signed in to it, and the ELN notes the Shibboleth ID. Nothing to prepare, and the account's data is all there |
| No account has it | The registration page opens, filled in. The user completes it (abbreviation, affiliation) and has an account |
| The account is deactivated in the ELN | The sign-in is refused |

Things to know:

- **Addresses that differ**: somebody registered in the ELN as `anna@gmail.example` whose IdP says
  `anna.smith@example.org` lands on the registration page and would get a second, empty account.
  Change the address in the ELN account first.
- **Passwords still work.** The ELN's own sign-in stays. An account registered through Shibboleth
  has a random password; its owner can set one with the ELN's "Forgot your password?", for
  programs that sign in with name and password.
- **The ELN's second factor is not asked** after a Shibboleth sign-in. If you need one, the IdP has
  to ask for it.
- **People who leave** can no longer sign in through the IdP, but with an ELN password they still
  can. Deactivate their ELN account as well.

Two settings of the ELN decide about new accounts. Both are off by default:

| Setting | Effect |
| --- | --- |
| `DEVISE_NEW_ACCOUNT_INACTIVE` = `true` | People can register, but an administrator has to activate each new account |
| `DEVISE_DISABLED_SIGN_UP` = `true` | Nobody can register. People without an account end up on the sign-in page; an administrator creates the accounts, with the e-mail address the IdP sends |

```bash
./chemOrc instance settings config set .env --key DEVISE_NEW_ACCOUNT_INACTIVE --value true -i main
./chemOrc restart -i main
```

**Signing out** of the ELN ends the session in the ELN only. The proxy's Shibboleth session
lasts 8 hours at most, and 1 hour without use; the IdP has its own. Until both have ended, a click
on the button signs the same person in again without a password. On a shared computer, close the
browser, or also open `https://eln.example.org/Shibboleth.sso/Logout`.

## 8. Several instances

Every instance with a public address of its own is a separate SP, with its own entity ID
(`https://<its host>/shibboleth`), metadata and sessions. All of them use the same IdP and the same
certificate. For each one:

1. give it an address of its own,
2. [register it](#4-register-the-sp-with-your-idp) with the IdP,
3. [switch Shibboleth on](#5-switch-it-on-in-the-eln) in its ELN.

When you add an instance later, chemOrc adds it to its proxy by itself, or makes the files for your own
Apache again; the last two steps remain yours.
Different IdPs for different instances are not possible. If two instances have the same host
name, only the first is served.

The applicationId of each instance has to be different. It is kept as `shibboleth_app_id` in
`chem_orc.yml`; the IdP never sees it.

## 9. Federations

A federation (a national one, for example) publishes one large file with the metadata of all its
IdPs. Don't use that file here, for two reasons:

- **The button needs one IdP.** With several, the SP doesn't know where to send the user, and
  chemOrc sets up no page to choose one. Configuring then warns that there is no default IdP. A
  sign-in works only through a link that names the IdP:

  ```text
  https://eln.example.org/Shibboleth.sso/Login?entityID=https%3A%2F%2Fidp.example.org%2Fidp%2Fshibboleth&target=https%3A%2F%2Feln.example.org%2Fusers%2Fauth%2Fshibboleth%2Fcallback
  ```

- **You would trust every IdP in it.** The ELN finds accounts by e-mail address, and the SP doesn't
  check which IdP may use which address. Any IdP in the file could sign somebody in to any account.

Your institution can still be in a federation, and you can register your SP there. Only give chemOrc
the metadata of your own IdP: from the IdP itself (often `https://<idp host>/idp/shibboleth`), or
from the federation's service for single entries, if it has one.

If people from several institutions have to sign in, run an Apache with a Shibboleth of
[your own](#with-an-apache-of-your-institution) (`own-shibboleth`) with a discovery service, or use an IdP proxy that stands in front of the others and takes care of the addresses.

## 10. Keeping it running

### Security updates

**An Apache of your institution** gets its updates with that machine's packages. For chemOrc's own:

The image is built on your server, so updates don't come by themselves. Every
`system plugins proxy configure` builds it again with Debian's current packages; a running proxy is
then restarted if you agree. Do this about once a month, and when a security notice for Apache,
OpenSSL or Shibboleth appears:

```bash
./chemOrc system plugins proxy configure -q
./chemOrc system plugins proxy stop
./chemOrc system plugins proxy start
```

Everything keeps its settings. Restarting the proxy ends the Shibboleth sessions, but not the
sessions in the ELN: people who are signed in stay signed in.

### The IdP's metadata changes

- **You gave an address**: the SP fetches new metadata every 2 hours; a new certificate of the IdP
  needs nothing from you.
- **You gave a file**: give the new one with `idp`, and for your own Apache copy it there again.
- **The IdP gets a new entity ID, or you move to another IdP**: name it with `idp`, and register the SP with the new IdP.

### The SP's certificate

chemOrc makes it once (with your own Apache, the commands do); it is valid for 10 years, and chemOrc warns from 60 days before its end. To
replace it earlier, for example because the key got into the wrong hands:

1. Agree on a time with the IdP's administrators. Between steps 3 and 4 nobody can sign in through
   Shibboleth; the sign-in with a password works all the time.
2. Delete `sp-cert.pem` and `sp-key.pem` in `proxy/`.
3. Run `system plugins sign-in shibboleth idp` again with the IdP's metadata.
4. Send the new metadata of every instance to the IdP.

The key has to be RSA; see [Security](../reference/security.md#shibboleth-service-provider-key).

### An instance gets a new address

```bash
./chemOrc instance settings address https://notebook.example.org -i main
```

The entity ID and the ACS address change with it. With an Apache of your institution, put the new files
in place. Register the new metadata with the IdP, and remove
the old SP there.

### Backups

An instance's backup contains the ELN's accounts and its `userProvider` setting, but not the folder
`proxy/`. Keep a copy of `proxy/sp-cert.pem` and `proxy/sp-key.pem` in a safe place. If you put them
into `proxy/` before you configure the proxy on a new server with the same addresses, the IdP needs
no change.

### Switching it off

Switch it off in the ELN first, so that the button disappears. Then take it off the Apache:

```bash
./chemOrc system plugins sign-in shibboleth sign-in --off -i main
./chemOrc restart -i main
./chemOrc system plugins sign-in shibboleth idp --off
```

chemOrc's own Apache then is a plain proxy. For an Apache of your institution, `idp --off` removes
chemOrc's files; take the include line out of the virtual host yourself, **after** the ELN has restarted
without the button, and refuse the address as [here](own-reverse-proxy.md#3-apache).

People who registered through Shibboleth need a password from then on ("Forgot your password?"; the
ELN has to be able to send e-mail for that).

## 11. The files and settings

For chemOrc's own Apache, all of these are in `proxy/` (for one of your institution, see
[section 3](#with-an-apache-of-your-institution)). chemOrc writes them, and writes them again when you configure the
proxy or when an instance is added, removed or gets a new address. **Changes made by hand are lost.**

| File | What it is |
| --- | --- |
| `compose.yml` | The proxy's container; your choices are at the top, under `x-chemorc-settings` |
| `httpd.conf` | Apache: one virtual host per instance |
| `shibboleth2.xml` | The SP: entity IDs, IdP, sessions |
| `attribute-map.xml` | Which SAML attributes are passed on, and under which names |
| `sp-cert.pem`, `sp-key.pem` | The SP's certificate and secret key. Existing ones are kept |
| `apache-shib/` | What the image is built from |
| `ssl/` or `certbot/` | The certificate for HTTPS |
| `logs/` | Apache's `access.log` and `error.log` |

What chemOrc sets in `shibboleth2.xml`:

| Setting | Value | Meaning |
| --- | --- | --- |
| `entityID` per instance | `https://<host>/shibboleth` | Each instance is an SP of its own |
| `lifetime` | 28800 | A session lasts 8 hours at most |
| `timeout` | 3600 | and ends after 1 hour without use |
| `cookieProps`, `handlerSSL` | `https`, `true` | Cookies and the SP's addresses work over HTTPS only |
| `checkAddress` | `false` | The user's IP address may change during a sign-in (mobile networks, VPN) |
| `redirectLimit` | `exact` | After the sign-in, people are only sent back to your own address |
| `clockSkew` | 180 | Accepted difference between the clocks, in seconds |
| `supportContact` | `--contact` | The address on the error pages |
| `reloadInterval` | 7200 | How often the IdP's metadata is fetched, in seconds |

The addresses of the SP, below `https://<host>/Shibboleth.sso/`:

| Address | What it does |
| --- | --- |
| `Metadata` | The SP's metadata |
| `SAML2/POST` | Receives the IdP's answer (ACS) |
| `Login` | Starts a sign-in |
| `Logout` | Ends the Shibboleth session |
| `Session` | Shows your own session, without the values |
| `Status` | The SP's state; answers only inside the proxy's container |

**You need something chemOrc doesn't offer**, such as more attributes, a discovery service or access
rules by group? Then run an Apache of your own, start with the files chemOrc makes for `own`, and
change to `own-shibboleth` once they are in place: chemOrc then leaves the SP to you. Set each
instance's `app-id` to the ID of its `ApplicationOverride` in `shibboleth2.xml`.

## 12. When something goes wrong

### Where to look

Start with `./chemOrc system plugins sign-in shibboleth check -i main`. On an Apache of your institution,
the commands below work without `docker exec <container>` (`systemctl status shibd` instead of
`supervisorctl status`). For chemOrc's own, find the container's name with `docker ps`; it begins with `chemorc-proxy-` and ends with `-apache`.

```bash
docker exec <container> supervisorctl status                       # both programs should be RUNNING
docker exec <container> tail -n 50 /var/log/shibboleth/shibd.log   # the SP: metadata, answers, attributes
docker exec <container> cat /var/log/shibboleth/shibd_warn.log     # only its warnings and errors
docker exec <container> tail /var/log/shibboleth/transaction.log   # one entry per sign-in
docker exec <container> shibd -t                                   # checks shibboleth2.xml
```

Apache's own logs are in `proxy/logs/`. The container's log (`docker logs`, and so Dozzle) says only
whether the two programs started. The files in `/var/log/shibboleth` are gone once the proxy is
stopped, so copy what you need first. The ELN's side is in the instance's own log.

Follow the sign-in step by step. The place where it stops tells you which part is the problem:

### Before the IdP's page

| What you see | Cause and remedy |
| --- | --- |
| No **Login with …** button | The setting isn't on, `true` is in quotes, or the instance wasn't restarted ([section 5](#5-switch-it-on-in-the-eln)) |
| `404` for the whole address | The proxy doesn't know the host name: check the instance's address, and that no other instance has the same one |
| `Metadata` shows the ELN's page or `404` | The Apache runs without Shibboleth: name the IdP (`idp`), or add the include line to the virtual host of your own Apache |
| "your Apache doesn't guard the ELN's Shibboleth address yet" | The include line is missing, is in another virtual host, or stands before `<Location "/">`. A `RewriteRule` with `[P]` in the virtual host also goes past it |
| "your Apache answers for …, not for …" | It still uses older files: copy them again and restart `shibd` |
| `shibsp::ListenerException` | `shibd` isn't running: see `supervisorctl status` and `shibd_warn.log` |
| The proxy restarts again and again or doesn't start | An error in Apache's start: `proxy/logs/error.log` and `docker logs <container>` |
| "Unable to locate metadata for identity provider" | The IdP's metadata is missing or doesn't contain this IdP. Is the address reachable from the server? Is the file still at its place? |
| "None of the configured SessionInitiators handled the request" | There is no default IdP; configuring warned about it. The metadata describes several IdPs, or chemOrc couldn't read it ([section 9](#9-federations)) |

### On the IdP's page

| What you see | Cause and remedy |
| --- | --- |
| "Unknown service", "unsupported request", "client not found" | The IdP doesn't know your SP yet, or knows it by another entity ID. Compare with `Metadata` |
| "Invalid redirect", "ACS not allowed" | The registered ACS address is different. The port, and `https`, count |
| "Invalid signature" | The IdP has an old SP certificate: send the metadata again |

### After the sign-in at the IdP

The SP's error pages say what is wrong; `shibd.log` has the details.

| What you see | Cause and remedy |
| --- | --- |
| "Message rejected, was issued in the future", "Message expired, was issued too long ago" | The clocks differ: check the time on the server |
| "Message was signed, but signature could not be verified" | The IdP signs with a certificate that isn't in the metadata you use: get the current metadata |
| "Unable to establish security of incoming assertion" | Often an answer from an IdP that isn't in the metadata: `shibd.log` then says "no metadata found, can't establish identity of issuer" and names it |
| "Assertion contains an unacceptable AudienceRestriction" | The IdP has registered your SP under a wrong entity ID |
| "failed to decrypt assertion" | The IdP encrypts with an old SP certificate: send the metadata again |
| "Attempt to spoof header (mail) was detected" | The request already had headers with the attributes' names. Another proxy in front may set them: remove them there |
| The browser goes back and forth between IdP and ELN | The session cookie is missing: open the ELN only by its `https` address, and don't switch HTTPS off for the proxy |

### Back in the ELN

| What you see | Cause and remedy |
| --- | --- |
| The registration page, although the account exists | `mail` is missing, has two values, or differs from the account's address. Look at `/Shibboleth.sso/Session`, then at the account |
| The registration page is empty | No attributes arrived: the IdP releases none, or under other names. In `shibd.log`, "skipping SAML 2.0 Attribute with Name: …" shows each name the proxy doesn't know |
| `eppn` is missing in the session | Not released, or its scope isn't in the IdP's metadata: `shibd.log` says "attribute (eppn) invalid scope" |
| The sign-in page instead of the registration | Registration is switched off (`DEVISE_DISABLED_SIGN_UP`): create the account |
| "Your account is not activated yet" | An administrator has to activate it (`DEVISE_NEW_ACCOUNT_INACTIVE`) |
| A `400` page or an `http://` address after the sign-in | The instance has an old address: `./chemOrc restart -i main` |

Don't post logs with names and e-mail addresses publicly when you ask for help.

## 13. What it doesn't do

- **No choice between several IdPs** (no discovery service), and one set of IdP metadata for all
  instances.
- **No check of a signature on the metadata.** Use an `https` address or a file you trust.
- **No common sign-out.** Signing out of the ELN ends neither the Shibboleth session nor the IdP's.
- **No groups or roles** from the IdP; give permissions in the ELN.
- **The error pages of the SP name the contact address you gave** (`--contact`, or the
  field in the guide). Without one, they name nobody: tell your users whom to ask at your institution.
- **Not air-gapped with chemOrc's own Apache**, because its image is built from downloaded packages.
- **No change of an Apache of your institution.** chemOrc makes the files; you install them.
