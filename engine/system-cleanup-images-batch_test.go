package engine

import (
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// With many images and containers, the queries name a bounded number of them
// each and the answers add up.
func TestImageQueriesAreBatched(t *testing.T) {
	const total = 250
	var longest int
	orig := core.ExecCommand
	t.Cleanup(func() { core.ExecCommand = orig })
	core.ExecCommand = func(_ io.Reader, _ string, args ...string) ([]byte, error) {
		has := func(prefix []string) bool {
			return len(args) >= len(prefix) && slices.Equal(args[:len(prefix)], prefix)
		}
		var out strings.Builder
		switch {
		case has(imageListArgs), has(containerListArgs):
			for i := range total {
				fmt.Fprintf(&out, "id%03d\n", i)
			}
		case has(imageInspectArgs):
			longest = max(longest, len(args)-len(imageInspectArgs))
			for _, id := range args[len(imageInspectArgs):] {
				fmt.Fprintf(&out, "{\"Id\":%q}\n", id)
			}
		case has(containerImageArgs):
			longest = max(longest, len(args)-len(containerImageArgs))
			for _, id := range args[len(containerImageArgs):] {
				out.WriteString("img-" + id + "\n")
			}
		default:
			t.Errorf("unexpected command %v", args)
		}
		return []byte(out.String()), nil
	}
	images, err := hostImages()
	if err != nil || len(images) != total {
		t.Fatalf("hostImages: %d images, %v", len(images), err)
	}
	used, err := imagesInUse()
	if err != nil || len(used) != total {
		t.Fatalf("imagesInUse: %d images, %v", len(used), err)
	}
	if longest > core.ImageQueryBatch {
		t.Errorf("a query named %d images or containers, at most %d allowed", longest, core.ImageQueryBatch)
	}
}
