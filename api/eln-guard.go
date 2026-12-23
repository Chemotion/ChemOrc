package api

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/gomarten/marten"
)

// belowMinimumAllowed are the requests on /api/instances/:name/<rest>
// ("METHOD rest", "" for the instance itself) that still run on an instance
// whose ELN is below core.MinimumELNVersion: what gets it to ELN 4 safely
// (upgrade, backups, its logs if the upgrade fails), stopping, selecting
// and removing it. Everything else on such an instance is refused, also
// requests added later. chemOrc installs and manages ELN 4 and newer only:
// anything below must be upgraded to be compatible. The CLI's list is
// cli/eln-guard.go's.
var belowMinimumAllowed = map[string]bool{
	"GET ":                  true, // status
	"DELETE ":               true, // remove
	"POST switch":           true,
	"POST stop":             true,
	"POST upgrade":          true,
	"POST parcel/upgrade":   true, // the upgrade of an air-gapped instance
	"POST backup":           true, // snapshot or archive
	"POST replace":          true, // restore (the rollback of a failed upgrade)
	"GET backups":           true,
	"GET backups/verify":    true,
	"POST backups/verify":   true,
	"POST backups/prune":    true,
	"GET backups/schedule":  true,
	"GET backups/retention": true, // explains the KEEP/PRUNE marks of the list
	"GET backups/folder":    true, // where the backups are: removing the instance names the folders it leaves
	"GET logs":              true,
	"GET logs/dump":         true,
	// the parcel request of an air-gapped instance is how it gets to ELN 4
	"GET parcel-request":         true,
	"GET parcel-request/targets": true,
}

// instanceRequest splits an /api/instances/<name>/<rest> path; ok is false
// for any other path. path is the escaped one (URL.EscapedPath): the name is
// unescaped here, once.
func instanceRequest(path string) (name, rest string, ok bool) {
	tail, found := strings.CutPrefix(path, "/api/instances/")
	if !found || tail == "" {
		return "", "", false
	}
	escaped, rest, _ := strings.Cut(tail, "/")
	name, err := url.PathUnescape(escaped)
	if err != nil {
		return "", "", false
	}
	return name, strings.TrimSuffix(rest, "/"), true
}

// elnGuard refuses, with 412 and the reason in "error", a request on an
// instance whose ELN is below core.MinimumELNVersion unless it is one of
// belowMinimumAllowed (see core.RefuseBelowMinimumELN). Requests on unknown
// instances pass: their handlers answer them.
func elnGuard(next marten.Handler) marten.Handler {
	return func(c *marten.Ctx) error {
		name, rest, ok := instanceRequest(c.Request.URL.EscapedPath())
		if !ok || c.Request.Method == http.MethodOptions || belowMinimumAllowed[c.Request.Method+" "+rest] {
			return next(c)
		}
		if err := core.RefuseBelowMinimumELN(name); err != nil {
			core.ZLog.Debug().Msgf("Refused %s %s: %s", c.Request.Method, c.Request.URL.Path, err)
			return c.JSON(http.StatusPreconditionFailed, marten.M{"status": "upgrade-required", "error": err.Error()})
		}
		return next(c)
	}
}
