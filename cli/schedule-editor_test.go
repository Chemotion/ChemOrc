package cli

import (
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/engine/backup"
)

// answeringPrompter answers a String question from a list, as a person who
// is asked again until the validator accepts: it records what was refused.
type answeringPrompter struct {
	stubPrompter
	answers  []string
	rejected *[]string
}

func (p answeringPrompter) String(_ string, validate func(string) error, _ ...string) (string, error) {
	for _, a := range p.answers {
		if validate == nil || validate(a) == nil {
			return a, nil
		}
		*p.rejected = append(*p.rejected, a)
	}
	return "", nil
}

// The interactive schedule editor offers each retention number and the
// defaults: picking a number asks for the new one (a number the prune can't
// follow is refused where it is typed, not after the editor is left) and
// saves it; picking the defaults gives them back; "done" ends the editor.
func TestBackupScheduleEditorEditsRetention(t *testing.T) {
	defer testSetup(t)()
	want := backup.DefaultRetention()

	choices := []string{"keep-weekly:", "done"}
	sel := func(options []string) string {
		next := choices[0]
		choices = choices[1:]
		for _, o := range options {
			if strings.HasPrefix(o, next) {
				return o
			}
		}
		t.Fatalf("no option starting with %q in %v", next, options)
		return ""
	}
	var rejected []string
	prompter = answeringPrompter{stubPrompter: stubPrompter{selectFn: sel}, answers: []string{"many", "99", "5"}, rejected: &rejected}
	if _, err := runEncCLI(t, "instance", "backup", "schedule"); err != nil {
		t.Fatal(err)
	}
	if strings.Join(rejected, ",") != "many,99" {
		t.Errorf("refused answers %v, want many and 99", rejected)
	}
	got := backup.RetentionOf("testinst")
	if got.KeepWeekly != 5 || got.KeepDays != want.KeepDays || got.KeepMonthly != want.KeepMonthly {
		t.Errorf("retention after the edit: %+v (defaults %+v)", got, want)
	}

	choices = []string{"retention defaults", "done"}
	prompter = stubPrompter{selectFn: sel}
	if _, err := runEncCLI(t, "instance", "backup", "schedule"); err != nil {
		t.Fatal(err)
	}
	if got := backup.RetentionOf("testinst"); got != want {
		t.Errorf("retention after choosing the defaults: %+v, want %+v", got, want)
	}
}
