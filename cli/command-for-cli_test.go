package cli

import "testing"

// The commands chemOrc suggests must run when pasted: on Windows a full path
// with spaces does not, so a program in the current folder is .\chemOrc.exe,
// and another path with spaces is quoted for PowerShell.
func TestCommandForCLI(t *testing.T) {
	for _, c := range []struct{ goos, arg0, wd, want string }{
		{"linux", "./chemOrc", "/srv/chem", "./chemOrc"},
		{"linux", "/srv/chem orc/chemOrc", "/srv", "/srv/chem orc/chemOrc"},
		{"windows", `C:\Users\a\chem orc\chemOrc.exe`, `C:\Users\a\chem orc`, `.\chemOrc.exe`},
		{"windows", `C:\Users\a\chem orc\chemOrc.exe`, `c:\users\a\CHEM ORC\`, `.\chemOrc.exe`},
		{"windows", `chemOrc.exe`, `C:\x`, `.\chemOrc.exe`},
		{"windows", `chemOrc`, `C:\x`, `.\chemOrc`},
		{"windows", `.\chemOrc.exe`, `C:\x`, `.\chemOrc.exe`},
		{"windows", `C:\Program Files\chemOrc\chemOrc.exe`, `C:\data`, `& "C:\Program Files\chemOrc\chemOrc.exe"`},
		{"windows", `C:\tools\chemOrc.exe`, `C:\data`, `C:\tools\chemOrc.exe`},
	} {
		if got := commandForCLI(c.goos, c.arg0, c.wd); got != c.want {
			t.Errorf("commandForCLI(%s, %q, %q) = %q, want %q", c.goos, c.arg0, c.wd, got, c.want)
		}
	}
}
