package core

import (
	"strings"
)

// CleanPatchOutput drops what `bash -i` (the image's chemotion script)
// prints without a terminal.
func CleanPatchOutput(out string) string {
	var keep []string
	for line := range strings.SplitSeq(strings.ReplaceAll(out, "\r\n", "\n"), "\n") {
		if strings.HasPrefix(line, "bash: cannot set terminal process group") ||
			strings.HasPrefix(line, "bash: no job control in this shell") {
			continue
		}
		keep = append(keep, line)
	}
	return strings.TrimSpace(strings.Join(keep, "\n"))
}
