# Settings of the ELN

## Accounts, e-mail and other settings

The ELN's `.env` file holds the settings people ask about most: who may create an account, the mail
server the ELN sends its e-mails through, the title of the page, and when it does its work in the
background. chemOrc asks for them in plain words, so you don't have to know the names of the variables.

- **In the dashboard**: on the Instance page, press **Edit** at *Settings File (.env)*. The settings are in groups that open and close; each says in a few words what it does.
  Change what you want and press **Save**: only what you changed is written. A password is never shown;
  leave its field empty to keep it, or press **Remove**. Whatever the form doesn't list stays in the
  list below it, *Other variables*. If the instance is running, chemOrc then offers to restart it,
  because the ELN reads the file when it starts.
- **On the command line**: `./chemOrc instance settings config set .env` asks group by group,
  shows each setting's explanation and what it has now, and writes your answers together at the end.
  A password you leave empty stays as it is. With `--key` and `--value` (or with `-q`) it sets that
  one variable, as for the other files, and warns when the ELN would not understand the value.
- **Who may create an account.** *People can create an account themselves* decides whether the
  sign-in page has a link to register. Switched off, only an administrator makes accounts
  (`instance users create`). If you leave it on, you can have each new account wait until an
  administrator activates it.
- **E-mail.** The ELN sends its e-mails (confirmations, forgotten passwords, notifications)
  through a mail server. Ask your IT department for the server's name, the port, and the user name and
  password if it needs them; use a port for STARTTLS, usually 587. **Port 465 doesn't work** with this
  ELN. People who have to confirm their e-mail address are locked out when e-mail doesn't work, so
  chemOrc warns you about that.
- **Test the mail settings** before you rely on them. The instance has to be on, because the ELN itself
  sends the e-mail. In the dashboard, the E-mail group has *Send a test e-mail*: it uses what you typed,
  also before you saved it, and saves nothing. On the command line, `./chemOrc instance settings
  config test-mail --to me@example.org` uses the saved settings (the questions of `config set .env`
  have the same test, with your unsaved answers). Either says whether the mail server accepted the
  e-mail, or why not. Then look whether it arrived, in the spam folder too.

```bash
./chemOrc instance settings config set .env                     # the questions
./chemOrc instance settings config test-mail --to me@example.org
./chemOrc -q instance settings config set .env --key SMTP_PORT --value 587
```

## Welcome message

The ELN shows a text of yours on its start page, written in Markdown.
**Anyone who can open the start page sees it, and new users also get it by e-mail.**

- **In the dashboard**: Instance page, *Welcome Message*, **Edit**. The preview beside the text shows the
  common Markdown (headings, lists, links, bold and italic, quotes, code); pictures are only named there.

![The welcome message with its preview](../images/welcome-message.png)

- **On the command line**: give a file, or leave `--file` out to write the text in your editor.

```bash
./chemOrc instance settings config set welcome-message.md --file message.md
./chemOrc instance settings config set welcome-message.md          # opens the editor
./chemOrc instance settings config view welcome-message.md
./chemOrc instance settings config delete welcome-message.md       # no message any more
```

A running ELN shows a change at once, without a restart. chemOrc keeps the text in
`shared/pullin/public/welcome-message.md` of the instance's folder, so it stays through restarts and
upgrades; a text that is already there is the one you edit. The text can have up to 64 KiB. HTML in it
stays plain text on the start page, but the ELN passes it on in the e-mail, so write Markdown only.

## ELN configuration files (`instance settings config`)

The ELN reads its settings from files in its app folder (`config/*.yml`, `.env`). An instance can
have its own copy of a file in `shared/pullin/`: the ELN copies it over the image's file at every
start, so **the copy replaces the image's file whole**. chemOrc therefore always edits the whole
file, starting from the instance's copy, or from the eln image's own file when there is none, and
changes only the key you set. Everything else stays: other sections (`shared:`, `development:`,
`test:`), comments, quotes and the types of values.

| File | Edited | Notes |
| --- | --- | --- |
| `config/spectra.yml` | key by key | on ELN 4 the ChemSpectra address is under `shared:`; chemOrc sets it there |
| `config/ketcher_service.yml`, `indigo_service.yml`, `sds_text_service.yml` | key by key | the address the ELN reaches the service at (chemOrc sets it when you turn the service off or choose [another server](services.md#a-service-from-another-server)) |
| `.env` | key by key | the ELN's environment; values are written exactly as given. Its main settings have a form and questions: see [above](#accounts-e-mail-and-other-settings) |
| `config/converter.yml` | key by key | the file conversion settings; a list such as `ext` is given as `[.aif, .cif]` |

Only the files of the optional services (spectra, converter, ketchersvc, indigo_service, pdftext)
and `.env` are edited this way; the [welcome message](#welcome-message) is edited as one text. Every other file of the ELN's app folder (`datacollectors.yml`,
`storage.yml`, `database.yml`, ...) is refused here; edit it with the dashboard's Workspace file
explorer or `chemOrc system maintain files`. A copy of such a file an instance already has (from an
earlier edit or a chemCLI 0.2 takeover) stays mounted and is rebuilt on an upgrade.

```bash
./chemOrc instance settings config list                          # the editable files: the instance's copy or the image's file
./chemOrc instance settings config view config/spectra.yml       # the settings the ELN reads (shared: with production: over it)
./chemOrc instance settings config set config/spectra.yml --key chemspectra.url --value http://spectra:4000/
./chemOrc instance settings config set config/ketcher_service.yml --key url --value http://ketchersvc:4000/render
./chemOrc instance settings config set .env --key SMTP_ADDRESS --value smtp.example.org
./chemOrc instance settings config view config/converter.yml --sections    # shared: and production: apart
./chemOrc instance settings config set config/converter.yml --key ext --value '[.aif, .cif]' --section production
./chemOrc instance settings config delete config/spectra.yml --key nmriumwrapper   # this key back to the image's value
./chemOrc instance settings config delete config/converter.yml --key ext --section production   # only production's value back
./chemOrc instance settings config delete config/spectra.yml                       # the whole file back to the image's
```

- **Keys** are dotted (`chemspectra.url`), without the ELN's leading `:`. Write a dot that is part
  of a key as `\.`; a number picks an entry of a list (`items.1.name`). A key goes where the
  ELN reads it: the section that already has it (`production:` when both do), and for a new key
  `production:`, or `shared:` in files that keep everything there.
- **Sections.** A file has a `shared:` section (used for every environment) and a `production:`
  section (what the ELN runs as); where both have a key, production's value wins, and a list in
  production replaces the whole list in shared. To set or reset a key in one of them, add
  `--section shared` or `--section production` (not for `.env`); `view --sections` shows the two
  apart and marks a shared key that production overrides. The dashboard shows two groups when both
  sections have settings.
- **Values**: a value replacing text stays text (`'5001'` stays quoted); a number or `true`/`false`
  takes the type it reads as. A value starting with `[` or `{` is YAML: a list or a mapping. In
  `.env` a value keeps its quotes, and a new variable is written in single quotes.
- **`delete --key`** gives one key the value the image's own file has (or removes it when the
  image's file doesn't have it); the rest of the instance's copy stays.
- **`delete`** gives the instance the image's own file back: chemOrc writes it into the
  instance's app volume (with a short-lived eln container) and removes the instance's copy.
- A file that doesn't read as YAML is reported, and nothing is changed: fix it or `delete` it.
- After a change to a running instance, chemOrc offers a restart; the ELN reads the files when it
  starts. The dashboard does the same: a service on the Services page has **Edit Settings File**, with a
  **Reset** per key (**Clear** where the image's own file doesn't have the key: it removes the key), and
  **Restore Settings File** for the whole file; `.env` is on the Instance page.
- chemOrc reads the image's own file with Docker (`docker run` of the instance's eln image), so the
  image must be present (it is, for an installed instance; air-gapped too).
- `chem_orc.yml` records the keys set through chemOrc (`instances.<name>.config.<file>`, as
  `key=value`). These files hold passwords and keys: chemOrc's log names the file, section and key
  of each change, never a value.
- **An upgrade** makes each copy again from the new release's file and the keys you set through
  chemOrc. What you changed in `.env` by hand besides those keys is carried over too. A copy of another
  file that you edited by hand is kept as it is: compare it with the new release's file
  (see [Which ELN versions chemOrc installs](upgrading-the-eln.md#which-eln-versions-chemorc-installs)).
