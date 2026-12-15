package cli

import (
	"reflect"
	"testing"
)

// On Windows the dashboard URL went through `cmd /c start <url>`, which
// parses it as a command line: an `&` in it (a query, a user-chosen
// --server-token) ended the command and ran the rest. rundll32 takes the URL
// as one argument.
func TestBrowserCommand(t *testing.T) {
	const dash = "http://127.0.0.1:24366/?token=a&calc.exe"
	cases := []struct {
		goos, name string
		args       []string
	}{
		{"windows", "rundll32", []string{"url.dll,FileProtocolHandler", dash}},
		{"darwin", "open", []string{dash}},
		{"linux", "xdg-open", []string{dash}},
	}
	for _, tc := range cases {
		name, args, err := browserCommand(tc.goos, dash)
		if err != nil {
			t.Fatalf("%s: %v", tc.goos, err)
		}
		if name != tc.name || !reflect.DeepEqual(args, tc.args) {
			t.Errorf("%s: got %s %q, want %s %q", tc.goos, name, args, tc.name, tc.args)
		}
	}

	for _, bad := range []string{"file:///etc/passwd", "javascript:alert(1)", "C:\\Windows\\calc.exe", "http://", "-a calc"} {
		if name, args, err := browserCommand("windows", bad); err == nil {
			t.Errorf("%q: would run %s %q, want it refused", bad, name, args)
		}
	}
}
