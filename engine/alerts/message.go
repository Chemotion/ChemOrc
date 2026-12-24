package alerts

import (
	"time"

	"github.com/Chemotion/chemOrc/core"
)

// message is one alert. Text is what chat services show; the other fields
// are for programs that read the webhook. Nothing in it is a secret: the
// reason was redacted when the failure was remembered.
type message struct {
	Event    string `json:"event"` // job-failed, job-works, test
	Title    string `json:"title"`
	Text     string `json:"text"`
	Job      string `json:"job,omitempty"`
	Instance string `json:"instance,omitempty"`
	Time     string `json:"time"`
	Ref      string `json:"reference,omitempty"`
	Reason   string `json:"reason,omitempty"`
	Computer string `json:"computer"`
	Folder   string `json:"folder"`
}

func newMessage(event, title, text string) message {
	return message{Event: event, Title: core.NameCLI + ": " + title, Text: text, Time: time.Now().Format(time.RFC3339), Computer: computer(), Folder: core.WorkDir}
}

// of is " of <instance>" for a job of an instance.
func of(instance string) string {
	if instance == "" {
		return ""
	}
	return " of " + instance
}

func (m message) about(f core.CronFailure) message {
	m.Job, m.Instance = f.Job, f.Instance
	return m
}

func (m message) withWhere() message {
	m.Text += core.ToSprintf("\n\nComputer: %s\nFolder: %s", m.Computer, m.Folder)
	return m
}

func failedMessage(f core.CronFailure) message {
	m := newMessage("job-failed", core.ToSprintf("%s%s failed", f.Job, of(f.Instance)),
		core.CronFailureMessage(f)+core.ToSprintf(" If it keeps failing, you hear about it once a day.")).about(f)
	m.Ref, m.Reason, m.Time = f.Ref, f.Reason, f.Time
	return m.withWhere()
}

func worksMessage(f core.CronFailure) message {
	return newMessage("job-works", core.ToSprintf("%s%s works again", f.Job, of(f.Instance)),
		core.ToSprintf("The scheduled job `%s`%s works again.", f.Job, of(f.Instance))).about(f).withWhere()
}

func testMessage() message {
	return newMessage("test", "test alert", "This is a test: alerts about failed scheduled jobs reach you this way.").withWhere()
}
