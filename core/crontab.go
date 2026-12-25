package core

import (
	"os/exec"
	"strings"
	"testing"
)

// ReadCrontab executes "crontab -l" to get current crontab list. Settable for unit tests.
var ReadCrontab = func() (string, error) {
	if testing.Testing() {
		// A test got here past the seam: it sees an empty crontab, never the
		// developer's own (whose content a test would then try to rewrite).
		return "", nil
	}
	out, err := exec.Command("crontab", "-l").CombinedOutput()
	if err != nil {
		if strings.Contains(strings.ToLower(string(out)), "no crontab") {
			return "", nil
		}
		return "", ToError("failed to read crontab: %s (%w)", string(out), err)
	}
	return string(out), nil
}

// WriteCrontab writes updated content back using "crontab -". Settable for unit tests.
var WriteCrontab = func(content string) error {
	content = strings.TrimSpace(content)
	if content != "" {
		content += "\n"
	}
	if DryRun() {
		LogInfo("[DRY-RUN] Would write the following crontab content:\n%s", content)
		return nil
	}
	return InstallCrontab(content)
}

// InstallCrontab replaces the crontab with content ("crontab -"): what
// WriteCrontab runs once its dry-run check let the write through. A test
// that wants that check to run for real fakes this instead of WriteCrontab.
var InstallCrontab = func(content string) error {
	if testing.Testing() {
		// A test got here past the seam: it would change the developer's
		// own crontab (the start of every run installs a daily job).
		panic("a test wrote the real crontab; stub core.WriteCrontab (SetCrontabMocksForTest)")
	}
	cmd := exec.Command("crontab", "-")
	cmd.Stdin = strings.NewReader(content)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return ToError("failed to write crontab: %s (%w)", string(out), err)
	}
	return nil
}

// SetCrontabMocksForTest allows other packages (like api) to mock crontab read/write.
func SetCrontabMocksForTest(read func() (string, error), write func(string) error) func() {
	origRead := ReadCrontab
	origWrite := WriteCrontab
	ReadCrontab = read
	WriteCrontab = write
	return func() {
		ReadCrontab = origRead
		WriteCrontab = origWrite
	}
}

// ParseCronFromCrontab returns the cron expression of the managed block for
// jobType and instanceName in crontabContent, and whether the block exists.
func ParseCronFromCrontab(crontabContent, instanceName, jobType string) (cronExpr string, enabled bool) {
	lines := strings.Split(crontabContent, "\n")
	startTag := ToSprintf("# BEGIN CHEMORC %s FOR %s", jobType, instanceName)
	endTag := ToSprintf("# END CHEMORC %s FOR %s", jobType, instanceName)

	inBlock := false
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == startTag {
			inBlock = true
			enabled = true
			continue
		}
		if line == endTag {
			break
		}
		if inBlock {
			if strings.HasPrefix(line, "#") {
				continue
			}
			parts := strings.Fields(line)
			if len(parts) >= 5 {
				cronExpr = strings.Join(parts[:5], " ")
			}
		}
	}
	return
}

// BuildCronBlock renders the managed crontab block for one instance and job.
func BuildCronBlock(instanceName, jobType, cronExpr, command string) string {
	return ToSprintf(
		"# ==========================================\n"+
			"# CHEMORC MANAGED %s SCHEDULE: %s\n"+
			"# DO NOT EDIT THIS BLOCK DIRECTLY.\n"+
			"# ==========================================\n"+
			"# BEGIN CHEMORC %s FOR %s\n"+
			"%s %s\n"+
			"# END CHEMORC %s FOR %s\n",
		jobType, instanceName, jobType, instanceName, cronExpr, command, jobType, instanceName,
	)
}

// UpdateCrontabContent replaces (or, for an empty newBlock, removes) the managed
// block for jobType and instanceName in crontabContent. A block whose END
// line is missing loses only what is recognisably chemOrc's (its BEGIN line
// and the lines that run chemOrc in the folder dir); every other line stays.
func UpdateCrontabContent(crontabContent, instanceName, jobType string, newBlock, dir string) string {
	lines := strings.Split(crontabContent, "\n")
	startTag := ToSprintf("# BEGIN CHEMORC %s FOR %s", jobType, instanceName)
	endTag := ToSprintf("# END CHEMORC %s FOR %s", jobType, instanceName)
	headerMarker := ToSprintf("# CHEMORC MANAGED %s SCHEDULE: %s", jobType, instanceName)

	var newLines []string
	inBlock := false
	inserted := false
	// after a BEGIN line without END: what follows is dropped only while it
	// is a job line of chemOrc in this folder
	orphan := false
	jobMarker := "cd " + strings.ReplaceAll(ShellQuoteArg(absWorkFolder(dir)), "%", `\%`) + " && "
	ownsLine := func(line string) bool {
		return dir != "" && strings.Contains(line, jobMarker) && strings.Contains(line, InvokedByEnv+"="+IfaceCron)
	}

	// Skip header marker lines when rebuilding to avoid duplicate headers
	skipLines := 0

	for i := range lines {
		if skipLines > 0 {
			skipLines--
			continue
		}

		line := lines[i]
		trimmed := strings.TrimSpace(line)

		// Look ahead to check if this is the start of a header block we manage
		if trimmed == "# ==========================================" && i+1 < len(lines) && strings.TrimSpace(lines[i+1]) == headerMarker {
			// Skip the 4 header lines: separator, marker, do not edit warning, separator
			skipLines = 3
			continue
		}

		if orphan {
			if ownsLine(line) {
				continue
			}
			orphan = false
		}

		if trimmed == startTag {
			if !endsBlock(lines[i+1:], startTag, endTag) {
				orphan = true
			} else {
				inBlock = true
			}
			if newBlock != "" && !inserted {
				newLines = append(newLines, strings.TrimSuffix(newBlock, "\n"))
				inserted = true
			}
			continue
		}
		if trimmed == endTag {
			inBlock = false
			continue
		}
		if !inBlock {
			newLines = append(newLines, line)
		}
	}

	if newBlock != "" && !inserted {
		if len(newLines) > 0 && newLines[len(newLines)-1] != "" {
			newLines = append(newLines, "")
		}
		newLines = append(newLines, strings.TrimSuffix(newBlock, "\n"))
	}

	// Clean up any double empty lines that might result from removals
	var cleanedLines []string
	lastEmpty := false
	for _, l := range newLines {
		if strings.TrimSpace(l) == "" {
			if !lastEmpty {
				cleanedLines = append(cleanedLines, "")
				lastEmpty = true
			}
		} else {
			cleanedLines = append(cleanedLines, l)
			lastEmpty = false
		}
	}

	return strings.Join(cleanedLines, "\n")
}

// endsBlock reports whether the block that was opened before lines is closed:
// its end tag comes, and before the block is opened a second time.
func endsBlock(lines []string, startTag, endTag string) bool {
	for _, line := range lines {
		switch strings.TrimSpace(line) {
		case endTag:
			return true
		case startTag:
			return false
		}
	}
	return false
}

// CronCommand renders an executable and its arguments for a crontab line:
// each value single-quoted (cron runs the line through /bin/sh -c), and every
// "%" escaped, since cron turns an unescaped "%" into a newline and passes the
// rest of the line as stdin.
func CronCommand(execPath string, args []string) string {
	parts := []string{InvokedByEnv + "=" + IfaceCron, ShellQuoteArg(execPath)}
	for _, arg := range args {
		parts = append(parts, ShellQuoteArg(arg))
	}
	return strings.ReplaceAll(strings.Join(parts, " "), "%", `\%`)
}

// InstanceCronJobs are the managed crontab blocks kept per instance (the
// backup schedule: engine/backup/schedule.go).
var InstanceCronJobs = []string{
	ScheduleJobName(ScheduleJobSnapshot), ScheduleJobName(ScheduleJobArchive),
	ScheduleJobName(ScheduleJobPrune), ScheduleJobName(ScheduleJobPruneSnapshotRemote),
	ScheduleJobName(ScheduleJobPruneArchiveLocal), ScheduleJobName(ScheduleJobPruneArchiveRemote),
}

// RemoveInstanceCronJobs removes the scheduled jobs of the instance whose
// internal name is name: a removed instance must leave no scheduled job
// behind. A no-op in a dry run (which only says so).
func RemoveInstanceCronJobs(name string) error {
	if name == "" || !Sched.Supported() {
		return nil
	}
	if DryRun() {
		LogInfo("[DRY-RUN] would remove the scheduled jobs of %s", name)
		return nil
	}
	if err := Sched.RemoveOwner(name); err != nil {
		return err
	}
	LogDebug("Removed the scheduled jobs of %s, if it had any.", name)
	return nil
}

// RemoveCronJobsInFolder removes every scheduled job that runs in dir,
// whatever its type or owner name: an uninstall leaves no job of this work
// folder behind, also ones written by an older chemOrc. It returns how many
// it removed.
func RemoveCronJobsInFolder(dir string) (int, error) {
	if dir == "" || !Sched.Supported() {
		return 0, nil
	}
	if DryRun() {
		LogInfo("[DRY-RUN] would remove the scheduled jobs of %s", dir)
		return 0, nil
	}
	removed, err := Sched.RemoveFolder(dir)
	if err != nil {
		return 0, err
	}
	if removed > 0 {
		LogInfo("Removed %d scheduled job(s) of %s.", removed, dir)
	}
	return removed, nil
}

// dropCronBlocksRunningIn is RemoveCronJobsInFolder on text: each managed
// block (BEGIN … END, with the four header lines BuildCronBlock writes before
// it) whose lines `cd` into dir is left out.
func dropCronBlocksRunningIn(content, dir string) (string, int) {
	marker := "cd " + strings.ReplaceAll(ShellQuoteArg(dir), "%", `\%`) + " && "
	lines := strings.Split(content, "\n")
	drop := make([]bool, len(lines))
	removed := 0
	for i := 0; i < len(lines); i++ {
		if !strings.HasPrefix(lines[i], "# BEGIN CHEMORC ") {
			continue
		}
		end := i
		for end++; end < len(lines) && !strings.HasPrefix(lines[end], "# END CHEMORC ") && !strings.HasPrefix(lines[end], "# BEGIN CHEMORC "); {
			end++
		}
		if end == len(lines) || strings.HasPrefix(lines[end], "# BEGIN CHEMORC ") {
			// an unterminated block is left alone, with what follows it: the
			// next block's end is not its own
			i = end - 1
			continue
		}
		inFolder := false
		for j := i + 1; j < end; j++ {
			if strings.Contains(lines[j], marker) {
				inFolder = true
			}
		}
		if inFolder {
			removed++
			start := i
			if i >= 4 && strings.HasPrefix(lines[i-3], "# CHEMORC MANAGED ") && strings.HasPrefix(lines[i-4], "# ====") {
				start = i - 4
			}
			for j := start; j <= end; j++ {
				drop[j] = true
			}
		}
		i = end
	}
	var kept []string
	for i, line := range lines {
		if !drop[i] {
			kept = append(kept, line)
		}
	}
	return strings.Join(kept, "\n"), removed
}
