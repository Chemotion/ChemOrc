package api

import (
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/gomarten/marten"
)

// recoveryRequest names where the backups of a whole site are (a folder on
// this machine, or an archive location with what it needs) and, for the
// run, the answers to the questions. Nothing is kept on the server between
// the scan and the run: the second request carries the same place again.
// It holds credentials and a password: read here, never written to a log,
// an answer or an operation record.
type recoveryRequest struct {
	Folder string `json:"folder"`
	// CredentialsFile is a copy of the credentials file of the installation
	// that made the backups, on this machine: read for the request only.
	CredentialsFile string `json:"credentialsFile"`
	placeRequest
	Instances         []string          `json:"instances"`
	Stamps            map[string]string `json:"stamps"`
	RecreateSchedules bool              `json:"recreateSchedules"`
	CopyBackups       bool              `json:"copyBackups"`
	KeyPaths          []string          `json:"keyPaths"`
	AdoptInstallation bool              `json:"adoptInstallation"`
}

// recoverSite is engine.RecoverSite, recoverySourcesAtSnapshots finds the
// instances at a snapshot place; tests replace them.
var (
	recoverSite                = engine.RecoverSite
	recoverySourcesAtSnapshots = engine.RecoverySourcesAtSnapshots
)

// recoverySourceSet is one full snapshot set a source can be rebuilt from;
// without a stamp, its newest archive.
type recoverySourceSet struct {
	Stamp string    `json:"stamp"`
	Label string    `json:"label"`
	Time  time.Time `json:"time"`
}

// recoverySourceAnswer is what the dashboard shows of one instance found:
// facts only, never a path's content, a password or a credential.
type recoverySourceAnswer struct {
	GivenName        string              `json:"givenName"`
	Address          string              `json:"address"`
	Retired          bool                `json:"retired"`
	Recoverable      bool                `json:"recoverable"`
	Reason           string              `json:"reason"`
	Describe         string              `json:"describe"`
	Sets             []recoverySourceSet `json:"sets"`
	ArchiveLocation  string              `json:"archiveLocation"`
	SnapshotLocation string              `json:"snapshotLocation"`
	MissingKeys      []string            `json:"missingKeys"`
	HasSchedule      bool                `json:"hasSchedule"`
	HasBackupsToCopy bool                `json:"hasBackupsToCopy"`
	ExistsHere       bool                `json:"existsHere"`
}

// handleRecoveryStorages lists the storages a recovery can read archives from
// (the form's choices, with their settings and examples; never a value): the
// same list the place of an instance's archives offers, for a machine that
// has no instance yet.
func handleRecoveryStorages(c *marten.Ctx) error {
	return c.OK(marten.M{"backends": core.RemoteBackends, "reachSeconds": core.PlaceReachSeconds})
}

// recoverySources finds the sources the request names; when it can't,
// refuse is the answer to send (400, with needsPassword where the archives
// ask for theirs).
func recoverySources(c *marten.Ctx, req recoveryRequest) (sources []engine.RecoverySource, refuse func() error) {
	if f := strings.TrimSpace(req.CredentialsFile); f != "" {
		if _, err := backup.AddCredentialsFile(f); err != nil {
			return nil, func() error { return c.BadRequest("cannot use the credentials file " + f + ": " + err.Error()) }
		}
	}
	switch {
	case req.Folder != "" && req.Location != "":
		return nil, func() error { return c.BadRequest("give either a folder or an archive location, not both") }
	case req.Folder != "":
		if !core.ExistingDir(req.Folder) {
			return nil, func() error { return c.BadRequest(req.Folder + " is not a folder on this machine") }
		}
		sources, err := engine.ScanForRecovery(req.Folder)
		if err != nil {
			return nil, func() error { return c.BadRequest("could not scan " + req.Folder + ": " + err.Error()) }
		}
		if len(sources) == 0 {
			return nil, func() error {
				return c.BadRequest("found no backups in " + req.Folder + ": it should hold instances/<name>/backup (snapshot sets), instances/<name>/archive (opened with the " + core.CredentialsFilename + " of the installation that made it) or chemCLI 0.2's backup files")
			}
		}
		return sources, nil
	case req.Location != "":
		kind, err := placeKind(req.Kind)
		if err != nil {
			return nil, func() error { return c.BadRequest(err.Error()) }
		}
		l := req.location()
		backup.FillFromGiven(kind, &l, &req.Password)
		if req.Password == "" {
			return nil, func() error {
				return c.JSON(http.StatusBadRequest, marten.M{"error": "the password of the " + kind + "s is needed", "needsPassword": true})
			}
		}
		find := engine.RecoverySourcesAt
		if kind == core.BackupKindSnapshot {
			find = recoverySourcesAtSnapshots
		}
		sources, err := find(l, req.Password)
		if err != nil {
			return nil, func() error { return locationFailed(c, err) }
		}
		if len(sources) == 0 && core.DryRun() {
			return nil, func() error {
				return c.BadRequest("a dry run does not read " + req.Location + ", so the instances there are not known")
			}
		}
		if len(sources) == 0 {
			return nil, func() error { return c.BadRequest("found no " + kind + "s of instances at " + req.Location) }
		}
		return sources, nil
	}
	return nil, func() error { return c.BadRequest("give a folder, or an archive location") }
}

// whyNotRecoverable is the reason a source can't be rebuilt here, "" when it can.
func whyNotRecoverable(s engine.RecoverySource, existing []string) string {
	if ok, why := s.Recoverable(); !ok {
		return why
	}
	if slices.Contains(existing, s.GivenName) {
		return "this machine already has an instance " + s.GivenName
	}
	return ""
}

// handleRecoveryScan lists the instances whose backups are in a folder or
// at an archive location, and what a rebuild of each would ask. It changes
// nothing.
func handleRecoveryScan(c *marten.Ctx) error {
	defer backup.GivenForRequest()() // the files it is given are for it only
	var req recoveryRequest
	if err := c.Bind(&req); err != nil {
		return c.BadRequest("the request is not valid JSON")
	}
	sources, refuse := recoverySources(c, req)
	if refuse != nil {
		return refuse()
	}
	existing := core.AllInstances()
	answers := make([]recoverySourceAnswer, 0, len(sources))
	for _, s := range sources {
		reason := whyNotRecoverable(s, existing)
		sets := make([]recoverySourceSet, 0, len(s.Sets)+1)
		if s.ArchiveFirst() {
			sets = append(sets, recoverySourceSet{Label: "the newest archive (the snapshots are of an older instance of this name)"})
		}
		for _, set := range s.Sets {
			version := set.ELNVersion
			if version == "" {
				version = "unknown"
			}
			sets = append(sets, recoverySourceSet{Stamp: set.TimestampStr, Time: set.Time,
				Label: core.ToSprintf("taken %s, ELN %s", set.Time.Format("2006-01-02 15:04"), version)})
		}
		if len(s.Sets) == 0 {
			for _, set := range s.RemoteSets {
				if !set.Full {
					continue
				}
				version := set.ELNVersion
				if version == "" {
					version = "unknown"
				}
				sets = append(sets, recoverySourceSet{Stamp: set.Stamp, Time: set.Time,
					Label: core.ToSprintf("taken %s, ELN %s, at the remote place", set.Time.Format("2006-01-02 15:04"), version)})
			}
		}
		missing := s.NeededKeys("") // of another set: said when it is chosen
		if missing == nil {
			missing = []string{}
		}
		answers = append(answers, recoverySourceAnswer{
			GivenName: s.GivenName, Address: s.Address, Retired: s.Retired,
			Recoverable: reason == "", Reason: reason, Describe: s.Describe(), Sets: sets,
			ArchiveLocation: s.ArchiveLocation, SnapshotLocation: s.SnapshotLocation, MissingKeys: missing, HasSchedule: s.HasSchedule(),
			HasBackupsToCopy: s.HasBackupsToCopy(), ExistsHere: slices.Contains(existing, s.GivenName),
		})
	}
	core.LogDecision("", "recovery scan").Int("found", len(answers)).Msgf("The dashboard scanned for the backups of a whole site: %d instance(s) found.", len(answers))
	return c.OK(marten.M{"sources": answers, "canAdoptInstallation": engine.CanAdoptInstallation(sources)})
}

// recoveryOutcomeAnswer is what happened to one instance of a run.
type recoveryOutcomeAnswer struct {
	Name              string   `json:"name"`
	OK                bool     `json:"ok"`
	Error             string   `json:"error"`
	From              string   `json:"from"`
	Address           string   `json:"address"`
	Warnings          []string `json:"warnings"`
	BackupsCopied     bool     `json:"backupsCopied"`
	ScheduleRecreated bool     `json:"scheduleRecreated"`
}

// handleRecoveryRun rebuilds the chosen instances from the backups the
// request names, one after the other. Names that were not found or can't be
// rebuilt are refused (400) before anything is made; a backup key that is
// still missing is 422 with its ids. The answer is 200 even when some
// instances failed: each outcome says, and failed counts them.
func handleRecoveryRun(c *marten.Ctx) error {
	defer backup.GivenForRequest()() // the files it is given are for it only
	var req recoveryRequest
	if err := c.Bind(&req); err != nil {
		return c.BadRequest("the request is not valid JSON")
	}
	if len(req.Instances) == 0 {
		return c.BadRequest("name the instances to rebuild")
	}
	sources, refuse := recoverySources(c, req)
	if refuse != nil {
		return refuse()
	}
	existing := core.AllInstances()
	byName := map[string]engine.RecoverySource{}
	for _, s := range sources {
		byName[s.GivenName] = s
	}
	var chosen []engine.RecoverySource
	for _, name := range req.Instances {
		s, ok := byName[name]
		if !ok {
			return c.BadRequest("there are no backups of " + name + " there")
		}
		if why := whyNotRecoverable(s, existing); why != "" {
			return c.BadRequest(name + " can't be rebuilt: " + why)
		}
		if slices.ContainsFunc(chosen, func(o engine.RecoverySource) bool { return o.GivenName == name }) {
			continue
		}
		chosen = append(chosen, s)
	}
	for name, stamp := range req.Stamps {
		s, ok := byName[name]
		if !ok || !slices.ContainsFunc(chosen, func(o engine.RecoverySource) bool { return o.GivenName == name }) {
			return c.BadRequest("a snapshot is named for " + name + ", which is not among the instances to rebuild")
		}
		if stamp != "" && !slices.ContainsFunc(s.Sets, func(i backup.SnapshotInfo) bool { return i.TimestampStr == stamp }) &&
			!slices.ContainsFunc(s.RemoteSets, func(r backup.RemoteSet) bool { return r.Stamp == stamp && r.Full }) {
			return c.BadRequest(name + " has no snapshot " + stamp)
		}
	}
	for _, path := range req.KeyPaths {
		if err := useRequestKeyFile(strings.TrimSpace(path)); err != nil {
			return c.BadRequest("cannot use the key file " + path + ": " + err.Error())
		}
	}
	if missing := engine.StillMissingKeys(chosen, req.Stamps); len(missing) > 0 {
		return c.JSON(http.StatusUnprocessableEntity, marten.M{
			"error":         "the backups are encrypted with keys that are not here: " + strings.Join(missing, ", ") + "; give their key files",
			"missingKeyIds": missing,
		})
	}

	core.LogDecision("", "recovery").Int("instances", len(chosen)).Bool("recreate schedules", req.RecreateSchedules).Bool("copy backups", req.CopyBackups).
		Bool("adopt installation", req.AdoptInstallation).Msgf("The dashboard rebuilds %d instance(s) from backups.", len(chosen))
	outcomes, err := recoverSite(chosen, engine.SiteRecoveryOptions{
		Stamps:           req.Stamps,
		RecreateSchedule: req.RecreateSchedules, CopyBackups: req.CopyBackups,
		OfferAdoption: func(string) (bool, string, error) {
			if req.AdoptInstallation {
				return true, "dashboard, asked for", nil
			}
			return false, "dashboard, not asked for", nil
		},
	})
	if err != nil {
		return c.ServerError(err.Error())
	}
	answers := make([]recoveryOutcomeAnswer, 0, len(outcomes))
	failed := 0
	for _, o := range outcomes {
		a := recoveryOutcomeAnswer{Name: o.Name, OK: o.Err == nil, From: o.Result.From, Address: o.Result.Address,
			Warnings: o.Result.Warnings, BackupsCopied: o.Result.BackupsCopied, ScheduleRecreated: o.Result.ScheduleRecreated}
		if a.Warnings == nil {
			a.Warnings = []string{}
		}
		if o.Err != nil {
			failed++
			a.Error = o.Err.Error()
		}
		answers = append(answers, a)
	}
	return c.OK(marten.M{"outcomes": answers, "failed": failed})
}
