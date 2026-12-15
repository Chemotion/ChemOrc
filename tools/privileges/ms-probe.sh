#!/bin/zsh
# ms-probe.sh: exercise spectra -> msconvert (wine) the way chem_spectra does for a .raw upload.
# There is no real Thermo RAW file here: msconvert identifies formats by content, so a synthetic
# mzML stored under a .RAW name goes through the same wine msconvert run.
TOOLS=${0:A:h}
dc() { "$TOOLS/dc.sh" "$@"; }
d=probe_$$_$RANDOM
dc exec -T spectra sh -c "cat > /tmp/mkmzml.py" < "$TOOLS/probe/mkmzml.py"
dc exec -T spectra sh -c "mkdir -p /shared/$d && /app/venv/bin/python /tmp/mkmzml.py /shared/$d/in.RAW" 2>&1 | tail -3
out=$(dc exec -T spectra docker exec -d msconvert_docker wine msconvert /data/$d/in.RAW -o /data/$d --simAsSpectra --32 --zlib --filter '"peakPicking true 1-"' --filter '"zeroSamples removeExtra"' --ignoreUnknownInstrumentError 2>&1 | tail -3)
echo "shim: $out"
sleep 1
if dc exec -T msconvert test -s /shared/$d/in.mzML; then echo "PROBE msconvert.wine_conversion OK in.mzML produced"; else echo "PROBE msconvert.wine_conversion FAIL no in.mzML; $(dc exec -T msconvert ls -la /shared/$d | tr '\n' ' ')"; fi
# full chem_spectra path with a .raw upload (spectra writes the file, calls msconvert, reads the mzML)
dc exec -T spectra sh -c "/app/venv/bin/python /tmp/mkmzml.py /tmp/up.raw && curl -s -o /tmp/ms.zip -D - -F file=@/tmp/up.raw -F molfile=false http://localhost:4000/zip_jcamp_n_img | head -3; ls -la /tmp/ms.zip" 2>&1 | tail -4
rc=$(dc exec -T spectra sh -c 'head -c 2 /tmp/ms.zip' 2>/dev/null)
if [ "$rc" = "PK" ]; then echo "PROBE spectra.raw_via_msconvert OK zip returned"; else echo "PROBE spectra.raw_via_msconvert FAIL $(dc exec -T spectra head -c 300 /tmp/ms.zip)"; fi
dc exec -T spectra rm -rf /shared/$d /tmp/up.raw /tmp/ms.zip
