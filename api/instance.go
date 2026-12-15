package api

import (
	"fmt"
	"slices"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/Chemotion/chemOrc/engine/patch"
	"github.com/gomarten/marten"
)

// CreateInstanceRequest body struct for instance creation
type CreateInstanceRequest struct {
	Name    string `json:"name"`
	Use     string `json:"use"`
	Address string `json:"address"`
	Port    int    `json:"port"`
}

func handleListInstances(c *marten.Ctx) error {
	return c.OK(core.SettledInstances())
}

func handleGetInstance(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	// upgradeRequired: why the instance must be upgraded before anything
	// but upgrade, off, backups and remove works on it (ELN below
	// core.MinimumELNVersion); "" otherwise.
	upgradeRequired := ""
	if err := core.RefuseBelowMinimumELN(name); err != nil {
		upgradeRequired = err.Error()
	}
	return c.OK(marten.M{
		"name":            name,
		"status":          core.InstanceStatus(name),
		"elnVersion":      core.GetELNVersion(name),
		"upgradeRequired": upgradeRequired,
		// the retired mark, null when it is not retired
		"retired": core.InstanceRetired(name),
		// the ages of the newest full snapshot and archive, the limit and
		// whether they are overdue, as `instance check status` says
		"backupFreshness": backup.BackupFreshness(name, time.Now()),
		// what the last check of the ELN patch feed offered, and how many
		// local patches the instance has, as `instance check status` says
		"patchFeed": patchFeedStatus(name),
	})
}

func handleGetSelectedInstance(c *marten.Ctx) error {
	return c.OK(marten.M{
		"selected": core.SelectedInstance(),
	})
}

func handleSwitchInstance(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	engine.InstanceSwitch(name)
	return c.OK(marten.M{
		"message": "Instance switched successfully",
		"current": core.SelectedInstance(),
	})
}

func handleCreateInstance(c *marten.Ctx) error {
	var req CreateInstanceRequest
	if err := c.Bind(&req); err != nil {
		return c.BadRequest(err.Error())
	}
	if slices.Contains(core.AllInstances(), req.Name) {
		return c.BadRequest(fmt.Sprintf("instance %s already exists", req.Name))
	}
	if err := newInstanceNameValidate(req.Name); err != nil {
		return c.BadRequest(fmt.Sprintf("name is invalid: %s", err.Error()))
	}
	if req.Use == "" {
		req.Use = core.ComposeEmbedded
	}
	if req.Address == "" {
		req.Address = core.AddressDefault
	}
	if req.Port < 0 || req.Port > core.MaxPort {
		return c.BadRequest(fmt.Sprintf("port must be between 1 and %d", core.MaxPort))
	}
	addressToUse := req.Address
	if req.Port > 0 {
		protocol, domain, _ := core.SplitAddress(req.Address)
		addressToUse = fmt.Sprintf("%s://%s:%d", protocol, domain, req.Port)
	}
	if err := core.AddressValidate(addressToUse); err != nil {
		return c.BadRequest(fmt.Sprintf("address is invalid: %s", err.Error()))
	}

	details := map[string]string{
		"givenName":     req.Name,
		"name":          fmt.Sprintf("%s-%s", req.Name, core.GetNewUniqueID()),
		"accessAddress": addressToUse,
		"use":           req.Use,
	}

	// (engine no longer prompts, so no callback stubbing is needed here.)
	name := details["name"]
	defer trackActiveOp()()

	fw, cleanup := startStreamWriter(c, name)
	defer cleanup()

	result := "Instance created successfully"
	if warning := core.PlainHTTPWarningFor(addressToUse); warning != "" {
		result += ". " + warning // the dashboard shows the result
	}
	writeStreamResult(fw, runRecovered(func() error { return engine.InstanceCreate(details) }), result)
	return nil
}

func handleDeleteInstance(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	if len(core.AllInstances()) == 1 {
		return c.BadRequest("Cannot delete the only instance.")
	}

	force := c.QueryBool("force")
	// The backups are kept (moved aside) unless the dashboard asked to
	// delete them too.
	withBackups := c.QueryBool("withBackups")
	return streamVirtualizerAction(c, name, func() error {
		_, err := engine.RemoveInstance(name, force, withBackups)
		// Removing the selected instance selects another one, once the
		// removal succeeded; after a failure (or a dry run) nothing changes.
		if err == nil && !core.DryRun() && name == core.SelectedInstance() {
			engine.InstanceSwitch(nextInstanceAfterRemoval(name))
		}
		return err
	})
}

// nextInstanceAfterRemoval is the instance to select when the selected one
// was removed: the first by name that is not retired, else the first.
func nextInstanceAfterRemoval(removed string) string {
	names := slices.DeleteFunc(core.SettledInstances(), func(n string) bool { return n == removed })
	slices.Sort(names)
	for _, n := range names {
		if !core.IsRetired(n) {
			return n
		}
	}
	if len(names) > 0 {
		return names[0]
	}
	return ""
}

// patchFeedStatus is the last patch feed check for an instance; null when
// it was never checked.
func patchFeedStatus(name string) any {
	offers, local, checked, ok := patch.InstanceOffers(name)
	if !ok {
		return nil
	}
	if offers == nil {
		offers = []patch.FeedOffer{}
	}
	return marten.M{"offers": offers, "localPatches": local, "checked": checked}
}
