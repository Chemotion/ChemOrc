package core

import (
	"io"
	"slices"
	"strings"
	"testing"
)

func TestHelperRunLabelsTheContainer(t *testing.T) {
	coreTestFixture(t)
	if got, want := HelperRun("x"), []string{"run", "--rm", "x"}; !slices.Equal(got, want) {
		t.Errorf("without a key: %v, want %v", got, want)
	}
	seed, id, _ := NewInstallationKey()
	if err := SetInstallation(seed, nil); err != nil {
		t.Fatal(err)
	}
	want := []string{"run", "--rm", "--label", ComponentLabel + "=" + HelperComponent, "--label", InstallationLabel + "=" + id, "x"}
	if got := HelperRun("x"); !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestRemoveLeftoverHelpers(t *testing.T) {
	const listing = "aaa\tmain-1_chemotion_db\nbbb\t/srv/main-1_x,other-2_chemotion_db\nccc\t/srv/a,main-1_chemotion_app\nddd\t\n"
	for name, tc := range map[string]struct {
		project string
		ids     []string
		want    []string // the containers removed
	}{
		"one instance":       {"main-1", []string{"me"}, []string{"aaa", "ccc"}},
		"another instance":   {"other-2", []string{"me"}, []string{"bbb"}},
		"no part of a name":  {"main", []string{"me"}, nil},
		"whole installation": {"", []string{"", "me"}, []string{"aaa", "bbb", "ccc", "ddd"}},
		"no installation id": {"", []string{""}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			coreTestFixture(t)
			orig := ExecCommand
			defer func() { ExecCommand = orig }()
			var removed []string
			ExecCommand = func(_ io.Reader, _ string, args ...string) ([]byte, error) {
				line := strings.Join(args, " ")
				switch args[0] {
				case "ps":
					for _, want := range []string{"label=" + ComponentLabel + "=" + HelperComponent, "label=" + InstallationLabel + "=me", "status=created"} {
						if !slices.Contains(args, want) {
							t.Errorf("the list lacks the filter %s: %s", want, line)
						}
					}
					if strings.Contains(line, "status=running") {
						t.Errorf("lists running helpers: %s", line)
					}
					return []byte(listing), nil
				case "rm":
					if len(args) != 2 {
						t.Errorf("removes with %s, want no force", line)
					}
					removed = append(removed, args[len(args)-1])
				default:
					t.Errorf("ran %s", line)
				}
				return nil, nil
			}
			RemoveLeftoverHelpers(tc.project, tc.ids...)
			if !slices.Equal(removed, tc.want) {
				t.Errorf("removed %v, want %v", removed, tc.want)
			}
		})
	}
}
