package core

import (
	"os"
	"slices"
	"testing"
)

func TestTakeScheduledRunArg(t *testing.T) {
	for name, tc := range map[string]struct {
		args, want []string
		iface      string
	}{
		"scheduled":           {[]string{"chemOrc", ScheduledRunArg, "system", "info"}, []string{"chemOrc", "system", "info"}, IfaceCron},
		"typed":               {[]string{"chemOrc", "system", "info"}, []string{"chemOrc", "system", "info"}, IfaceCLI},
		"not the first":       {[]string{"chemOrc", "system", ScheduledRunArg}, []string{"chemOrc", "system", ScheduledRunArg}, IfaceCLI},
		"without a command":   {[]string{"chemOrc"}, []string{"chemOrc"}, IfaceCLI},
		"no arguments at all": {nil, nil, IfaceCLI},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(InvokedByEnv, "")
			orig := os.Args
			defer func() { os.Args = orig }()
			os.Args = slices.Clone(tc.args)
			TakeScheduledRunArg()
			if !slices.Equal(os.Args, tc.want) || invokedIface() != tc.iface {
				t.Errorf("arguments %v as %s, want %v as %s", os.Args, invokedIface(), tc.want, tc.iface)
			}
		})
	}
}
