package core

import (
	"bytes"
	"strings"
	"sync"
	"time"
)

// Progress is what a running change is doing, for whoever waits for it: the
// dashboard's server runs one change at a time, and shows this meanwhile.
type Progress struct {
	// Step is the part of the work it is on, "" between two of them.
	Step string
	// Done of Total is how far it got with a number of equal things, the
	// one in work included; Total is 0 when there is nothing to count.
	Done, Total int
	// Lines is the end of what its Docker commands printed, without secrets.
	Lines []string
	// LogsHint is set once a wait for the ELN has gone on long: where to
	// look at its log. Nil before that.
	LogsHint *LogsHint
	// LastOutput is when they last printed something; zero before that.
	LastOutput time.Time
}

// LogsHint says where to look when a start takes long: the instance and the
// service whose log to read, and the path under the dashboard's own address of that
// container in Dozzle ("" when Dozzle is not running).
type LogsHint struct {
	Instance   string
	Service    string
	DozzlePath string
}

// ProgressLogsHint tells whoever follows the change that the log of a service
// is worth a look.
func ProgressLogsHint(hint LogsHint) {
	progressMu.Lock()
	defer progressMu.Unlock()
	if progress != nil {
		progress.LogsHint = &hint
	}
}

var (
	progressMu sync.Mutex
	progress   *Progress // nil while nobody follows
)

// ProgressBegin starts following the change that runs now, and returns the
// function that ends it.
func ProgressBegin() func() {
	progressMu.Lock()
	defer progressMu.Unlock()
	mine := &Progress{}
	progress = mine
	return func() {
		progressMu.Lock()
		defer progressMu.Unlock()
		if progress == mine {
			progress = nil
		}
	}
}

// CurrentProgress is a copy of it, empty while nobody follows.
func CurrentProgress() Progress {
	progressMu.Lock()
	defer progressMu.Unlock()
	if progress == nil {
		return Progress{}
	}
	p := *progress
	p.Lines = append([]string{}, progress.Lines...)
	if progress.LogsHint != nil {
		hint := *progress.LogsHint
		p.LogsHint = &hint
	}
	return p
}

func progressFollowed() bool {
	progressMu.Lock()
	defer progressMu.Unlock()
	return progress != nil
}

// ProgressStep names the step that starts now, and returns the function that
// goes back to the one around it.
func ProgressStep(text string) func() {
	progressMu.Lock()
	defer progressMu.Unlock()
	if progress == nil {
		return func() {}
	}
	mine, before := progress, progress.Step
	mine.Step = text
	return func() {
		progressMu.Lock()
		defer progressMu.Unlock()
		mine.Step = before
	}
}

// ProgressCount says that the work on thing n (from 1) of total starts:
// doing is the work ("Removing image"), name the thing. It is a message too.
// n above total ends the counting.
func ProgressCount(doing string, n, total int, name string) {
	switch {
	case n > total:
	case total > 1:
		LogInfo("%s %d of %d: %s", doing, n, total, name)
	default:
		LogInfo("%s %s", doing, name)
	}
	progressMu.Lock()
	defer progressMu.Unlock()
	if progress == nil {
		return
	}
	if n > total {
		progress.Step, progress.Done, progress.Total = "", 0, 0
		return
	}
	progress.Step, progress.Done, progress.Total = doing+" "+name, n, total
}

// stepWords say in plain words what a step with such a name does. The log
// keeps the names.
var stepWords = []struct{ name, words string }{
	{"compose up", "Starting the containers"},
	{"pull", "Downloading the images"},
	{"save parcel images", "Writing the images into the parcel"},
	{"load parcel images", "Loading the images of the parcel"},
	{"compose up ", "Starting "},
	{"pull ", "Downloading "},
	{"wait for ", "Waiting for "},
}

// stepText is the name of a TimeStep for a person.
func stepText(name string) string {
	for _, w := range stepWords {
		if name == w.name {
			return w.words
		}
		if rest, ok := strings.CutPrefix(name, w.name); ok && strings.HasSuffix(w.name, " ") {
			return w.words + rest
		}
	}
	if name == "" {
		return ""
	}
	return strings.ToUpper(name[:1]) + name[1:]
}

// progressLines takes the output of a command into the progress, line by
// line. A carriage return ends a line too: that is how a bar is redrawn.
type progressLines struct {
	mu   sync.Mutex
	rest []byte
}

func (w *progressLines) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.rest = append(w.rest, p...)
	for {
		i := bytes.IndexAny(w.rest, "\r\n")
		if i < 0 {
			break
		}
		addProgressLine(w.rest[:i])
		w.rest = w.rest[i+1:]
	}
	if len(w.rest) > ProgressLineBytes { // output without lines is not kept whole
		addProgressLine(w.rest)
		w.rest = nil
	}
	return len(p), nil
}

func addProgressLine(line []byte) {
	text := strings.TrimSpace(strings.ToValidUTF8(string(line), ""))
	if text == "" {
		return
	}
	text = RedactSecrets(text)
	if r := []rune(text); len(r) > ProgressLineBytes {
		text = string(r[:ProgressLineBytes]) + "…"
	}
	progressMu.Lock()
	defer progressMu.Unlock()
	if progress == nil {
		return
	}
	progress.LastOutput = time.Now()
	progress.Lines = append(progress.Lines, text)
	if extra := len(progress.Lines) - ProgressLinesKept; extra > 0 {
		progress.Lines = append([]string{}, progress.Lines[extra:]...)
	}
}
