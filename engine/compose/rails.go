package compose

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"

	"github.com/Chemotion/chemOrc/core"
)

// ErrELNStarting is returned when a command in the ELN container failed
// while the container was still starting (its health check not yet passed).
var ErrELNStarting = errors.New("the ELN is still starting; try again in a minute")

// withoutSecrets is err for the log: without the values of input's fields
// that are a password or a secret, which the ELN's own error may repeat.
func withoutSecrets(err error, input []byte) error {
	var fields any
	if json.Unmarshal(input, &fields) != nil {
		return err
	}
	text := err.Error()
	var walk func(name string, value any)
	walk = func(name string, value any) {
		switch v := value.(type) {
		case map[string]any:
			for k, inner := range v {
				walk(strings.ToLower(k), inner)
			}
		case []any:
			for _, inner := range v {
				walk(name, inner)
			}
		case string:
			if v != "" && (strings.Contains(name, "secret") || strings.Contains(name, "password")) {
				text = strings.ReplaceAll(text, v, "<hidden>")
			}
		}
	}
	walk("", fields)
	if text == err.Error() {
		return err
	}
	return errors.New(text)
}

// RunRailsCommand executes a command inside the rails environment, passing input via JSON stdin.
func RunRailsCommand(givenName, service, rubyScript string, jsonInput []byte) (output string, err error) {
	instanceDir := core.WorkPath(core.InstancesWord, core.GetInternalName(givenName))

	argv := []string{"compose", "exec", "-T", "--workdir", "/chemotion/app", service, "bundle", "exec", "rails", "runner", rubyScript}

	var stdin io.Reader
	if len(jsonInput) > 0 {
		stdin = bytes.NewReader(jsonInput)
	}

	bOutput, err := core.ExecCommandDir(instanceDir, stdin, core.Virtualizer, argv...)
	if err != nil {
		if ServiceStarting(givenName, service) {
			core.LogDecision(givenName, "rails command").Str("choice", "report starting").Str("reason", "the "+service+" container's health check has not passed yet").Err(withoutSecrets(err, jsonInput)).Msg("A Rails command failed while the container was starting")
			return "", ErrELNStarting
		}
		err = withoutSecrets(err, jsonInput)
		core.LogWarn(err, "Failed to execute Rails command inside service: %s.", service)
		return "", err
	}
	// `rails runner` boots the full Rails environment before executing the
	// given script, printing its own logging to stdout along the way (cron
	// job scheduling, PG extension checks, deprecation warnings, ...). Every
	// script passed by callers here does exactly one final `puts`, which is
	// always the LAST line of the combined output — take only that line so
	// callers never have to parse (or accidentally match against) Rails'
	// own boot noise.
	trimmed := strings.TrimSpace(string(bOutput))
	if trimmed == "" {
		return "", nil
	}
	lines := strings.Split(trimmed, "\n")
	return strings.TrimSpace(lines[len(lines)-1]), nil
}
