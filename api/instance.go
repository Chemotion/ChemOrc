package api

import (
	"fmt"
	"net/http"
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
	// SkipServices are optional services to leave out: switched off, and
	// their images not downloaded.
	SkipServices []string `json:"skipServices"`
	// Background makes the request answer once the instance is made, and
	// download its images afterwards (see instance-setup.go); Start true
	// turns the instance on when they are there (absent: it stays off).
	Background bool  `json:"background"`
	Start      *bool `json:"start"`
	// Admin, when given, replaces the default admin account of the new ELN
	// once the instance has started and answers: at the end of the setup
	// with Start, else after its first start from the dashboard (see
	// instance-setup.go). Only with Background: the password is kept in the
	// running server's memory for that and nowhere else.
	Admin *AdminAccountRequest `json:"admin"`
	// Proxy false keeps the instance out of chemOrc's reverse proxy: it is
	// reached at its own port (core.NoProxyKey). Absent or true: routed
	// when it has a public host name, as every instance.
	Proxy *bool `json:"proxy"`
}

// AdminAccountRequest is the admin account a new instance gets instead of
// the default one.
type AdminAccountRequest struct {
	Email     string `json:"email"`
	Firstname string `json:"firstname"`
	Lastname  string `json:"lastname"`
	Password  string `json:"password"`
}

// adminAccount is the checked account of the request; nil when none is
// given.
func (req CreateInstanceRequest) adminAccount() (*engine.AdminAccount, error) {
	if req.Admin == nil {
		return nil, nil
	}
	if !req.Background {
		return nil, fmt.Errorf("the admin account is set up when the new instance has started: give it only with background")
	}
	a := engine.AdminAccount{
		Email: req.Admin.Email, Firstname: req.Admin.Firstname, Lastname: req.Admin.Lastname,
		Password: req.Admin.Password,
	}.Trimmed()
	if err := a.Validate(); err != nil {
		return nil, err
	}
	return &a, nil
}

func handleListInstances(c *marten.Ctx) error {
	return c.OK(core.SettledInstances())
}

func handleGetInstance(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	return c.OK(instanceSummary(name))
}

// instanceSummary is an instance at a glance.
func instanceSummary(name string) marten.M {
	// upgradeRequired: why the instance must be upgraded before anything
	// but upgrade, off, backups and remove works on it (ELN below
	// core.MinimumELNVersion); "" otherwise.
	upgradeRequired := ""
	if err := core.RefuseBelowMinimumELN(name); err != nil {
		upgradeRequired = err.Error()
	}
	return marten.M{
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
	}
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
	if err := engine.InstanceSwitch(name); err != nil {
		return c.ServerError(err.Error())
	}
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
	admin, err := req.adminAccount()
	if err != nil {
		return c.BadRequest(err.Error())
	}
	addressToUse := req.Address
	if req.Port > 0 {
		addressToUse = core.AddressWithPort(req.Address, req.Port)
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

	skipModel, err := engine.ServiceModelWithout(req.SkipServices)
	if err != nil {
		return c.BadRequest(err.Error())
	}
	if skipModel != "" {
		details[engine.DetailServiceModel] = skipModel
	}
	if req.Proxy != nil && !*req.Proxy {
		details[engine.DetailNoProxy] = "true"
	}
	if req.Background {
		return createInBackground(c, details, req.Start != nil && *req.Start, admin)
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
	err = runRecovered(func() error { return engine.InstanceCreate(details) })
	if err != nil {
		c.Set(streamFailedKey, true)
	}
	writeStreamResult(fw, err, result)
	return nil
}

// createInBackground makes the instance and answers; its images are
// downloaded, and the instance started if start, by a job that goes on
// meanwhile (startSetup); admin, when given, replaces the default admin
// account once the instance has started (at the end of the setup with start,
// else after its first start from the dashboard).
func createInBackground(c *marten.Ctx, details map[string]string, start bool, admin *engine.AdminAccount) error {
	details[engine.DetailDeferSetup] = "true"
	defer trackActiveOp()()
	if err := runRecovered(func() error { return engine.InstanceCreate(details) }); err != nil {
		return c.JSON(http.StatusInternalServerError, marten.M{"error": core.RedactSecrets(err.Error())})
	}
	result := "Instance created successfully"
	if warning := core.PlainHTTPWarningFor(details["accessAddress"]); warning != "" {
		result += ". " + warning
	}
	if core.DryRun() {
		return c.OK(marten.M{"message": "[DRY-RUN] would create the instance, download its images and start it", "name": details["givenName"], "state": setupNone})
	}
	setAdminPending(details["givenName"], admin)
	startSetup(details["givenName"], start)
	return c.OK(marten.M{"message": result, "name": details["givenName"], "state": setupWaiting})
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
	return streamVirtualizerActionResult(c, name, func() (string, error) {
		_, loginsKey, err := engine.RemoveInstanceKeeping(name, force, withBackups)
		// Removing the selected instance selects another one, once the
		// removal succeeded; after a failure (or a dry run) nothing changes.
		if err == nil && !core.DryRun() {
			setAdminPending(name, nil) // the held admin details go with it
		}
		if err == nil && !core.DryRun() && name == core.SelectedInstance() {
			if next := nextInstanceAfterRemoval(name); next != "" {
				if errSwitch := engine.InstanceSwitch(next); errSwitch != nil {
					core.LogWarn(errSwitch, "%s is removed, but %s could not be selected in its place", name, next)
				}
			} else {
				engine.ForgetSelectedInstance(name)
			}
		}
		message := "Action completed successfully"
		if loginsKey != "" {
			message = engine.RemoteLoginsKeptNotice(name, loginsKey)
		}
		return message, err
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
