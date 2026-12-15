"""End-to-end API paths beyond the verify kit (run with the kit's .venv-eln4 python).

  e2e.py <manifest.json> <probe_dir>      env: CHEMOTION_URL, CHEMOTION_USER, CHEMOTION_PASSWORD

1. JCAMP upload into an analysis dataset of sample s1: the worker must create derived files
   (peak JCAMP / image) through spectra. Waits up to 180 s.
2. SDS PDF upload (save_manual_sds) then extract_sds, which calls pdftext from the ELN web process.
Prints "PROBE <name> OK|FAIL <detail>" lines.
"""
import json, os, sys, time

from chemotion_api import Instance


def out(name, ok, detail=""):
    print(f"PROBE {name} {'OK' if ok else 'FAIL'} {str(detail)[:300]}", flush=True)


manifest = json.load(open(sys.argv[1]))
pdir = sys.argv[2]
inst = Instance(os.environ["CHEMOTION_URL"])
inst.test_connection()
inst.login(os.environ["CHEMOTION_USER"], os.environ["CHEMOTION_PASSWORD"])
s1 = next(s for s in manifest["samples"] if s["key"] == "s1")
sample = inst.get_sample(s1["id"])

# 1. JCAMP through spectra (worker job)
try:
    tag = "priv%d" % int(time.time())
    an = sample.analyses.add_analyses(f"{tag} jcamp")
    path = os.path.join(pdir, f"{tag}.jdx")
    open(path, "wb").write(open(os.path.join(pdir, "ir.jdx"), "rb").read())
    an.add_dataset(path)
    sample.save()
    names = []
    for _ in range(36):
        time.sleep(5)
        smp = inst.get_sample(s1["id"])
        an2 = smp.analyses.by_name(f"{tag} jcamp")
        atts = []
        for ds in an2.datasets:
            atts += [a["filename"] if isinstance(a, dict) else getattr(a, "filename", str(a)) for a in (ds.attachments or [])]
        names = atts
        if any(n.endswith((".png", ".peak.jdx", ".jpg", ".jpeg")) or ".peak" in n for n in names):
            break
    derived = [n for n in names if n != f"{tag}.jdx"]
    out("spectra.jcamp_upload_derivatives", bool(derived), f"files={names}")
except Exception as e:  # noqa: BLE001
    out("spectra.jcamp_upload_derivatives", False, f"{type(e).__name__}: {e}")

# 2. SDS PDF through pdftext (ELN web process)
try:
    con = inst._con
    import io
    pdf_bytes = open(os.path.join(pdir, "sds.pdf"), "rb").read() + f"\n%unique {time.time()}\n".encode()
    fh = io.BytesIO(pdf_bytes)
    if True:
        r = con.post("/api/v1/chemicals/save_manual_sds",
                     data={"sample_id": s1["id"], "cas": "64-17-5", "vendor_name": "Probe",
                           "vendor_product": f"probe-{int(time.time())}", "vendor_info": json.dumps({"productNumber": "probe-1"})},
                     files={"attached_file": ("sds.pdf", fh, "application/pdf")})
    ok_save = r.status_code in (200, 201)
    link = None
    if ok_save:
        txt = r.text
        import re
        m = re.search(r'/safety_sheets/[^"\\]+\.pdf', txt) or re.search(r'safety_sheets/[^"\\]+', txt)
        link = m.group(0) if m else None
    if not link:
        out("pdftext.extract_sds_via_web", False, f"save status={r.status_code} body={r.text[:200]}")
    else:
        g = con.get("/api/v1/chemicals/extract_sds", params={"path": link})
        out("pdftext.extract_sds_via_web", g.status_code == 200, f"status={g.status_code} body={g.text[:200]}")
except Exception as e:  # noqa: BLE001
    out("pdftext.extract_sds_via_web", False, f"{type(e).__name__}: {e}")
