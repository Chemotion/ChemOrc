# Writes a tiny synthetic mzML (3 MS1 spectra) with pyopenms (present in the spectra image).
import sys, pyopenms
exp = pyopenms.MSExperiment()
for i in range(3):
    s = pyopenms.MSSpectrum()
    s.setMSLevel(1); s.setRT(1.0 + i)
    s.set_peaks(([100.0 + 10 * j for j in range(20)], [1000.0 * (1 + (j % 5)) for j in range(20)]))
    exp.addSpectrum(s)
pyopenms.MzMLFile().store(sys.argv[1], exp)
