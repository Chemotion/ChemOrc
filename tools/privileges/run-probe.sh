#!/bin/zsh
# run-probe.sh <eln|worker>: copy the probe inputs into the container and run probe.rb with rails
# runner; prints its "PROBE <name> OK|FAIL" lines.
TOOLS=${0:A:h}
svc=${1:-eln}
tar c -C "$TOOLS/probe" . | "$TOOLS/dc.sh" exec -T $svc sh -c 'mkdir -p /tmp/probe_in && tar x --no-same-owner -C /tmp/probe_in && cp /tmp/probe_in/probe.rb /tmp/probe.rb'
"$TOOLS/dc.sh" exec -T --workdir /chemotion/app $svc bundle exec rails runner /tmp/probe.rb 2>&1 | grep -E '^PROBE|Error|error' | grep -v 'WARN\|INFO'
