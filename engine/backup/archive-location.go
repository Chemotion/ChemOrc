package backup

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/Chemotion/chemOrc/core"
)

// ArchiveLocation is where an instance's archives are kept when that is not
// its archive folder: a restic location (s3:…, sftp:…), and what lets restic
// in. It is stored whole in the archive folder (ArchiveLocationFilename,
// owner-only), beside the password: with the folder it goes wherever the
// instance's backups go, and no backup, duplicate or support bundle holds it.
type ArchiveLocation struct {
	Location  string            `json:"location"`
	Variables map[string]string `json:"variables,omitempty"`
	// KeyFile is the content of the key file, not its path.
	KeyFile string `json:"keyFile,omitempty"`
}

// Backend is the storage the location names.
func (l ArchiveLocation) Backend() (core.ArchiveBackend, bool) {
	scheme, _, _ := strings.Cut(l.Location, ":")
	for _, b := range core.ArchiveBackends {
		if b.Scheme == scheme {
			return b, true
		}
	}
	return core.ArchiveBackend{}, false
}

// hide blacks out the location's own secret values in what restic printed.
func (l *ArchiveLocation) hide(out string) string {
	if l == nil {
		return out
	}
	b, _ := l.Backend()
	for name, value := range l.Variables {
		public := slices.ContainsFunc(b.Vars, func(v core.ArchiveVariable) bool { return v.Name == name && !v.Secret })
		if value != "" && !public {
			out = strings.ReplaceAll(out, value, "***")
		}
	}
	return out
}

var (
	archiveVariableName = regexp.MustCompile(`^[A-Z][A-Z0-9_]*$`)
	addressVariable     = regexp.MustCompile(`URL|ENDPOINT|SUFFIX`)
	// locationPassword finds user:password@ in a location, whatever the
	// password is made of; portInLocation tells host:port/folder@x from it.
	locationPassword = regexp.MustCompile(`//[^/@:]*:([^@]*)@`)
	portInLocation   = regexp.MustCompile(`^[0-9]+/`)
)

// Validate says what is wrong with the location or missing from it.
func (l ArchiveLocation) Validate() error {
	var schemes []string
	for _, b := range core.ArchiveBackends {
		schemes = append(schemes, b.Scheme+":")
	}
	b, ok := l.Backend()
	if !ok {
		return core.ToError("%q is no place for archives: it must start with one of %s (for example %s)", core.RedactSecrets(l.Location), strings.Join(schemes, ", "), core.ArchiveBackends[0].Example)
	}
	rest := strings.TrimPrefix(l.Location, b.Scheme+":")
	if strings.Trim(rest, "/:") == "" || strings.ContainsFunc(l.Location, func(r rune) bool { return r <= ' ' || r == 0x7f }) {
		return core.ToError("the location is not complete; it should look like %s", b.Example)
	}
	if m := locationPassword.FindStringSubmatch(l.Location); m != nil && !portInLocation.MatchString(m[1]) {
		return core.ToError("the location must not hold a password: it is shown and logged. Give the user name and the password (or the key file) apart from it")
	}
	for name, value := range l.Variables {
		known := slices.ContainsFunc(b.Vars, func(v core.ArchiveVariable) bool { return v.Name == name })
		if !archiveVariableName.MatchString(name) || !(known || slices.ContainsFunc(b.Prefixes, func(p string) bool { return strings.HasPrefix(name, p) })) {
			return core.ToError("%s is no setting of %s", name, b.Title)
		}
		if strings.ContainsAny(value, "\r\n\x00") {
			return core.ToError("the value of %s must be one line", name)
		}
	}
	var missing []string
	for _, v := range b.Vars {
		if v.Required && l.Variables[v.Name] == "" {
			missing = append(missing, core.ToSprintf("%s (%s)", v.Label, v.Name))
		}
	}
	if b.KeyFileRequired && strings.TrimSpace(l.KeyFile) == "" {
		missing = append(missing, "key file ("+b.KeyFile+")")
	}
	if len(missing) > 0 {
		return core.ToError("%s needs: %s", b.Title, strings.Join(missing, ", "))
	}
	if b.KeyFile == "" && l.KeyFile != "" {
		return core.ToError("%s takes no key file", b.Title)
	}
	return nil
}

// prepare writes what a restic container needs to get in, as files only their
// owner can read, and returns docker's and restic's arguments for them;
// nothing secret is in those. known hosts of SFTP are kept in dir. remove
// takes the files away again.
func (l ArchiveLocation) prepare(dir string) (dockerArgs, resticOptions []string, remove func(), err error) {
	var files []string
	remove = func() {
		for _, f := range files {
			_ = os.Remove(f)
		}
	}
	defer func() {
		if err != nil {
			remove()
		}
	}()
	write := func(kind, content string) (string, error) {
		if core.DryRun() {
			return filepath.Join(core.WorkDir.String(), ".archive-"+kind+"-dry-run"), nil
		}
		f, err := os.CreateTemp(core.WorkDir.String(), ".archive-"+kind+"-*") // created 0600
		if err != nil {
			return "", err
		}
		files = append(files, f.Name())
		_, err = f.WriteString(content)
		if errClose := f.Close(); err == nil {
			err = errClose
		}
		return f.Name(), err
	}
	variables := map[string]string{}
	for name, value := range l.Variables {
		if value != "" {
			variables[name] = value
		}
	}
	scheme, _, _ := strings.Cut(l.Location, ":")
	if l.KeyFile != "" {
		path, err := write("key", strings.TrimRight(strings.ReplaceAll(l.KeyFile, "\r\n", "\n"), "\n")+"\n") // ssh wants the last newline
		if err != nil {
			return nil, nil, remove, core.ToError("could not write the key file for restic: %w", err)
		}
		dockerArgs = append(dockerArgs, "-v", resticAbs(path)+":"+core.ArchiveKeyMount+":ro")
		if scheme == "gs" {
			variables["GOOGLE_APPLICATION_CREDENTIALS"] = core.ArchiveKeyMount
		}
	}
	if scheme == "sftp" {
		args := "-i " + core.ArchiveKeyMount + " -o IdentitiesOnly=yes -o BatchMode=yes -o StrictHostKeyChecking="
		if dir == "" {
			args += "no -o UserKnownHostsFile=/dev/null"
		} else {
			known := filepath.Join(dir, core.ArchiveKnownHostsFilename)
			if !core.DryRun() {
				f, err := os.OpenFile(known, os.O_CREATE|os.O_APPEND, core.PrivateFileMode)
				if err != nil {
					return nil, nil, remove, core.ToError("could not keep the host key of the SFTP server: %w", err)
				}
				_ = f.Close()
			}
			dockerArgs = append(dockerArgs, "-v", resticAbs(known)+":"+core.ArchiveKnownHostsMount)
			args += "accept-new -o UserKnownHostsFile=" + core.ArchiveKnownHostsMount
		}
		resticOptions = []string{"-o", "sftp.args=" + args}
	}
	if len(variables) > 0 {
		names := make([]string, 0, len(variables))
		for name := range variables {
			names = append(names, name)
		}
		sort.Strings(names)
		var env strings.Builder
		for _, name := range names {
			env.WriteString(name + "=" + variables[name] + "\n")
		}
		path, err := write("env", env.String())
		if err != nil {
			return nil, nil, remove, core.ToError("could not write the credentials for restic: %w", err)
		}
		dockerArgs = append(dockerArgs, "--env-file", resticAbs(path))
	}
	return dockerArgs, resticOptions, remove, nil
}

// readArchiveLocation reads the location stored in the archive folder dir;
// elsewhere is true when there is such a file, also one that can't be read.
func readArchiveLocation(dir string) (l *ArchiveLocation, elsewhere bool) {
	content, err := os.ReadFile(filepath.Join(dir, core.ArchiveLocationFilename))
	if os.IsNotExist(err) {
		return nil, false
	}
	l = &ArchiveLocation{}
	if err != nil || json.Unmarshal(content, l) != nil || l.Location == "" {
		return nil, true
	}
	return l, true
}

// archiveLocationIn is the location stored in dir, nil when the archives are
// in dir itself. A file that can't be read is an error: never a reason to
// take the folder for the repository.
func archiveLocationIn(dir string) (*ArchiveLocation, error) {
	l, elsewhere := readArchiveLocation(dir)
	if elsewhere && l == nil {
		return nil, core.ToError("%s, which says where the archives are, can't be read; set the place of the archives again", filepath.Join(dir, core.ArchiveLocationFilename))
	}
	return l, nil
}

// ArchiveFolderRepo says whether dir, an archive folder found by a recovery,
// leads to archives: it is a repository, or names one elsewhere (location).
func ArchiveFolderRepo(dir string) (location *ArchiveLocation, ok bool) {
	if l, elsewhere := readArchiveLocation(dir); elsewhere {
		return l, l != nil
	}
	return nil, core.ExistingFile(filepath.Join(dir, "config"))
}

// ArchivePlace is what may be shown of where an instance's archives are: the
// names of what is stored to get in, never the values.
type ArchivePlace struct {
	// Location is "" for the instance's archive folder, Folder.
	Location   string                `json:"location"`
	Folder     string                `json:"folder"`
	Set        []string              `json:"set"`
	HasKeyFile bool                  `json:"hasKeyFile"`
	Backends   []core.ArchiveBackend `json:"backends"`
	// FolderArchives: there are archives in the folder too (from before they
	// went elsewhere); they stay there, and are not listed.
	FolderArchives bool `json:"folderArchives"`
	// Problem is set when the stored location can't be read: setting it
	// again, or going back to the folder, repairs that.
	Problem string `json:"problem"`
}

// ArchivePlaceOf says where the archives of givenName are.
func ArchivePlaceOf(givenName string) (ArchivePlace, error) {
	p := ArchivePlace{Set: []string{}, Backends: core.ArchiveBackends}
	name := core.InternalNameOrEmpty(givenName)
	if name == "" {
		return p, core.ToError("invalid instance name")
	}
	p.Folder = resticRepoDir(name)
	l, err := archiveLocationIn(p.Folder)
	if err != nil {
		p.Problem = err.Error()
	}
	if l == nil {
		return p, nil
	}
	p.Location, p.HasKeyFile = l.Location, l.KeyFile != ""
	p.FolderArchives = core.ExistingFile(filepath.Join(p.Folder, "config"))
	for name, value := range l.Variables {
		if value != "" {
			p.Set = append(p.Set, name)
		}
	}
	sort.Strings(p.Set)
	return p, nil
}

// restic's exit codes for a repository that isn't there, and for a password
// that doesn't open it, and when it was ended: what timeout does once the
// time is over.
const (
	resticNoRepository  = 10
	resticWrongPassword = 12
	resticEnded         = 130
)

// resticReason is why restic failed, in one line, from what it printed: its
// last error, or, when it was ended while it tried again and again, the
// reason it gave for that. "" when it said nothing of the kind.
func resticReason(out string, ended bool) string {
	fatal, retried := "", ""
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		var msg struct {
			Type    string `json:"message_type"`
			Message string `json:"message"`
		}
		if json.Unmarshal([]byte(line), &msg) == nil && msg.Type == "exit_error" {
			fatal, _, _ = strings.Cut(msg.Message, "\n")
		} else if strings.HasPrefix(line, "Fatal: ") {
			fatal = line
		} else if _, rest, ok := strings.Cut(line, "returned error, retrying after "); ok {
			if _, why, ok := strings.Cut(rest, ": "); ok {
				retried = why
			}
		} else if why, ok := strings.CutPrefix(line, "subprocess ssh: "); ok {
			retried = why
		}
	}
	reason := strings.TrimPrefix(fatal, "Fatal: ")
	if retried != "" && (ended || strings.Contains(reason, "sftp session")) {
		reason = retried
	}
	return core.RedactSecrets(reason)
}

// unreachable matches a reason that came from the network, not from the
// storage itself.
var unreachable = regexp.MustCompile(`dial |lookup |i/o timeout|no route|connection reset|deadline exceeded`)

// openLocation lists the archives of a repository elsewhere (restic's JSON),
// after a short look whether it lets restic in at all: a storage that
// refuses, or isn't there, is told soon, and a long list still has its time.
func openLocation(repo ResticRepo) (out string, err error) {
	if out, err = repo.run(core.ArchiveReachSeconds, []string{"cat", "config"}, nil); err != nil {
		return out, err
	}
	return repo.run(core.ArchiveListSeconds, []string{"snapshots", "--json"}, nil)
}

// locationError is the error of a try of a location that failed for another
// reason than its repository or password; the log has all of restic's output.
func locationError(l ArchiveLocation, out string, err error) error {
	ended := core.ExitCodeOf(err) == resticEnded
	reason := resticReason(out, ended)
	if reason == "" {
		reason = err.Error()
	}
	if ended && (reason == "" || unreachable.MatchString(reason)) {
		return core.ToError("%s does not answer; check the address and the network (%s)", l.Location, reason)
	}
	return core.ToError("%s can't be used: %s", l.Location, reason)
}

// ArchiveLocationCheck is what a try of a location found.
type ArchiveLocationCheck struct {
	// Exists: a repository is there already, and the password opens it.
	Exists   bool `json:"exists"`
	Archives int  `json:"archives"`
	// Others are the instances (internal names) that made archives there and
	// are not this one.
	Others  []string `json:"others"`
	Message string   `json:"message"`
}

// ErrArchivesOfOthers refuses a location that holds another instance's
// archives: both would prune what the other keeps.
var ErrArchivesOfOthers = errors.New("the location holds the archives of another instance")

// ErrArchivePassword is the failure of a try that found archives the given
// password does not open: asking for theirs is the way on.
var ErrArchivePassword = errors.New("the archive password does not open them")

// archivePasswordError says so in its own words, and is an ErrArchivePassword.
type archivePasswordError struct{ msg string }

func (e archivePasswordError) Error() string        { return e.msg }
func (e archivePasswordError) Is(target error) bool { return target == ErrArchivePassword }

// completeLocation fills in what is stored for the same storage and was not
// given again: the interfaces never show it, so they can't send it back.
func completeLocation(givenName string, l ArchiveLocation) ArchiveLocation {
	l.Location = strings.TrimSpace(l.Location)
	variables := map[string]string{}
	stored, _ := readArchiveLocation(resticRepoDir(core.GetInternalName(givenName)))
	keep := stored != nil && sameStorage(*stored, l)
	for name, value := range l.Variables {
		// a variable can name the server, too
		if addressVariable.MatchString(name) && strings.TrimSpace(value) != "" && stored != nil && strings.TrimSpace(value) != stored.Variables[name] {
			keep = false
		}
	}
	if keep {
		for name, value := range stored.Variables {
			variables[name] = value
		}
		if strings.TrimSpace(l.KeyFile) == "" {
			l.KeyFile = stored.KeyFile
		}
	}
	for name, value := range l.Variables {
		if value = strings.TrimSpace(value); value != "" || !keep {
			variables[name] = value
		}
	}
	l.Variables = variables
	return l
}

// sameStorage: the same kind of storage on the same server. Stored
// credentials are never sent to another one.
func sameStorage(a, b ArchiveLocation) bool {
	server := func(l ArchiveLocation) string {
		scheme, rest, _ := strings.Cut(strings.TrimSpace(l.Location), ":")
		if scheme == "azure" || scheme == "gs" || scheme == "b2" || scheme == "swift" {
			return scheme // the account is in the credentials
		}
		protocol := ""
		if i := strings.Index(rest, "//"); i >= 0 {
			protocol, rest = rest[:i], rest[i+2:]
		}
		host, _, _ := strings.Cut(rest, "/")
		return scheme + ":" + protocol + "//" + strings.ToLower(host)
	}
	return server(a) == server(b)
}

// CheckArchiveLocation tries the location with the archive password of the
// instance (or password, for archives that are there already), and changes
// nothing, here or there.
func CheckArchiveLocation(givenName string, l ArchiveLocation, password string) (res ArchiveLocationCheck, err error) {
	done := core.ActionStart("archive location check", givenName)
	defer func() { done(err, recover()) }()
	name := core.InternalNameOrEmpty(givenName)
	if name == "" {
		return res, core.ToError("invalid instance name")
	}
	l = completeLocation(givenName, l)
	return checkArchiveLocation(givenName, name, l, password)
}

func checkArchiveLocation(givenName, name string, l ArchiveLocation, password string) (res ArchiveLocationCheck, err error) {
	res.Others = []string{}
	if err := l.Validate(); err != nil {
		return res, err
	}
	if core.Airgapped() {
		return res, core.ToError("this installation is air-gapped; its archives stay in the instance's folder")
	}
	if other := archiveLocationUser(givenName, l.Location); other != "" {
		return res, core.ToError("%s keeps its archives at %s already. Every instance needs a place of its own: add a folder to the location", other, l.Location)
	}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] would try the archive location %s", l.Location)
		res.Message = "[DRY-RUN] would try the location"
		return res, nil
	}
	if password == "" {
		password = ArchivePassword(givenName)
	}
	known := password != ""
	if !known {
		password = core.GetNewPassword() // restic wants one; it opens nothing
	}
	repo := ResticRepo{Label: givenName, Password: password, Location: &l, ReadOnly: true}
	out, errRun := openLocation(repo)
	if errRun != nil {
		switch core.ExitCodeOf(errRun) {
		case resticNoRepository:
			res.Message = "The location answers. There are no archives in it yet."
			return res, nil
		case resticWrongPassword:
			if !known {
				return res, archivePasswordError{core.ToSprintf("there are archives at %s already. Give their password to use them, or choose another folder for %s", l.Location, givenName)}
			}
			return res, archivePasswordError{core.ToSprintf("there are archives at %s already, and the password does not open them", l.Location)}
		}
		return res, locationError(l, out, errRun)
	}
	list, err := parseResticSnapshots(out)
	if err != nil {
		return res, err
	}
	res.Exists, res.Archives = true, len(list)
	stored, _ := readArchiveLocation(resticRepoDir(name))
	// the place it has already: all of it is its own, also what carries the
	// name of the instance this one replaced
	own := stored != nil && stored.Location == l.Location
	for _, a := range list {
		other := strings.TrimPrefix(a.Hostname, core.ArchiveHostPrefix)
		if !own && other != name && !slices.Contains(res.Others, other) {
			res.Others = append(res.Others, other)
		}
	}
	sort.Strings(res.Others)
	res.Message = core.ToSprintf("The location answers. It holds %d archive(s), and the password opens them.", len(list))
	if len(res.Others) > 0 {
		res.Message += " They are of " + strings.Join(res.Others, ", ") + "."
	}
	return res, nil
}

// archiveLocationUser is the other instance here whose archives are at
// location; "" for none.
func archiveLocationUser(givenName, location string) string {
	for _, other := range core.AllInstances() {
		if other == givenName {
			continue
		}
		if l, _ := readArchiveLocation(resticRepoDir(core.GetInternalName(other))); l != nil && strings.TrimRight(l.Location, "/") == strings.TrimRight(location, "/") {
			return other
		}
	}
	return ""
}

// SetArchiveLocation makes l the place of the instance's archives. It is
// tried first (CheckArchiveLocation); where there is no repository, one is
// made, with the instance's archive password. password opens archives that are
// there already, and becomes the instance's. takeOver accepts archives of
// another instance as this one's. Archives in the folder stay there. Nothing
// is stored unless all of it worked.
func SetArchiveLocation(givenName string, l ArchiveLocation, password string, takeOver bool) (res ArchiveLocationCheck, err error) {
	done := core.ActionStart("archive location", givenName)
	defer func() { done(err, recover()) }()
	name := core.InternalNameOrEmpty(givenName)
	if name == "" {
		return res, core.ToError("invalid instance name")
	}
	l = completeLocation(givenName, l)
	if res, err = checkArchiveLocation(givenName, name, l, password); err != nil || core.DryRun() {
		return res, err
	}
	if len(res.Others) > 0 && !takeOver {
		return res, core.ToError("%w: %s. Pruning the archives of %s would delete theirs too. Choose a folder of its own for %s, or confirm that they are its own from now on", ErrArchivesOfOthers, strings.Join(res.Others, ", "), givenName, givenName)
	}
	dir := resticRepoDir(name)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return res, err
	}
	// Setting a place again is the answer to a server whose key changed: the
	// key known so far goes before anything below talks to the server, and
	// what it learns now (restic init) is kept for every later use.
	if err := os.Remove(filepath.Join(dir, core.ArchiveKnownHostsFilename)); err != nil && !os.IsNotExist(err) {
		core.LogWarn(err, "The host key known so far could not be removed")
	}
	key := core.JoinKey(core.InstancesWord, givenName, core.ResticPasswordKey)
	if own := ArchivePassword(givenName); password != "" && password != own && (res.Exists || own == "") {
		// the instance's own password opens what it has archived so far
		if own != "" && resticRepoExists(name) {
			return res, core.ToError("the archives at %s have another password than the archives %s has already, and an instance has one only. Choose a new folder there for %s", l.Location, givenName, givenName)
		}
		core.Conf.Set(key, password)
		if err := core.WriteConfig(false); err != nil {
			core.Conf.Set(key, own)
			return res, err
		}
	}
	// saves the password before anything is made with it
	if password, err = GetResticPassword(givenName, !res.Exists); err != nil {
		return res, err
	}
	if !res.Exists {
		repo := ResticRepo{Label: givenName, Dir: dir, Password: password, Location: &l}
		if out, err := repo.run(core.ArchiveListSeconds, []string{"init"}, nil); err != nil {
			return res, core.ToError("%s can be reached, but no archive can be made there; may the account write? (%w)", l.Location, locationError(l, out, err))
		}
		res.Message = "The location is ready. New archives go there."
	}
	if err := saveArchiveLocation(dir, l); err != nil {
		return res, core.ToError("could not save the location: %w", err)
	}
	setArchiveStamp(name, newestArchiveTime(givenName, res))
	core.LogDecision(givenName, "archive location").Str("choice", l.Location).Bool("existed", res.Exists).Int("archives", res.Archives).Strs("others", res.Others).
		Msgf("The archives of %s are kept at %s from now on.", givenName, l.Location)
	return res, nil
}

// newestArchiveTime asks for the newest archive at a location that held some.
func newestArchiveTime(givenName string, res ArchiveLocationCheck) *time.Time {
	if res.Archives == 0 {
		return nil
	}
	list, err := ResticSnapshots(givenName)
	if err != nil || len(list) == 0 {
		return nil
	}
	return &list[0].Time
}

// setArchiveStamp makes the freshness check see the archives of the place
// that counts now.
func setArchiveStamp(name string, at *time.Time) {
	var err error
	if at != nil {
		err = WriteArchiveStamp(name, *at)
	} else if err = os.Remove(filepath.Join(core.InstanceArchiveDir(name), core.ArchiveStampFilename)); os.IsNotExist(err) {
		err = nil
	}
	if err != nil {
		core.LogWarn(err, "The time of the newest archive could not be recorded; its age will show wrong")
	}
}

// ArchiveLocationLocal keeps the archives in the instance's folder again.
// Those elsewhere stay there, with the password they have; the credentials
// stored for that place go.
func ArchiveLocationLocal(givenName string) (err error) {
	done := core.ActionStart("archive location local", givenName)
	defer func() { done(err, recover()) }()
	name := core.InternalNameOrEmpty(givenName)
	if name == "" {
		return core.ToError("invalid instance name")
	}
	dir := resticRepoDir(name)
	l, elsewhere := readArchiveLocation(dir)
	if !elsewhere {
		return nil
	}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] would keep the archives of %s in %s again", givenName, dir)
		return nil
	}
	for _, f := range []string{core.ArchiveLocationFilename, core.ArchiveKnownHostsFilename} {
		if err := os.Remove(filepath.Join(dir, f)); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	setArchiveStamp(name, newestArchiveTime(givenName, ArchiveLocationCheck{Archives: boolCount(resticRepoExists(name))}))
	was := "a place that could not be read"
	if l != nil {
		was = l.Location
	}
	core.LogDecision(givenName, "archive location").Str("choice", "folder").Str("was", was).
		Msgf("The archives of %s are kept in %s again. The ones at %s stay there.", givenName, dir, was)
	return nil
}

func boolCount(b bool) int {
	if b {
		return 1
	}
	return 0
}

// ArchivesAt lists the archives at a location, newest first, by the internal
// name of the instance that made them: what a recovery from a bucket starts
// with, on a machine that knows nothing of them but the location, what lets
// restic in, and the password.
func ArchivesAt(l ArchiveLocation, password string) (repo ResticRepo, byInstance map[string][]ResticSnapshotInfo, err error) {
	if err := l.Validate(); err != nil {
		return repo, nil, err
	}
	if password == "" {
		return repo, nil, core.ToError("the archives at %s can't be opened without their password", l.Location)
	}
	repo = ResticRepo{Label: l.Location, Password: password, Location: &l, ReadOnly: true}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] would list the archives at %s", l.Location)
		return repo, nil, nil
	}
	out, err := openLocation(repo)
	switch core.ExitCodeOf(err) {
	case resticNoRepository:
		return repo, nil, core.ToError("there are no archives at %s", l.Location)
	case resticWrongPassword:
		return repo, nil, archivePasswordError{core.ToSprintf("the password does not open the archives at %s", l.Location)}
	}
	if err != nil {
		return repo, nil, locationError(l, out, err)
	}
	list, err := parseResticSnapshots(out)
	if err != nil {
		return repo, nil, err
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Time.After(list[j].Time) })
	byInstance = map[string][]ResticSnapshotInfo{}
	for _, a := range list {
		if name, ok := strings.CutPrefix(a.Hostname, core.ArchiveHostPrefix); ok {
			byInstance[name] = append(byInstance[name], a)
		}
	}
	return repo, byInstance, nil
}

// KeepArchiveLocation makes the location a recovery read from the place of
// the recovered instance's archives, with their password. It is refused when
// another instance here archives there.
func KeepArchiveLocation(givenName, internal string, l ArchiveLocation, password string) error {
	if other := archiveLocationUser(givenName, l.Location); other != "" {
		return core.ToError("%s keeps its archives at %s already", other, l.Location)
	}
	dir := resticRepoDir(internal)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	if err := WriteArchivePasswordFile(dir, password); err != nil {
		return err
	}
	return saveArchiveLocation(dir, l)
}

// saveArchiveLocation writes the location into the archive folder dir.
func saveArchiveLocation(dir string, l ArchiveLocation) error {
	content, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	return writePrivateFile(filepath.Join(dir, core.ArchiveLocationFilename), append(content, '\n'))
}
