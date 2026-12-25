package api

import (
	"fmt"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/Chemotion/chemOrc/engine/compose"
	"github.com/gomarten/marten"
)

func handleUpgradeInstance(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	var req struct {
		Use string `json:"use"` // "embedded" or file path or URL
		// Action mirrors the CLI's staged upgrade:
		// "all" (default) | "prepare" (pull+backup) | "upgrade-only" | "pull-only"
		Action     string `json:"action"`
		StartAfter bool   `json:"startAfter"` // start the instance once upgraded
		// NoBackup is the CLI's --no-backup: the "all" action doesn't take
		// the snapshot first. The other actions take theirs, or none, as
		// they always do.
		NoBackup bool `json:"noBackup"`
	}
	if err := bindOptional(c, &req); err != nil {
		return c.BadRequest(err.Error())
	}
	if req.Use == "" {
		req.Use = core.ComposeEmbedded
	}

	if req.StartAfter {
		if refused, err := retiredGuard(c, name); refused {
			return err
		}
	}

	pull, takeSnapshot, stop, upgrade, err := upgradeStages(req.Action, req.NoBackup)
	if err != nil {
		return c.BadRequest(err.Error())
	}
	if req.NoBackup && !takeSnapshot && (req.Action == "" || req.Action == "all") {
		core.LogDecision(name, "snapshot before the upgrade").Str("choice", "none").Str("reason", "asked to (noBackup)").
			Msgf("The upgrade of %s takes no snapshot first, as asked: there is no way back through chemOrc if it goes wrong.", name)
	}

	// reject early: performing the upgrade requires a shut-down instance
	// (preparation phases are fine while it runs); "all" stops it itself
	if upgrade && !stop {
		if _, shutDown := engine.InstanceShutDownStatus(name); !shutDown {
			return c.BadRequest("Cannot upgrade an instance that is not properly shut down. Please turn it off before continuing.")
		}
	}

	// before a download, a snapshot or a stop
	if err := engine.CheckUpgradeTarget(name, req.Use); err != nil {
		return c.BadRequest(err.Error())
	}

	// Before anything runs: afterwards the instance already reports the new version.
	warning := engine.UpgradeNotice(core.GetELNVersion(name), engine.ComposeTargetVersion(req.Use))

	if pull {
		if _, err := compose.ParseAndPullCompose(req.Use); err != nil {
			return c.ServerError(err.Error())
		}
	}
	if takeSnapshot {
		if err := backup.InstanceSnapshot(name, core.PortionFull); err != nil {
			return c.ServerError("backup failed during upgrade preparation: " + err.Error())
		}
	}
	if stop {
		if err := engine.InstanceStop(name); err != nil {
			return c.ServerError(err.Error())
		}
	}
	if upgrade {
		// "all" pulled above; "upgrade-only" means the images are already
		// there. Either way the upgrade itself doesn't pull again.
		if err := engine.InstanceUpgrade(name, req.Use, false); err != nil {
			return c.ServerError(err.Error())
		}
		if req.StartAfter {
			if err := engine.InstanceStart(name); err != nil {
				return c.ServerError(err.Error())
			}
		}
	}

	message := "Instance upgrade process completed."
	if !upgrade {
		message = "Upgrade preparation completed (" + req.Action + ")."
	}
	// The GUI shows "warning" (empty when the upgrade doesn't cross into ELN 4).
	return c.OK(marten.M{
		"status":  "success",
		"message": message,
		"warning": warning,
	})
}

// upgradeStages are the stages an upgrade action runs: pull the images, take
// the snapshot, stop the instance, upgrade it. noBackup (the CLI's
// --no-backup) leaves out the snapshot of "all"; the other actions are as
// they are.
func upgradeStages(action string, noBackup bool) (pull, backup, stop, upgrade bool, err error) {
	switch action {
	case "", "all":
		return true, !noBackup, true, true, nil
	case "prepare":
		return true, true, false, false, nil
	case "upgrade-only":
		return false, false, false, true, nil
	case "pull-only":
		return true, false, false, false, nil
	}
	return false, false, false, false, fmt.Errorf("action must be one of: all, prepare, upgrade-only, pull-only")
}
