package coretest

import (
	"slices"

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
