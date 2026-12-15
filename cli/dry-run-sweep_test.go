package cli

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/Chemotion/chemOrc/engine/history"
	"github.com/chigopher/pathlib"
)

// dryRunSweepCase is how the dry-run sweep runs one command: the arguments
// and flags after the command's path, or, when skip is set, why it is not
// run at all.
type dryRunSweepCase struct {
	args []string
	skip string
	// prepare, when set, brings the work folder into the state the command
	// needs (with commands run for real), before the dry run.
	prepare func(t *testing.T)
	// argsFrom, when set, gives more arguments once prepare has run (ids
	// it made).
	argsFrom func(t *testing.T) []string
	// say, when set, is what the interactive dry run must print (all of
	// it) and it must end without an error: a dry run shows what the
	// command would do instead of refusing, and never claims it did it.
	say []string
	// notSay is what it must not print (a claim that the change happened).
	notSay []string
}

// dryRunSweepTable has an entry for every command of the command tree
// (testdata/command_tree.txt). A command without one fails the sweep, so a
// new command gets swept, or says why not, from the day it is added.
var dryRunSweepTable = map[string]dryRunSweepCase{
	"gui":                                   {skip: "starts the dashboard server and waits for it; the API's per-request dry-run has its own tests"},
	"gui connect":                           {skip: "opens an SSH tunnel to the dashboard on another host and waits on it; nothing on this machine changes"},
	"gui headless":                          {skip: "starts the dashboard server and waits for it; the API's per-request dry-run has its own tests"},
	"instance":                              {},
	"instance backup":                       {},
	"instance backup archive":               {},
	"instance backup encryption":            {},
	"instance backup encryption key":        {prepare: sweepEncryptionOn},
	"instance backup encryption key export": {args: []string{"--output", "key-export.txt"}, prepare: sweepEncryptionOn},
	"instance backup encryption off":        {prepare: sweepEncryptionOn},
	"instance backup encryption on":         {args: []string{"--i-understand-key-loss"}},
	"instance backup encryption status":     {},
	"instance backup list":                  {},
	"instance backup prune":                 {args: []string{"--force"}, prepare: sweepSnapshotTaken},
	"instance backup restore":               {args: []string{"--new-name", "restoredinst", "--keep-backups", "--drop-schedules"}, prepare: sweepSnapshotTaken},
	"instance backup schedule":              {args: []string{"--snapshot", "daily"}, say: []string{"[DRY-RUN] Would update the backup schedule"}},
	"instance backup snapshot":              {},
	"instance check":                        {},
	"instance check backups":                {prepare: sweepSnapshotTaken},
	"instance check log-dump":               {},
	"instance check logs":                   {args: []string{"--tail", "5"}},
	"instance check status":                 {},
	"instance new duplicate":                {},
	"instance new duplicate local":          {args: []string{"--name", "copyinst"}},
	"instance new duplicate remote":         {args: []string{"remotehost", "--remote-address", "http://remotehost:4000", "--remote-dir", "/srv/chemorc", "--remote-name", "copyinst"}},
	"instance maintain files":               {},
	"instance maintain files in":            {args: []string{"sweep-input.txt", "shared/sweep-input.txt", "--name", "testinst"}, say: []string{"[DRY-RUN] Would copy sweep-input.txt"}},
	"instance maintain files out":           {args: []string{"shared/sweep-output.txt", "sweep-output.txt", "--name", "testinst"}},
	"instance maintain":                     {},
	"instance maintain console":             {},
	"instance maintain console psql":        {skip: "an interactive console in the container, attached to the terminal; it changes nothing by itself"},
	"instance maintain console rails":       {skip: "an interactive console in the container, attached to the terminal; it changes nothing by itself"},
	"instance maintain console shell":       {skip: "an interactive console in the container, attached to the terminal; it changes nothing by itself"},
	"instance maintain remove":              {args: []string{"--name", "otherinst", "--force"}},
	"instance maintain reset":               {say: []string{"[DRY-RUN] would take the containers of testinst down"}, notSay: []string{"Successfully reset"}},
	"instance settings":                     {},
	"instance settings address":             {args: []string{"http://chemotion.example.org:4000"}},
	"instance settings archives":            {},
	"instance settings archives local":      {},
	"instance settings archives set":        {args: []string{"--location", "s3:https://s3.example.org/bucket/sweep", "--credentials-file", "sweep-credentials.env"}, say: []string{"[DRY-RUN] would try the archive location"}, notSay: []string{"are kept at"}},
	"instance settings archives show":       {},
	"instance settings archives test":       {args: []string{"--location", "s3:https://s3.example.org/bucket/sweep", "--credentials-file", "sweep-credentials.env"}},
	"instance settings config":              {},
	"instance settings config delete":       {args: []string{"config/spectra.yml", "--key", "chemspectra"}},
	"instance settings config list":         {},
	"instance settings config set":          {args: []string{"config/spectra.yml", "--key", "chemspectra.url", "--value", "http://spectra:4000/"}, say: []string{"[DRY-RUN] Would set configuration key chemspectra.url"}},
	"instance settings config test-mail": {args: []string{"--to", "me@example.org"}, say: []string{"[DRY-RUN] Would send a test e-mail to me@example.org"},
		prepare: func(t *testing.T) {
			sweepRun(t, "instance", "settings", "config", "set", ".env", "--key", "SMTP_ADDRESS", "--value", "smtp.example.org")
		}},
	"instance settings config view":              {args: []string{"config/spectra.yml"}},
	"instance settings networks":                 {},
	"instance settings networks per-link":        {},
	"instance settings networks shared":          {},
	"instance settings patch":                    {},
	"instance settings patch add":                {args: []string{"sweep-patch"}},
	"instance settings patch available":          {args: []string{"--from", "sweep-feed"}, prepare: sweepFeedCopy},
	"instance settings patch list":               {},
	"instance settings patch reset":              {},
	"instance settings patch revert":             {args: []string{"0123456789abcdef0123456789abcdef01234567"}},
	"instance settings privileges":               {},
	"instance settings privileges minimal":       {},
	"instance settings privileges standard":      {},
	"instance settings services":                 {},
	"instance settings services disable":         {args: []string{"ketchersvc"}, say: []string{"[DRY-RUN] Would mark service ketchersvc disabled"}},
	"instance settings services enable":          {args: []string{"ketchersvc"}, say: []string{"[DRY-RUN] Would mark service ketchersvc enabled"}},
	"instance settings services list":            {},
	"instance settings services rollback":        {args: []string{"ketchersvc", "--unsupported"}, prepare: sweepServiceChanged},
	"instance settings services version":         {args: []string{"ketchersvc", "complat/chemotion:ketchersvc-4.0.0", "--unsupported"}},
	"instance upgrade":                           {},
	"instance users":                             {},
	"instance users create":                      {args: []string{"--email", "new@example.com", "--firstname", "New", "--lastname", "User", "--abbreviation", "NU", "--password=Sweep-Password-1"}, say: []string{"[DRY-RUN] Would create a user in testinst"}},
	"instance users delete":                      {args: []string{"--email", "test@example.com"}, say: []string{"[DRY-RUN] Would delete a user of testinst"}},
	"instance users describe":                    {args: []string{"--email", "test@example.com"}, say: []string{"[DRY-RUN] Would show the details of a user of testinst"}},
	"instance users list":                        {say: []string{"[DRY-RUN] Would list the users of testinst"}},
	"instance users reset-2fa":                   {args: []string{"--email", "test@example.com"}, say: []string{"[DRY-RUN] Would reset the two-factor sign-in of a user of testinst"}},
	"instance users unlock":                      {args: []string{"--email", "test@example.com"}, say: []string{"[DRY-RUN] Would unlock a user of testinst"}},
	"instance users update":                      {args: []string{"--email", "test@example.com", "--firstname", "Changed"}, say: []string{"[DRY-RUN] Would update a user of testinst"}},
	"off":                                        {say: []string{"[DRY-RUN] Would stop the instance called testinst"}},
	"on":                                         {},
	"restart":                                    {},
	"switch":                                     {args: []string{"otherinst"}, say: []string{"[DRY-RUN] Would switch the instance being managed to"}},
	"system":                                     {},
	"system history":                             {prepare: sweepHistoryOn},
	"system history diff":                        {prepare: sweepHistoryOn, argsFrom: sweepHistoryID},
	"system history disable":                     {prepare: sweepHistoryOn},
	"system history enable":                      {},
	"system history list":                        {prepare: sweepHistoryOn},
	"system history prune":                       {args: []string{"--force"}, prepare: sweepHistoryOn},
	"system history restore":                     {prepare: sweepHistoryOn, argsFrom: sweepHistoryID},
	"system history show":                        {prepare: sweepHistoryOn, argsFrom: sweepHistoryID},
	"system check":                               {},
	"system check info":                          {},
	"system check addresses":                     {args: []string{"--test"}, say: []string{"[DRY-RUN] Would try"}},
	"system completion":                          {},
	"system completion disable":                  {args: []string{"bash"}, prepare: sweepCompletionOn, say: []string{"[DRY-RUN] Would switch completion with Tab off for bash"}},
	"system completion enable":                   {args: []string{"bash"}, say: []string{"[DRY-RUN] Would switch completion with Tab on for bash"}},
	"system instances":                           {},
	"system check log":                           {},
	"system maintain":                            {},
	"system maintain check-installation":         {},
	"system maintain cleanup":                    {args: []string{"--force"}},
	"system maintain files":                      {},
	"system maintain files edit":                 {skip: "opens a file in the user's editor, attached to the terminal"},
	"system maintain files list":                 {},
	"system maintain files view":                 {args: []string{"chem_orc.yml"}},
	"system maintain parcel":                     {},
	"system maintain parcel export":              {args: []string{"--out", "sweep-parcel.tar"}},
	"system maintain parcel image":               {args: []string{"eln-image-3.1.2", "--out", "sweep-image.tar"}},
	"system maintain parcel import":              {args: []string{"sweep-parcel.tar", "--name", "parcelinst"}},
	"system maintain parcel load":                {args: []string{"sweep-parcel.tar"}},
	"system maintain parcel request":             {args: []string{"--name", "testinst", "--out", "sweep-request.yml"}},
	"system maintain parcel upgrade":             {args: []string{"sweep-parcel.tar"}},
	"system maintain support-bundle":             {args: []string{"--output", "sweep-bundle.tar.gz"}},
	"system maintain uninstall":                  {},
	"system maintain update":                     {args: []string{"--force"}},
	"instance new":                               {},
	"instance new fresh":                         {args: []string{"--name", "freshinst", "--address", "http://localhost:4200"}},
	"instance new from-backup":                   {args: []string{"--name", "restored", "--address", "http://localhost:4300", "--use", "sweep-compose.yml"}, prepare: sweepSnapshotTaken, argsFrom: sweepSnapshotFiles},
	"system plugins":                             {},
	"system plugins dozzle":                      {},
	"system plugins dozzle configure":            {args: []string{"--port", "8090"}, say: []string{"[DRY-RUN] Would pull the images of Dozzle"}},
	"system plugins dozzle start":                {prepare: sweepDozzleConfigured, say: []string{"[DRY-RUN] Would start the Dozzle service"}},
	"system plugins dozzle status":               {prepare: sweepDozzleConfigured},
	"system plugins goaccess":                    {},
	"system plugins goaccess configure":          {args: []string{"--port", "8091"}, say: []string{"[DRY-RUN] Would configure the Network Dashboard"}},
	"system plugins goaccess start":              {prepare: sweepGoAccessConfigured, say: []string{"[DRY-RUN] Would start the Network Dashboard service"}},
	"system plugins goaccess status":             {prepare: sweepGoAccessConfigured},
	"system plugins goaccess stop":               {prepare: sweepGoAccessConfigured, say: []string{"[DRY-RUN] Would stop the Network Dashboard service"}},
	"system plugins glances":                     {},
	"system plugins glances configure":           {args: []string{"--port", "8092"}, say: []string{"[DRY-RUN] Would configure the System Dashboard"}},
	"system plugins glances start":               {prepare: sweepGlancesConfigured, say: []string{"[DRY-RUN] Would start the System Dashboard service"}},
	"system plugins glances status":              {prepare: sweepGlancesConfigured},
	"system plugins glances stop":                {prepare: sweepGlancesConfigured, say: []string{"[DRY-RUN] Would stop the System Dashboard service"}},
	"system plugins dozzle stop":                 {prepare: sweepDozzleConfigured, say: []string{"[DRY-RUN] Would stop the Dozzle service"}},
	"system plugins proxy":                       {},
	"system plugins proxy configure":             {args: []string{"--type", "traefik", "--http-port", "8088"}},
	"system plugins proxy start":                 {prepare: sweepProxyConfigured, say: []string{"[DRY-RUN] Would start the proxy service"}},
	"system plugins proxy status":                {prepare: sweepProxyConfigured},
	"system plugins proxy stop":                  {prepare: sweepProxyConfigured, say: []string{"[DRY-RUN] Would stop the proxy service"}},
	"system plugins proxy remove":                {prepare: sweepProxyConfigured, say: []string{"[DRY-RUN] Would stop the", "reverse proxy, move its folder aside"}},
	"system telemetry":                           {},
	"system telemetry disable":                   {prepare: sweepTelemetryOn, say: []string{"[DRY-RUN] Would send the withdrawal notice"}},
	"system telemetry enable":                    {say: []string{"[DRY-RUN] Would turn telemetry on"}},
	"system telemetry preview":                   {},
	"system telemetry register":                  {args: []string{"--email", "sweep@example.org"}, prepare: sweepReceiverSet},
	"system telemetry send":                      {},
	"system telemetry status":                    {},
	"system plugins sign-in shibboleth":          {},
	"system plugins sign-in shibboleth apache":   {args: []string{"own"}},
	"system plugins sign-in shibboleth app-id":   {args: []string{"eln-one"}},
	"system plugins sign-in shibboleth check":    {},
	"system plugins sign-in shibboleth idp":      {args: []string{"https://idp.example.org/metadata"}},
	"system plugins sign-in shibboleth register": {args: []string{"--state", "sent"}},
	"system plugins sign-in shibboleth sign-in":  {args: []string{"--off"}},
	"system plugins sign-in shibboleth status":   {},
	"system plugins sign-in":                     {},
	"system plugins sign-in oidc":                {},
	"system plugins sign-in oidc disable":        {},
	"system plugins sign-in oidc set":            {args: []string{"--issuer", "https://login.example.org", "--client-id", "eln", "--secret-file", "sweep-credentials.env"}},
	"system plugins sign-in oidc show":           {},
	"system plugins sign-in oidc test":           {},
}

// sweepCommandPaths are the commands of the command tree, in its order.
func sweepCommandPaths(t *testing.T) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "command_tree.txt"))
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if i := strings.Index(line, " ["); i > 0 {
			paths = append(paths, line[:i])
		}
	}
	return paths
}

// sweepEffects collects what a command did that a dry run must not do.
type sweepEffects struct {
	mu      sync.Mutex
	changes []string
}

func (e *sweepEffects) add(format string, a ...any) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.changes = append(e.changes, fmt.Sprintf(format, a...))
}

func (e *sweepEffects) take() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := e.changes
	e.changes = nil
	return out
}

// sweepTransport answers every HTTP request with an error, so nothing leaves
// the machine; a request that would change something elsewhere (anything
// but GET and HEAD, e.g. a telemetry report) is an effect.
type sweepTransport struct{ effects *sweepEffects }

func (s sweepTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		s.effects.add("network: %s %s", r.Method, r.URL)
	}
	return nil, errors.New("no network in the dry-run sweep")
}

// sweepSetup is testSetup with the real dry-run checks of the exec and
// crontab seams in place: only the process below them is faked, and every
// process that runs is recorded. It adds the files of the selected instance
// so that commands reach their dry-run paths.
func sweepSetup(t *testing.T, effects *sweepEffects) func() {
	t.Helper()
	realExecDir, realVirtualizerDir, realVirtualizer := core.ExecCommandDir, core.CallVirtualizerDir, core.CallVirtualizer
	realWriteCrontab := core.WriteCrontab
	teardown := testSetup(t)
	answer := core.ExecCommandDir // testSetup's fake answers to queries
	core.ExecCommandDir, core.CallVirtualizerDir, core.CallVirtualizer = realExecDir, realVirtualizerDir, realVirtualizer

	origRun := core.RunProcess
	core.RunProcess = func(cmd *exec.Cmd) error {
		name, args := filepath.Base(cmd.Args[0]), cmd.Args[1:]
		if !core.IsReadOnlyCommand(name, args) {
			effects.add("process: %s %s", name, strings.Join(args, " "))
		}
		if cliFakeSnapshotContainers(cmd.Dir, args) {
			return nil
		}
		out, err := answer(cmd.Dir, cmd.Stdin, name, args...)
		if cmd.Stdout != nil {
			_, _ = cmd.Stdout.Write(out)
		}
		return err
	}
	work, err := filepath.Abs(".")
	if err != nil {
		t.Fatal(err)
	}
	// The crontab holds a job of the instance, so that commands which
	// would remove or rewrite it get as far as trying.
	crontab := core.BuildCronBlock("testinst-12345", "SNAPSHOT", "0 3 * * *", "cd '"+work+"' && ./chemOrc instance backup snapshot -i testinst -q")
	restoreCrontab := core.SetCrontabMocksForTest(func() (string, error) { return crontab, nil }, realWriteCrontab)
	origInstall := core.InstallCrontab
	core.InstallCrontab = func(c string) error {
		if strings.TrimSpace(c) != strings.TrimSpace(crontab) {
			effects.add("crontab written")
			crontab = c
		}
		return nil
	}
	origTransport := http.DefaultTransport
	http.DefaultTransport = sweepTransport{effects}
	origDownload := core.DownloadFile
	core.DownloadFile = func(fileURL, location string) (pathlib.Path, error) {
		effects.add("download: %s into %s", fileURL, location)
		return pathlib.Path{}, errors.New("no network in the dry-run sweep")
	}
	origSSH, origSCP := sshTunnelCommand, scpCommand
	sshTunnelCommand = func(name string, arg ...string) *exec.Cmd {
		effects.add("ssh: %s", strings.Join(arg, " "))
		return exec.Command("false")
	}
	scpCommand = func(name string, arg ...string) *exec.Cmd {
		effects.add("scp: %s", strings.Join(arg, " "))
		return exec.Command("false")
	}
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv("EDITOR", "false")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Cleanup(backup.ResetKeyringForTest)

	// Two instances on ELN 4 (one alone can't be removed or switched from).
	const image = "complat/chemotion:eln-4.0.2"
	compose := "services:\n  eln:\n    image: " + image + "\n    ports:\n      - \"4000:4000\"\n    volumes:\n      - chemotion_data:/chemotion/data/\n      - chemotion_app:/chemotion/app\n" +
		"  worker:\n    image: " + image + "\n  ketchersvc:\n    image: complat/chemotion:ketchersvc-4.0.1\n" +
		"volumes:\n  chemotion_data:\n  chemotion_app:\n"
	files := map[string]string{
		"sweep-input.txt":       "a file to copy in\n",
		"sweep-patch/fix.patch": "From 0123456789abcdef0123456789abcdef01234567 Mon Sep 17 00:00:00 2001\nSubject: [PATCH] fix\n\n---\ndiff --git a/x b/x\n--- a/x\n+++ b/x\n@@ -1 +1 @@\n-a\n+b\n",
		"sweep-parcel.tar":      "not a real parcel\n",
		"sweep-credentials.env": "AWS_ACCESS_KEY_ID=sweepid\nAWS_SECRET_ACCESS_KEY=sweepsecret\n",
		"sweep-compose.yml":     compose,
	}
	for i, given := range []string{"testinst", "otherinst"} {
		internal := given + "-12345"
		files[filepath.Join(core.InstancesWord, internal, core.ComposeFilename)] = compose
		files[filepath.Join(core.InstancesWord, internal, core.OrcComposeFilename)] = "services: {}\n"
		core.Conf.Set(core.JoinKey(core.InstancesWord, given, "name"), internal)
		core.Conf.Set(core.JoinKey(core.InstancesWord, given, "image"), image)
		core.Conf.Set(core.JoinKey(core.InstancesWord, given, "port"), 4000+i)
		core.Conf.Set(core.JoinKey(core.InstancesWord, given, "accessAddress"), fmt.Sprintf("http://localhost:%d", 4000+i))
	}
	for p, content := range files {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if sweepTemplate != "" {
		sweepCopyTree(t, sweepTemplate, work)
	} else {
		if err := core.Conf.WriteConfig(); err != nil {
			t.Fatal(err)
		}
		// One real run makes what every installation has: the
		// installation key, the daily job in the crontab.
		sweepRun(t, "system", "instances", "-q")
	}
	return func() {
		core.RunProcess = origRun
		restoreCrontab()
		core.InstallCrontab = origInstall
		http.DefaultTransport = origTransport
		core.DownloadFile = origDownload
		sshTunnelCommand, scpCommand = origSSH, origSCP
		teardown()
	}
}

// TestDryRunSweepChangesNothing runs every command of the command tree with
// --dry-run, each in a fresh work folder (HOME inside it), and fails for each
// one that wrote or removed a file in the work folder (the log aside),
// changed the crontab, ran a process that changes something (Docker above
// all) or sent something over the network.
func TestDryRunSweepChangesNothing(t *testing.T) {
	paths := sweepCommandPaths(t)
	inTree := map[string]bool{}
	for _, path := range paths {
		inTree[path] = true
		if _, ok := dryRunSweepTable[path]; !ok {
			t.Errorf("%q is in the command tree but not in dryRunSweepTable: add it, with the arguments to run it or the reason it is left out", path)
		}
	}
	for path := range dryRunSweepTable {
		if !inTree[path] {
			t.Errorf("dryRunSweepTable has %q, which is not in the command tree", path)
		}
	}
	// The work folder every command starts from is made once (making an
	// installation key takes a while) and copied for each.
	func() {
		defer sweepSetup(t, &sweepEffects{})()
		sweepTemplate = t.TempDir()
		sweepCopyTree(t, ".", sweepTemplate)
	}()
	defer func() { sweepTemplate = "" }()
	for _, path := range paths {
		entry, ok := dryRunSweepTable[path]
		if !ok || entry.skip != "" {
			continue
		}
		for _, quiet := range []bool{false, true} {
			mode := map[bool]string{false: "interactive", true: "quiet"}[quiet]
			t.Run(path+"/"+mode, func(t *testing.T) { sweepOne(t, path, entry, quiet) })
		}
	}
}

// sweepOne runs one command with --dry-run, interactively (on a pretended
// terminal, every question answered) or in quiet mode, and fails listing
// whatever it changed.
func sweepOne(t *testing.T, path string, entry dryRunSweepCase, quiet bool) {
	effects := &sweepEffects{}
	defer sweepSetup(t, effects)()
	if entry.prepare != nil {
		entry.prepare(t)
	}
	effects.take() // what the real runs of the preparation did
	args := append(strings.Fields(path), entry.args...)
	if entry.argsFrom != nil {
		args = append(args, entry.argsFrom(t)...)
	}
	args = append(args, "--dry-run")
	if quiet {
		args = append(args, "--quiet")
	} else {
		pretendTerminal(t)
	}
	work, err := filepath.Abs(".")
	if err != nil {
		t.Fatal(err)
	}
	before := sweepSnapshot(t, work)
	startupArgs = func() []string { return args }
	defer func() { startupArgs = func() []string { return os.Args[1:] } }()
	var out string
	func() {
		defer func() {
			if r := recover(); r != nil {
				effects.add("panic: %v", r)
			}
		}()
		out = captureOutput(func() {
			rootCmd.SetArgs(args)
			_ = Execute()
		})
	}()
	// SWEEP_DEBUG=1 shows every output: how far each command got
	if os.Getenv("SWEEP_DEBUG") != "" {
		t.Logf("`%s` output:\n%s", strings.Join(args, " "), out)
	}
	if !quiet {
		for _, line := range strings.Split(out, "\n") {
			if claim := sweepClaim(line); claim != "" {
				t.Errorf("`%s` claims %q under --dry-run, though nothing happened: %s", strings.Join(args, " "), claim, strings.TrimSpace(line))
			}
		}
		for _, want := range entry.say {
			if !strings.Contains(out, want) {
				t.Errorf("`%s` did not say %q under --dry-run; output:\n%s", strings.Join(args, " "), want, out)
			}
		}
		for _, bad := range entry.notSay {
			if strings.Contains(out, bad) {
				t.Errorf("`%s` said %q under --dry-run, though nothing happened; output:\n%s", strings.Join(args, " "), bad, out)
			}
		}
		if len(entry.say) > 0 && strings.Contains(out, "ERR") {
			t.Errorf("`%s` refused or failed under --dry-run; output:\n%s", strings.Join(args, " "), out)
		}
	}
	changes := append(effects.take(), sweepDiff(before, sweepSnapshot(t, work))...)
	if len(changes) > 0 {
		t.Errorf("`%s` changed something under --dry-run:\n  %s\noutput:\n%s", strings.Join(args, " "), strings.Join(changes, "\n  "), out)
	}
}

// sweepTemplate is the prepared work folder sweepSetup copies, once made.
var sweepTemplate string

// sweepCopyTree copies the files under from (the log aside) into to,
// replacing those there.
func sweepCopyTree(t *testing.T, from, to string) {
	t.Helper()
	err := filepath.WalkDir(from, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, p)
		if rel == "." || sweepLogFile(rel) {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(to, rel), info.Mode().Perm())
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(to, rel), data, info.Mode().Perm())
	})
	if err != nil {
		t.Fatal(err)
	}
}

// sweepRun runs a command for real, to prepare the work folder for a dry
// run; it fails the test if the command fails.
func sweepRun(t *testing.T, args ...string) {
	t.Helper()
	startupArgs = func() []string { return args }
	defer func() { startupArgs = func() []string { return os.Args[1:] } }()
	var err error
	out := captureOutput(func() {
		rootCmd.SetArgs(args)
		err = Execute()
	})
	resetCommandFlagsRecursively(rootCmd)
	// What the run left in memory goes, as at the end of a process: the
	// dry run reads the configuration from the file.
	core.Conf = core.NewSafeViper()
	core.Conf.SetConfigFile(core.DefaultConfigFilepath)
	_ = core.Conf.ReadInConfig()
	if err != nil {
		t.Fatalf("preparing with `%s`: %v\n%s", strings.Join(args, " "), err, out)
	}
}

// sweepFeedCopy brings a copy of the patch feed into sweep-feed, as for
// an air-gapped installation.
func sweepFeedCopy(t *testing.T) {
	writeFeedCopy(t, "sweep-feed")
}

func sweepCompletionOn(t *testing.T) {
	sweepRun(t, "system", "completion", "enable", "bash", "-q")
}

func sweepEncryptionOn(t *testing.T) {
	sweepRun(t, "instance", "backup", "encryption", "on", "--i-understand-key-loss", "-q")
}

func sweepSnapshotTaken(t *testing.T) {
	sweepRun(t, "instance", "backup", "snapshot", "-q")
}

func sweepServiceChanged(t *testing.T) {
	sweepRun(t, "instance", "settings", "services", "version", "ketchersvc", "complat/chemotion:ketchersvc-4.0.0", "--unsupported", "-q")
}

// sweepSnapshotFiles names the database dump and data archive of the
// snapshot sweepSnapshotTaken took.
func sweepSnapshotFiles(t *testing.T) []string {
	t.Helper()
	var db string
	_ = filepath.WalkDir(".", func(p string, d os.DirEntry, err error) error {
		if err == nil && db == "" && strings.HasSuffix(p, core.SnapshotDBSuffix) {
			db = p
		}
		return nil
	})
	if db == "" {
		t.Fatal("the snapshot made no database dump")
	}
	db, _ = filepath.Abs(db)
	return []string{"--db", db, "--data", strings.TrimSuffix(db, core.SnapshotDBSuffix) + core.SnapshotDataSuffix}
}

// sweepHistoryID is the id of the newest record of the history.
func sweepHistoryID(t *testing.T) []string {
	t.Helper()
	entries, err := history.HistoryList()
	if err != nil || len(entries) == 0 {
		t.Fatalf("no history to name: %v", err)
	}
	return []string{entries[0].ID}
}

func sweepHistoryOn(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	sweepRun(t, "system", "history", "enable", "-q")
	sweepRun(t, "system", "telemetry", "status", "-q") // a second record to show, diff and restore
}

func sweepGoAccessConfigured(t *testing.T) {
	sweepRun(t, "system", "plugins", "goaccess", "configure", "--port", "8091", "-q")
}

func sweepGlancesConfigured(t *testing.T) {
	sweepRun(t, "system", "plugins", "glances", "configure", "--port", "8092", "-q")
}

func sweepDozzleConfigured(t *testing.T) {
	sweepRun(t, "system", "plugins", "dozzle", "configure", "--port", "8090", "-q")
}

func sweepProxyConfigured(t *testing.T) {
	sweepRun(t, "system", "plugins", "proxy", "configure", "--type", "traefik", "--http-port", "8088", "-q")
}

func sweepTelemetryOn(t *testing.T) {
	sweepRun(t, "system", "telemetry", "enable", "-q")
}

// sweepReceiverSet gives the build a receiver address, so that a command
// that would send to it gets as far as its dry run (the sweep's transport
// records any POST).
func sweepReceiverSet(t *testing.T) {
	t.Setenv(core.TelemetryURLEnv, "https://receiver.example.org")
	t.Cleanup(engine.SetTelemetryReceiverAnswersForTest(true))
}

// sweepSnapshot records every path under root with its mode and content.
func sweepSnapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	snap := map[string]string{}
	err := filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		if rel == "." || sweepLogFile(rel) {
			return nil
		}
		entry := info.Mode().String()
		if info.Mode().IsRegular() {
			data, errRead := os.ReadFile(p)
			if errRead != nil {
				return errRead
			}
			entry += " " + string(data)
		}
		snap[filepath.ToSlash(rel)] = entry
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return snap
}

// sweepLogFile reports whether rel is chemOrc's log or one of its rotated
// files: the only thing a dry run writes in the work folder.
func sweepLogFile(rel string) bool {
	base := filepath.Base(rel)
	return filepath.Dir(rel) == "." && (strings.HasPrefix(base, strings.TrimSuffix(core.LogFilename, ".log")+".") && strings.Contains(base, ".log"))
}

// sweepDiff lists the paths created, changed or removed between two
// snapshots.
func sweepDiff(before, after map[string]string) []string {
	var out []string
	for p, b := range before {
		if a, ok := after[p]; !ok {
			out = append(out, "removed: "+p)
		} else if a != b {
			out = append(out, "changed: "+p)
		}
	}
	for p := range after {
		if _, ok := before[p]; !ok {
			out = append(out, "created: "+p)
		}
	}
	return out
}

// sweepClaims are the words with which a command says that a change was
// made. A dry run makes none, so a line with one of them must say "would"
// (or be a dry-run line) instead.
var sweepClaims = []string{"uccessfully", "has the image's value again", "schedule updated", "are now", "Telemetry is on", "Telemetry is off;", "switched to", "has taken this folder over"}

// sweepClaim returns the claim line makes that a change happened, or "" if
// it makes none (or says it only would happen).
func sweepClaim(line string) string {
	if strings.Contains(line, "[DRY-RUN]") || strings.Contains(line, "Would ") || strings.Contains(line, "would ") {
		return ""
	}
	for _, claim := range sweepClaims {
		if strings.Contains(line, claim) {
			return claim
		}
	}
	return ""
}
