package api

import (
	"net/http"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/gomarten/marten"
)

// rootfulDockerState is what the dashboard shows of a Docker engine that
// runs as root: whether it does, whether the user accepted the risk, the
// line to show where they did, and Docker's guide to rootless mode.
func rootfulDockerState() marten.M {
	return marten.M{
		"rootful":  core.RootfulDocker(),
		"accepted": core.RootfulDockerAccepted(),
		"risk":     core.RootfulDockerRisk(),
		"warning":  core.RootfulDockerWarning(),
		"guideUrl": core.RootlessGuideURL,
	}
}

// handleGetRootfulDocker answers GET /api/system/rootful-docker.
func handleGetRootfulDocker(c *marten.Ctx) error {
	return c.OK(rootfulDockerState())
}

// handleSetRootfulDocker answers POST /api/system/rootful-docker with
// {"accepted": bool}: the dashboard's "I understand the risk" (and its
// withdrawal), stored like --accept-rootful-docker.
func handleSetRootfulDocker(c *marten.Ctx) error {
	var req struct {
		Accepted *bool `json:"accepted"`
	}
	if err := c.Bind(&req); err != nil || req.Accepted == nil {
		return c.BadRequest(`expected {"accepted": true} or {"accepted": false}`)
	}
	if err := core.PersistRootfulDockerAccepted(*req.Accepted); err != nil {
		return c.ServerError(err.Error())
	}
	core.LogInfo("The risk of a rootful Docker is now accepted: %t", *req.Accepted)
	return c.OK(rootfulDockerState())
}

// rootfulGuard refuses, with 412 and the reason in "error", every request
// that changes something while the user has taken back the acceptance of a
// rootful Docker (the stored value is false, as the toggle or
// --accept-rootful-docker=false leaves it): the dashboard was started under
// the acceptance, and the CLI refuses the same. Only the toggle itself and
// the housekeeping of the page pass.
func rootfulGuard(next marten.Handler) marten.Handler {
	return func(c *marten.Ctx) error {
		path := c.Request.URL.Path
		if c.Request.Method == http.MethodGet || c.Request.Method == http.MethodOptions || !strings.HasPrefix(path, "/api") ||
			path == "/api/system/rootful-docker" || path == "/api/auth/exchange" || path == LoginCodePath || path == "/api/shutdown" || path == "/api/system/client-log" {
			return next(c)
		}
		if !core.Conf.IsSet(core.JoinKey(core.StateWord, "accept-rootful-docker")) || core.RootfulDockerAccepted() || core.DryRun() || c.QueryBool("dry-run") {
			return next(c)
		}
		if err := core.RootfulDockerRefusal(); err != nil {
			core.ZLog.Debug().Msgf("Refused %s %s: %s", c.Request.Method, path, err)
			return c.JSON(http.StatusPreconditionFailed, marten.M{"status": "rootful-docker", "error": err.Error()})
		}
		return next(c)
	}
}
