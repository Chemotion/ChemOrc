package backup

import (
	"io"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// The rows of rdkit.mols are left out of a dump: one RDKit can't read back
// would stop the whole restore, and the table is rebuilt from the samples
// afterwards. Every other table's rows stay as they are.
func TestDropRdkitMolsRows(t *testing.T) {
	in := "SET x = 1;\n" +
		"COPY public.samples (id, name) FROM stdin;\n1\tA\n2\tB\n\\.\n" +
		"COPY rdkit.mols (id, m) FROM stdin;\n1\tC[C@H](N)O |&1:1|\n2\tnot a molecule\n\\.\n" +
		"COPY public.reactions (id) FROM stdin;\n7\n\\.\n" +
		"SELECT 1;\n"
	r := dropRdkitMolsRows(strings.NewReader(in))
	out, err := io.ReadAll(r)
	_ = r.Close()
	if err != nil {
		t.Fatal(err)
	}
	want := "SET x = 1;\n" +
		"COPY public.samples (id, name) FROM stdin;\n1\tA\n2\tB\n\\.\n" +
		"COPY public.reactions (id) FROM stdin;\n7\n\\.\n" +
		"SELECT 1;\n"
	if string(out) != want {
		t.Errorf("got\n%s\nwant\n%s", out, want)
	}
}

// Only an ELN that can rebuild the table (core.RdkitRebuildSince and later)
// gets its rows left out; an older one keeps them.
func TestRdkitMolsLeftOutOnlyWhenRebuilt(t *testing.T) {
	for version, want := range map[string]bool{"4.0.2": true, "4.1.0": true, "4.0.1": false, "unknown": false} {
		if got := rdkitMolsRebuilt(version); got != want {
			t.Errorf("ELN %s: %v, want %v", version, got, want)
		}
	}
	_ = core.RdkitRebuildSince
}
