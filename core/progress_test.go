package core

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestProgressFollowsStepsAndCounts(t *testing.T) {
	ProgressStep("nobody follows")()
	ProgressCount("Removing image", 1, 2, "a")
	if p := CurrentProgress(); p.Step != "" || p.Total != 0 {
		t.Errorf("without a follower: %+v", p)
	}

	end := ProgressBegin()
	outer := ProgressStep("Snapshot")
	timed := TimeStep("main", "pull some/image:1")
	if got := CurrentProgress().Step; got != "Downloading some/image:1" {
		t.Errorf("step %q", got)
	}
	timed(errors.New("no network"))
	if got := CurrentProgress().Step; got != "Snapshot" {
		t.Errorf("after the inner step: %q", got)
	}
	outer()
	ProgressCount("Removing image", 3, 12, "x")
	if p := CurrentProgress(); p.Step != "Removing image x" || p.Done != 3 || p.Total != 12 {
		t.Errorf("%+v", p)
	}
	ProgressCount("Removing image", 13, 12, "")
	if p := CurrentProgress(); p.Step != "" || p.Done != 0 || p.Total != 0 {
		t.Errorf("after the last: %+v", p)
	}
	end()
	if p := CurrentProgress(); p.Step != "" || p.Lines != nil {
		t.Errorf("after the end: %+v", p)
	}
}

func TestProgressKeepsTheEndOfTheOutput(t *testing.T) {
	defer ProgressBegin()()
	w := &progressLines{}
	for i := range ProgressLinesKept + 5 {
		fmt.Fprintf(w, "line %d\n", i)
	}
	fmt.Fprint(w, "half")
	lines := CurrentProgress().Lines
	if len(lines) != ProgressLinesKept || lines[len(lines)-1] != fmt.Sprintf("line %d", ProgressLinesKept+4) {
		t.Errorf("%d lines, the last %q", len(lines), lines[len(lines)-1])
	}
	fmt.Fprint(w, " done\rPASSWORD=geheim\r\n\n")
	lines = CurrentProgress().Lines
	if got := lines[len(lines)-2:]; got[0] != "half done" || strings.Contains(got[1], "geheim") {
		t.Errorf("%q", got)
	}
	fmt.Fprint(w, strings.Repeat("ü", 3*ProgressLineBytes))
	if got := CurrentProgress(); len([]rune(got.Lines[len(got.Lines)-1])) > ProgressLineBytes+1 || got.LastOutput.IsZero() {
		t.Errorf("a line without an end: %d", len(got.Lines[len(got.Lines)-1]))
	}
}

func TestStepText(t *testing.T) {
	for name, want := range map[string]string{
		"pull": "Downloading the images", "pull a:1": "Downloading a:1", "compose up": "Starting the containers",
		"compose up eln worker": "Starting eln worker", "wait for the instance to answer": "Waiting for the instance to answer",
		"database dump": "Database dump", "": "",
	} {
		if got := stepText(name); got != want {
			t.Errorf("%q: %q, want %q", name, got, want)
		}
	}
}
