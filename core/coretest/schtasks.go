package coretest

import (
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/Chemotion/chemOrc/core"
)

// FakeSchtasks stands in for the Windows Task Scheduler: the scheduler of
// core.Sched is the schtasks one for the test, and the schtasks.exe it
// runs (through core.ExecCommand) is this recording fake. It keeps the
// tasks /Create makes (name -> the arguments of the call, and the XML file
// it was given, read while the call runs, as the real one does), lists them
// like `/Query /FO CSV /NH`, answers `/Query /XML` with XML[name] or else
// the XML the task was made from, and records every call.
type FakeSchtasks struct {
	Calls   [][]string
	Tasks   map[string][]string
	Created map[string]string // the XML of each task, decoded from its UTF-16 file
	XML     map[string]string // overrides what /Query /XML answers
}

// UseFakeSchtasks makes a test schedule through the schtasks scheduler
// against a FakeSchtasks; both are put back at the end of the test.
func UseFakeSchtasks(t *testing.T) *FakeSchtasks {
	t.Helper()
	f := &FakeSchtasks{Tasks: map[string][]string{}, Created: map[string]string{}, XML: map[string]string{}}
	orig := core.ExecCommand
	core.ExecCommand = func(_ io.Reader, name string, args ...string) ([]byte, error) {
		if name != core.SchtasksBinary {
			t.Fatalf("ran %s, want %s", name, core.SchtasksBinary)
		}
		f.Calls = append(f.Calls, args)
		switch args[0] {
		case "/Create":
			task := args[slices.Index(args, "/TN")+1]
			if slices.Contains(args, "/TR") {
				t.Errorf("task %s made with /TR, which is limited to 261 characters: %v", task, args)
			}
			doc, err := os.ReadFile(args[slices.Index(args, "/XML")+1])
			if err != nil {
				t.Fatalf("the XML file of %s: %v", task, err)
			}
			f.Tasks[task] = args
			f.Created[task] = decodeUTF16LE(t, doc)
		case "/Delete":
			delete(f.Tasks, args[slices.Index(args, "/TN")+1])
			delete(f.Created, args[slices.Index(args, "/TN")+1])
		case "/Query":
			if slices.Contains(args, "/XML") {
				task := args[slices.Index(args, "/TN")+1]
				if doc, ok := f.XML[task]; ok {
					return []byte(doc), nil
				}
				return []byte(f.Created[task]), nil
			}
			var out strings.Builder
			out.WriteString("\"\\Microsoft\\Windows\\Defrag\\ScheduledDefrag\",\"N/A\",\"Ready\"\r\n")
			for _, name := range f.Names() {
				fmt.Fprintf(&out, "\"%s\",\"2026-12-10 02:00:00\",\"Ready\"\r\n", name)
			}
			return []byte(out.String()), nil
		}
		return nil, nil
	}
	t.Cleanup(func() { core.ExecCommand = orig })
	t.Cleanup(core.SetSchedulerForTest(core.NewSchtasksScheduler()))
	return f
}

// Names are the names of the tasks, sorted.
func (f *FakeSchtasks) Names() []string {
	var names []string
	for name := range f.Tasks {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// Action is the command line of the task's action: its command and its
// arguments, as the XML holds them.
func (f *FakeSchtasks) Action(name string) string {
	var doc struct {
		Command   string `xml:"Actions>Exec>Command"`
		Arguments string `xml:"Actions>Exec>Arguments"`
	}
	dec := xml.NewDecoder(strings.NewReader(f.Created[name]))
	dec.CharsetReader = func(_ string, in io.Reader) (io.Reader, error) { return in, nil }
	if err := dec.Decode(&doc); err != nil {
		return ""
	}
	return doc.Command + " " + doc.Arguments
}

// WorkingDirectory is the folder the task's action runs in.
func (f *FakeSchtasks) WorkingDirectory(name string) string {
	var doc struct {
		Dir string `xml:"Actions>Exec>WorkingDirectory"`
	}
	dec := xml.NewDecoder(strings.NewReader(f.Created[name]))
	dec.CharsetReader = func(_ string, in io.Reader) (io.Reader, error) { return in, nil }
	_ = dec.Decode(&doc)
	return doc.Dir
}

// When is the cron expression read back from the XML the task was made from.
func (f *FakeSchtasks) When(name string) string {
	cron, _ := core.CronFromTaskXML([]byte(f.Created[name]))
	return cron
}

func decodeUTF16LE(t *testing.T, b []byte) string {
	t.Helper()
	if len(b) < 2 || b[0] != 0xFF || b[1] != 0xFE || len(b)%2 != 0 {
		t.Fatalf("the task file is not UTF-16 LE with a byte order mark: % x", b[:min(len(b), 4)])
	}
	units := make([]uint16, 0, len(b)/2)
	for i := 2; i < len(b); i += 2 {
		units = append(units, uint16(b[i])|uint16(b[i+1])<<8)
	}
	return string(utf16.Decode(units))
}
