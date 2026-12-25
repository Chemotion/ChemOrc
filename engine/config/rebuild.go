package config

import (
	"errors"
	"os"

	"github.com/Chemotion/chemOrc/core"
	"github.com/rs/zerolog"
)

// RebuildPulledInConfigs renders each pulled-in copy of a structured config
// file of an instance again from the eln image's own file plus the keys
// chem_orc.yml records for it (instances.<name>.config.<kind>), for a full
// ELN upgrade: a pulled-in copy replaces the image's file whole, so without
// this an upgrade keeps the old release's values the admin never set (the
// NMRium wrapper path, Ketcher's extSrc). Call it once compose.yml names the
// new image; own are the changes made besides the recorded keys
// (ReadOwnEdits): those of .env are carried over, a YAML file with some is
// kept as it is. A copy without recorded keys (edited as a whole, or a file
// edited as text) is kept, and the user is told to compare it. A file that
// fails is kept as it was; the errors are joined. Each file is a decision
// line; never a value.
func RebuildPulledInConfigs(givenName string, own OwnEdits) (rebuilt []string, err error) {
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] Would render the pulled-in config files of %s again from the new eln image and the keys %s records", givenName, core.DefaultConfigFilepath)
		return nil, nil
	}
	var errs []error
	for _, f := range configFiles {
		p, errPath := GetConfigPath(givenName, f.Name)
		if errPath != nil {
			return rebuilt, errPath
		}
		if _, errStat := os.Stat(p); errStat != nil {
			continue
		}
		var recs []string
		if f.Kind != "" {
			recs = core.Conf.GetStringSlice(recordKey(givenName, f.Kind))
		}
		if len(recs) == 0 {
			core.LogInstance(givenName, zerolog.InfoLevel).Str("decision", "config rebuilt").Str("file", f.Name).Str("choice", "kept").
				Str("reason", "no keys recorded: the file was edited as a whole").
				Msgf("%s of %s is kept as it is (edited as a whole); compare it with the new image's file, which it replaces whole.", f.Name, givenName)
			continue
		}
		if reason := own[f.Name].keep; reason != "" {
			core.LogInstance(givenName, zerolog.WarnLevel).Str("decision", "config rebuilt").Str("file", f.Name).Str("choice", "kept").Str("reason", reason).
				Msgf("%s of %s is kept as it is: %s. Compare it with the new image's file, which it replaces whole.", f.Name, givenName, reason)
			continue
		}
		content, errRender := renderFromImage(givenName, f, recs)
		if errRender != nil {
			core.LogInstance(givenName, zerolog.WarnLevel).Str("decision", "config rebuilt").Str("file", f.Name).Str("choice", "kept").Err(errRender).
				Msgf("%s of %s could not be rendered from the new image; the old copy is kept.", f.Name, givenName)
			errs = append(errs, errRender)
			continue
		}
		content = own[f.Name].carryInto(f, content)
		if err := writePulledIn(givenName, f.Name, content); err != nil {
			errs = append(errs, err)
			continue
		}
		rebuilt = append(rebuilt, f.Name)
		core.LogDecision(givenName, "config rebuilt").Str("file", f.Name).Str("choice", "rebuilt").Int("keys", len(recs)).Int("own_changes", len(own[f.Name].lines)+len(own[f.Name].removed)).
			Str("reason", "an upgrade: the new image's file plus the recorded keys").Msg("Rendered the pulled-in config file again from the new image")
	}
	return rebuilt, errors.Join(errs...)
}

// renderFromImage is the image's file of f with the recorded keys (recs,
// "key=value") set, in their order.
func renderFromImage(givenName string, f configFile, recs []string) (string, error) {
	raw, _, err := readImageFile(givenName, f.Name)
	if err != nil {
		return "", core.ToError("could not read the new eln image's %s: %w", f.Name, err)
	}
	if f.Kind == envKind {
		for _, rec := range recs {
			_, key, value := parseRecord(rec)
			if raw, err = setEnvValue(raw, key, value); err != nil {
				return "", err
			}
		}
		return raw, nil
	}
	doc, err := parseYAMLDocument(raw)
	if err != nil {
		return "", parseError(f.Name, SourceImage, err)
	}
	for _, rec := range recs {
		section, key, value := parseRecord(rec)
		segs, err := keySegments(key)
		if err != nil {
			return "", err
		}
		if _, err := setYAMLKey(doc, segs, value, f.ColonKeys, section); err != nil {
			return "", core.ToError("could not set %s in %s: %w", key, f.Name, err)
		}
	}
	return renderYAMLDocument(doc)
}
