package backup

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/Chemotion/chemOrc/core"
)

// Credentials files given for this run besides the work folder's own: a copy
// a recovery was given (--credentials-file), or the one of a work folder it
// scans. They are read, never changed; what a recovery keeps of them goes
// into this work folder's file. The work folder's own file is looked in
// after them, read as it is at each look: it keeps the entries of removed
// instances, under <internal>.removed-<stamp>, whose backups stayed here.
var (
	givenCredentialsMu sync.Mutex
	givenCredentials   []givenCredentialsFile
)

type givenCredentialsFile struct {
	path string
	c    core.Credentials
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
	givenCredentialsMu.Lock()
	defer givenCredentialsMu.Unlock()
	if i := slices.IndexFunc(givenCredentials, func(g givenCredentialsFile) bool { return g.path == abs }); i >= 0 {
		givenCredentials[i].c = c
	} else {
		givenCredentials = append(givenCredentials, givenCredentialsFile{path: abs, c: c})
	}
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

// openRequests counts the requests of a long-running process (the
// dashboard) that may give credentials or key files (GivenForRequest).
var (
	openRequestsMu sync.Mutex
	openRequests   int
)

// GivenForRequest marks a request of a long-running process that may give
// credentials files (AddCredentialsFile) or key files (AddKeyFile) for its
// own use; the function it returns ends it. When the last request that is
// open ends, everything given is forgotten: a copy of another
// installation's logins and keys lives no longer than the requests that
// use it, and requests that overlap share what they gave. A command-line
// run never calls it: what it is given lasts for the run.
func GivenForRequest() (end func()) {
	openRequestsMu.Lock()
	openRequests++
	openRequestsMu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			openRequestsMu.Lock()
			defer openRequestsMu.Unlock()
			if openRequests--; openRequests == 0 {
				forgetGiven()
				core.LogDebug("Forgot the credentials and key files given for the requests that ended.")
			}
		})
	}
}

// forgetGiven forgets the credentials and key files given so far.
func forgetGiven() {
	keyringMu.Lock()
	clear(givenKeys)
	keyringMu.Unlock()
	givenCredentialsMu.Lock()
	givenCredentials = nil
	givenCredentialsMu.Unlock()
}

// ResetGivenCredentialsForTest forgets the credentials files given for this
// run.
func ResetGivenCredentialsForTest() {
	givenCredentialsMu.Lock()
	defer givenCredentialsMu.Unlock()
	givenCredentials = nil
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

// givenCredentialsList are the files given for this run.
func givenCredentialsList() []core.Credentials {
	givenCredentialsMu.Lock()
	defer givenCredentialsMu.Unlock()
	list := make([]core.Credentials, 0, len(givenCredentials))
	for _, g := range givenCredentials {
		list = append(list, g.c)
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
