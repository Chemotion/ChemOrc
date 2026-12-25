package backup

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Chemotion/chemOrc/core"
)

// RemotePlace is the remote place of an instance's archives or
// snapshots: a restic location (s3:…, sftp:…), and what lets restic in. It
// is stored whole in the credentials file (core.CredentialsFilename), in the
// entry of the instance folder beside the archive password: the entry goes
// wherever the instance's backups go, and no backup, duplicate or support
// bundle holds it.
type RemotePlace struct {
	Location  string            `json:"location"`
	Variables map[string]string `json:"variables,omitempty"`
	// KeyFile is the content of the key file, not its path.
	KeyFile string `json:"keyFile,omitempty"`
	// Local: the kind is kept on this computer too, and each run sends what
	// it makes to the place as well; false: it is kept only at the place,
	// where each run sends it (a snapshot set passes through the backup
	// folder, an archive is made there). A place stored before both were possible has
	// none: it replaced the archive folder, and still does.
	Local bool `json:"local,omitempty"`
}

// Backend is the storage the location names.
func (l RemotePlace) Backend() (core.RemoteBackend, bool) {
	scheme, _, _ := strings.Cut(l.Location, ":")
	for _, b := range core.RemoteBackends {
		if b.Scheme == scheme {
			return b, true
		}
	}
	return core.RemoteBackend{}, false
}

// hide blacks out the location's own secret values in what restic printed.
func (l *RemotePlace) hide(out string) string {
	if l == nil {
		return out
	}
	b, _ := l.Backend()
	for name, value := range l.Variables {
		public := slices.ContainsFunc(b.Vars, func(v core.PlaceVariable) bool { return v.Name == name && !v.Secret })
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
func (l RemotePlace) Validate() error {
	var schemes []string
	for _, b := range core.RemoteBackends {
		schemes = append(schemes, b.Scheme+":")
	}
	b, ok := l.Backend()
	if !ok {
		return core.ToError("%q is no place for archives: it must start with one of %s (for example %s)", core.RedactSecrets(l.Location), strings.Join(schemes, ", "), core.RemoteBackends[0].Example)
	}
	rest := strings.TrimPrefix(l.Location, b.Scheme+":")
	if strings.Trim(rest, "/:") == "" || strings.ContainsFunc(l.Location, func(r rune) bool { return r <= ' ' || r == 0x7f }) {
		return core.ToError("the location is not complete; it should look like %s", b.Example)
	}
	if m := locationPassword.FindStringSubmatch(l.Location); m != nil && !portInLocation.MatchString(m[1]) {
		return core.ToError("the location must not hold a password: it is shown and logged. Give the user name and the password (or the key file) apart from it")
	}
	if b.Scheme == "sftp" {
		authority, port := sftpTarget(l.Location)
		if strings.HasPrefix(authority, "-") || strings.Contains(authority, "@-") {
			return core.ToError("the server's name or the user name in the location must not start with a dash")
		}
		if n, err := strconv.Atoi(port); port != "" && (err != nil || n < 1 || n > 65535) {
			return core.ToError("%q in the location is no port", port)
		}
	}
	for name, value := range l.Variables {
		known := slices.ContainsFunc(b.Vars, func(v core.PlaceVariable) bool { return v.Name == name })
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
func (l RemotePlace) prepare(dir string) (dockerArgs, resticOptions []string, remove func(), err error) {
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
			return filepath.Join(core.WorkDir, core.PlaceScratchPrefix+kind+"-dry-run"), nil
		}
		f, err := os.CreateTemp(core.WorkDir, core.PlaceScratchPrefix+kind+"-*") // created 0600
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
		path, err := write(placeScratchKey, strings.TrimRight(strings.ReplaceAll(l.KeyFile, "\r\n", "\n"), "\n")+"\n") // ssh wants the last newline
		if err != nil {
			return nil, nil, remove, core.ToError("could not write the key file for restic: %w", err)
		}
		dockerArgs = append(dockerArgs, "-v", resticAbs(path)+":"+core.PlaceKeyMount+":ro")
		if scheme == "gs" {
			variables["GOOGLE_APPLICATION_CREDENTIALS"] = core.PlaceKeyMount
		}
	}
	if scheme == "sftp" {
		args := "-i " + core.PlaceKeyMount + " -o IdentitiesOnly=yes -o BatchMode=yes -o StrictHostKeyChecking="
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
		slices.Sort(names)
		var env strings.Builder
		for _, name := range names {
			env.WriteString(name + "=" + variables[name] + "\n")
		}
		path, err := write(placeScratchEnv, env.String())
		if err != nil {
			return nil, nil, remove, core.ToError("could not write the credentials for restic: %w", err)
		}
		dockerArgs = append(dockerArgs, "--env-file", resticAbs(path))
	}
	return dockerArgs, resticOptions, remove, nil
}

// readPlace reads the remote place of kind of the instance whose internal
// name is name from the credentials file; elsewhere is true when it has one,
// also when the file can't be read (never a reason to take the folder for
// the repository).
func readPlace(name, kind string) (l *RemotePlace, elsewhere bool) {
	c, err := core.ReadCredentials()
	if err != nil {
		core.LogDebugErr(err, "The remote place of the %ss of %s can't be read", kind, name)
		return nil, true
	}
	p, ok := c.Of(name).Places[kind]
	if !ok {
		return nil, false
	}
	if p.Location == "" {
		return nil, true
	}
	place := locationFromPlace(p)
	return &place, true
}

// placeIn is readPlace with a place that can't be read as an error.
func placeIn(name, kind string) (*RemotePlace, error) {
	l, elsewhere := readPlace(name, kind)
	if elsewhere && l == nil {
		if _, err := core.ReadCredentials(); err != nil {
			return nil, core.ToError("the remote place of the %ss can't be read: %w", kind, err)
		}
		return nil, core.ToError("the remote place of the %ss in %s is not complete; set it again", kind, core.CredentialsPath())
	}
	return l, nil
}

// placeDir is the folder of the backups of kind on this computer: the
// backup folder for snapshots, the archive folder for archives. The SSH
// host keys of an SFTP place are kept there (ArchiveKnownHostsFilename).
func placeDir(name, kind string) string {
	if kind == core.BackupKindSnapshot {
		return core.InstanceBackupDir(name)
	}
	return resticRepoDir(name)
}

// validKind refuses anything but the two kinds of backup.
func validKind(kind string) error {
	if kind != core.BackupKindSnapshot && kind != core.BackupKindArchive {
		return core.ToError("%q is no kind of backup: %s or %s", kind, core.BackupKindSnapshot, core.BackupKindArchive)
	}
	return nil
}

// ArchiveFolderRepo says whether dir, an archive folder found by a recovery,
// leads to archives: it is a repository, or place (the archive place of its
// instance in a credentials file given for the run) names one elsewhere.
func ArchiveFolderRepo(dir string, place *core.CredentialsPlace) (location *RemotePlace, ok bool) {
	if place != nil {
		if place.Location == "" {
			return nil, false
		}
		l := locationFromPlace(*place)
		return &l, true
	}
	return nil, core.ExistingFile(filepath.Join(dir, "config"))
}

// PlaceInfo is what may be shown of where an instance's archives or
// snapshots (Kind) are: the names of what is stored to get in, never the
// values.
type PlaceInfo struct {
	Kind string `json:"kind"`
	// Location is "" without a remote place: the kind is kept in Folder.
	Location string `json:"location"`
	// Local: the kind is kept on this computer (always, without a remote
	// place; with one, when it goes to both).
	Local      bool                 `json:"local"`
	Folder     string               `json:"folder"`
	Set        []string             `json:"set"`
	HasKeyFile bool                 `json:"hasKeyFile"`
	Backends   []core.RemoteBackend `json:"backends"`
	// ReachSeconds is the longest a try of a place can take.
	ReachSeconds int `json:"reachSeconds"`
	// FolderArchives: there are archives in the folder too (from before they
	// went elsewhere); they stay there, and are not listed.
	FolderArchives bool `json:"folderArchives"`
	// Problem is set when the stored location can't be read: setting it
	// again, or going back to the folder, repairs that.
	Problem string `json:"problem"`
}

// PlaceOf says where the backups of kind of givenName are.
func PlaceOf(givenName, kind string) (PlaceInfo, error) {
	p := PlaceInfo{Kind: kind, Local: true, Set: []string{}, Backends: core.RemoteBackends, ReachSeconds: core.PlaceReachSeconds}
	if err := validKind(kind); err != nil {
		return p, err
	}
	name := core.InternalNameOrEmpty(givenName)
	if name == "" {
		return p, core.ToError("invalid instance name")
	}
	p.Folder = placeDir(name, kind)
	l, err := placeIn(name, kind)
	if err != nil {
		p.Problem = err.Error()
	}
	if l == nil {
		return p, nil
	}
	p.Location, p.HasKeyFile, p.Local = l.Location, l.KeyFile != "", l.Local
	p.FolderArchives = kind == core.BackupKindArchive && !l.Local && core.ExistingFile(filepath.Join(p.Folder, "config"))
	for name, value := range l.Variables {
		if value != "" {
			p.Set = append(p.Set, name)
		}
	}
	slices.Sort(p.Set)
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
	for line := range strings.SplitSeq(out, "\n") {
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
	} else if ended && strings.HasSuffix(reason, "context canceled") {
		reason = "" // restic was stopped while it waited: nothing answered
	}
	return core.RedactSecrets(reason)
}

// unreachable matches a reason that came from the network, not from the
// storage itself.
var unreachable = regexp.MustCompile(`dial |lookup |i/o timeout|no route|connection reset|deadline exceeded`)

// sshAway matches what ssh says when it finds no server. restic does not try
// again after it, as it does with a storage reached over HTTP: it fails at
// once, before its bound.
var sshAway = regexp.MustCompile(`^ssh: (connect to host|Could not resolve hostname) `)

// openLocation lists the archives of a repository elsewhere (restic's JSON),
// after a short look whether it lets restic in at all: a storage that
// refuses, or isn't there, is told soon, and a long list still has its time.
func openLocation(repo ResticRepo) (out string, err error) {
	if out, err = repo.run(core.PlaceReachSeconds, []string{"cat", "config"}, nil); err != nil {
		return out, err
	}
	return repo.run(core.ArchiveListSeconds, []string{"snapshots", "--json"}, nil)
}

// answers is the short look of openLocation on its own: an error when the
// place of a repository elsewhere does not let restic in within
// PlaceReachSeconds. What follows has no such bound, and restic's own tries
// go on for many minutes. A repository on this computer always answers.
func (r ResticRepo) answers() error {
	if r.Location == nil {
		return nil
	}
	args := []string{"cat", "config"}
	if !r.ReadOnly {
		args = append(args, "--no-lock")
	}
	out, err := r.run(core.PlaceReachSeconds, args, nil)
	if placeAway(out, err) {
		return &RemotePlaceError{locationError(*r.Location, out, err)}
	}
	if err != nil {
		return core.ToError("%s could not be read: %w", r.Location.Location, err)
	}
	return nil
}

// placeAway reports whether a failed run of restic found no server: it was
// ended while it waited for one, or ssh or the network said so.
func placeAway(out string, err error) bool {
	if err == nil {
		return false
	}
	reason := resticReason(out, false)
	return endedByTimeout(err) || sshAway.MatchString(reason) || unreachable.MatchString(reason)
}

// s3NoBucket is how an S3 storage tells that the bucket of a location is not
// there (NoSuchBucket).
const s3NoBucket = "The specified bucket does not exist"

// locationError is the error of a try of a location that failed for another
// reason than its repository or password; the log has all of restic's output.
func locationError(l RemotePlace, out string, err error) error {
	ended := endedByTimeout(err)
	reason := resticReason(out, ended)
	silent := reason == ""
	if silent {
		reason = err.Error()
		if ended {
			reason = "timed out"
		}
	}
	if ended && (silent || unreachable.MatchString(reason)) || sshAway.MatchString(reason) {
		return core.ToError("%s does not answer; check the address and the network (%s)", l.Location, reason)
	}
	return core.ToError("%s can't be used: %s", l.Location, reason)
}

// PlaceCheck is what a try of a location found.
type PlaceCheck struct {
	// Exists: a repository is there already, and the password opens it.
	Exists   bool `json:"exists"`
	Archives int  `json:"archives"`
	// Others are the instances (internal names) that made archives there and
	// are not this one.
	Others  []string `json:"others"`
	Message string   `json:"message"`
	// KeptKey is the kept key of the credentials file the logins of the
	// former place are under, when another one replaced it.
	KeptKey string `json:"keptKey,omitempty"`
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
func completeLocation(givenName, kind string, l RemotePlace) RemotePlace {
	l.Location = strings.TrimSpace(l.Location)
	variables := map[string]string{}
	stored, _ := readPlace(core.GetInternalName(givenName), kind)
	keep := stored != nil && sameStorage(*stored, l)
	for name, value := range l.Variables {
		// a variable can name the server, too
		if addressVariable.MatchString(name) && strings.TrimSpace(value) != "" && stored != nil && strings.TrimSpace(value) != stored.Variables[name] {
			keep = false
		}
	}
	if keep {
		maps.Copy(variables, stored.Variables)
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
func sameStorage(a, b RemotePlace) bool {
	server := func(l RemotePlace) string {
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

// CheckLocation tries the location as the remote place of the backups of
// kind with the archive password of the instance (or password, for archives
// that are there already), and changes nothing, here or there.
func CheckLocation(givenName, kind string, l RemotePlace, password string) (res PlaceCheck, err error) {
	done := core.ActionStart(kind+" location check", givenName)
	defer func() { done(err, recover()) }()
	if err := validKind(kind); err != nil {
		return res, err
	}
	name := core.InternalNameOrEmpty(givenName)
	if name == "" {
		return res, core.ToError("invalid instance name")
	}
	l = completeLocation(givenName, kind, l)
	return checkPlaceAt(givenName, name, kind, l, password)
}

func checkPlaceAt(givenName, name, kind string, l RemotePlace, password string) (res PlaceCheck, err error) {
	res.Others = []string{}
	if err := l.Validate(); err != nil {
		return res, err
	}
	if core.Airgapped() {
		return res, core.ToError("this installation is air-gapped; its %ss stay in the instance's folder", kind)
	}
	if other, what := locationUser(givenName, kind, l.Location); other != "" {
		return res, core.ToError("%s keeps its %ss at %s already. Every place needs a folder of its own: add a folder to the location", other, what, l.Location)
	}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] would try the %s location %s", kind, l.Location)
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
		if strings.Contains(out, s3NoBucket) {
			// restic makes the bucket with the repository (restic init)
			res.Message = "The location answers. Its bucket is not there yet; it is made when the place is set."
			return res, nil
		}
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
	for _, a := range list {
		switch tagged := slices.Contains(a.Tags, core.RemoteSnapshotTag); {
		case kind == core.BackupKindSnapshot && !tagged:
			return res, core.ToError("%s holds archives; the snapshots need a place of their own: add a folder to the location", l.Location)
		case kind == core.BackupKindArchive && tagged:
			return res, core.ToError("%s holds snapshot sets; the archives need a place of their own: add a folder to the location", l.Location)
		}
	}
	res.Exists, res.Archives = true, len(list)
	stored, _ := readPlace(name, kind)
	// the place it has already: all of it is its own, also what carries the
	// name of the instance this one replaced
	own := stored != nil && stored.Location == l.Location
	for _, a := range list {
		other := strings.TrimPrefix(a.Hostname, core.ArchiveHostPrefix)
		if !own && other != name && !slices.Contains(res.Others, other) {
			res.Others = append(res.Others, other)
		}
	}
	slices.Sort(res.Others)
	res.Message = core.ToSprintf("The location answers. It holds %d archive(s), and the password opens them.", len(list))
	if len(res.Others) > 0 {
		res.Message += " They are of " + strings.Join(res.Others, ", ") + "."
	}
	return res, nil
}

// locationUser is the instance here whose backups other than givenName's of
// kind are at location, and their kind; "" for none. Every place is one
// instance's, and holds one kind.
func locationUser(givenName, kind, location string) (who, what string) {
	for _, other := range core.AllInstances() {
		for _, k := range []string{core.BackupKindSnapshot, core.BackupKindArchive} {
			if other == givenName && k == kind {
				continue
			}
			if l, _ := readPlace(core.GetInternalName(other), k); l != nil && strings.TrimRight(l.Location, "/") == strings.TrimRight(location, "/") {
				return other, k
			}
		}
	}
	return "", ""
}

// SetLocation makes l the remote place of the backups of kind; l.Local says
// whether they are kept on this computer too. It is tried first
// (CheckLocation); where there is no repository, one is made, with the
// instance's archive password. password opens backups that are there already,
// and becomes the instance's. takeOver accepts archives of another instance
// as this one's. What is in the folder stays there. Nothing is stored unless
// all of it worked. A snapshot place is a restic repository opened with the
// instance's archive password, as its archives are.
func SetLocation(givenName, kind string, l RemotePlace, password string, takeOver bool) (res PlaceCheck, err error) {
	done := core.ActionStart(kind+" location", givenName)
	defer func() { done(err, recover()) }()
	if err := validKind(kind); err != nil {
		return res, err
	}
	name := core.InternalNameOrEmpty(givenName)
	if name == "" {
		return res, core.ToError("invalid instance name")
	}
	l = completeLocation(givenName, kind, l)
	if res, err = checkPlaceAt(givenName, name, kind, l, password); err != nil || core.DryRun() {
		return res, err
	}
	if len(res.Others) > 0 && !takeOver {
		return res, core.ToError("%w: %s. Pruning the %ss of %s would delete theirs too. Choose a folder of its own for %s, or confirm that they are its own from now on", ErrArchivesOfOthers, strings.Join(res.Others, ", "), kind, givenName, givenName)
	}
	dir := placeDir(name, kind)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return res, err
	}
	if own := ArchivePassword(givenName); password != "" && password != own && (res.Exists || own == "") {
		// the instance's own password opens what it has archived so far
		if own != "" && hasRepository(name) {
			return res, core.ToError("the %ss at %s have another password than the backups %s has already, and an instance has one only. Choose a new folder there for %s", kind, l.Location, givenName, givenName)
		}
		if err := SetArchivePasswordOf(name, password); err != nil {
			return res, err
		}
	}
	// Setting a place again is the answer to a server whose key changed: the
	// key known so far goes after the checks that can refuse this and before anything below talks to the server, and
	// what it learns now (restic init) is kept for every later use.
	// When this fails, the place kept so far has its known key again.
	knownHosts := filepath.Join(dir, core.ArchiveKnownHostsFilename)
	if known, errRead := os.ReadFile(knownHosts); errRead == nil {
		defer func() {
			if err == nil {
				return
			}
			if errBack := core.WriteFileAtomic(knownHosts, known, core.PrivateFileMode); errBack != nil {
				core.LogWarn(errBack, "The host key known so far could not be put back")
			}
		}()
	}
	if err := os.Remove(knownHosts); err != nil && !os.IsNotExist(err) {
		core.LogWarn(err, "The host key known so far could not be removed")
	}
	// saves the password before anything is made with it
	if password, err = GetResticPassword(givenName, !res.Exists); err != nil {
		return res, err
	}
	if !res.Exists {
		repo := ResticRepo{Label: givenName, Dir: dir, Password: password, Location: &l}
		args, mounts := []string{"init"}, []string(nil)
		if local := resticRepoDir(name); kind == core.BackupKindArchive && l.Local && core.ExistingFile(filepath.Join(local, "config")) {
			// the archives copied there from here deduplicate as here
			args = append(args, "--from-repo", core.RemoteFromRepoMount, "--from-password-file", core.ResticPasswordMount, "--copy-chunker-params")
			mounts = []string{"-v", resticAbs(local) + ":" + core.RemoteFromRepoMount}
		}
		if out, err := repo.run(core.ArchiveListSeconds, args, mounts); err != nil {
			return res, core.ToError("%s can be reached, but no %s can be kept there; may the account write? (%w)", l.Location, kind, locationError(l, out, err))
		}
		res.Message = core.ToSprintf("The location is ready. New %ss go there.", kind)
	} else if strings.HasPrefix(l.Location, "sftp:") {
		// the repository is there: the server's host key is learned now,
		// as restic init learns it, not at the first backup
		repo := ResticRepo{Label: givenName, Dir: dir, Password: password, Location: &l}
		// --no-lock: a read, which another machine's lock must not stop
		if out, err := repo.run(core.PlaceReachSeconds, []string{"cat", "config", "--no-lock"}, nil); err != nil {
			return res, core.ToError("could not learn the host key of the server of %s: %w", l.Location, locationError(l, out, err))
		}
		core.LogDecision(givenName, kind+" location").Str("choice", "host key learned").Str("location", l.Location).
			Msgf("Learned the host key of the server of %s; a later change of it is refused.", l.Location)
	}
	former, _ := readPlace(name, kind)
	if res.KeptKey, err = replacePlace(name, kind, l); err != nil {
		return res, core.ToError("could not save the location: %w", err)
	}
	if res.KeptKey != "" && former != nil {
		notice := PlaceLoginsKeptNotice(givenName, kind, former.Location, res.KeptKey)
		core.LogDecision(givenName, kind+" location").Str("choice", "former logins kept").Str("was", former.Location).Str("logins kept under", res.KeptKey).Msg(notice)
		res.Message = strings.TrimSpace(res.Message + " " + notice)
	}
	if kind == core.BackupKindArchive && !l.Local {
		setArchiveStamp(name, newestArchiveTime(givenName, res))
	}
	where := map[bool]string{true: "on this computer and at " + l.Location, false: "only at " + l.Location}[l.Local]
	core.LogDecision(givenName, kind+" location").Str("choice", l.Location).Bool("local", l.Local).Bool("existed", res.Exists).Int("backups", res.Archives).Strs("others", res.Others).
		Msgf("The %ss of %s are kept %s from now on.", kind, givenName, where)
	return res, nil
}

// hasRepository: the instance has a restic repository, of any kind or place;
// they all open with its one password.
func hasRepository(name string) bool {
	if core.ExistingFile(filepath.Join(resticRepoDir(name), "config")) {
		return true
	}
	for _, kind := range []string{core.BackupKindSnapshot, core.BackupKindArchive} {
		if _, elsewhere := readPlace(name, kind); elsewhere {
			return true
		}
	}
	return false
}

// KeptLocally reports whether the backups of kind of givenName are kept on
// this computer: always without a remote place, and with one when they go
// to both.
func KeptLocally(givenName, kind string) bool {
	l, elsewhere := readPlace(core.GetInternalName(givenName), kind)
	return !elsewhere || (l != nil && l.Local)
}

// SetPlaceLocal says whether the backups of kind, which have a remote
// place, are kept on this computer too (local) or only at the place. What
// is here stays here either way; the next run of the kind writes to the
// places as they are then.
func SetPlaceLocal(givenName, kind string, local bool) (err error) {
	done := core.ActionStart(kind+" places", givenName)
	defer func() { done(err, recover()) }()
	if err := validKind(kind); err != nil {
		return err
	}
	name := core.InternalNameOrEmpty(givenName)
	if name == "" {
		return core.ToError("invalid instance name")
	}
	l, err := placeIn(name, kind)
	if err != nil {
		return err
	}
	if l == nil {
		return NoRemotePlaceError(givenName, kind)
	}
	if l.Local == local {
		core.LogInfo("The %ss of %s are kept that way already.", kind, givenName)
		return nil
	}
	where := map[bool]string{true: "on this computer and at " + l.Location, false: "only at " + l.Location}[local]
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] would keep the %ss of %s %s", kind, givenName, where)
		return nil
	}
	l.Local = local
	if err := savePlace(name, kind, *l); err != nil {
		return core.ToError("could not save the place: %w", err)
	}
	if kind == core.BackupKindArchive {
		setArchiveStamp(name, newestArchiveTime(givenName, PlaceCheck{Archives: boolCount(resticRepoExists(name))}))
	}
	core.LogDecision(givenName, kind+" places").Str("choice", map[bool]string{true: "both", false: "remote"}[local]).Str("location", l.Location).
		Msgf("The %ss of %s are kept %s from now on; what is on this computer stays.", kind, givenName, where)
	return nil
}

// RemotePlaceRepo is the repository at the remote place of givenName's
// backups of kind: where they are copied to when they are kept here too,
// the only one when they aren't.
func RemotePlaceRepo(givenName, kind string) (ResticRepo, error) {
	name := core.InternalNameOrEmpty(givenName)
	if name == "" {
		return ResticRepo{}, core.ToError("invalid instance name")
	}
	l, err := placeIn(name, kind)
	if err != nil {
		return ResticRepo{}, err
	}
	if l == nil {
		return ResticRepo{}, NoRemotePlaceError(givenName, kind)
	}
	password, err := GetResticPassword(givenName, false)
	if err != nil {
		return ResticRepo{}, err
	}
	return ResticRepo{Label: givenName, Dir: placeDir(name, kind), Password: password, Location: l}, nil
}

// newestArchiveTime asks for the newest archive at a location that held some.
func newestArchiveTime(givenName string, res PlaceCheck) *time.Time {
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

// RemoveLocation keeps the backups of kind only on this computer again (see
// RemoveLocationKeeping).
func RemoveLocation(givenName, kind string) error {
	_, err := RemoveLocationKeeping(givenName, kind)
	return err
}

// RemoveLocationKeeping keeps the backups of kind only on this computer
// again. The backups at the former place stay there, and so do the logins
// that reach them: they move out of the instance's entry of the credentials
// file into a kept one (core.Credentials.KeepAside), with the password that
// opens that place and, for snapshots, the backup keys, so that
// `system maintain credentials forget` drops them once that data is gone.
// It returns the kept key ("" when nothing was kept: no place, a dry run).
func RemoveLocationKeeping(givenName, kind string) (keptKey string, err error) {
	defer ForgetSharedListings()
	done := core.ActionStart(kind+" location local", givenName)
	defer func() { done(err, recover()) }()
	if err := validKind(kind); err != nil {
		return "", err
	}
	name := core.InternalNameOrEmpty(givenName)
	if name == "" {
		return "", core.ToError("invalid instance name")
	}
	dir := placeDir(name, kind)
	l, elsewhere := readPlace(name, kind)
	if !elsewhere {
		return "", nil
	}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] would keep the %ss of %s in %s again, and the logins of the former place under a kept key", kind, givenName, dir)
		return "", nil
	}
	if keptKey, err = keepPlaceAside(name, kind); err != nil {
		return "", err
	}
	if err := os.Remove(filepath.Join(dir, core.ArchiveKnownHostsFilename)); err != nil && !os.IsNotExist(err) {
		core.LogWarn(err, "The host key of the former place could not be removed")
	}
	if kind == core.BackupKindArchive && (l == nil || !l.Local) {
		setArchiveStamp(name, newestArchiveTime(givenName, PlaceCheck{Archives: boolCount(resticRepoExists(name))}))
	}
	if kind == core.BackupKindSnapshot {
		// the time recorded for a set sent there counts no longer; the sets
		// here tell their own
		if err := os.Remove(filepath.Join(dir, core.SnapshotStampFilename)); err != nil && !os.IsNotExist(err) {
			core.LogWarn(err, "The time of the newest snapshot at the former place could not be forgotten; the age of the snapshots of %s may show too young", givenName)
		}
	}
	dropRemotePrune(givenName, kind)
	was := "a place that could not be read"
	if l != nil {
		was = l.Location
	}
	core.LogDecision(givenName, kind+" location").Str("choice", "folder").Str("was", was).Str("logins kept under", keptKey).
		Msgf("The %ss of %s are kept in %s again. The ones at %s stay there, and so do the logins that reach them, under %s.", kind, givenName, dir, was, keptKey)
	return keptKey, nil
}

// keepPlaceAside moves the remote place of kind of the instance folder name
// out of its entry of the credentials file into a kept one, with the
// password that opens it and, for snapshots, the backup keys (copies: the
// instance keeps its own). It returns the kept key.
func keepPlaceAside(name, kind string) (key string, err error) {
	err = core.UpdateCredentials("kept the "+kind+" place of "+name+" aside", func(c *core.Credentials) error {
		key = asidePlace(c, name, kind)
		return nil
	})
	return key, err
}

// asidePlace is keepPlaceAside in c; "" without such a place.
func asidePlace(c *core.Credentials, name, kind string) (key string) {
	entry := c.Instances[name]
	place, ok := entry.Places[kind]
	if !ok {
		return ""
	}
	kept := core.InstanceCredentials{ArchivePassword: entry.ArchivePassword, Places: map[string]core.CredentialsPlace{kind: place}}
	if kind == core.BackupKindSnapshot && len(entry.BackupKeys) > 0 {
		kept.BackupKeys = maps.Clone(entry.BackupKeys)
	}
	key = c.KeepAside(name, kept, time.Now())
	delete(entry.Places, kind)
	c.Instances[name] = entry
	return key
}

// replacePlace is savePlace that keeps the logins of a former place at another
// location aside, in the same step: what is there stays there, perhaps as the
// only copies. It returns the kept key.
func replacePlace(name, kind string, l RemotePlace) (key string, err error) {
	defer ForgetSharedListings()
	err = core.UpdateCredentials(kind+" place of "+name, func(c *core.Credentials) error {
		if former, ok := c.Instances[name].Places[kind]; ok && strings.TrimRight(former.Location, "/") != strings.TrimRight(l.Location, "/") {
			key = asidePlace(c, name, kind)
		}
		entry := c.Instances[name]
		if entry.Places == nil {
			entry.Places = map[string]core.CredentialsPlace{}
		}
		entry.Places[kind] = placeFromLocation(l)
		c.Instances[name] = entry
		return nil
	})
	return key, err
}

// OnlyCopiesWarning says what going back to this computer means when the
// backups of kind of givenName are kept only at where: those are the only
// copies, chemOrc no longer lists or prunes them, and their logins stay
// under a kept key until forgotten.
func OnlyCopiesWarning(givenName, kind, where string) string {
	return core.ToSprintf("The %ss of %s are kept only at %s: those are the only copies. Going back to this computer, %s no longer lists or prunes them; the logins that reach them stay in %s under a kept key, which `%s system maintain credentials forget` drops once they are no longer needed.",
		kind, givenName, where, core.NameCLI, core.CredentialsFilename, core.CommandForCLI)
}

// PlaceLoginsKeptNotice says that the logins of the former place of kind
// (where) of givenName stay in the credentials file under key, and how to
// drop them.
func PlaceLoginsKeptNotice(givenName, kind, where, key string) string {
	return core.ToSprintf("The logins of %s, the former %s place of %s, stay in %s under the key %s, with the password that opens it: %s deletes nothing at a remote place, and without them nobody could reach the %ss there. To drop them once those %ss are gone, run `%s system maintain credentials forget %s` (or use the dashboard's list of kept logins); keep a copy of the file first.",
		where, kind, givenName, core.CredentialsPath(), key, core.NameCLI, kind, kind, core.CommandForCLI, key)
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
func ArchivesAt(l RemotePlace, password string) (repo ResticRepo, byInstance map[string][]ResticSnapshotInfo, err error) {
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
	slices.SortFunc(list, func(a, b ResticSnapshotInfo) int { return b.Time.Compare(a.Time) })
	byInstance = map[string][]ResticSnapshotInfo{}
	for _, a := range list {
		if slices.Contains(a.Tags, core.RemoteSnapshotTag) {
			continue // a snapshot set, not an archive
		}
		if name, ok := strings.CutPrefix(a.Hostname, core.ArchiveHostPrefix); ok {
			byInstance[name] = append(byInstance[name], a)
		}
	}
	return repo, byInstance, nil
}

// KeepRecoveredPlace makes l, the place of kind a recovery read the
// backups of the instance (internal) from, the recovered instance's remote
// place of that kind. It is refused when another instance here uses it.
//
//   - Password: the place's password becomes the instance's (one opens both
//     its repositories), unless one is stored already that a repository
//     here was made with: then the place is refused, since the instance
//     can't have two.
//   - Folder: the kind's folder is made (the snapshot folder, or the archive
//     folder), where the place's SSH host keys and, for snapshots, the sets
//     waiting to be sent are kept.
//   - Here too: snapshots are kept on this computer as well (the recovered
//     instance's folder holds the set it was rebuilt from; `remote-only`
//     changes that); archives stay as l says.
func KeepRecoveredPlace(givenName, internal, kind string, l RemotePlace, password string) error {
	if err := validKind(kind); err != nil {
		return err
	}
	if other, what := locationUser(givenName, kind, l.Location); other != "" {
		return core.ToError("%s keeps its %ss at %s already", other, what, l.Location)
	}
	if stored := archivePasswordOf(internal); password != "" && stored != password {
		if stored != "" && core.ExistingFile(filepath.Join(resticRepoDir(internal), "config")) {
			return core.ToError("the %s place %s has another password than the archives of %s on this computer", kind, l.Location, givenName)
		}
		if err := SetArchivePasswordOf(internal, password); err != nil {
			return err
		}
		core.LogDecision(givenName, "recovery place").Str("kind", kind).Bool("replaced", stored != "").
			Msgf("The password of the %s place is the password of %s now.", kind, givenName)
	}
	if err := os.MkdirAll(placeDir(internal, kind), 0700); err != nil {
		return err
	}
	if kind == core.BackupKindSnapshot {
		l.Local = true
	}
	core.LogDecision(givenName, "recovery place").Str("kind", kind).Str("location", l.Location).Bool("local", l.Local).
		Msgf("The %s place a recovery read from is the place of %s's %ss now.", kind, givenName, kind)
	return savePlace(internal, kind, l)
}

// savePlace writes the remote place of kind of the instance name into the
// credentials file.
func savePlace(name, kind string, l RemotePlace) error {
	defer ForgetSharedListings()
	return core.UpdateInstanceCredentials(name, kind+" place", func(c *core.InstanceCredentials) error {
		if c.Places == nil {
			c.Places = map[string]core.CredentialsPlace{}
		}
		c.Places[kind] = placeFromLocation(l)
		return nil
	})
}
