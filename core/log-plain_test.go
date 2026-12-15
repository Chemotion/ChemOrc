package core

import (
	"bytes"
	"strings"
	"testing"

	"github.com/rs/zerolog"
)

func TestPlainLogWriterDropsColourCodesFromTheLogFile(t *testing.T) {
	var buf bytes.Buffer
	logger := zerolog.New(plainLogWriter{&buf})
	logger.Info().Str("subprocess", "docker compose run").Msg("\x1b[35m[backup]\x1b[0m done; managing is \x1b[32mp5a\x1b[0m")

	got := buf.String()
	if strings.Contains(got, "u001b") || strings.Contains(got, "\x1b") {
		t.Fatalf("colour codes left in the log line: %s", got)
	}
	if !strings.Contains(got, `"message":"[backup] done; managing is p5a"`) {
		t.Errorf("message text changed: %s", got)
	}
}

// An age secret key (a backup key) is taken out of any line that reaches the
// file, whatever field it is in: the second guard behind never logging one.
func TestPlainLogWriterDropsAgeSecretKeys(t *testing.T) {
	var buf bytes.Buffer
	logger := zerolog.New(plainLogWriter{&buf})
	logger.Info().Str("detail", "AGE-SECRET-KEY-PQ-1QQQFAKEPQKEY0123").Msg("key AGE-SECRET-KEY-1QQQFAKEX25519KEY0123 read")

	got := buf.String()
	for _, secret := range []string{"QQQFAKEPQKEY0123", "QQQFAKEX25519KEY0123"} {
		if strings.Contains(got, secret) {
			t.Fatalf("an age secret key reached the log line: %s", got)
		}
	}
	if !strings.Contains(got, "key AGE-SECRET-KEY-<redacted> read") {
		t.Errorf("the key is not marked as redacted: %s", got)
	}
}

// The level path (the split writer for warnings) drops a key too.
func TestPlainLogWriterDropsAgeSecretKeysOnTheLevelPath(t *testing.T) {
	var buf bytes.Buffer
	logger := zerolog.New(plainLogWriter{zerolog.MultiLevelWriter(&buf)})
	logger.Warn().Msg("key AGE-SECRET-KEY-1QQQFAKEX25519KEY0123 read")
	if got := buf.String(); strings.Contains(got, "QQQFAKEX25519KEY0123") || !strings.Contains(got, "AGE-SECRET-KEY-<redacted>") {
		t.Fatalf("an age secret key reached the log line on the level path: %s", got)
	}
}
