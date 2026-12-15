package core

import "testing"

// Only a flag switches quiet or debug mode on, never a letter of a value or
// of something that is no bundle of flags.
func TestBundleHas(t *testing.T) {
	for _, c := range []struct {
		arg  string
		flag rune
		want bool
	}{
		{"-q", 'q', true}, {"-dq", 'q', true}, {"-dq", 'd', true}, {"-qimain", 'q', true}, {"-d=true", 'd', true},
		{"-iquick", 'q', false}, {"-nlab-d", 'd', false}, {"-i=dq", 'd', false},
		{"--dry-run", 'd', false}, {"quiet", 'q', false}, {"-", 'd', false},
		{"-test.testlogfile=/tmp/go-build1/b001/testlog.txt", 'd', false},
	} {
		if got := bundleHas(c.arg, c.flag); got != c.want {
			t.Errorf("bundleHas(%q, %c) = %v", c.arg, c.flag, got)
		}
	}
}
