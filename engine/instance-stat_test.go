package engine

import (
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// InstanceStat asks docker ps for the instance's containers by compose label
// and then asks docker stats for exactly those, instead of matching names.
func TestInstanceStatUsesLabelsAndReturnsStatsError(t *testing.T) {
	psOut := "eln\tabc123abc123\ndb\tdef456def456\n"
	calls := containerMatchSetup(t, "inst1", "inst1-123", psOut)
	statsErr := errors.New("stats broke")
	failStats := false
	core.ExecCommandDir = func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		*calls = append(*calls, args)
		if args[0] == "stats" {
			if failStats {
				return nil, statsErr
			}
			return []byte("abc123abc123|10MiB / 2GiB|0.5%|1.0%\ndef456def456|20MiB / 2GiB|1.0%|2.0%\n"), nil
		}
		return []byte(psOut), nil
	}
	if err := InstanceStat("inst1"); err != nil {
		t.Fatalf("InstanceStat: %v", err)
	}
	var psArgs, statsArgs []string
	for _, c := range *calls {
		switch c[0] {
		case "ps":
			psArgs = c
		case "stats":
			statsArgs = c
		}
	}
	if !slices.Contains(psArgs, "label="+core.LabelProject+"=inst1-123") {
		t.Errorf("ps does not filter by the project label: %q", psArgs)
	}
	if !slices.Contains(statsArgs, "abc123abc123") || !slices.Contains(statsArgs, "def456def456") {
		t.Errorf("stats is not asked for the labelled containers: %q", statsArgs)
	}
	failStats = true
	if err := InstanceStat("inst1"); !errors.Is(err, statsErr) {
		t.Errorf("InstanceStat error = %v, want the stats error", err)
	}
}

// GetServices lists the compose service labels, not names trimmed of a prefix.
func TestGetServicesReadsLabels(t *testing.T) {
	containerMatchSetup(t, "inst1", "inst1-123", "eln\tabc\ndb\tdef\n\n")
	got := core.GetServices("inst1")
	if !slices.Equal(got, []string{"eln", "db"}) {
		t.Errorf("services = %q", got)
	}
	calls := containerMatchSetup(t, "inst1", "inst1-123", "")
	core.GetServices("inst1")
	if f := (*calls)[0][len((*calls)[0])-1]; !strings.Contains(f, "Label") {
		t.Errorf("format %q does not read the service label", f)
	}
}
