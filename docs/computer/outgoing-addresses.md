# Outgoing addresses

A site with a strict firewall has to know which internet addresses to allow. This page lists every
one that the ELN, its services, the users' browsers, chemOrc and Docker contact. All use HTTPS (port
443). Without an address, only what is named in the "Without it" column stops working; the rest keeps
working.

To see the list, and which addresses your installation is blocked from, use:

```sh
./chemOrc system check addresses          # the list, grouped by who contacts
./chemOrc system check addresses --test   # also try each address once
```

The dashboard has the same on the Advanced page, in the panel "Outgoing addresses", with a button
"Test now". The API has `GET /api/system/addresses` and `POST /api/system/addresses/test`.

## The addresses

### The ELN's containers (`eln` and `worker`)

| Address | What for | Without it | When |
|---|---|---|---|
| `pubchem.ncbi.nlm.nih.gov` | names, CAS numbers and safety data of molecules | no look-up of molecules in PubChem | always |
| `commonchemistry.cas.org` | CAS look-up | no CAS look-up | only with a CAS API key |
| `dx.doi.org` | literature by DOI | no literature by DOI | always |
| `doi.org` | literature by DOI | no literature by DOI | always |
| `rest.uniprot.org` | proteins of sequence-based samples | no protein data for sequence-based samples | always |
| `www.chemotion-repository.net` | publishing to the Chemotion repository | no publishing to the Chemotion repository | always |
| `www.sigmaaldrich.com` | download of safety data sheets | no download of safety data sheets from this maker | always |
| `www.fishersci.com` | download of safety data sheets | no download of safety data sheets from this maker | always |
| `documents.thermofisher.com` | download of safety data sheets | no download of safety data sheets from this maker | always |
| `orcid.org` | sign-in with ORCID | no sign-in with ORCID | only with ORCID sign-in (off by default) |
| `pub.orcid.org` | sign-in with ORCID | no sign-in with ORCID | only with ORCID sign-in (off by default) |

### The spectra service

| Address | What for | Without it | When |
|---|---|---|---|
| `nmrshiftdb.nmr.uni-koeln.de` | NMR prediction | no NMR prediction | always |

### The users' browsers

| Address | What for | Without it | When |
|---|---|---|---|
| `service.tib.eu` | ontology search in device descriptions | no ontology search in device descriptions | always |
| `data.cheminfo.org` | databases in NMRium | no databases in NMRium | always |
| `nmr-prediction.service.zakodium.com` | NMR prediction in NMRium | no NMR prediction in NMRium | always |

### chemOrc, on the machine it runs on

| Address | What for | Without it | When |
|---|---|---|---|
| `api.github.com` | the check for a new chemOrc | no notice of a new chemOrc | always |
| `github.com` | download of a new chemOrc | no download of a new chemOrc | always |
| `release-assets.githubusercontent.com` | download of a new chemOrc | no download of a new chemOrc | always |
| `raw.githubusercontent.com` | patches for the ELN and compose files | no patches and no new compose files | always |
| `acme-v02.api.letsencrypt.org` | certificates from Let's Encrypt | no certificate from Let's Encrypt | only with Let's Encrypt certificates |
| `deb.debian.org` | building the Apache and Shibboleth proxy image | no Apache proxy with Shibboleth | only when that proxy image is built |

### Docker, on the machine it runs on

| Address | What for | Without it | When |
|---|---|---|---|
| `registry-1.docker.io` | images of the ELN and its services | no images; only parcels work | always |
| `auth.docker.io` | sign-in to the image registry | no images; only parcels work | always |
| `production.cloudfront.docker.com` | download of image layers (Docker uses one of these two, or both) | no images; only parcels work | always |
| `production.cloudflare.docker.com` | download of image layers (Docker uses one of these two, or both) | no images; only parcels work | always |

## What is not in the table

- **What you set up yourself:** a mail server, the webhook of the [alerts](alerts.md), a remote place for backups (S3, SFTP, REST), an identity
  provider, data collectors. Their addresses are yours; allow them as your setup needs.
- **The usage numbers.** If you agree to send them ([Telemetry](../reference/privacy-telemetry.md)) and this
  chemOrc has a receiver address, that address is added to the list shown by `system check addresses`.
- **Links in pages.** `www.chemotion.net` and the links in the ELN's pages are only opened when a person
  clicks them.
- **The other services** (the converter, msconvert, ketchersvc, pdftext and indigo_service) need no
  internet address.

## Let's Encrypt needs a way in too

For a certificate from Let's Encrypt, the address `acme-v02.api.letsencrypt.org` must be reachable from
your server, and Let's Encrypt must reach your server from the internet: on port 80 if the proxy is nginx
or Apache, on port 443 if it is Traefik. A firewall that blocks that incoming connection stops the
certificate, even if the outgoing address is allowed. With your own certificate none of this is needed.

## How the test works

`system check addresses --test` tries each address once with a plain GET request. It sends no version, no
name and no other data. Any answer from the server, also 401, 403 or 404, means the address is reachable.

- The ELN's addresses are tried from inside the running `eln` container of the instance you choose
  (`-n`, else the selected one). The spectra service's are tried from the `spectra` container; if that
  has neither `curl` nor Python, they are tried from the `eln` container and the result says so. Both
  use one command in the container for all addresses. An instance that is off cannot be tested: the rows
  say "turn the instance on to test".
- chemOrc's and Docker's addresses are tried from the machine chemOrc runs on, with its proxy settings.
- The users' browsers can't be tried from the server. The result says "open https://host in a user's
  browser": do that from a computer your users work on.
- On an [air-gapped](isolated-installations.md) installation the test is refused and nothing is contacted; the list
  marks the addresses of chemOrc and Docker as not contacted. Under `--dry-run` nothing is contacted.

Each result is one of:

| Result | Meaning |
|---|---|
| Reachable | The address answered, or took the encrypted connection: some servers do not answer a plain request. |
| Blocked or not reachable | No answer: the name was not found, the connection timed out (10 seconds) or was refused. A firewall is the usual reason. |
| Wrong certificate | The address answered, but with a certificate that is not its own. A firewall that looks into HTTPS does this. Programs refuse such a connection, so the address is as good as blocked: let the firewall pass it untouched, or see [A firewall that looks into HTTPS](#a-firewall-that-looks-into-https). |
| Try in a browser | A user's browser contacts it; chemOrc can't try it. |
| Not tested | Not tried, for the reason given (instance off, air-gapped, usage numbers off). |

## Proxies

A company proxy for chemOrc is set with the variables `HTTPS_PROXY` (and `NO_PROXY`) in the environment
that starts chemOrc. The test of chemOrc's addresses follows them. Docker and the ELN's containers have
settings of their own for a proxy: chemOrc does not pass its variables on to them. Docker's are in Docker's
own configuration (they decide how images are pulled), the containers' in their environment. Because the
test of the ELN's addresses runs inside the container, it shows what the ELN itself gets through; the
test of Docker's addresses runs from the machine and does not prove that Docker's own settings work.

## A firewall that looks into HTTPS

Some networks open every HTTPS connection and sign it again with a certificate of their own. The test
then says "Wrong certificate". The best fix is to let the firewall pass chemOrc's addresses untouched.
If that is not possible, give chemOrc the network's certificate (ask your IT department for it, as a
PEM file) in the environment that starts chemOrc:

- `SSL_CERT_FILE`: a file with the certificates chemOrc trusts, for example
  `SSL_CERT_FILE=/etc/ssl/certs/company-ca.pem ./chemOrc`.
- `SSL_CERT_DIR`: a folder of such files, instead.

This works on Linux, Windows and macOS. chemOrc then trusts only the certificates you give it, not the
ones your system trusts, so put every certificate it needs into that file or folder. It applies to
everything chemOrc fetches itself: its own new versions, ELN versions and patches, sign-in provider
metadata, usage numbers and the test above. Docker pulls images with its own trust settings (on Linux, a
file per registry under `/etc/docker/certs.d/`; Docker Desktop uses the system's certificates), and the
ELN's containers have their own too.
