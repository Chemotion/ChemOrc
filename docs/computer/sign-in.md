# Sign-in with Shibboleth or OpenID Connect

By default, people sign in to the ELN with an account that the ELN itself keeps. chemOrc can also let
them sign in with the account of their institution. There are two ways. Both need an **https address**
for the instance (see [HTTPS](https.md)), and a person at your institution who may register the ELN.

| | **Shibboleth** | **OpenID Connect (OIDC)** |
| --- | --- | --- |
| Take it when | Your institution or federation runs a Shibboleth identity provider (IdP), as most German universities do. | Your institution has a login service that speaks OpenID Connect, such as the NFDI login service. |
| Needs | An **Apache** in front of the ELN, chemOrc's own or your institution's. | Nothing in particular: any reverse proxy, or none. |
| Setup | More steps: the Apache, the registration with the IdP, the ELN's button, a test. | Four steps per instance. |

Registering the ELN with the provider can take days. Both guided setups are checklists that show where
you are from what is really there: close the checklist and come back when the provider answers.

## Shibboleth

1. Set up the reverse proxy with **Apache**: [Setting up a reverse proxy](reverse-proxy.md).
2. Open the **Plugins** page and, under *Reverse Proxy Settings*, *Sign-in*, choose **Set up Shibboleth sign-in**.
3. Follow the checklist: choose the Apache the browsers reach (chemOrc's own, or one of your
   institution), then for each instance register it with the IdP, switch the sign-in on in the ELN, and
   run the checks.
4. chemOrc gives you the values and an e-mail text for the IdP's administrators.

![The checklist of the Shibboleth sign-in, waiting for the answer of the IdP](../images/shibboleth-checklist.png)

> ### On the command line
>
> ```bash
> ./chemOrc system plugins sign-in shibboleth          # the checklist and a menu: the next step first
> ./chemOrc system plugins sign-in shibboleth status   # the checklist for all instances
> ./chemOrc system plugins sign-in shibboleth check    # the checks
> ```

Details, what to prepare, accounts, federations and troubleshooting: [Shibboleth sign-in](shibboleth.md).

## OpenID Connect

1. Make sure the instance has an `https://` address.
2. Open the **Plugins** page and, under *Reverse Proxy Settings*, *Sign-in*, choose **Set up OpenID Connect sign-in**.
3. Follow the checklist. It shows what to ask the provider for (the ELN's return address), and takes the
   *issuer* (an https address), the *client ID* and the *client secret* that the provider gives you, and
   the name for the button ("Login with ...").
4. Restart the instance when asked: the ELN reads the setting when it starts.
5. Run the test. It checks the provider's description, that the ELN reaches the provider, the ELN's
   button, and that the button leads to the provider with the right client ID.

![The checklist of the OpenID Connect sign-in, at the registration with the provider](../images/oidc-checklist.png)

> ### On the command line
>
> ```bash
> ./chemOrc system plugins sign-in oidc                                    # the checklist and a menu
> ./chemOrc system plugins sign-in oidc set --issuer https://login.example.org --client-id <id> --label "Example login" --secret-file secret.txt
> ./chemOrc system plugins sign-in oidc test
> ./chemOrc system plugins sign-in oidc disable
> ```
>
> `set` asks for the client secret without showing it, or reads the first line of `--secret-file`.
> The secret is never a flag.

Details, what to enter, switching it off and troubleshooting: [OpenID Connect sign-in](oidc.md).
