package core

import "strings"

// PlaceName is the name of the place of the backups of kind (BackupKind*)
// where (BackupPlace*): "snapshot-local", "archive-remote".
func PlaceName(kind, where string) string { return kind + "-" + where }

// PlaceParts is the kind and the where PlaceName made place of.
func PlaceParts(place string) (kind, where string) {
	kind, where, _ = strings.Cut(place, "-")
	return kind, where
}
