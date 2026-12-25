package core

import (
	"errors"
	"net/http"
	neturl "net/url"
	"os"
	"strings"
	"sync"
	"time"
)

// Whether GitHub can be reached is recorded in the state section of
// chem_orc.yml (GitHubReachedKey, GitHubFailingSinceKey) by every request to
// a GitHub address, so that a connection that has been missing for more than
// GitHubUnreachableWarnDays is said once per run, on interactive commands, in
// `instance check status` and on the dashboard.

var (
	githubMu          sync.Mutex
	githubWarned      bool // the warning was given in this run
	githubFailedInRun bool // a request to GitHub failed in this run
	// GitHubHosts are the domains (and their subdomains) that count as GitHub;
	// tests add the address of their test server.
	GitHubHosts = []string{GitHubDomain, GitHubUserContentDomain}
	// githubNow is the clock of the record; tests set it.
	githubNow = time.Now
)

// isGitHubURL reports whether rawURL is a GitHub address.
func isGitHubURL(rawURL string) bool {
	u, err := neturl.Parse(rawURL)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	for _, domain := range GitHubHosts {
		if host == domain || strings.HasSuffix(host, "."+domain) {
			return true
		}
	}
	return false
}

// GitHubFailedThisRun reports whether a request to GitHub has failed in this
// run: background checks then skip their further requests instead of waiting
// for the same time limit again.
func GitHubFailedThisRun() bool {
	githubMu.Lock()
	defer githubMu.Unlock()
	return githubFailedInRun
}

// noteNetResult logs the outcome of a request, and for a GitHub address
// records it. A status below 500 counts as reached.
func noteNetResult(rawURL string, err error, started time.Time) {
	var status *netStatusError
	reached := err == nil || (errors.As(err, &status) && status.code < http.StatusInternalServerError)
	if err != nil {
		LogDecision("", "network request failed").Str("url", RedactSecrets(rawURL)).Dur("after", time.Since(started).Round(time.Millisecond)).Err(withoutSecretText(err)).
			Msg("A request failed; the caller continues as it decided")
	}
	if !isGitHubURL(rawURL) {
		return
	}
	githubMu.Lock()
	defer githubMu.Unlock()
	now := githubNow()
	changed := false
	reachedKey, failingKey := JoinKey(StateWord, GitHubReachedKey), JoinKey(StateWord, GitHubFailingSinceKey)
	if reached {
		if last := Conf.GetTime(reachedKey); last.IsZero() || now.Sub(last) > GitHubReachedWriteInterval || last.After(now) {
			Conf.Set(reachedKey, now)
			changed = true
		}
		if Conf.GetString(failingKey) != "" {
			Conf.Set(failingKey, "")
			changed = true
		}
	} else {
		githubFailedInRun = true
		if Conf.GetString(failingKey) == "" {
			Conf.Set(failingKey, now)
			changed = true
		}
	}
	if changed && !DryRun() && ExistingFile(Conf.ConfigFileUsed()) {
		WriteConfigIfUnlocked("whether GitHub can be reached")
	}
	if !reached && !githubWarned {
		if notice := githubNoticeAt(now); notice != "" {
			githubWarned = true
			if QuietRun() || os.Getenv(InvokedByEnv) == IfaceCron {
				ZLog.Warn().Msg(notice)
			} else {
				LogWarn(nil, "%s", notice)
			}
		}
	}
}

// ResetGitHubRunState forgets what this run learned about GitHub (for tests,
// which share one process).
func ResetGitHubRunState() {
	githubMu.Lock()
	defer githubMu.Unlock()
	githubWarned, githubFailedInRun = false, false
}

// GitHubUnreachableNotice is the one line to say when GitHub has not been
// reached for more than GitHubUnreachableWarnDays, "" when there is nothing
// to say: it works, it has not failed, it has not been long, or the
// installation is air-gapped or has switched the daily check off.
func GitHubUnreachableNotice(now time.Time) string {
	githubMu.Lock()
	defer githubMu.Unlock()
	return githubNoticeAt(now)
}

func githubNoticeAt(now time.Time) string {
	if Airgapped() {
		return ""
	}
	// `system maintain update --disable-autocheck` sets the next check far ahead
	if Conf.GetTime(JoinKey(StateWord, "version_checked_on")).After(now.Add(365 * 24 * time.Hour)) {
		return ""
	}
	failing := Conf.GetTime(JoinKey(StateWord, GitHubFailingSinceKey))
	if failing.IsZero() {
		return ""
	}
	since := Conf.GetTime(JoinKey(StateWord, GitHubReachedKey))
	if since.IsZero() {
		since = failing // never reached: count from the first failure
	}
	if now.Sub(since) <= time.Duration(GitHubUnreachableWarnDays)*24*time.Hour {
		return ""
	}
	return ToSprintf("%s has not reached GitHub since %s, so it can't see updates or critical patches. Check the network, proxy or firewall, or mark the installation air-gapped (--airgap) if that is intended.", NameCLI, since.Format("2006-01-02"))
}
