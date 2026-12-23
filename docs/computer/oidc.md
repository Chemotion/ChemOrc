# OpenID Connect sign-in

With OpenID Connect (OIDC), people sign in to the ELN with an account they have somewhere else: at
your institution's login service, for example. The login service is called the *provider* here. The
ELN never sees the password. The provider tells the ELN who the user is.

chemOrc sets up the ELN's side of it. It works with any reverse proxy, with yours or with none: the
only thing that counts is the address of the instance.

- [What you need](#what-you-need)
- [The steps](#the-steps)
- [In the dashboard](#in-the-dashboard)
- [On the command line](#on-the-command-line)
- [What to enter](#what-to-enter)
- [Test it](#test-it)
- [Switch it off](#switch-it-off)
- [When something goes wrong](#when-something-goes-wrong)
- [What it does not do](#what-it-does-not-do)

## What you need

1. **An https address for the instance**, such as `https://eln.example.org`. The provider sends the
   user's browser back to this address, and almost all providers refuse an address without HTTPS.
   Only `localhost` may use plain http, for trying things out on your own machine.
2. **A provider that speaks OpenID Connect**, and somebody who may register the ELN there. For
   example, the login service of NFDI has the issuer `https://regapp.nfdi-aai.de/oidc/realms/nfdi`.
   Other services have their own. Yours is "your provider" below.
3. **The instance running.** The sign-in is saved in the ELN's own database.

The ELN has these limits, which chemOrc checks for you before it saves anything:

- The ELN always asks for the scopes `openid email profile` and uses the *authorization code* flow.
  This cannot be changed.
- The provider has to describe itself at `<issuer>/.well-known/openid-configuration`.

## The steps

The guide is a checklist that shows where you are, worked out from what is really there. Registering
the ELN with the provider can take days: close the guide and come back when they answer. There are
four steps for each instance:

1. **Give the instance an https address.** Nothing to do if it has one.
2. **Register the ELN with the provider.** Ask the people who run the provider to register a client.
   The guide has the text for them (below). You get back a *client ID* and a *client secret*.
3. **Switch the sign-in on in the ELN.** You enter the issuer, the client ID and the client secret.
   chemOrc reads the provider's description, checks that the ELN can work with it, and saves the
   sign-in. Then the instance restarts: the ELN reads the sign-in only when it starts.
4. **Try it.** Automatic checks, and what to do yourself in a private browser window.

### What to ask the provider for

Register the ELN as a client with these values:

| | |
|---|---|
| Redirect URI | `<address of the instance>/users/auth/openid_connect/callback`, for example `https://eln.example.org/users/auth/openid_connect/callback` |
| Client type | confidential (the client has a secret) |
| Flow | authorization code |
| Scopes | `openid email profile` |

The ELN reads the e-mail address, the given name and the family name of the user.

### Who gets into which account

> **The e-mail address alone decides.** Whoever signs in at the provider with the address of an ELN account
> gets into that account, without its password. The ELN does not check that the provider has verified
> the address. Use only a provider whose users can't enter an address that isn't theirs, such as your
> institution's own login service, and ask for that when you register the ELN. This holds for the
> accounts of administrators too.

- **The address has an account in the ELN:** the person is signed in to it. Samples, reactions and
  collections are as before, and the password still works too.
- **The address is new:** the person gets the ELN's sign-up form, with name and address filled in,
  and makes an account there.

The guide shows these values with a **Copy** button, and a ready text for an e-mail to the provider's
people (with a button that opens your e-mail program). On the command line, `show` prints the same.

## In the dashboard

Open **Plugins**. **Sign-in**, under *Reverse Proxy Settings*, has the button **Set up OpenID Connect sign-in**. For each
instance the four steps are listed with their state: *Done*, *To do*, *Waiting* or *Problem*.

In step 3 fill in the form:

- **Issuer**, **Client ID**, **Client secret** and **Name on the button** (see [What to enter](#what-to-enter)).
- The client secret is typed into a password field. It is sent once, when you press **Save**, and
  the form forgets it. chemOrc never shows it again. When one is saved
  the form says *A secret is stored; leave empty to keep it.*
- Under the form the guide says in words what saving will change. Press **Save**, and you are asked
  whether to restart the instance. The button appears on the start page after the restart.

## On the command line

```bash
./chemOrc system plugins sign-in oidc                 # the checklist, and a menu that starts with the next step
./chemOrc system plugins sign-in oidc show -n main    # steps, redirect URI, the text for the provider
./chemOrc system plugins sign-in oidc set -n main     # asks for the issuer, the client ID, the secret (hidden) and the name
./chemOrc system plugins sign-in oidc test -n main    # the checks; the exit status is not zero when one fails
./chemOrc system plugins sign-in oidc disable -n main # switch the button off
```

`-n` names the instance; without it the selected one is used (`-i` works too).

For scripts, give everything on the command line. The client secret is never a flag, because a flag
can be seen by other users of the machine. Put it in a file that only you can read, and give the file:

```bash
./chemOrc --quiet system plugins sign-in oidc set -n main \
  --issuer https://login.example.org/realms/main \
  --client-id eln \
  --label "Example Login" \
  --secret-file ./oidc-secret.txt
```

The first line of the file is the secret. Leave `--secret-file` out when a secret is already saved
and you only change something else. Then restart the instance (`./chemOrc restart -i main`); without
`--quiet` you are asked.

## What to enter

| Field | Flag | What it is |
|---|---|---|
| Issuer | `--issuer` | The https address the provider calls its issuer, as the provider gives it, such as `https://login.example.org/realms/main`. It has no user name, no `?` part and no `#` part. Write it exactly as the provider does, with or without a slash at the end: the ELN compares it letter by letter. |
| Client ID | `--client-id` | The name the provider gave the ELN. One word. |
| Client secret | `--secret-file`, or asked | The password of the client, from the provider. Left empty, the saved one stays. |
| Name on the button | `--label` | The button reads "Login with *name*". The default is "OpenID Connect". |

Other sign-in services of the ELN (Shibboleth, for example) stay as they are. chemOrc changes only
the OpenID Connect part of the ELN's setting.

## Test it

The checks do what can be done without a person who signs in:

1. The provider describes itself in the way the ELN needs.
2. The ELN's container can reach the provider (a firewall may stop it, although your own computer can).
3. The ELN shows the button.
4. The button leads to the provider, with the right client ID and the right redirect URI.

They ask the ELN at its own port on this machine, so they work behind any reverse proxy.

Then try it yourself: open a private (incognito) browser window, go to the address of the instance,
press the button and sign in at the provider. Do it with a user who already has an account in the
ELN, and with one who has not (see [above](#who-gets-into-which-account)). The guide counts how many accounts have signed in with OpenID Connect.

## Switch it off

Press **Switch the sign-in off** in the dashboard, or run `system plugins sign-in oidc disable`.
The button goes away after the restart. The issuer, the client ID and the secret stay saved, so you
can switch it on again with **Save**. To remove them for good, ask the ELN's administrators; chemOrc
does not delete them.

## When something goes wrong

- **"the provider names itself X, not Y"**: the issuer you entered is not the one the provider
  states. Use exactly what the message says, a slash at the end included.
- **"could not read the description of the provider"**: the address is wrong, the provider is not
  reachable from the machine that runs chemOrc, or its certificate is not trusted. Open
  `<issuer>/.well-known/openid-configuration` in a browser.
- **The ELN's container does not reach the provider**: the machine can, but the container cannot.
  Look at the firewall and at the proxy settings of Docker. [Outgoing addresses](outgoing-addresses.md)
  tells how to test addresses from the container.
- **"The button in the ELN" fails**: the instance has not been restarted since the sign-in was
  saved, or the sign-in is switched off.
- **"The way to the provider" fails**: the button leads somewhere else, or with another client ID or
  redirect URI than saved. If you changed the address of the instance after saving, save the
  sign-in again and restart. If the ELN answers 404 to the check, it may start a sign-in only from
  a form; try the button in a browser.
- **The provider says the redirect URI is wrong**: the address of the instance changed, or the
  provider has another one registered. The redirect URI has to match to the letter.
- **A user cannot sign in although the provider accepts them**: look at the log of the ELN
  (`instance check logs`). The ELN matches the accounts, not chemOrc.
- **The sign-in is refused because the instance is off**: turn it on. The setting is in its database.

## What it does not do

- It does not register the ELN with the provider. Somebody has to do that, and that takes days.
- It does not change the scopes, the port or the flow: the ELN has them fixed.
- It does not offer a list of providers. You enter the issuer of yours.
- It keeps the client secret only in the ELN's setting, like the other secrets of the ELN. It is
  never written to chemOrc's files, its log, a support bundle or an answer of its API.
