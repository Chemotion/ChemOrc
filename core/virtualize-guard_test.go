package core

import "testing"

// Under test, a compose command that changes containers must not reach
// Docker: it panics instead, so a missing stub is caught at once.
func TestComposeCommandsThatChangeContainersPanicUnderTest(t *testing.T) {
	for _, args := range [][]string{
		{"compose", "-f", "compose.yml", "up", "-d"},
		{"compose", "-p", "x", "down"},
		{"compose", "rm", "-f"},
		{"compose", "pull"},
		{"compose", "restart", "nginx"},
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%v reached Docker under test", args)
				}
			}()
			_ = CallVirtualizerDir(t.TempDir(), args)
		}()
	}
	for _, args := range [][]string{{"compose", "ps"}, {"compose", "config"}, {"network", "ls"}} {
		if changesComposeContainers(args) {
			t.Errorf("%v counted as changing containers", args)
		}
	}
}
