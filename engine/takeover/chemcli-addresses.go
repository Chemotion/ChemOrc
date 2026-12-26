package takeover

import (
	"os"
	"path/filepath"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/compose"
	"github.com/Chemotion/chemOrc/engine/config"
)

// serviceAddresses brings the addresses of the services in an instance's own
// ELN files into the form chemOrc gives an address that is entered
// (compose.ServiceAddressForm). refused are those it would not take, each with
// the file and the reason: they stay as they are. With write the others are
// written, each a decision line; without it nothing changes. The files are in
// the takeover's archive, which puts them back when it fails. A file that
// can't be read or written is logged and stays: the ELN works as before.
//
// ChemCLI takeover only: remove once chemOrc is the standard (see docs/development/removing-the-takeover.md, "Removing the chemCLI takeover").
func serviceAddresses(in ChemCLIInstance, write bool) (refused []string) {
	dir := chemCLIInstanceDir(in.Name)
	for _, link := range core.ServiceElnLinks {
		rel := config.AllowedConfigs[link.File]
		if link.Key == "" || rel == "" {
			continue
		}
		path := filepath.Join(dir, filepath.FromSlash(rel))
		info, err := os.Lstat(path)
		if os.IsNotExist(err) {
			continue
		}
		var raw []byte
		if err == nil {
			if err = core.RefuseLinks(dir, rel); err == nil { // what a link names is not archived
				raw, err = os.ReadFile(path)
			}
		}
		if err != nil {
			core.LogWarn(err, "Could not check the address of %s in %s of %s", link.Service, link.File, in.GivenName)
			continue
		}
		var problem error
		content, replaced, err := config.ReplacedValue(link.File, string(raw), link.Key, func(value string) (string, error) {
			form, errForm := compose.ServiceAddressForm(link.Service, value)
			problem = errForm
			return form, errForm
		})
		switch {
		case problem != nil:
			refused = append(refused, core.ToSprintf("%s: %v", link.File, problem))
			continue
		case err != nil:
			core.LogWarn(err, "Could not check the address of %s in %s of %s", link.Service, link.File, in.GivenName)
			continue
		case !replaced || !write:
			continue
		}
		if err := core.WriteFileAtomic(path, []byte(content), info.Mode().Perm()); err != nil {
			core.LogWarn(err, "Could not complete the address of %s in %s of %s; it stays as it was", link.Service, link.File, in.GivenName)
			continue
		}
		core.LogDecision(in.GivenName, "takeover service address").Str("service", link.Service).Str("file", link.File).
			Str("key", link.Key).Str("choice", "completed").Str("reason", "its end was missing").
			Msgf("Completed the address of %s in %s of %s", link.Service, link.File, in.GivenName)
	}
	return refused
}
