#!/bin/zsh
# determine.sh - check (and find) the minimum Linux capabilities of every service of a Chemotion
# ELN stack, with plain `docker compose -p privtest` and nothing else. The procedure is in
# docs/development/eln-releases.md, "Determining privileges"; run it whenever an image pin in
# payload/compose.yml changes: chemOrc's sets (core.PrivilegeSets in core/constants.go)
# are only valid for the images they were determined for.
#
#   determine.sh [run]        fresh stack with the keys chemOrc writes for minimal privileges
#                             (go run ./tools/privileges/table orc), every path exercised,
#                             torn down at the end (exit 0 = all PROBEs OK)
#   determine.sh baseline     the same without them (proves the probes themselves work)
#   determine.sh ablate [svc...]
#                             start from Docker's default 14 capabilities and remove one at a time
#                             on the LIVE stack; a capability stays only if the service's
#                             acceptance check fails without it. Needs a running stack
#                             (`determine.sh up`). Default services: db dbupgrade converter
#                             indigo_service.
#   determine.sh up|down      bring the hardened stack up (and wait) / tear it down (down -v)
#   determine.sh digests      each image of the table: pulled digest against the table's
#
# Environment: PAYLOAD (compose file to test, default: the repository's payload/compose.yml),
#              KIT (a chemorc-verify-kit checkout with .venv-eln4; needed by run and baseline),
#              WORK (scratch folder, default ${TMPDIR:-/tmp}/chemorc-privtest-<uid>, private to you; never the
#              repository), PORT (host port for eln, default 4790), KEEP=1 (no teardown).
# Only the compose project "privtest" is touched; never other containers, volumes or networks.
# Nothing is built; images are pulled only if missing. The eln web port is overridden to $PORT.

set -u
setopt nullglob
TOOLS=${0:A:h}
REPO=${TOOLS:h:h}
source "$TOOLS/lib.sh"
case ${1:-run} in
  run|baseline|ablate|up|down|digests) ;;
  *) sed -n 2,26p "${0:A}"; exit 2;;
esac
# a folder in a shared /tmp: made private, and refused when it is a link or not ours
[[ -d $WORK && ( -L $WORK || ! -O $WORK ) ]] && { print -r -- "$WORK is a link or not yours: remove it or set WORK"; exit 2; }
mkdir -p -m 700 "$WORK" && cd "$WORK" || exit 2

PAYLOAD=${PAYLOAD:-$REPO/payload/compose.yml}
KIT=${KIT:-}
PORT=${PORT:-4790}
PROJECT=privtest
RES=$WORK/results; mkdir -p "$RES"
export CHEMORC_VERIFY_VARIANT=eln4 CHEMOTION_URL=http://127.0.0.1:$PORT CHEMOTION_USER=VK
export CHEMOTION_PASSWORD='Verify-Kit-2026!'

# --- chemOrc's table: service, image, digest, cap_add, where (orc|payload) -------------------
table() { (cd "$REPO" && go run ./tools/privileges/table "$@"); }
TABLE=$(table sets) || { print -r -- "cannot read chemOrc's privilege table"; exit 2; }
SERVICES=(${(f)"$(print -r -- "$TABLE" | cut -f1)"})
# Docker's default capability set, the starting point of `ablate`.
DEFAULT14=(AUDIT_WRITE CHOWN DAC_OVERRIDE FOWNER FSETID KILL MKNOD NET_BIND_SERVICE NET_RAW SETFCAP SETGID SETPCAP SETUID SYS_CHROOT)

PASS=0; FAILN=0
say()   { print -r -- "$*" | tee -a "$RES/determine.log"; }
probe_line() { # reads PROBE lines on stdin, counts them
  local l
  while IFS= read -r l; do
    say "$l"
    case $l in
      "PROBE "*" OK"*) PASS=$((PASS+1));;
      "PROBE "*" FAIL"*) FAILN=$((FAILN+1));;
    esac
  done
}
check() { # check <name> <command...>: run command, record PROBE line by exit status
  local name=$1; shift
  if "$@" >"$RES/check_${name}.out" 2>&1; then say "PROBE $name OK"; PASS=$((PASS+1))
  else say "PROBE $name FAIL (see $RES/check_${name}.out)"; FAILN=$((FAILN+1)); fi
}
need_kit() {
  [[ -n $KIT && -x $KIT/.venv-eln4/bin/chemorc-verify ]] || { say "set KIT to a chemorc-verify-kit checkout with .venv-eln4"; exit 2; }
}

prepare() {
  # compose file = the payload's, with the named volumes renamed so nothing of a real instance
  # is touched; services/ and shared/ are bind-mount folders owned by the invoking user, as
  # chemOrc creates them.
  sed -E 's/^(    name: )chemotion_(app|data|db|spectra)$/\1privtest_\2/' "$PAYLOAD" > compose.yml
  grep -q 'name: privtest_db' compose.yml || { say "volume rename failed: payload layout changed"; exit 2; }
  printf 'services:\n  eln:\n    ports: !override\n      - 127.0.0.1:%s:4000\n    volumes: ["./instrument:/instrument"]\n  worker:\n    volumes: ["./instrument:/instrument"]\n' "$PORT" > ports.override.yml
  mkdir -p services/converter/profiles services/converter/datasets shared/pullin shared/backup
  # a fresh instance starts without backups and converter profiles (leftovers are user-owned after reclaim)
  rm -f shared/backup/* services/converter/profiles/*/*.json; rmdir services/converter/profiles/* 2>/dev/null
  [[ -f shared/pullin/.version ]] || printf 'CHEMOTION_REF=unknown\nCHEMOTION_TAG=untagged\nRELEASE=unknown\nVERSION=unknown\n' > shared/pullin/.version
  # the host user's own files: one only they may read, and a folder a data collector empties
  mkdir -p shared/pullin/config instrument
  echo private > shared/pullin/config/privtest.key; chmod 600 shared/pullin/config/privtest.key
  echo 'services: {}' > caps.override.yml
  # the probes' inputs; e2e.py writes its uploads next to them
  rm -rf probe; cp -r "$TOOLS/probe" probe
}

hardened_override() { # ov/combined.yml: the privilege keys chemOrc writes (or nothing for baseline)
  mkdir -p ov
  if [[ ${MODE:-hardened} == baseline ]]; then echo 'services: {}' > ov/combined.yml; return; fi
  table orc > ov/combined.yml || { say "cannot write chemOrc's privilege keys"; exit 2; }
}

dcc() { CAPS=${CAPS:-ov/combined.yml} "$TOOLS/dc.sh" "$@"; }

wait_health() { # wait_health <service> <seconds>
  local cid i st
  for ((i=0; i<$2; i+=5)); do
    cid=$(dcc ps -aq "$1" 2>/dev/null | head -1)
    st=$(docker inspect -f '{{if .State.Health}}{{.State.Health.Status}}{{else}}{{.State.Status}}{{end}}' "$cid" 2>/dev/null)
    [[ $st == healthy || ( $st == running && $1 == (db|indigo_service) ) ]] && return 0
    sleep 5
  done
  say "timeout waiting for $1 (last state: $st)"; return 1
}

reclaim() { # give root-owned files in the bind-mount folders back to the user so they can be removed
  # default capabilities on purpose (chown needs CHOWN, which the hardened services lack)
  "$TOOLS/dc.sh" run --rm --no-deps -T --entrypoint sh converter -c "chown -R $(id -u):$(id -g) /srv/chemotion/profiles /srv/chemotion/datasets" >/dev/null 2>&1
  "$TOOLS/dc.sh" run --rm --no-deps -T --entrypoint sh eln -c "chown -R $(id -u):$(id -g) /backup /shared" >/dev/null 2>&1
}

teardown() {
  say "--- teardown"
  dcc down -v --remove-orphans 2>&1 | tail -15 | tee -a "$RES/determine.log"
  say "containers left:  $(docker ps -a --filter label=com.docker.compose.project=$PROJECT -q | wc -l)"
  say "volumes left:     $(docker volume ls -q --filter label=com.docker.compose.project=$PROJECT | wc -l) (by name: $(docker volume ls -q | grep -c '^privtest_'))"
  say "networks left:    $(docker network ls -q --filter label=com.docker.compose.project=$PROJECT | wc -l)"
}

digests() { # the table's image and digest against what is pulled; 1 when one differs
  local line svc img want have bad=0
  for line in ${(f)TABLE}; do
    svc=${line%%$'\t'*}; img=$(print -r -- "$line" | cut -f2); want=$(print -r -- "$line" | cut -f3)
    have=$(docker image inspect --format '{{.Id}} {{join .RepoDigests " "}}' "$img" 2>/dev/null)
    if [[ -z $have ]]; then say "$svc  $img  not pulled"; bad=1
    elif [[ " $have " == *"$want"* ]]; then say "$svc  $img  $want  matches"
    else say "$svc  $img  DIFFERS: table $want, pulled ${have%% *} - re-run privilege determination"; bad=1; fi
  done
  return $bad
}

pull_missing() {
  local img
  for img in ${(u)$(grep -E '^\s+image:' "$PAYLOAD" | awk '{print $2}')}; do
    docker image inspect "$img" >/dev/null 2>&1 || docker pull -q "$img"
  done
}

states() { # one line per container: uid, capabilities, no-new-privs, restarts, exit
  local s cid
  for s in $SERVICES; do
    cid=$(dcc ps -aq $s | head -1)
    [[ -z $cid ]] && { say "STATE $s: no container"; continue; }
    say "STATE $s: $(docker inspect -f '{{.State.Status}} exit={{.State.ExitCode}} restarts={{.RestartCount}} cfg-cap_drop={{.HostConfig.CapDrop}} cfg-cap_add={{.HostConfig.CapAdd}} secopt={{.HostConfig.SecurityOpt}}' $cid)"
    if [[ $(docker inspect -f '{{.State.Status}}' $cid) == running ]]; then
      say "       live: $(docker exec $cid sh -c 'echo uid=$(id -u) $(grep -E "^(CapEff|NoNewPrivs)" /proc/1/status | tr "\t\n" "= ")' 2>&1)"
    fi
  done
}

create_user() {
  dcc exec -T --workdir /chemotion/app eln bundle exec rails runner \
    "u=User.find_by(email:'verify@example.org') || User.new(email:'verify@example.org',first_name:'Verify',last_name:'Kit',name_abbreviation:'VK',password:'Verify-Kit-2026!',password_confirmation:'Verify-Kit-2026!',type:'Person'); u.skip_confirmation!; puts u.save" 2>&1 | tail -1 | grep -qx true
}

kit() { "$KIT/.venv-eln4/bin/chemorc-verify" "$@"; }

host_files() { # host_files <eln|worker>: the host user's private files reach the app, and their folder can be emptied
  echo collected > instrument/$1.txt; chmod 600 instrument/$1.txt; chmod 700 instrument
  dcc exec -T $1 sh -c "grep -q private /chemotion/app/config/privtest.key && grep -q collected /instrument/$1.txt && rm /instrument/$1.txt"
}

run_probes() {
  check eln:host_users_files host_files eln; check worker:host_users_files host_files worker
  "$TOOLS/run-probe.sh" eln    2>&1 | sed 's/^PROBE /PROBE eln:/'    | probe_line
  "$TOOLS/run-probe.sh" worker 2>&1 | sed 's/^PROBE /PROBE worker:/' | probe_line
  "$TOOLS/ms-probe.sh" 2>&1 | grep '^PROBE' | probe_line
  "$KIT/.venv-eln4/bin/python" -I "$TOOLS/probe/e2e.py" "$WORK/seed.json" "$WORK/probe" 2>&1 | grep '^PROBE' | probe_line
}

full_run() {
  need_kit
  : > "$RES/determine.log"
  say "=== determine.sh ${MODE:-hardened} $(date -Is)"
  say "payload: $PAYLOAD"
  [[ -z $(docker ps -aq --filter "label=com.docker.compose.project=$PROJECT") ]] || { say "project $PROJECT still has containers; run 'determine.sh down' first"; exit 2; }
  pull_missing; digests; prepare; hardened_override
  say "--- override in use"; cat ov/combined.yml | tee -a "$RES/determine.log"
  dcc config -q || exit 2
  say "--- fresh start (empty volumes)"
  dcc up -d 2>&1 | tail -20 | tee -a "$RES/determine.log"
  wait_health db 120; wait_health eln 1500; wait_health worker 300; wait_health ketchersvc 600
  wait_health spectra 120; wait_health converter 120; wait_health msconvert 120; wait_health indigo_service 60
  states
  check dbupgrade_fresh_exit0 test "$(docker inspect -f '{{.State.ExitCode}}' "$(dcc ps -aq dbupgrade | head -1)")" = 0
  check no_restarts bash -c "! docker ps -a --filter label=com.docker.compose.project=$PROJECT --format '{{.ID}}' | xargs docker inspect -f '{{.RestartCount}}' | grep -qv '^0$'"
  check create_user create_user
  say "--- verify kit"
  kit seed --manifest "$WORK/seed.json" --force 2>&1 | tee "$RES/kit_seed.out" | tail -3 | tee -a "$RES/determine.log"
  kit verify --manifest "$WORK/seed.json" 2>&1 | tee "$RES/kit_verify.out" | tail -2 | tee -a "$RES/determine.log"
  check kit_seed_and_verify grep -q 'RESULT: PASS' "$RES/kit_verify.out"
  say "--- service paths"
  run_probes
  say "--- one-off backup: chemOrc runs it with --cap-add DAC_OVERRIDE (the backup folder belongs to the host user)"
  rm -f shared/backup/backup-*.gz 2>/dev/null
  dcc run --rm --no-deps -T eln chemotion backup > "$RES/backup_nocap.out" 2>&1
  if grep -q 'Backup finished successfully' "$RES/backup_nocap.out"; then say "NOTE backup without extra caps: works"; else say "NOTE backup without extra caps: FAILS (expected on a user-owned /backup): $(grep -m1 -E 'Permission denied|Cannot' "$RES/backup_nocap.out")"; fi
  dcc run --rm --no-deps --cap-add DAC_OVERRIDE -T eln chemotion backup > "$RES/backup.out" 2>&1
  check backup_with_DAC_OVERRIDE grep -q 'Backup finished successfully' "$RES/backup.out"
  say "--- restore: seed a second data set, restore the backup, the first must survive and the second must be gone"
  kit seed --manifest "$WORK/seed2.json" --force >/dev/null 2>&1
  dcc stop -t 60 eln worker >/dev/null 2>&1
  dcc run --rm --no-deps --cap-add DAC_OVERRIDE -T eln chemotion restore > "$RES/restore.out" 2>&1
  check restore_output grep -q 'File restoration finished successfully' "$RES/restore.out"
  dcc up -d --no-deps eln worker >/dev/null 2>&1; wait_health eln 600; wait_health worker 300
  check restore_keeps_backup_data bash -c "'$KIT/.venv-eln4/bin/chemorc-verify' verify --manifest '$WORK/seed.json' | grep -q 'RESULT: PASS'"
  check restore_dropped_later_data bash -c "! '$KIT/.venv-eln4/bin/chemorc-verify' verify --manifest '$WORK/seed2.json' >/dev/null 2>&1"
  say "--- stop/start cycle (stop everything, start again)"
  dcc stop -t 120 >/dev/null 2>&1
  dcc start >/dev/null 2>&1
  wait_health db 120; wait_health eln 900; wait_health worker 300; wait_health ketchersvc 300
  check cycle_kit_verify bash -c "'$KIT/.venv-eln4/bin/chemorc-verify' verify --manifest '$WORK/seed.json' | grep -q 'RESULT: PASS'"
  run_probes
  say "--- dbupgrade one-shot on existing data (db stopped first, as chemOrc does)"
  dcc stop -t 120 eln worker db >/dev/null 2>&1
  dcc run --rm --no-deps -T dbupgrade > "$RES/dbupgrade_existing.out" 2>&1; local rc=$?
  check dbupgrade_existing_exit0 test $rc = 0
  check dbupgrade_existing_ran_maintenance grep -q '\[POST-UPGRADE\] done' "$RES/dbupgrade_existing.out"
  check dbupgrade_existing_no_permission_errors bash -c "! grep -qE 'Operation not permitted|Permission denied|failed switching' '$RES/dbupgrade_existing.out'"
  dcc up -d --no-deps db eln worker >/dev/null 2>&1; wait_health eln 600
  check after_dbupgrade_kit_verify bash -c "'$KIT/.venv-eln4/bin/chemorc-verify' verify --manifest '$WORK/seed.json' | grep -q 'RESULT: PASS'"
  say "=== RESULT: $PASS ok, $FAILN failed"
  if [[ ${KEEP:-0} != 1 ]]; then reclaim; teardown; fi
  return $(( FAILN > 0 ))
}

# --- ablation: remove one capability at a time from Docker's default set ------------------------
accept() { # accept <svc>: 0 when the service works with the currently generated override
  local svc=$1 out
  case $svc in
    db)
      sleep 12
      dcc exec -T db pg_isready -U postgres >/dev/null 2>&1 || return 1
      [[ $(docker inspect -f '{{.RestartCount}}' "$(dcc ps -aq db)") = 0 ]] || return 1
      dcc exec -T db psql -U postgres -tAc 'select count(*) from pg_database' >/dev/null 2>&1 ;;
    dbupgrade)
      out=$(dcc run --rm --no-deps -T dbupgrade 2>&1); local rc=$?
      [[ $rc = 0 ]] && print -r -- "$out" | grep -q '\[POST-UPGRADE\] done' && ! print -r -- "$out" | grep -qE 'Operation not permitted|Permission denied|failed switching' ;;
    converter)
      # profile creation writes into the bind-mounted profiles folder (owned by the host user): only
      # meaningful while profiles/chemotion does not exist yet, so remove it with default caps first
      CAPS=caps.override.yml "$TOOLS/dc.sh" run --rm --no-deps -T --entrypoint sh converter -c 'rm -f /srv/chemotion/profiles/chemotion/*.json; rmdir /srv/chemotion/profiles/chemotion 2>/dev/null; true' >/dev/null 2>&1
      sleep 8; wait_health converter 60 || return 1
      dcc cp "$TOOLS/probe/profile-noid.json" converter:/tmp/p.json >/dev/null 2>&1
      out=$(dcc exec -T converter curl -s -o /dev/null -w '%{http_code}' -u chemotion:chemotion -H 'Content-Type: application/json' --data @/tmp/p.json http://localhost:4000/profiles)
      [[ $out == 201 ]] ;;
    indigo_service)
      sleep 15
      [[ $(dcc exec -T indigo_service supervisorctl status 2>&1 | grep -c RUNNING) = 3 ]] || return 1
      "$TOOLS/run-probe.sh" eln 2>&1 | grep '^PROBE indigo_service' | grep -q ' OK' ;;
    *) say "no acceptance check for $svc: write one in accept() first"; return 1;;
  esac
}

ablate() {
  local svcs=("$@"); [[ ${#svcs} -gt 0 ]] || svcs=(db dbupgrade converter indigo_service)
  prepare
  local svc keep c trial
  for svc in $svcs; do
    keep=(${DEFAULT14})
    say "== ablate $svc (start: ${(j:,:)keep})"
    [[ $svc == dbupgrade ]] && "$TOOLS/dc.sh" stop -t 120 eln worker db >/dev/null 2>&1
    for c in ${DEFAULT14}; do
      trial=(${keep:#$c})
      gen_override ov/ablate.yml "${svc}=${(j:,:)trial}"
      if [[ $svc != dbupgrade ]]; then CAPS=ov/ablate.yml "$TOOLS/dc.sh" up -d --no-deps --force-recreate $svc >/dev/null 2>&1; fi
      if CAPS=ov/ablate.yml accept $svc; then keep=($trial); say "   $svc: $c not needed"; else say "   $svc: $c NEEDED"; fi
    done
    say "RESULT $svc minimal: ${(j:,:)keep:-<none>}"
    if [[ $svc == dbupgrade ]]; then CAPS=ov/combined.yml "$TOOLS/dc.sh" up -d --no-deps db eln worker >/dev/null 2>&1; fi
  done
}

cmd=${1:-run}; shift 2>/dev/null
case $cmd in
  run)      MODE=hardened; full_run;;
  baseline) MODE=baseline; full_run;;
  up)       MODE=hardened; prepare; hardened_override; pull_missing; dcc up -d 2>&1 | tail -3
            wait_health db 120; wait_health eln 1500; wait_health worker 300; wait_health ketchersvc 600; states;;
  down)     prepare; hardened_override; reclaim; teardown;;
  ablate)   MODE=hardened; hardened_override; ablate "$@";;
  digests)  digests;;
esac
