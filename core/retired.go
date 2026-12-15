package core

// Retired marks an instance that a restore replaced: it keeps its
// folder, project and volumes untouched, gets no backups and no schedules,
// and is not turned on unless the user confirms. Since is the day it was
// retired (RetiredDayLayout), ReplacedBy the given name of the instance
// that replaced it.
type Retired struct {
	Since      string `mapstructure:"since" json:"since"`
	ReplacedBy string `mapstructure:"replaced_by" json:"replacedBy"`
}

// RetiredKey is the key of the mark in an instance's section of chem_orc.yml.
const RetiredKey = "retired"

// RetiredPrefix starts the given name of a retired instance:
// retired-<old given name>-<date>.
const RetiredPrefix = "retired-"

// InstanceRetired is the retired mark of givenName, nil when it is not
// retired.
func InstanceRetired(givenName string) *Retired {
	key := JoinKey(InstancesWord, givenName, RetiredKey)
	if !Conf.IsSet(key) {
		return nil
	}
	var r Retired
	if err := Conf.UnmarshalKey(key, &r); err != nil || (r.Since == "" && r.ReplacedBy == "") {
		return nil
	}
	return &r
}

// IsRetired reports whether givenName is a retired instance.
func IsRetired(givenName string) bool {
	return InstanceRetired(givenName) != nil
}

// SetRetired marks givenName retired (r) or, with nil, not retired; the
// caller writes the configuration.
func SetRetired(givenName string, r *Retired) {
	key := JoinKey(InstancesWord, givenName, RetiredKey)
	if r == nil {
		if Conf.IsSet(key) {
			_ = Conf.Replace(key, nil) // a map of maps: can't fail
		}
		return
	}
	Conf.Set(key, map[string]any{"since": r.Since, "replaced_by": r.ReplacedBy})
}
