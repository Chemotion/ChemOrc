package core

import (
	"errors"
	"maps"
	"os"
	"slices"
	"strings"
	"time"
)

// What a removal leaves in the credentials file: the entries of instance
// folders that are no instance (a removal that deleted the backups keeps the
// remote places under <internal>.removed-<stamp>; one that kept them aside
// moves the entry to the name of the folder it kept them in). They are
// listed without a secret and dropped on request, which nothing else does.

// What ForgetCredentials refuses.
var (
	ErrCredentialsNoEntry     = errors.New("the credentials file has no such entry")
	ErrCredentialsOfInstance  = errors.New("that entry belongs to an instance")
	ErrCredentialsBackupsKept = errors.New("backups are kept in a folder of that name")
)

// KeptPlace is a remote place of a kept entry: its kind and its location
// without any password.
type KeptPlace struct {
	Kind     string `json:"kind"`
	Location string `json:"location"`
}

// KeptCredential is an entry of the credentials file that belongs to no
// instance, as it is shown: never a secret.
type KeptCredential struct {
	Key         string      `json:"key"`
	Stamp       string      `json:"stamp,omitempty"` // when the instance was removed
	Places      []KeptPlace `json:"places"`          // its remote places
	BackupKeys  int         `json:"backupKeys"`      // how many keys of encrypted snapshots
	HasPassword bool        `json:"hasPassword"`     // an archive password
	BackupsKept bool        `json:"backupsKept"`     // the backups are in instances/<key> on this computer
}

// KeepAside adds entry to c under a kept key of the instance folder
// internal: <internal>.removed-<stamp> (at, FileStampLayout), numbered when
// that is taken; the name a kept-aside folder would have, so that
// KeptCredentials lists it and ForgetCredentials drops it. It returns the
// key.
func (c *Credentials) KeepAside(internal string, entry InstanceCredentials, at time.Time) string {
	base := internal + RemovedFolderInfix + at.Format(FileStampLayout)
	key := base
	for n := 2; ; n++ {
		if _, taken := c.Instances[key]; !taken {
			break
		}
		key = ToSprintf("%s-%d", base, n)
	}
	if c.Instances == nil {
		c.Instances = map[string]InstanceCredentials{}
	}
	c.Instances[key] = entry
	return key
}

// keptStamp is the time a key's <internal>.removed-<stamp> says, as shown;
// "" for a key that has none.
func keptStamp(key string) string {
	_, stamp, ok := strings.Cut(key, RemovedFolderInfix)
	if !ok {
		return ""
	}
	if len(stamp) >= len(FileStampLayout) {
		if at, err := time.ParseInLocation(FileStampLayout, stamp[:len(FileStampLayout)], time.Local); err == nil {
			return at.Format("2006-01-02 15:04:05")
		}
	}
	return stamp
}

// currentInternalNames are the internal names of the instances there are.
func currentInternalNames() map[string]bool {
	names := map[string]bool{}
	instances, _ := GetInstances()
	for _, inst := range instances {
		names[inst.Name] = true
	}
	return names
}

// KeptCredentials lists the entries of the credentials file that belong to
// no instance, by key.
func KeptCredentials() ([]KeptCredential, error) {
	c, err := ReadCredentials()
	if err != nil {
		return nil, err
	}
	current := currentInternalNames()
	kept := []KeptCredential{}
	for _, key := range slices.Sorted(maps.Keys(c.Instances)) {
		if current[key] {
			continue
		}
		entry := c.Instances[key]
		k := KeptCredential{Key: key, Stamp: keptStamp(key), Places: []KeptPlace{}, BackupKeys: len(entry.BackupKeys),
			HasPassword: entry.ArchivePassword != "", BackupsKept: backupsKeptIn(key)}
		for _, kind := range slices.Sorted(maps.Keys(entry.Places)) {
			k.Places = append(k.Places, KeptPlace{Kind: kind, Location: RedactText(entry.Places[kind].Location)})
		}
		kept = append(kept, k)
	}
	return kept, nil
}

// ForgetCredentials drops the entry key of the credentials file: the
// archive password, the remote places with their logins and the backup keys
// of a removed instance, after which chemOrc can't open what is at those
// places. It refuses the entry of an instance (managed with the instance's
// backup settings) and one whose backups are kept in the folder
// instances/<key> (they are unreadable without it: delete that folder
// first). The decision is logged by key, never a secret.
func ForgetCredentials(key string) error {
	err := UpdateCredentials("forgot "+key, func(c *Credentials) error {
		if err := checkForgettable(*c, key); err != nil {
			return err
		}
		delete(c.Instances, key)
		return nil
	})
	if err == nil && !DryRun() {
		LogDecision("", "credentials forgotten").Str("key", key).Str("reason", "asked to").
			Msgf("Dropped the entry %s from %s.", key, CredentialsFilename)
	}
	return err
}

// checkForgettable is the refusal ForgetCredentials would give for key.
func checkForgettable(c Credentials, key string) error {
	if _, ok := c.Instances[key]; !ok {
		return ToError("%w: %s", ErrCredentialsNoEntry, key)
	}
	if currentInternalNames()[key] {
		return ToError("%w: %s is managed with its backup settings, not forgotten", ErrCredentialsOfInstance, key)
	}
	if backupsKeptIn(key) {
		return ToError("%w: %s keeps backups that can't be opened without this entry; delete that folder first, or restore from it", ErrCredentialsBackupsKept, WorkPath(InstancesWord, key))
	}
	return nil
}

// backupsKeptIn: the folder instances/<key> holds something, the backups a
// removal set aside under the key. A key that is no single folder name
// (the file edited by hand) names no folder; an empty folder keeps nothing.
func backupsKeptIn(key string) bool {
	if key == "" || key == "." || key == ".." || strings.ContainsAny(key, `/\`) {
		return false
	}
	folder := WorkPath(InstancesWord, key)
	entries, err := os.ReadDir(folder)
	if err != nil {
		return ExistingDir(folder) // one that can't be read may hold backups
	}
	return len(entries) > 0
}

// CheckForgetCredentials is the refusal ForgetCredentials would give for
// key now (nil when it would drop it), so a caller can refuse before it asks.
func CheckForgetCredentials(key string) error {
	c, err := ReadCredentials()
	if err != nil {
		return err
	}
	return checkForgettable(c, key)
}
