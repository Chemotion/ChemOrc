//go:build !windows

package core

// hideFile does nothing here: a leading dot already hides the file.
func hideFile(string) error { return nil }
