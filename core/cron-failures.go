package core

import (
	"encoding/json"
	"io"
	"os"
	"slices"
	"strings"
	"time"
)

// A scheduled job (cron) that fails is remembered in CronFailuresFilename, a
// private (0600) file in the work folder, not in chem_orc.yml: that can't be
// written while the dashboard holds its lock. The next interactive CLI run
// says so once, the dashboard through its API; either clears it. A job that
// later succeeds clears its own entry. Uninstall removes the file.

// CronFailure is a scheduled job that failed: which job (the command path,
// e.g. "instance backup snapshot"), for which instance ("" for the
// installation's own jobs), when, the reference that finds its lines in
// chem_orc.log, and why (redacted, shortened).
type CronFailure struct {
	Job      string `json:"job"`
	Instance string `json:"instance,omitempty"`
	Time     string `json:"time"`
	Ref      string `json:"ref"`
	Reason   string `json:"reason"`
	// Alerted is when an alert about it was last delivered (engine/alerts),
	// "" if none was; it stays while the job keeps failing.
	Alerted string `json:"alerted,omitempty"`
}

// cronFailureReasonMax bounds the reason kept: the log has the rest.
const cronFailureReasonMax = 300

// CronFailuresPath is the file's path in the work folder.
func CronFailuresPath() string { return WorkPath(CronFailuresFilename) }

// withCronFailures runs change on the remembered failures under a lock on
// the file (cron jobs of several instances can end at once) and writes
// back what it returns. create says whether a missing file is made.
func withCronFailures(create bool, change func([]CronFailure) []CronFailure) ([]CronFailure, error) {
	if DryRun() {
		return nil, nil
	}
	flags := os.O_RDWR
	if create {
		flags |= os.O_CREATE
	}
	file, err := os.OpenFile(CronFailuresPath(), flags, PrivateFileMode)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer file.Close()
	if err := LockFileBlocking(file); err != nil {
		return nil, err
	}
	defer func() { _ = UnlockFile(file) }()
	_ = file.Chmod(PrivateFileMode) // an older file keeps its mode on open
	content, err := io.ReadAll(file)
	if err != nil {
		return nil, err
	}
	var failures []CronFailure
	if strings.TrimSpace(string(content)) != "" {
		if err := json.Unmarshal(content, &failures); err != nil {
			LogDebugErr(err, "%s is unreadable; starting it again", CronFailuresFilename)
			failures = nil
		}
	}
	before := failures
	after := change(append([]CronFailure(nil), failures...))
	if len(after) == len(before) && !create {
		return before, nil // nothing changed
	}
	out := []byte{}
	if len(after) > 0 {
		if out, err = json.MarshalIndent(after, "", "  "); err != nil {
			return nil, err
		}
	}
	if err := file.Truncate(0); err != nil {
		return nil, err
	}
	if _, err := file.WriteAt(out, 0); err != nil {
		return nil, err
	}
	return before, nil
}

// RecordCronFailure remembers that job failed for instance with err,
// replacing an earlier failure of the same job.
func RecordCronFailure(job, instance, ref string, err error) error {
	_, errRecord := RecordedCronFailure(job, instance, ref, err)
	return errRecord
}

// RecordedCronFailure is RecordCronFailure, and returns what is remembered.
func RecordedCronFailure(job, instance, ref string, err error) (CronFailure, error) {
	reason := ""
	if err != nil {
		reason = RedactSecrets(err.Error())
	}
	if len(reason) > cronFailureReasonMax {
		reason = strings.ToValidUTF8(reason[:cronFailureReasonMax], "") + "…"
	}
	failure := CronFailure{Job: job, Instance: instance, Time: time.Now().Format(time.RFC3339), Ref: ref, Reason: reason}
	_, errWrite := withCronFailures(true, func(failures []CronFailure) []CronFailure {
		if i := slices.IndexFunc(failures, func(f CronFailure) bool { return f.Job == job && f.Instance == instance }); i >= 0 {
			failure.Alerted = failures[i].Alerted
		}
		return append(withoutCronFailure(failures, job, instance), failure)
	})
	return failure, errWrite
}

// MarkCronFailureAlerted remembers that an alert about the failure of job for
// instance was delivered at at. A failure that was shown and forgotten
// meanwhile stays forgotten.
func MarkCronFailureAlerted(job, instance string, at time.Time) error {
	_, err := withCronFailures(true, func(failures []CronFailure) []CronFailure {
		for i := range failures {
			if failures[i].Job == job && failures[i].Instance == instance {
				failures[i].Alerted = at.Format(time.RFC3339)
			}
		}
		return failures
	})
	return err
}

// ClearCronFailure forgets the failure of job for instance (it succeeded).
func ClearCronFailure(job, instance string) error {
	_, err := withCronFailures(false, func(failures []CronFailure) []CronFailure {
		return withoutCronFailure(failures, job, instance)
	})
	return err
}

// CronFailures are the failures remembered, oldest first.
func CronFailures() ([]CronFailure, error) {
	return withCronFailures(false, func(failures []CronFailure) []CronFailure { return failures })
}

// TakeCronFailures returns the failures remembered and forgets them: they
// have been shown.
func TakeCronFailures() ([]CronFailure, error) {
	return withCronFailures(false, func([]CronFailure) []CronFailure { return nil })
}

func withoutCronFailure(failures []CronFailure, job, instance string) []CronFailure {
	kept := failures[:0]
	for _, f := range failures {
		if f.Job != job || f.Instance != instance {
			kept = append(kept, f)
		}
	}
	return kept
}

// CronFailureMessage is how a failure is told to the user.
func CronFailureMessage(f CronFailure) string {
	what := "The scheduled job `" + f.Job + "`"
	if f.Instance != "" {
		what += " of " + f.Instance
	}
	when := f.Time
	if t, err := time.Parse(time.RFC3339, f.Time); err == nil {
		when = t.Format("2006-01-02 15:04")
	}
	return ToSprintf("%s failed at %s (reference %s): %s. Details in %s.", what, when, f.Ref, f.Reason, LogDisplayName)
}
