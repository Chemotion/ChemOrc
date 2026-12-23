package api

import "mime"

// attachmentDisposition is the Content-Disposition of a download named
// filename: quoted, escaped or encoded where the name needs it, so a name
// with a space or a semicolon stays one name.
func attachmentDisposition(filename string) string {
	if disposition := mime.FormatMediaType("attachment", map[string]string{"filename": filename}); disposition != "" {
		return disposition
	}
	return "attachment"
}
