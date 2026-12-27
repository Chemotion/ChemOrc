package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/config"
)

// createDetails are the details of an instance like the one of createSteps,
// changed by change, unless that is nil.
func createDetails(change func(d *NewInstance)) *NewInstance {
	details := &NewInstance{GivenName: "gamma", Name: "gamma-0a0b0c", AccessAddress: "http://localhost", Use: core.WorkPath("candidate.compose.yml")}
	if change != nil {
		change(details)
	}
	return details
}

// createSteps is an installation with the instances alpha, selected, and
// beta, a credentials file, and a compose file for a new instance whose
// images are not on this computer yet.
func createSteps(t *testing.T) *stepTrace {
	t.Helper()
	coretest.ConfigBaselineFixture(t)
	s := traceSteps(t)
	coretest.AllPortsFree(t)
	coretest.SetArchivePassword(t, "alpha-a1b2c3", "archive-secret")
	writeInWork(t, "candidate.compose.yml", stepsNewCompose)
	writeInWork(t, "admin.yml", "volumes:\n  chemotion_db:\n    name: lab-db\n")
	writeInWork(t, "instances/alpha-a1b2c3/compose.yml", stepsOldCompose)
	s.missing, s.networks = []string{"eln-4.0.2"}, "gamma-0a0b0c_chemotion|chemotion\n"
	origFS, origDownload := config.DefaultConfigsFS, core.DownloadFile
	t.Cleanup(func() { config.DefaultConfigsFS, core.DownloadFile = origFS, origDownload })
	return s
}

// writeInWork writes a file of the work folder.
func writeInWork(t *testing.T, name, body string) {
	t.Helper()
	path := core.WorkPath(name)
	if err := core.MkdirAllDefault(filepath.Dir(path)); err != nil {
		t.Fatal(err)
	}
	if err := core.WriteFileDefault(path, []byte(body)); err != nil {
		t.Fatal(err)
	}
}

// The Docker commands of a creation, and of taking a failed one back.
const (
	createPull     = "compose pull --policy missing --ignore-buildable [instances/gamma-0a0b0c]"
	createUp       = "compose up --no-start [instances/gamma-0a0b0c]"
	createDown     = "compose down --volumes --remove-orphans --timeout " + core.StopTimeoutSeconds + " [instances/gamma-0a0b0c]"
	createNetworks = "network rm gamma-0a0b0c_chemotion"
)

var createdAndTakenBack = []string{createPull, createUp, createDown, createNetworks}

// createSuccess is what a successful creation changes in the work folder.
var createSuccess = []string{
	"created: instances/gamma-0a0b0c",
	"created: instances/gamma-0a0b0c/.env",
	"created: instances/gamma-0a0b0c/backup",
	"created: instances/gamma-0a0b0c/compose.orc.yml",
	"created: instances/gamma-0a0b0c/compose.override.yml",
	"created: instances/gamma-0a0b0c/compose.yml",
	"created: instances/gamma-0a0b0c/services",
	"created: instances/gamma-0a0b0c/services/converter",
	"created: instances/gamma-0a0b0c/services/converter/datasets",
	"created: instances/gamma-0a0b0c/services/converter/profiles",
	"created: instances/gamma-0a0b0c/shared",
	"created: instances/gamma-0a0b0c/shared/log",
	"created: instances/gamma-0a0b0c/shared/pullin",
	"modified: chem_orc.yml",
}

// createFailure is a step of the creation that fails, with what it leaves.
// The instances in memory and the selected one are always as before.
type createFailure struct {
	name     string
	details  func(d *NewInstance) // changes those of createDetails
	setup    func(t *testing.T, s *stepTrace)
	fatal    bool     // it ends by LogFatal
	err      []string // texts of the error
	changes  []string // the files that differ from before
	commands []string // the Docker commands that ran
	// repair puts right by hand what stops a second try.
	repair func(t *testing.T)
}

func (tc createFailure) run(t *testing.T) {
	s := createSteps(t)
	details := createDetails(tc.details)
	if tc.setup != nil {
		tc.setup(t, s)
	}
	config, selected := instancesInMemory(t), selectedInMemory()
	r := runTraced(t, s, func() error { return InstanceCreate(details) })
	r.wantError(t, tc.fatal, tc.err...)
	wantLines(t, "changed files", r.changes, tc.changes)
	wantLines(t, "Docker commands", r.commands, tc.commands)
	if r.config != config {
		t.Errorf("in memory:\n%s\nwas\n%s", r.config, config)
	}
	if r.selected != selected {
		t.Errorf("selected: %s, was %s", r.selected, selected)
	}
	if core.InstanceCreating("gamma") {
		t.Error("it is still marked as being created")
	}

	// a second try, with nothing in the way any more
	s.heal()
	core.ForgetInterrupt()
	writeInWork(t, "candidate.compose.yml", stepsNewCompose)
	if tc.repair != nil {
		tc.repair(t)
	}
	r = runTraced(t, s, func() error { return InstanceCreate(createDetails(nil)) })
	if r.err != nil {
		t.Fatalf("the second try: %v", r.err)
	}
	wantLines(t, "Docker commands of the second try", r.commands, []string{createUp})
	if !strings.Contains(r.config, `"gamma":{"accessaddress":"http://localhost:4001","image":"org/chemotion:eln-4.0.2","name":"gamma-0a0b0c","port":4001,`) {
		t.Errorf("in memory after the second try:\n%s", r.config)
	}
}

// onceInPlace runs do right after the compose file came into the folder of
// the new instance.
func onceInPlace(do func(t *testing.T, folder string)) func(*testing.T, *stepTrace) {
	return func(t *testing.T, _ *stepTrace) {
		inner := core.RenamePath
		core.RenamePath = func(from, to string) error {
			err := inner(from, to)
			do(t, filepath.Dir(to))
			return err
		}
	}
}

// Every step of a creation that can fail, with what it leaves: the files of
// the work folder that differ from before (chem_orc.yml and the credentials
// among them) and the Docker commands that ran. Nothing of the instance
// stays in memory, the selected instance is the one from before, and a second
// try works.
func TestInstanceCreateFailuresAtEveryStep(t *testing.T) {
	stubFailed := coretest.ErrStubFailed.Error()
	nowhere := func(*testing.T, *stepTrace) { core.WorkDir = core.WorkPath("nowhere") }
	inFolder := func(name, body string) func(*testing.T, *stepTrace) {
		return onceInPlace(func(t *testing.T, folder string) {
			if err := core.WriteFileDefault(core.JoinPath(folder, name), []byte(body)); err != nil {
				t.Fatal(err)
			}
		})
	}
	newFile := func(body string) func(*testing.T, *stepTrace) {
		return func(t *testing.T, _ *stepTrace) { writeInWork(t, "candidate.compose.yml", body) }
	}
	for _, tc := range []createFailure{
		{
			name:    "the folder name is no name",
			details: func(d *NewInstance) { d.Name = "../gamma" },
			err:     []string{"the instance's folder name: \"../gamma\" has a path separator"},
		},
		{
			name:    "the name is reserved",
			details: func(d *NewInstance) { d.GivenName = "dozzle" },
			err:     []string{"dozzle"},
		},
		{
			name:    "the address is none",
			details: func(d *NewInstance) { d.AccessAddress = "nonsense" },
			fatal:   true,
			err:     []string{"Given address nonsense is invalid: "},
		},
		{
			name:    "the port is another instance's",
			details: func(d *NewInstance) { d.AccessAddress = "http://localhost:4100" },
			err:     []string{"port 4100 is taken by the instance beta of this work folder"},
		},
		{
			name:    "no built-in compose file",
			details: func(d *NewInstance) { d.Use = core.ComposeEmbedded },
			setup:   func(*testing.T, *stepTrace) { config.DefaultConfigsFS = nil },
			err:     []string{"Failed to load embedded compose template: embedded filesystem is not initialized"},
		},
		{
			name:    "the built-in compose file can't be written",
			details: func(d *NewInstance) { d.Use = core.ComposeEmbedded },
			setup: func(t *testing.T, s *stepTrace) {
				config.DefaultConfigsFS = fstest.MapFS{"payload/compose.yml": &fstest.MapFile{Data: []byte(stepsNewCompose)}}
				nowhere(t, s)
			},
			err: []string{"Failed to write embedded compose template to disk: open <work>/nowhere/<id>.compose.yml"},
		},
		{
			name:  "the file given can't be copied",
			setup: nowhere,
			err:   []string{"Failed to copy the suggested compose file <work>/candidate.compose.yml: open <work>/nowhere/"},
		},
		{
			name:    "the download fails",
			details: func(d *NewInstance) { d.Use = "https://example.org/compose.yml" },
			setup: func(*testing.T, *stepTrace) {
				core.DownloadFile = func(string, string) (string, error) { return "", coretest.ErrStubFailed }
			},
			err: []string{"Download failed: " + stubFailed},
		},
		{
			name:  "an ELN below the minimum",
			setup: newFile("services:\n  eln:\n    image: org/chemotion:eln-3.1.0\n"),
			err:   []string{"cannot create an instance with ELN 3.1.0"},
		},
		{
			name:  "the file is not YAML",
			setup: newFile("services: [eln: {ports: - unterminated\n"),
			err:   []string{"Failed to update the downloaded compose file: yaml:"},
		},
		{
			name:  "the file publishes no port",
			setup: newFile("services:\n  eln:\n    image: org/chemotion:eln-4.0.2\n"),
			err:   []string{"Failed to update the downloaded compose file: services.eln.ports[0] not found in <work>/<id>.compose.yml"},
		},
		{
			name: "the folder can't be made",
			setup: func(t *testing.T, _ *stepTrace) {
				if err := os.Rename(core.WorkPath(core.InstancesWord), core.WorkPath("aside")); err != nil {
					t.Fatal(err)
				}
				writeInWork(t, core.InstancesWord, "a file")
			},
			err: []string{"Unable to create folder to store instances of Chemotion ELN: mkdir <work>/instances"},
			repair: func(t *testing.T) {
				if err := os.Remove(core.WorkPath(core.InstancesWord)); err != nil {
					t.Fatal(err)
				}
				if err := os.Rename(core.WorkPath("aside"), core.WorkPath(core.InstancesWord)); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name:  "the compose file can't be put in place",
			setup: func(*testing.T, *stepTrace) { failRenames(nil, 1) },
			err:   []string{"Failed to move the prepared compose file into instance folder gamma-0a0b0c: " + stubFailed},
		},
		{
			name:    "the admin's file can't be copied",
			details: func(d *NewInstance) { d.AdminCompose = core.WorkDir + "/missing.yml" },
			err:     []string{"Failed to put the copied compose.override.yml into instance folder gamma-0a0b0c: open <work>/missing.yml"},
		},
		{
			name:  "a folder for the containers can't be made",
			setup: inFolder("shared", "a file"),
			err:   []string{"Unable to create host folder shared/pullin for new instance: mkdir <work>/instances/gamma-0a0b0c/shared"},
		},
		{
			name:  "the services can't be read",
			setup: inFolder(core.ComposeFilename, "services: [damaged\n"),
			err:   []string{"cannot read the services of gamma: yaml:"},
		},
		{
			name:    "the services to carry over can't be read",
			details: func(d *NewInstance) { d.ServiceModel = "{" },
			err:     []string{"unreadable service model to carry over: unexpected end of JSON input"},
		},
		{
			name:  "the pins can't be checked",
			setup: inFolder(core.ComposeFilename, "other: 1\n"),
			err:   []string{"no services found in compose.yml"},
		},
		{
			name: "compose.orc.yml can't be written",
			setup: onceInPlace(func(t *testing.T, folder string) {
				replaceByFolder(t, core.JoinPath(folder, core.OrcComposeFilename))
			}),
			err: []string{"Failed to write the extended compose file to its respective folder: "},
		},
		{
			name:    "another instance has the same volume",
			details: func(d *NewInstance) { d.AdminCompose = core.WorkDir + "/admin.yml" },
			setup: func(t *testing.T, _ *stepTrace) {
				writeInWork(t, "instances/alpha-a1b2c3/compose.override.yml", "volumes:\n  chemotion_db:\n    name: lab-db\n")
			},
			err: []string{"Refusing to create gamma: ", "volume lab-db (compose.override.yml line 3) is also alpha's"},
		},
		{
			name:     "the images can't be downloaded",
			setup:    func(_ *testing.T, s *stepTrace) { s.fail["pull"] = coretest.ErrStubFailed },
			err:      []string{"Failed to download the images of gamma: " + stubFailed},
			commands: []string{createPull},
		},
		{
			name:     "the download is cancelled",
			setup:    func(_ *testing.T, s *stepTrace) { s.fail["pull"] = core.ErrPullCancelled },
			err:      []string{"Failed to download the images of gamma: " + core.ErrPullCancelled.Error()},
			commands: []string{createPull},
		},
		{
			name:     "the containers can't be made",
			setup:    func(_ *testing.T, s *stepTrace) { s.fail["compose up"] = coretest.ErrStubFailed },
			err:      []string{"Failed to setup an instance of Chemotion ELN: " + stubFailed},
			commands: createdAndTakenBack,
		},
		{
			name: "the containers can't be made, nor removed",
			setup: func(_ *testing.T, s *stepTrace) {
				s.fail["compose up"], s.fail["compose down"], s.fail["network rm"] = coretest.ErrStubFailed, coretest.ErrStubFailed, coretest.ErrStubFailed
			},
			err:      []string{"Failed to setup an instance of Chemotion ELN: " + stubFailed},
			commands: createdAndTakenBack,
		},
		{
			name:     "chem_orc.yml can't be written",
			setup:    func(t *testing.T, s *stepTrace) { s.during["compose up"] = func() { s.anotherProcessWrites(t) } },
			err:      []string{"Failed to write config file: " + core.ErrConfigLocked.Error()},
			commands: createdAndTakenBack,
		},
		{
			name:     "chem_orc.yml is unreadable",
			setup:    func(t *testing.T, s *stepTrace) { s.during["compose up"] = func() { unreadableConfig(t) } },
			err:      []string{"Failed to write config file: unable to read the existing configuration file; to avoid data loss, it was not overwritten: "},
			changes:  []string{"modified: chem_orc.yml"},
			commands: createdAndTakenBack,
			repair: func(t *testing.T) {
				if err := core.WriteConfig(true); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name:    "chem_orc.yml can't be written, the setup deferred",
			details: func(d *NewInstance) { d.DeferSetup = true },
			setup:   func(t *testing.T, s *stepTrace) { s.anotherProcessWrites(t) },
			err:     []string{"Failed to write config file: " + core.ErrConfigLocked.Error()},
		},
		{
			name: "nothing was selected, and chem_orc.yml can't be written",
			setup: func(t *testing.T, s *stepTrace) {
				core.CurrentInstance = ""
				core.Conf.Set(core.JoinKey(core.StateWord, core.SelectorWord), "")
				s.during["compose up"] = func() { s.anotherProcessWrites(t) }
			},
			err:      []string{"Failed to write config file: "},
			commands: createdAndTakenBack,
		},
		{
			name: "the first run, and chem_orc.yml can't be written",
			setup: func(t *testing.T, s *stepTrace) {
				firstRun(t)
				s.during["compose up"] = func() { s.anotherProcessWrites(t) }
			},
			err:      []string{"Failed to write config file: "},
			commands: createdAndTakenBack,
			repair:   func(*testing.T) { core.Conf.Set("cli_state.first_port", 4001) },
		},
	} {
		t.Run(tc.name, tc.run)
	}
}

// firstRun leaves a work folder without a configuration.
func firstRun(t *testing.T) {
	t.Helper()
	path := core.Conf.ConfigFileUsed()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	core.Conf = core.NewSafeViper()
	core.Conf.SetConfigFile(path)
	core.CurrentInstance = ""
}

// createEvents is what a successful creation logs and runs, in its order.
var createEvents = []string{
	"info: Started: instance new",
	"decision compose source (own)",
	"info: Creating a new instance of chemOrc called gamma-0a0b0c.",
	"decision port binding (compose.yml)",
	"decision service image (default)",
	"decision networks (shared)",
	"info: Written compose files compose.yml and compose.orc.yml in the above steps.",
	"decision images (download)",
	"docker " + createPull,
	"info: Step took: pull",
	"docker " + createUp,
	"info: Wrote the configuration file",
	"info: Done: instance new",
}

// A successful creation, in each of its variants: what it logs and runs, in
// its order, the files it changes and the instance afterwards.
func TestInstanceCreateVariants(t *testing.T) {
	const services = `"services":{"eln":{"enabled":true},"ketchersvc":{"enabled":true}}`
	made := func(address string, port int, more string) string {
		return fmt.Sprintf(`"gamma":{"accessaddress":"%s","image":"org/chemotion:eln-4.0.2","name":"gamma-0a0b0c",%s}`, address, strings.Replace(more, "<port>", fmt.Sprintf(`"port":%d`, port), 1))
	}
	const plain = `<port>,` + services
	with := func(replace map[string][]string) (out []string) {
		for _, e := range createEvents {
			if by, ok := replace[e]; ok {
				out = append(out, by...)
				continue
			}
			out = append(out, e)
		}
		return out
	}
	noPull := func(by ...string) map[string][]string {
		return map[string][]string{createEvents[7]: by, createEvents[8]: nil, createEvents[9]: nil}
	}
	const suggested = "warn: You suggested a port while running on localhost. We strongly recommend that you use the default schema i.e. do not assign a specific port."
	for _, tc := range []struct {
		name      string
		details   func(d *NewInstance)
		setup     func(t *testing.T, s *stepTrace)
		events    []string
		changes   []string // default: createSuccess
		config    string   // the instance in memory; default: at the first free port
		published string   // default: port 4001 on every address
		selected  string   // default: alpha
	}{
		{name: "downloading the images", events: createEvents},
		{name: "with the images here", setup: func(_ *testing.T, s *stepTrace) { s.missing = nil }, events: with(noPull())},
		{
			name:   "air-gapped",
			setup:  func(*testing.T, *stepTrace) { core.Conf.Set("cli_state.airgap", true) },
			events: with(noPull()),
		},
		{
			name:   "quiet",
			setup:  func(*testing.T, *stepTrace) { core.Conf.Set("cli_state.quiet", true) },
			events: createEvents,
		},
		{
			name:    "dry run",
			setup:   func(*testing.T, *stepTrace) { core.Conf.Set("cli_state.dry-run", true) },
			changes: []string{},
			config:  "none",
			events: append(slices.Clone(createEvents[:2]),
				"info: [DRY-RUN] would create instance gamma (gamma-0a0b0c) at http://localhost:4001 on port 4001 from <work>/candidate.compose.yml",
				"info: Done: instance new"),
		},
		{
			name:    "the setup deferred",
			details: func(d *NewInstance) { d.DeferSetup = true },
			events:  append(append(slices.Clone(createEvents[:7]), "decision images (later)"), createEvents[11:]...),
		},
		{
			name:    "from the built-in compose file",
			details: func(d *NewInstance) { d.Use = core.ComposeEmbedded },
			setup: func(*testing.T, *stepTrace) {
				config.DefaultConfigsFS = fstest.MapFS{"payload/compose.yml": &fstest.MapFile{Data: []byte(stepsNewCompose)}}
			},
			events: with(map[string][]string{createEvents[1]: {"decision compose source (built-in)"}}),
		},
		{
			name:    "from a downloaded compose file",
			details: func(d *NewInstance) { d.Use = "https://example.org/compose.yml" },
			setup: func(*testing.T, *stepTrace) {
				core.DownloadFile = func(_, to string) (string, error) { return to, core.WriteFileDefault(to, []byte(stepsNewCompose)) }
			},
			events: createEvents,
		},
		{
			name:      "at a port of the user's choice",
			details:   func(d *NewInstance) { d.AccessAddress = "http://localhost:4321" },
			events:    slices.Insert(slices.Clone(createEvents), 1, suggested),
			config:    made("http://localhost:4321", 4321, plain),
			published: "4321",
		},
		{
			name:    "at a host name, kept out of the proxy",
			details: func(d *NewInstance) { d.AccessAddress = "https://eln.example.org"; d.NoProxy = new(true) },
			events:  slices.Insert(slices.Clone(createEvents), 2, "decision proxy routing (own port)"),
			config:  made("https://eln.example.org", 4001, `"no_proxy":true,`+plain),
		},
		{
			name:    "at a host name without encryption",
			details: func(d *NewInstance) { d.AccessAddress = "http://eln.example.org" },
			events:  slices.Insert(slices.Clone(createEvents), 1, "warn: "+core.PlainHTTPWarningFor("http://eln.example.org")),
			config:  made("http://eln.example.org", 4001, plain),
		},
		{
			name: "in place of another, at its port and address",
			details: func(d *NewInstance) {
				d.AccessAddress = "https://eln.example.org"
				d.KeptPort = 4100
				d.KeptBind = "127.0.0.1:"
				d.KeepsPort = true
			},
			events:    slices.Insert(slices.Clone(createEvents), 7, "decision clash (<nil>)"), // beta has that port here
			config:    made("https://eln.example.org", 4100, plain),
			published: "127.0.0.1:4100",
		},
		{
			name: "in place of another, whose address names the port",
			details: func(d *NewInstance) {
				d.AccessAddress = "http://localhost:4100"
				d.KeptPort = 4100
				d.KeptBind = "127.0.0.1:"
				d.KeepsPort = true
			},
			events:    slices.Insert(slices.Insert(slices.Clone(createEvents), 7, "decision clash (<nil>)"), 1, suggested),
			config:    made("http://localhost:4100", 4100, plain),
			published: "127.0.0.1:4100",
		},
		{
			name: "as another is: its services, networks, privileges and admin file",
			details: func(d *NewInstance) {
				d.ServiceModel = `{"ketchersvc":{"enabled":false},"gone":{"enabled":true}}`
				d.Networks = core.NetworksPerLink
				d.Privileges = core.PrivilegesMinimal
				d.AdminCompose = core.WorkDir + "/admin.yml"
			},
			events: with(map[string][]string{
				createEvents[2]: {
					createEvents[2],
					"decision service model (carried)", "decision service model (dropped)",
					"decision networks (" + core.NetworksPerLink + ")", "decision privileges (" + core.PrivilegesMinimal + ")",
				},
				createEvents[3]: {"decision service on/off (off)", createEvents[3]},
				createEvents[5]: {"decision privileges (" + core.PrivilegesMinimal + ")", "decision networks (" + core.NetworksPerLink + ")"},
				// the ELN is told that ketchersvc is off, which this image has no file for
				createEvents[11]: {createEvents[11], "info: Started: config set", "info: Step failed after 0s: read a file of the eln image", "info: Failed: config set",
					"warn: gamma was made without ketchersvc, but its ELN is not told and tries it in vain"},
			}),
			config: made("http://localhost:4001", 4001, `"networks":"`+core.NetworksPerLink+`",<port>,"privileges":"`+core.PrivilegesMinimal+
				`","services":{"eln":{"enabled":true},"ketchersvc":{"enabled":false}}`),
		},
		{
			name: "with nothing selected before",
			setup: func(*testing.T, *stepTrace) {
				core.CurrentInstance = ""
				core.Conf.Set(core.JoinKey(core.StateWord, core.SelectorWord), "")
			},
			events:   createEvents,
			selected: "gamma",
		},
		{
			name:      "the first of the installation",
			setup:     func(t *testing.T, _ *stepTrace) { firstRun(t) },
			events:    createEvents,
			changes:   append([]string{"created: chem_orc.yml"}, createSuccess[:len(createSuccess)-1]...),
			config:    made("http://localhost:4000", 4000, plain),
			published: "4000",
			selected:  "gamma",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := createSteps(t)
			if tc.setup != nil {
				tc.setup(t, s)
			}
			before := instancesInMemory(t)
			details := createDetails(tc.details)
			r := runTraced(t, s, func() error { return InstanceCreate(details) })
			if r.err != nil {
				t.Fatal(r.err)
			}
			wantLines(t, "log and Docker commands", r.events, tc.events)
			if tc.changes == nil {
				tc.changes = createSuccess
			}
			wantLines(t, "changed files", r.changes, tc.changes)
			if tc.selected == "" {
				tc.selected = "alpha"
			}
			selected := tc.selected + "|" + tc.selected
			if r.selected != selected {
				t.Errorf("selected: %s, want %s", r.selected, selected)
			}
			switch tc.config {
			case "none":
				if r.config != before {
					t.Errorf("in memory:\n%s\nwas\n%s", r.config, before)
				}
				return
			case "":
				tc.config = made("http://localhost:4001", 4001, plain)
			}
			if !strings.HasSuffix(r.config, tc.config+"}") {
				t.Errorf("in memory:\n%s\nwant\n%s", r.config, tc.config)
			}
			if tc.published == "" {
				tc.published = "4001"
			}
			if prefix, port, _, err := core.PublishedExposure(core.WorkPath("instances/gamma-0a0b0c/compose.yml")); err != nil || prefix+port != tc.published {
				t.Errorf("published at %s%s (%v), want %s", prefix, port, err, tc.published)
			} else if strconv.FormatUint(details.Port, 10) != port {
				t.Errorf("the details tell the caller port %d, published is %s", details.Port, port)
			}
			if !strings.Contains(r.config, `"gamma":{"accessaddress":"`+details.AccessAddress+`"`) {
				t.Errorf("the details tell the caller the address %s, in memory is\n%s", details.AccessAddress, r.config)
			}
		})
	}
}
