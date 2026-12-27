package signin

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/Chemotion/chemOrc/core"
)

// What the sign-in services have in common: how the ELN is asked about them,
// and the last step of their set-up.

// askELNDatabase reads the answer of the instance's database to query, one
// JSON value, into found.
func askELNDatabase(givenName, query string, found any) error {
	dir := core.WorkPath(core.InstancesWord, core.GetInternalName(givenName))
	out, err := core.ExecCommandDir(dir, nil, core.Virtualizer, "compose", "exec", "-T", core.ServiceDB,
		"psql", "-X", "-U", "postgres", "-d", core.ElnDatabaseName, "-v", "ON_ERROR_STOP=1", "-tA", "-c", query)
	if err != nil {
		return core.ToError("could not read the sign-in settings of %s: %w", givenName, err)
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(out))), found); err != nil {
		return core.ToError("could not understand the sign-in settings of %s: %w", givenName, err)
	}
	return nil
}

// elnButtonLabel asks the running ELN, at the instance's own published port,
// for the label of the button of the sign-in service key: "" when it shows
// none, unnamed when the button has no label.
func elnButtonLabel(givenName, key, unnamed string) (string, error) {
	client := core.NetClient()
	client.Timeout = core.ShibbolethCheckTimeout
	resp, err := client.Get(strings.TrimRight(core.InstancePingURL(givenName), "/") + core.ELNSignInServicesPath)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("the ELN answered %s", resp.Status)
	}
	var answer struct {
		Providers map[string]struct {
			Label string `json:"label"`
		} `json:"omniauth_providers"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, core.IdpMetadataMaxBytes)).Decode(&answer); err != nil {
		return "", err
	}
	button, ok := answer.Providers[key]
	if !ok {
		return "", nil
	}
	if button.Label == "" {
		return unnamed, nil
	}
	return button.Label, nil
}

// signInTestStep is the last step of a set-up: that somebody has signed in
// with the service.
func signInTestStep(service string, accounts int, button string) SetupStep {
	step := SetupStep{Key: "test", Title: "Try it", State: StepTodo}
	switch {
	case accounts == 1:
		step.State, step.Text = StepDone, "1 account has signed in with "+service+"."
	case accounts > 1:
		step.State, step.Text = StepDone, core.ToSprintf("%d accounts have signed in with %s.", accounts, service)
	case button == "":
		step.Text = "This comes after the ELN shows its button."
	default:
		step.Text = "Nobody has signed in with " + service + " yet. Run the checks, then sign in yourself in a private browser window."
	}
	return step
}
