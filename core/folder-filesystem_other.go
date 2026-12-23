//go:build !linux && !darwin

package core

// folderFileSystem can't tell the type here.
func folderFileSystem(string) string { return "" }
