#!/bin/zsh
# dc.sh: docker compose for the compose project "privtest" only, in $WORK
# (see determine.sh). CAPS names the override with the capabilities to use.
: ${WORK:=${TMPDIR:-/tmp}/chemorc-privtest-$UID}
cd "$WORK" || exit 2
exec docker compose -p privtest -f compose.yml -f ports.override.yml -f ${CAPS:-caps.override.yml} "$@"
