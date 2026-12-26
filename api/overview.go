package api

import (
	"slices"
	"sync"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/gomarten/marten"
)

// handleGetOverview is every instance at a glance, by name: what GET
// /instances/:name says of one, with its address and its optional services.
// The slower part, which asks the containers and the other servers, stays with
// GET /instances/:name/health: a page reads it for one instance after another.
func handleGetOverview(c *marten.Ctx) error {
	names := core.SettledInstances()
	slices.Sort(names) // they come in any order
	found := make([]marten.M, len(names))
	next := make(chan int)
	var wg sync.WaitGroup
	for range min(core.OverviewAtOnce, len(names)) {
		wg.Go(func() {
			for i := range next {
				found[i] = overviewOf(names[i])
			}
		})
	}
	for i := range names {
		next <- i
	}
	close(next)
	wg.Wait()
	return c.OK(found)
}

// overviewOf is one instance of the overview; one that can't be read is still
// in it, by its name, and doesn't keep the others from being shown.
func overviewOf(name string) (m marten.M) {
	m = marten.M{"name": name, "status": "unknown", "services": []engine.ServiceSource{}}
	defer recoverToLog("instance overview")
	m = instanceSummary(name)
	m["address"] = core.InstancePublicURL(name, core.Conf.GetString(core.JoinKey(core.InstancesWord, name, "accessAddress")))
	services, err := engine.ServiceSources(name)
	if err != nil {
		m["servicesError"] = core.RedactText(err.Error())
	}
	m["services"] = services
	return m
}
