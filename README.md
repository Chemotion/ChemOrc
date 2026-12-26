# The ELN patch feed of chemOrc

chemOrc reads `patches/index.yml` from this branch to tell each installation which fixes
to the Chemotion ELN's code apply to its instances. Each patch is one `git format-patch`
file, `patches/<id>/v<n>.patch`; `index.yml` is written by `tools/patchfeed`, never by hand.

Only the repository's administrators can push here, directly; there are no pull requests.
Nobody can delete the branch or rewrite its history. How a patch is made, checked and
published: `docs/development/eln-releases.md` on the `main` branch, "The ELN patch feed".
