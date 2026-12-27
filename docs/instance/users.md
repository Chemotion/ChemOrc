# Users

```bash
./chemOrc instance users create --email max.mustermann@example.org --firstname Max --lastname Mustermann --abbreviation MM
./chemOrc instance users list|describe|update|unlock|reset-2fa|delete   # one subcommand per action, with the relevant flags
./chemOrc instance users describe --user MM                   # an email address or an abbreviation
```

`describe`, `update`, `unlock`, `reset-2fa` and `delete` name the user with `--user`: an email address or an
abbreviation (`--email` works as before; give only one of the two). An address must match as
written, apart from upper and lower case; an abbreviation is tried as written first, then
regardless of case. If no user matches, the command says so and does nothing; if several match
(`jd` and `JD` can be two people), it lists them and does nothing, so give the email address.
Groups are not users here. `update --abbreviation` is the *new* abbreviation; the user is
still named with `--user`. `delete` asks first, naming the user it found by name, address and
abbreviation; in quiet mode (`-q`) it asks nothing.
`describe` also shows whether the user has two-factor sign-in on (`twofactor: on` or `off`).

**A user who lost the phone (two-factor sign-in).** The ELN gives an administrator no way to
help a user who can no longer make the codes for two-factor sign-in. `instance users reset-2fa
--user MM` switches it off for that user and removes the saved secret and the backup codes, so
that the lost phone is of no use even if the user turns two-factor sign-in on again later. The
user then signs in with the password only, and can turn it on again in the profile, with a new
phone. The command asks first, naming the user (the answer is no unless you type yes); in quiet
mode (`-q`) it asks nothing. If the user does not use two-factor sign-in, it says so and
changes nothing.

First make sure the request really comes from that person: call them, or see them. The
password does not change, and neither do API tokens or open sessions. If the phone was stolen
rather than lost, change the password as well (`instance users update --user MM --password`).
The dashboard has the same under **Users**, **Management**: the **Reset 2FA** button next to
**Unlock**, with a question first.

`users list` prints a table with each user's email, abbreviation, the days since the last
sign-in (`never` if the user never signed in) and the used and allocated disk space (`not set`
when neither is tracked; `no limit` when only a used size is known; `n/a` on an ELN without
those columns). The most recent sign-in comes first. `--inactive <days>` shows only the users
who did not sign in for at least that many days, never-signed-in users included, for example
`./chemOrc instance users list --inactive 180`. The dashboard's users page shows the same table
with a *Not signed in for at least … days* box. The used space is the figure the ELN itself keeps; it is refreshed by
the ELN's own periodic job, so it can lag behind. In quiet mode (`-q`) nothing is printed.

Without `--password` you're asked for one. In scripts (`-q`) a password is required:
pass `--password='...'` (the `=` form), or a bare `--password` to have chemOrc generate one
and print it once.
