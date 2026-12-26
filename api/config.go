package api

import (
	"errors"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/config"
	"github.com/gomarten/marten"
)

// SaveConfigRequest represents the request body to save configuration content.
type SaveConfigRequest struct {
	Content string `json:"content"`
}

// SetStructuredConfigRequest represents the request body used to set one key
// within a structured config kind's map (deletion instead uses DELETE with a
// ?key= query parameter — see handleDeleteStructuredConfig).
type SetStructuredConfigRequest struct {
	Key   string `json:"key"`
	Value any    `json:"value"`
	// Section is "shared" or "production" to set the key there; empty for
	// the section the ELN reads the key from.
	Section string `json:"section"`
}

// isUnknownConfigKindErr reports whether err is engine's "unknown config kind"
// error, config.ErrNotEditable (a file chemOrc keeps but doesn't offer
// for editing) or config.ErrBadSection, surfaced by the config functions of engine/config/config.go
// — used to turn an unrecognized kind or file into a 400 instead of a 500.
func isUnknownConfigKindErr(err error) bool {
	return err != nil && (errors.Is(err, config.ErrNotEditable) || errors.Is(err, config.ErrBadSection) || errors.Is(err, config.ErrBadWelcomeMessage) || strings.Contains(err.Error(), "unknown config kind"))
}

func handleListConfigs(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	configs, err := config.ListInstanceConfigs(name)
	if err != nil {
		return c.ServerError(err.Error())
	}
	return c.OK(configs)
}

func handleGetConfig(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	filename := c.Request.URL.Query().Get("filename")
	if filename == "" {
		return c.BadRequest("filename query parameter is required")
	}
	// the instance's copy, else the image's own file: an edit starts from it
	content, source, err := config.GetConfigBase(name, filename)
	if err != nil {
		if isUnknownConfigKindErr(err) {
			return c.BadRequest(err.Error())
		}
		return c.ServerError(err.Error())
	}
	return c.OK(marten.M{
		"filename": filename,
		"content":  content,
		"source":   source,
	})
}

func handleSaveConfig(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	filename := c.Request.URL.Query().Get("filename")
	if filename == "" {
		return c.BadRequest("filename query parameter is required")
	}
	var req SaveConfigRequest
	if err := c.Bind(&req); err != nil {
		return c.BadRequest(err.Error())
	}
	wasRunning := core.InstanceStatus(name) == core.StatusUp
	if err := config.WriteInstanceConfig(name, filename, req.Content); err != nil {
		if isUnknownConfigKindErr(err) {
			return c.BadRequest(err.Error())
		}
		return c.ServerError(err.Error())
	}
	return c.OK(marten.M{
		"message":    "Configuration saved successfully",
		"changed":    true,
		"wasRunning": wasRunning,
		"live":       config.IsLive(filename), // in use already: no restart needed
	})
}

func handleDeleteConfig(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	filename := c.Request.URL.Query().Get("filename")
	if filename == "" {
		return c.BadRequest("filename query parameter is required")
	}
	// gives the instance the image's own file back (app volume and pulled-in copy)
	wasRunning := core.InstanceStatus(name) == core.StatusUp
	if err := config.DeleteInstanceConfig(name, filename); err != nil {
		if isUnknownConfigKindErr(err) {
			return c.BadRequest(err.Error())
		}
		return c.ServerError(err.Error())
	}
	return c.OK(marten.M{
		"message":    "The image's own " + filename + " is back",
		"changed":    true,
		"wasRunning": wasRunning,
		"live":       config.IsLive(filename),
	})
}

// handleGetStructuredConfig returns what the ELN reads from a file edited key
// by key (config.GetStructuredConfig: shared: with production: laid over it;
// .env's variables). The kinds are those GET /configs lists with a "kind" (any other file or kind is a 400);
// config/converter.yml has none and stays on the raw-file routes above.
func handleGetStructuredConfig(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	kind := c.Param("kind")
	cfg, err := config.GetStructuredConfig(name, kind)
	if err != nil {
		if isUnknownConfigKindErr(err) {
			return c.BadRequest(err.Error())
		}
		return c.ServerError(err.Error())
	}
	return c.OK(cfg)
}

// handleGetConfigSections returns the two sections of a YAML file side by
// side, {"shared": {...}, "production": {...}} (a section the file lacks is
// {}); .env has none (400).
func handleGetConfigSections(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	secs, err := config.GetConfigSections(name, c.Param("kind"))
	if err != nil {
		if isUnknownConfigKindErr(err) {
			return c.BadRequest(err.Error())
		}
		return c.ServerError(err.Error())
	}
	return c.OK(secs)
}

// handleGetImageKeys lists the (dotted) keys the eln image's own file has for
// a structured kind: {"keys": [...], "shared": [...], "production": [...]},
// the last two being the keys of each section. A key of the structured config
// that is not among them is the user's own: nothing to reset it to, it can
// only be cleared.
func handleGetImageKeys(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	keys, err := config.ImageStructuredKeySections(name, c.Param("kind"))
	if err != nil {
		if isUnknownConfigKindErr(err) {
			return c.BadRequest(err.Error())
		}
		return c.ServerError(err.Error())
	}
	return c.OK(keys)
}

// handleSetStructuredConfig sets one (possibly nested, dotted) key within a
// structured config kind's map. The response's "wasRunning" reflects the
// instance's status captured *before* the change is applied (mirroring
// cli/system-plugins-dozzle.go's dozzleConfigureCmd precedent: capture
// running-state before, changed-state after) so the frontend can decide
// whether to offer a restart; this handler deliberately never restarts the
// instance itself.
func handleSetStructuredConfig(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	kind := c.Param("kind")
	var req SetStructuredConfigRequest
	if err := c.Bind(&req); err != nil {
		return c.BadRequest(err.Error())
	}
	if req.Key == "" {
		return c.BadRequest("key is required")
	}

	wasRunning := core.InstanceStatus(name) == core.StatusUp
	changed, err := config.SetStructuredConfigValue(name, kind, req.Key, req.Value, req.Section)
	if err != nil {
		if isUnknownConfigKindErr(err) {
			return c.BadRequest(err.Error())
		}
		return c.ServerError(err.Error())
	}
	return c.OK(marten.M{
		"changed":    changed,
		"wasRunning": wasRunning,
	})
}

// handleDeleteStructuredConfig removes one (possibly nested, dotted) key from
// a structured config kind's map (only a section's value with ?section=shared
// or ?section=production). Same wasRunning/changed response shape as
// handleSetStructuredConfig, same "no restart triggered here" contract.
func handleDeleteStructuredConfig(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	kind := c.Param("kind")
	key := c.Query("key")
	if key == "" {
		return c.BadRequest("key query parameter is required")
	}

	wasRunning := core.InstanceStatus(name) == core.StatusUp
	changed, err := config.DeleteStructuredConfigKey(name, kind, key, c.Query("section"))
	if err != nil {
		if isUnknownConfigKindErr(err) {
			return c.BadRequest(err.Error())
		}
		return c.ServerError(err.Error())
	}
	return c.OK(marten.M{
		"changed":    changed,
		"wasRunning": wasRunning,
	})
}
