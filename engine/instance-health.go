package engine

import (
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/Chemotion/chemOrc/engine/compose"
)

// InstanceHealth is what the status says beside "Up": whether every service
// runs, what the ELN's background jobs do, and whether the disk holds.
type InstanceHealth struct {
	// Up is false for an instance that is off: only the disk is looked at.
	Up bool `json:"up"`
	// Running and Services count the services that run and that should.
	Running  int `json:"running"`
	Services int `json:"services"`
	// Jobs is nil when they could not be read, or the instance is off.
	Jobs *JobQueue `json:"jobs,omitempty"`
	// Users is nil when they could not be counted, or the instance is off.
	Users *UserCounts `json:"users,omitempty"`
	// Problems are the findings, the most telling first.
	Problems []HealthProblem `json:"problems"`
}

// HealthProblem is one finding in words.
type HealthProblem struct {
	// Service is the service it is about, "" for the jobs and the disk.
	Service string `json:"service,omitempty"`
	Text    string `json:"text"`
}

// JobQueue is the ELN's queue of background jobs (its table delayed_jobs):
// imports, exports, mails, data collection and the regular look-ups.
type JobQueue struct {
	// Waiting counts the jobs that are due and not yet taken by the worker;
	// WaitingSeconds is how long the oldest of them waits.
	Waiting        int   `json:"waiting"`
	WaitingSeconds int64 `json:"waitingSeconds"`
	Running        int   `json:"running"`
	// Lost are jobs held for longer than a job may run.
	Lost []JobInfo `json:"lost,omitempty"`
	// Failing are jobs whose last try failed. The ELN tries again, with
	// growing pauses, and deletes a job after its last try.
	FailingCount int       `json:"failingCount"`
	Failing      []JobInfo `json:"failing,omitempty"`
}

// UserCounts are the people and admins of an instance, without the deleted
// ones: how many there are, and how many signed in within the last Months.
type UserCounts struct {
	Active int `json:"active"`
	Total  int `json:"total"`
	Months int `json:"months"`
}

// JobInfo is one background job.
type JobInfo struct {
	Name     string `json:"name"`
	Seconds  int64  `json:"seconds,omitempty"`
	Attempts int    `json:"attempts,omitempty"`
	// NextTrySeconds is the time to the next try, below 0 when it is due.
	NextTrySeconds int64  `json:"nextTrySeconds,omitempty"`
	Error          string `json:"error,omitempty"`
}

// jobsQuery reads the queue without the arguments of the jobs, which can
// hold personal data. The table's times are UTC without a zone.
var jobsQuery = core.ToSprintf(`WITH j AS (SELECT attempts, failed_at, locked_at, coalesce(last_error, '') AS last_error,
coalesce(substring(handler from 'job_class: ([A-Za-z0-9_:]+)'), substring(handler from 'method_name: :?([A-Za-z0-9_?!]+)'), 'a job') AS name,
extract(epoch FROM (now() at time zone 'utc') - run_at)::bigint AS due, extract(epoch FROM (now() at time zone 'utc') - locked_at)::bigint AS held FROM delayed_jobs)
SELECT json_build_object(
'waiting', (SELECT count(*) FROM j WHERE locked_at IS NULL AND failed_at IS NULL AND attempts = 0 AND due >= 0),
'waitingSeconds', (SELECT coalesce(max(due), 0) FROM j WHERE locked_at IS NULL AND failed_at IS NULL AND attempts = 0 AND due >= 0),
'running', (SELECT count(*) FROM j WHERE held <= %[1]d),
'lost', (SELECT coalesce(json_agg(json_build_object('name', name, 'seconds', held)), '[]'::json) FROM (SELECT * FROM j WHERE held > %[1]d ORDER BY held DESC LIMIT %[2]d) l),
'failingCount', (SELECT count(*) FROM j WHERE attempts > 0 AND locked_at IS NULL),
'failing', (SELECT coalesce(json_agg(json_build_object('name', name, 'attempts', attempts, 'nextTrySeconds', -due, 'error', left(split_part(last_error, E'\n', 1), 300))), '[]'::json)
 FROM (SELECT * FROM j WHERE attempts > 0 AND locked_at IS NULL ORDER BY attempts DESC LIMIT %[2]d) f))`,
	int(core.JobRunLimit.Seconds()), core.JobsListed)

// usersQuery counts the same users as telemetryUsersScript, without starting
// Rails: a page may ask it of every instance each minute.
var usersQuery = core.ToSprintf(`SELECT json_build_object('total', count(*), 'active', count(*) FILTER (
WHERE greatest(current_sign_in_at, last_sign_in_at) > (now() at time zone 'utc') - interval '%[1]d months'), 'months', %[1]d)
FROM users WHERE deleted_at IS NULL AND type IN ('Person', 'Admin')`, core.ActiveUserMonths)

// quotedText and mailAddress are the parts of an error message that can name
// a person: the value a program complains about, and an address.
var (
	quotedText  = regexp.MustCompile(`"[^"]*"|'[^']*'|\x60[^\x60]*\x60|“[^”]*”`)
	mailAddress = regexp.MustCompile(`[^\s<>@:,;()]+@[^\s<>@:,;()]+`)
)

// jobErrorText is the error of a job without what can name a person and
// without secrets: it goes to the screen, the log and the dashboard.
func jobErrorText(text string) string {
	text = quotedText.ReplaceAllString(strings.TrimSpace(text), "…")
	return core.RedactText(mailAddress.ReplaceAllString(text, "…"))
}

// readJobQueue asks the instance's database for the state of the jobs.
func readJobQueue(givenName string) (*JobQueue, error) {
	var q JobQueue
	if err := askDatabase(givenName, jobsQuery, &q); err != nil {
		return nil, core.ToError("could not read the background jobs of %s: %w", givenName, err)
	}
	for i := range q.Failing {
		q.Failing[i].Error = jobErrorText(q.Failing[i].Error)
	}
	return &q, nil
}

// readUserCounts asks the instance's database how many users there are.
func readUserCounts(givenName string) (*UserCounts, error) {
	var u UserCounts
	if err := askDatabase(givenName, usersQuery, &u); err != nil {
		return nil, core.ToError("could not count the users of %s: %w", givenName, err)
	}
	return &u, nil
}

// askDatabase runs a query that only reads and answers with one JSON object.
func askDatabase(givenName, query string, into any) error {
	out, err := core.ExecCommandDir(instanceComposeDir(givenName), nil, core.Virtualizer, "compose", "exec", "-T", core.ServiceDB,
		"psql", "-X", "-U", "postgres", "-d", core.ElnDatabaseName, "-v", "ON_ERROR_STOP=1", "-tA", "-c", query)
	if err != nil {
		return err
	}
	return json.Unmarshal([]byte(strings.TrimSpace(string(out))), into)
}

// instanceComposeDir is the folder of the instance's compose files.
func instanceComposeDir(givenName string) string {
	return core.WorkPath(core.InstancesWord, core.GetInternalName(givenName))
}

// containerState is what `docker inspect` says of a container.
type containerState struct {
	Service, Status, Health string
	OneOff, OutOfMemory     bool
	ExitCode, Restarts      int
	Started                 time.Time
}

const containerStateFormat = `{{index .Config.Labels "` + core.LabelComposeService + `"}}|{{index .Config.Labels "com.docker.compose.oneoff"}}|{{.State.Status}}|` +
	`{{if .State.Health}}{{.State.Health.Status}}{{end}}|{{.State.OOMKilled}}|{{.State.ExitCode}}|{{.RestartCount}}|{{.State.StartedAt}}`

// readContainerStates inspects the containers of the instance; those of
// one-off commands are left out.
func readContainerStates(givenName string) ([]containerState, error) {
	containers, err := core.ServiceContainers(givenName, false)
	if err != nil || len(containers) == 0 {
		return nil, err
	}
	args := []string{"inspect", "--format", containerStateFormat}
	for _, c := range containers {
		args = append(args, c.ID)
	}
	out, err := core.ExecCommand(nil, core.Virtualizer, args...)
	if err != nil {
		return nil, err
	}
	var states []containerState
	for line := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
		f := strings.Split(strings.TrimSpace(line), "|")
		if len(f) != 8 || strings.EqualFold(f[1], "true") {
			continue
		}
		c := containerState{Service: f[0], Status: f[2], Health: f[3], OutOfMemory: f[4] == "true"}
		c.ExitCode, _ = strconv.Atoi(f[5])
		c.Restarts, _ = strconv.Atoi(f[6])
		c.Started, _ = time.Parse(time.RFC3339Nano, f[7])
		states = append(states, c)
	}
	return states, nil
}

// withoutService is what doesn't work while service is not running, as the
// end of a sentence; "" when nothing is known.
func withoutService(service string) string {
	if service == core.ServiceWorker {
		return ": imports, exports, mails and data collection wait until it runs"
	}
	if stops := core.ServiceStops(service); stops != "" {
		return ": " + stops
	}
	return ""
}

// unusedContainer says whether a container is one the ELN does not use,
// because it gets the service elsewhere or not at all.
func unusedContainer(service string, services []compose.ServiceStatus) bool {
	return slices.ContainsFunc(services, func(s compose.ServiceStatus) bool {
		return s.Unused && slices.Contains(compose.CompanionsOf(s.Name), service)
	})
}

// probeService is compose.ProbeService; tests replace it.
var probeService = compose.ProbeService

// elsewhereProblems asks the other servers the ELN gets services from, all at
// once, and says which don't answer as they should.
func elsewhereProblems(givenName string, services []compose.ServiceStatus) []HealthProblem {
	results := make([]compose.ServiceCheck, len(services))
	var wg sync.WaitGroup
	for i, s := range services {
		if s.Source == core.ServiceElsewhere {
			wg.Go(func() { results[i] = probeService(givenName, s.Name, s.Address) })
		}
	}
	wg.Wait()
	var found []HealthProblem
	for i, s := range services {
		if results[i].State == compose.CheckFails {
			found = append(found, HealthProblem{Service: s.Name, Text: core.ToSprintf("%s, which the ELN gets from another server, does not work: %s%s", s.Name, results[i].Text, withoutService(s.Name))})
		}
	}
	return found
}

// containerProblems says what is wrong with a container, nil for nothing.
// phase is what the container still does before its program runs (see
// compose.StartupPhase).
func containerProblems(c containerState, phase string, now time.Time) []HealthProblem {
	var found []HealthProblem
	add := func(format string, args ...any) {
		found = append(found, HealthProblem{Service: c.Service, Text: core.ToSprintf(format, args...)})
	}
	if c.OutOfMemory {
		add("%s ran out of memory, and the system ended one of its programs. Give the machine more memory, or raise the limit set for %s", c.Service, c.Service)
	}
	sinceStart := now.Sub(c.Started)
	switch {
	case c.Status == "restarting":
		add("%s stops again and again: Docker restarted it %s, the last exit code is %d%s", c.Service, times(c.Restarts), c.ExitCode, withoutService(c.Service))
	case c.Status == "running" && c.Restarts > 0 && sinceStart < core.RecentRestart:
		add("%s stopped on its own and Docker restarted it (%s so far, last %s ago)", c.Service, times(c.Restarts), shortAge(sinceStart))
	case c.Status == "running" && c.Health == "unhealthy" && phase == "":
		add("%s runs but doesn't answer its health check%s", c.Service, withoutService(c.Service))
	case c.Service == core.ServiceDBUpgrade:
		// it runs once at each start and ends
		if c.Status == "exited" && c.ExitCode != 0 {
			add("%s, which prepares the database, failed with exit code %d", c.Service, c.ExitCode)
		}
	case c.Status != "running":
		add("%s is not running (%s)%s", c.Service, c.Status, withoutService(c.Service))
	}
	return found
}

// jobProblems says what is wrong with the queue.
func jobProblems(q *JobQueue) []HealthProblem {
	var found []HealthProblem
	add := func(format string, args ...any) {
		found = append(found, HealthProblem{Text: core.ToSprintf(format, args...)})
	}
	if wait := time.Duration(q.WaitingSeconds) * time.Second; wait > core.JobWaitLimit {
		add("%s for the worker, the oldest for %s", countJobs(q.Waiting, "waits", "wait"), shortAge(wait))
	}
	for _, j := range q.Lost {
		add("The background job %s has been held for %s, longer than a job may run: its worker stopped. Another one takes it up", j.Name, shortAge(time.Duration(j.Seconds)*time.Second))
	}
	for _, j := range q.Failing {
		next := "it is due again now"
		if j.NextTrySeconds > 0 {
			next = "the next try is in " + shortAge(time.Duration(j.NextTrySeconds)*time.Second)
		}
		text := core.ToSprintf("The background job %s failed %s; %s", j.Name, times(j.Attempts), next)
		if j.Error != "" {
			text += ". Last error: " + j.Error
		}
		found = append(found, HealthProblem{Text: text})
	}
	if more := q.FailingCount - len(q.Failing); more > 0 {
		add("%s as well", countJobs(more, "fails", "fail"))
	}
	return found
}

func countJobs(n int, one, many string) string {
	if n == 1 {
		return "1 background job " + one
	}
	return core.ToSprintf("%d background jobs %s", n, many)
}

func times(n int) string {
	if n == 1 {
		return "once"
	}
	return core.ToSprintf("%d times", n)
}

// shortAge is a duration in its largest unit: "3 minutes".
func shortAge(d time.Duration) string {
	if d < time.Minute {
		return "less than a minute"
	}
	return backup.HumanAge(d)
}

// diskProblems looks at the free space where the database is (Docker's disk)
// and in the folder of the instances, which holds the backups.
func diskProblems(givenName string, up bool) []HealthProblem {
	var found []HealthProblem
	low := func(where string, free uint64) {
		found = append(found, HealthProblem{Text: core.ToSprintf("Only %s of disk space left %s: a full disk stops the database. Free some space (`%s system maintain cleanup`)", core.HumanBytes(free), where, core.CommandForCLI)})
	}
	dir := instanceComposeDir(givenName)
	onHost, errHost := core.FreeSpace(dir)
	if errHost != nil {
		core.LogDebugErr(errHost, "Could not tell the free space in %s", dir)
	} else if onHost < core.DiskLowBytes {
		low("in "+dir, onHost)
	}
	if !up {
		return found
	}
	out, err := core.ExecCommandDir(dir, nil, core.Virtualizer, "compose", "exec", "-T", core.ServiceDB, "df", "-Pk", "/var/lib/postgresql/data")
	if err != nil {
		core.LogDebugErr(err, "Could not tell the free space of the database of %s", givenName)
		return found
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	f := strings.Fields(lines[len(lines)-1])
	if len(f) < 4 {
		return found
	}
	if kb, err := strconv.ParseUint(f[3], 10, 64); err == nil && kb*1024 < core.DiskLowBytes && !(errHost == nil && onHost < core.DiskLowBytes && sameDisk(kb*1024, onHost)) {
		low("where Docker keeps the database", kb*1024)
	}
	return found
}

// sameDisk tells two looks at one disk, a moment apart, from two disks.
func sameDisk(a, b uint64) bool {
	const apart = 64 << 20
	return max(a, b)-min(a, b) < apart
}

// ReadInstanceHealth looks at the containers, the background jobs, the disk
// and the number of users of the instance. It only reads.
func ReadInstanceHealth(givenName string) (InstanceHealth, error) {
	h := InstanceHealth{Problems: []HealthProblem{}}
	if core.DryRun() {
		return h, nil
	}
	states, err := readContainerStates(givenName)
	if err != nil {
		return h, core.ToError("could not read the containers of %s: %w", givenName, err)
	}
	dbRuns := false
	seen := map[string]bool{}
	for _, c := range states {
		running := c.Status == "running"
		h.Up = h.Up || running || c.Status == "restarting"
		dbRuns = dbRuns || c.Service == core.ServiceDB && running
		seen[c.Service] = true
		if c.Service != core.ServiceDBUpgrade {
			h.Services++
			if running {
				h.Running++
			}
		}
	}
	if !h.Up {
		h.Problems = append(h.Problems, diskProblems(givenName, false)...)
		return h, nil
	}
	wanted, errWanted := compose.ListInstanceServices(givenName)
	if errWanted != nil {
		core.LogDebugErr(errWanted, "Could not tell the services %s should have", givenName)
	}
	h.Problems = append(h.Problems, elsewhereProblems(givenName, wanted)...)
	now := time.Now()
	for _, c := range states {
		if unusedContainer(c.Service, wanted) {
			continue // the ELN does not ask it
		}
		phase := ""
		if c.Health == "unhealthy" {
			phase = compose.StartupPhase(givenName, c.Service)
		}
		h.Problems = append(h.Problems, containerProblems(c, phase, now)...)
	}
	for _, s := range wanted {
		if s.Enabled && !s.Unused && !seen[s.Name] {
			h.Services++
			h.Problems = append(h.Problems, HealthProblem{Service: s.Name, Text: core.ToSprintf("%s is switched on but has no container%s. Restart the instance to bring it back", s.Name, withoutService(s.Name))})
		}
	}
	if dbRuns {
		if h.Jobs, err = readJobQueue(givenName); err != nil {
			core.LogDebugErr(err, "No background jobs of %s", givenName)
			h.Problems = append(h.Problems, HealthProblem{Text: "The background jobs could not be read. While the ELN starts for the first time, or migrates its database, this is normal"})
		} else {
			h.Problems = append(h.Problems, jobProblems(h.Jobs)...)
			// no problem of its own: the ELN runs without this count
			if h.Users, err = readUserCounts(givenName); err != nil {
				core.LogDebugErr(err, "No user counts of %s", givenName)
			}
		}
	}
	h.Problems = append(h.Problems, diskProblems(givenName, dbRuns)...)
	return h, nil
}

// Summary is the counts in a few words.
func (u *UserCounts) Summary() string {
	return core.ToSprintf("%d of %d active (signed in within the last %d months)", u.Active, u.Total, u.Months)
}

// Summary is the queue in a few words.
func (q *JobQueue) Summary() string {
	if q.Waiting == 0 && q.Running == 0 && q.FailingCount == 0 && len(q.Lost) == 0 {
		return "none waiting, none failing"
	}
	return core.ToSprintf("%d running, %d waiting, %d failing", q.Running, q.Waiting, q.FailingCount)
}
