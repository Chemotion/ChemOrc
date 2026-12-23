package api

import (
	"mime"
	"testing"
)

func TestAttachmentDispositionKeepsTheNameWhole(t *testing.T) {
	for _, name := range []string{"bundle-1.zip", "my instance.yml", "a;b.zip", `q"uote.zip`} {
		_, params, err := mime.ParseMediaType(attachmentDisposition(name))
		if err != nil || params["filename"] != name {
			t.Errorf("%q: %q, %v", name, params["filename"], err)
		}
	}
	if got := attachmentDisposition("my instance.yml"); got != `attachment; filename="my instance.yml"` {
		t.Errorf("a name with a space is quoted: %s", got)
	}
}
