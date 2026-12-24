package alerts

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	neturl "net/url"

	"github.com/Chemotion/chemOrc/core"
)

// doRequest sends a request; a seam, so that tests contact nothing.
var doRequest = func(req *http.Request) (*http.Response, error) {
	client := core.NetClient()
	// the address is a secret, and a redirect would lose the message anyway
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return client.Do(req)
}

// postWebhook posts m as JSON. The field text is what Slack, Mattermost
// and Rocket.Chat show. No error repeats the address.
func postWebhook(address string, m message) error {
	u, err := checkWebhook(address)
	if err != nil {
		return err
	}
	body, err := json.Marshal(m)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), core.AlertTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(body))
	if err != nil {
		return core.ToError("the address of the webhook can't be used")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", core.NameCLI+"/"+core.VersionCLI)
	resp, err := doRequest(req)
	if err != nil {
		var inURL *neturl.Error // it holds the whole address
		if errors.As(err, &inURL) {
			err = inURL.Err
		}
		return core.ToError("%s could not be reached: %w", u.Host, err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, core.AlertsMaxAnswer))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return core.ToError("%s answered %d %s", u.Host, resp.StatusCode, http.StatusText(resp.StatusCode))
	}
	return nil
}

// SetRequestForTest answers the webhook's requests with answer until the
// returned function is called.
func SetRequestForTest(answer func(*http.Request) (*http.Response, error)) func() {
	orig := doRequest
	doRequest = answer
	return func() { doRequest = orig }
}
