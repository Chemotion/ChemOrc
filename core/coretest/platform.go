package coretest

import (
	"os"
	"slices"
	"syscall"

	"github.com/Chemotion/chemOrc/core"
)

// AnswerPlatform answers the platform queries of core.EnginePlatform
// and core.ImagePlatform for a stubbed core.ExecCommand: args (after
// the virtualizer) asking for the engine's platform or an image's get
// platform, except an image in images, which gets its own. ok is false for
// any other command.
func AnswerPlatform(args []string, platform string, images map[string]string) (out []byte, ok bool) {
	if slices.Equal(args, core.EnginePlatformArgs()) {
		return []byte(platform + "\n"), true
	}
	if len(args) == 5 && slices.Equal(args, core.ImagePlatformArgs(args[4])) {
		if p, found := images[args[4]]; found {
			return []byte(p + "\n"), true
		}
		return []byte(platform + "\n"), true
	}
	return nil, false
}

// OnAnotherDisk makes every core.MovePath rename fail as one onto another
// disk does, so it copies, for the test.
func OnAnotherDisk(t interface {
	Helper()
	Cleanup(func())
}) {
	t.Helper()
	orig := core.RenamePath
	core.RenamePath = func(from, to string) error {
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: syscall.EXDEV}
	}
	t.Cleanup(func() { core.RenamePath = orig })
}
