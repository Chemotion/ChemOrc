package compose

import (
	"strings"
	"sync"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/dozzle"
)

// A start that waits for the ELN (WaitWhilePreparing, WaitWhileUnhealthyRunning)
// tells the user once, after core.ELNLogsHintAfter, to look at the log of the
// ELN. The clock runs from the first wait of the start, across both kinds.
var (
	waitClocks     = map[string]*waitClock{}
	waitClocksLock sync.Mutex
)

type waitClock struct {
	began, last time.Time
	told        bool
}

// waitClockGap is how long without a look ends a wait: a later one is
// another start, with a clock of its own.
const waitClockGap = 5 * time.Minute

// EndStartWait forgets the clock of the start of an instance.
func EndStartWait(givenName string) {
	waitClocksLock.Lock()
	defer waitClocksLock.Unlock()
	delete(waitClocks, givenName)
}

// dozzleLink says where the container shows in Dozzle: the address on this
// machine, and the path under the dashboard's own address. Both are "" when
// Dozzle does not run. A seam for tests.
var dozzleLink = func(container string) (direct, dashboard string) {
	if status, err := dozzle.Tool.Status(); err != nil || status != "Running" {
		return "", ""
	}
	url, err := dozzle.Tool.URL()
	if err != nil {
		return "", ""
	}
	return url + "container/" + container, core.DozzleBasePath + "/container/" + container
}

// LogsHintText is what the user is told, for the command line: the
// command that shows the log of the ELN, Dozzle's page of its container when
// there is one, and chemOrc's own log.
func LogsHintText(givenName, dozzleURL string) string {
	text := core.ToSprintf("The ELN of %s has been starting for %s. Have a look at its log: `%s instance check logs -i %s --service %s --follow`",
		givenName, core.ELNLogsHintAfter.Round(time.Minute), core.CommandForCLI, givenName, core.PrimaryService)
	if dozzleURL != "" {
		text += " or in Dozzle: " + dozzleURL
	}
	return text + ". chemOrc's own log is " + core.LogDisplayName + "."
}

// hintNow is the clock of the waits' hint; tests set their own.
var hintNow = time.Now

// hintLogs tells the user once, when the start has waited long enough for the
// ELN, where to look at its log.
func hintLogs(givenName string) {
	now := hintNow()
	waitClocksLock.Lock()
	c := waitClocks[givenName]
	if c == nil || now.Sub(c.last) > waitClockGap {
		c = &waitClock{began: now}
		waitClocks[givenName] = c
	}
	c.last = now
	due := !c.told && now.Sub(c.began) >= core.ELNLogsHintAfter
	if due {
		c.told = true
	}
	waitClocksLock.Unlock()
	if !due {
		return
	}
	var direct, dashboard string
	if container := serviceContainer(givenName, core.PrimaryService); container != "" {
		direct, dashboard = dozzleLink(strings.TrimSpace(container))
	}
	core.LogDecision(givenName, "tell the user to look at the log of the ELN").
		Str("waited", now.Sub(c.began).Round(time.Second).String()).Bool("dozzle", direct != "").Msg("The start has waited long for the ELN; telling where to look at its log")
	core.LogInfo("%s", LogsHintText(givenName, direct))
	core.ProgressLogsHint(core.LogsHint{Instance: givenName, Service: core.PrimaryService, DozzlePath: dashboard})
}
