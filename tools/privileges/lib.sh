# Shared helpers of the privilege determination (sourced by determine.sh, or by
# hand for experiments: `source tools/privileges/lib.sh`). Everything uses the
# compose project "privtest" in $WORK only.
TOOLS="${${(%):-%x}:A:h}"
: ${WORK:=${TMPDIR:-/tmp}/chemorc-privtest-$UID}
export WORK

# gen_override <file> <svc>=<CAP,CAP,...> ...   (empty cap list = cap_drop ALL and nothing added)
# For experiments (ablate, try_*); a full run uses the keys chemOrc writes.
gen_override() {
  local out=$1; shift
  { echo "services:"
    local spec svc caps c
    for spec in "$@"; do
      svc=${spec%%=*}; caps=${spec#*=}
      echo "  ${svc}:"
      echo "    cap_drop:"; echo "      - ALL"
      if [[ -n $caps ]]; then
        echo "    cap_add:"
        for c in ${(s:,:)caps}; do echo "      - $c"; done
      fi
      echo "    security_opt:"; echo "      - no-new-privileges:true"
    done
  } > "$out"
}

# try_svc <svc> <caps-csv> [wait-seconds]: recreate only <svc> hardened with the given caps (no deps),
# then print state, restart count, last log lines.
try_svc() {
  local svc=$1 caps=$2 wait=${3:-10}
  gen_override "$WORK/ov/try_${svc}.yml" "${svc}=${caps}"
  CAPS="ov/try_${svc}.yml" "$TOOLS/dc.sh" up -d --no-deps --force-recreate "$svc" >/dev/null 2>&1
  sleep "$wait"
  local cid=$("$TOOLS/dc.sh" ps -aq "$svc")
  echo "### $svc caps=[${caps}] state=$(docker inspect -f '{{.State.Status}} exit={{.State.ExitCode}} restarts={{.RestartCount}} health={{if .State.Health}}{{.State.Health.Status}}{{else}}-{{end}}' $cid)"
  "$TOOLS/dc.sh" logs --tail "${LOGN:-8}" "$svc" 2>&1 | cut -c1-220
}

# try_oneshot <svc> <caps-csv>: run a one-shot service (dbupgrade) hardened with `compose run --rm`.
try_oneshot() {
  local svc=$1 caps=$2
  gen_override "$WORK/ov/try_${svc}.yml" "${svc}=${caps}"
  echo "### oneshot $svc caps=[${caps}]"
  CAPS="ov/try_${svc}.yml" "$TOOLS/dc.sh" run --rm --no-deps -T "$svc" 2>&1 | cut -c1-220 | tail -${LOGN:-15}
  echo "exit=${pipestatus[1]}"
}

# try_yaml <svc> <yaml-file> [wait]: recreate <svc> with an arbitrary override file (relative to $WORK),
# print state + logs
try_yaml() {
  local svc=$1 y=$2 wait=${3:-12}
  CAPS="$y" "$TOOLS/dc.sh" up -d --no-deps --force-recreate "$svc" >/dev/null 2>&1
  sleep "$wait"
  local cid=$("$TOOLS/dc.sh" ps -aq "$svc")
  echo "### $svc [$y] state=$(docker inspect -f '{{.State.Status}} exit={{.State.ExitCode}} restarts={{.RestartCount}} health={{if .State.Health}}{{.State.Health.Status}}{{else}}-{{end}}' $cid)"
  CAPS="$y" "$TOOLS/dc.sh" logs --tail "${LOGN:-6}" "$svc" 2>&1 | cut -c1-200
}
