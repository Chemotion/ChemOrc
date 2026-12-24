package backup

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"filippo.io/age"
	"github.com/Chemotion/chemOrc/core"
)

// givenStore holds the files given for a command-line run or for one request
// of the dashboard; they are read, never changed or stored.
//
// credentials are the credentials files given besides the work folder's own:
// a copy a recovery was given (--credentials-file), or the one of a work
// folder it scans. What a recovery keeps of them goes into this work
// folder's file. The work folder's own file is looked in after them, read as
// it is at each look: it keeps the entries of removed instances, under
// <internal>.removed-<stamp>, whose backups stayed here.
//
// keys are the backup keys given (--key-file, or asked for), by key id. The
// keys kept are in the credentials file (core.CredentialsFilename), in the
// entry of the instance folder whose snapshots they open; a credentials file
// that was given brings its keys too.
type givenStore struct {
	mu          sync.Mutex
	credentials []givenCredentialsFile
	keys        map[string]age.Identity
}

type givenCredentialsFile struct {
	path string
	c    core.Credentials
}

// givenForRun is the store of a command-line run; a request has its own
// (GivenForRequest), under requestStore.
var (
	givenForRun  = &givenStore{}
	requestStore = new(core.ScopeKey)
)

// givenStores are the stores the calling goroutine looks in: its request's,
// then the run's.
func givenStores() []*givenStore {
	var stores []*givenStore
	for _, v := range core.ScopedValues(requestStore) {
		stores = append(stores, v.(*givenStore))
	}
	return append(stores, givenForRun)
}

// addCredentials keeps the content of the credentials file at path, in
// place of what was read from there before.
func (g *givenStore) addCredentials(path string, c core.Credentials) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if i := slices.IndexFunc(g.credentials, func(f givenCredentialsFile) bool { return f.path == path }); i >= 0 {
		g.credentials[i].c = c
		return
	}
	g.credentials = append(g.credentials, givenCredentialsFile{path: path, c: c})
}

func (g *givenStore) addKeys(keys map[string]age.Identity) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.keys == nil {
		g.keys = map[string]age.Identity{}
	}
	maps.Copy(g.keys, keys)
}

// GivenForRequest marks a request of a long-running process that may give
// credentials files (AddCredentialsFile) or key files (AddKeyFile): until
// the function it returns is called, on the same goroutine, what is given is
// for that request only. Requests that overlap don't see each other's, and a
// copy of another installation's logins and keys lives no longer than the
// request that brought it. A command-line run never calls it: what it is
// given lasts for the run.
func GivenForRequest() (end func()) {
	return core.Scoped(requestStore, &givenStore{})
}

// givenKeys are the keys given, by key id.
func givenKeys() map[string]age.Identity {
	keys := map[string]age.Identity{}
	for _, g := range slices.Backward(givenStores()) {
		g.mu.Lock()
		maps.Copy(keys, g.keys)
		g.mu.Unlock()
	}
	return keys
}

// AddCredentialsFile reads a credentials file given for this run (it is not
// stored) and returns the instance folders it has entries for. The same
// file given again is read again and counts once: a copy replaced at the
// same path is what counts. This work folder's own file is not added (it is
// looked in anyway, as it is at each look): only its folders are returned.
func AddCredentialsFile(path string) ([]string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	if same, errSame := filepath.EvalSymlinks(abs); errSame == nil && same == mustEval(core.CredentialsPath()) {
		c, err := core.ReadCredentials()
		if err != nil {
			return nil, err
		}
		folders := slices.Sorted(maps.Keys(c.Instances))
		core.LogDecision("", "credentials file").Str("choice", "own").Str("file", abs).Strs("folders", folders).
			Msgf("The credentials file given is this work folder's own, which is read anyway (%s).", strings.Join(folders, ", "))
		return folders, nil
	}
	if _, err := os.Stat(abs); err != nil {
		return nil, err // a given file must be there; only the work folder's own may be missing
	}
	c, err := core.ReadCredentialsFile(abs)
	if err != nil {
		return nil, err
	}
	folders := slices.Sorted(maps.Keys(c.Instances))
	givenStores()[0].addCredentials(abs, c)
	core.LogDecision("", "credentials file").Str("choice", "given").Str("file", abs).Strs("folders", folders).
		Msgf("Using the credentials in %s for this run (%s).", abs, strings.Join(folders, ", "))
	return folders, nil
}

// mustEval is path with its links resolved, or path when it can't be.
func mustEval(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return resolved
	}
	return abs
}

// GivenCredentialsOf is the entry of the instance folder folder in the
// credentials files given for this run, then in this work folder's own: the
// first that has one.
func GivenCredentialsOf(folder string) core.InstanceCredentials {
	for _, c := range credentialsToLookIn() {
		if entry := c.Of(folder); !entry.Empty() {
			return entry
		}
	}
	return core.InstanceCredentials{}
}

// GivenArchivePasswords are the archive passwords of the credentials files
// given for this run, then this work folder's own, each once: what a
// restic repository found without a name is tried with.
func GivenArchivePasswords() []string {
	var out []string
	for _, c := range credentialsToLookIn() {
		for _, key := range slices.Sorted(maps.Keys(c.Instances)) {
			if p := c.Instances[key].ArchivePassword; p != "" && !slices.Contains(out, p) {
				out = append(out, p)
			}
		}
	}
	return out
}

// credentialsToLookIn are the files given for this run, then this work
// folder's own as it is now (left out when it can't be read).
func credentialsToLookIn() []core.Credentials {
	list := givenCredentialsList()
	if core.ExistingFile(core.CredentialsPath()) {
		own, err := core.ReadCredentials()
		if err != nil {
			core.LogDebugErr(err, "This work folder's credentials file is not looked in")
			return list
		}
		list = append(list, own)
	}
	return list
}

// GivenPlaceAt finds the remote place of kind at location in the
// credentials files given for this run, then in this work folder's own (a
// removed instance's kept places): its logins and the password of the
// instance whose place it is.
func GivenPlaceAt(kind, location string) (l RemotePlace, password string, ok bool) {
	want := strings.TrimRight(strings.TrimSpace(location), "/")
	for _, c := range credentialsToLookIn() {
		for _, folder := range slices.Sorted(maps.Keys(c.Instances)) {
			entry := c.Instances[folder]
			if p, found := entry.Places[kind]; found && strings.TrimRight(p.Location, "/") == want {
				return locationFromPlace(p), entry.ArchivePassword, true
			}
		}
	}
	return RemotePlace{}, "", false
}

// givenCredentialsList are the credentials files given.
func givenCredentialsList() []core.Credentials {
	var list []core.Credentials
	for _, g := range givenStores() {
		g.mu.Lock()
		for _, f := range g.credentials {
			list = append(list, f.c)
		}
		g.mu.Unlock()
	}
	return list
}

// locationFromPlace is a place of the credentials file as restic is given it.
func locationFromPlace(p core.CredentialsPlace) RemotePlace {
	return RemotePlace{Location: p.Location, Variables: p.Variables, KeyFile: p.KeyFile, Local: p.Local}
}

// placeFromLocation is l as the credentials file holds it.
func placeFromLocation(l RemotePlace) core.CredentialsPlace {
	return core.CredentialsPlace{Location: l.Location, Variables: l.Variables, KeyFile: l.KeyFile, Local: l.Local}
}

// FillFromGiven completes the place of kind a recovery reads from with what
// the credentials files given for this run hold for that location: the
// logins and key file when l has neither, the password when password is
// empty. It says whether a given file had the place.
func FillFromGiven(kind string, l *RemotePlace, password *string) bool {
	given, pass, ok := GivenPlaceAt(kind, l.Location)
	if !ok {
		return false
	}
	logins := len(l.Variables) == 0 && l.KeyFile == ""
	if logins {
		l.Variables, l.KeyFile = given.Variables, given.KeyFile
	}
	filled := *password == "" && pass != ""
	if filled {
		*password = pass
	}
	core.LogDecision("", "recovery place").Str("kind", kind).Bool("logins from the file", logins).Bool("password from the file", filled).
		Msgf("The %s place of the recovery is in a credentials file given for this run.", kind)
	return true
}
