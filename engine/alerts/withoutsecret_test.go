package alerts

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"
)

func TestWithoutSecretKnowsThePlainAnswer(t *testing.T) {
	pass := "s3cret-of-the-server"
	sent := base64.StdEncoding.EncodeToString([]byte("\x00ada\x00" + pass))
	err := withoutSecret(errors.New("535 bad: "+sent), pass, "\x00ada\x00"+pass)
	if err == nil || strings.Contains(err.Error(), sent) {
		t.Errorf("shown: %v", err)
	}
	if err := withoutSecret(errors.New("no route"), pass); err.Error() != "no route" {
		t.Errorf("a harmless error: %v", err)
	}
}
