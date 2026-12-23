package compose

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// changeFixture is the instance "img" (imagesInstance) with a config file,
// docker stubbed: calls records each argv, states is what `ps` says (the
// test changes it; a func sees the calls so far), present the images on the
// host.
type changeFixture struct {
	dir     string
	calls   []string
	states  func(calls []string) map[string]ServiceRuntime
	present map[string]bool
	pullErr error
	snapErr error
}

func newChangeFixture(t *testing.T) *changeFixture {
	t.Helper()
	f := &changeFixture{present: map[string]bool{}}
	f.dir = imagesInstance(t, false)
	core.Conf.SetConfigFile(core.WorkPath(core.DefaultConfigFilepath))
	if err := core.WriteConfig(true); err != nil {
		t.Fatal(err)
	}
	generate(t)
	f.states = func([]string) map[string]ServiceRuntime {
		return map[string]ServiceRuntime{"eln": {State: "running", Health: "healthy"}, "worker": {State: "running"}, "spectra": {State: "running", Health: "healthy"}}
	}
	origDir, origStates, origOnHost := core.CallVirtualizerDir, serviceStates, imageOnHost
	origTimeout, origSettle, origInterval := core.ServiceHealthTimeout, core.ServiceRunSettle, core.PingInterval
	t.Cleanup(func() {
		core.CallVirtualizerDir, serviceStates, imageOnHost = origDir, origStates, origOnHost
		core.ServiceHealthTimeout, core.ServiceRunSettle, core.PingInterval = origTimeout, origSettle, origInterval
	})
	core.ServiceHealthTimeout, core.ServiceRunSettle, core.PingInterval = 50*time.Millisecond, 0, time.Millisecond
	core.CallVirtualizerDir = func(_ string, args []string) error {
		f.calls = append(f.calls, strings.Join(args, " "))
		if args[0] == "pull" {
			return f.pullErr
		}
		return nil
	}
	serviceStates = func(string) (map[string]ServiceRuntime, error) { return f.states(f.calls), nil }
	imageOnHost = func(image string) bool { return f.present[image] }
	origSnapshot := SnapshotBeforeELN
	t.Cleanup(func() { SnapshotBeforeELN = origSnapshot })
	SnapshotBeforeELN = func(givenName string) (string, error) {
		m, _ := core.ServiceModels(givenName)
		f.calls = append(f.calls, "snapshot with eln "+m["eln"].Image)
		return "20261213-200000", f.snapErr
	}
	return f
}

// A version change pins the image, keeps the old one as previous_image,
// regenerates compose.orc.yml, pulls that image only and recreates only
// that service; a product or tag version names the image too.
func TestChangeServiceVersionAppliesOneService(t *testing.T) {
	f := newChangeFixture(t)
	buf, _ := coretest.CaptureLog(t)
	res, err := ChangeServiceVersion("img", "spectra", "4.1.0", false)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Applied || !res.Healthy || res.RolledBack || res.From != "c:spectra-4.0.2" || res.To != "c:spectra-4.1.0" {
		t.Errorf("result = %+v", res)
	}
	m, _ := core.ServiceModels("img")
	if m["spectra"].Image != "c:spectra-4.1.0" || m["spectra"].PreviousImage != "c:spectra-4.0.2" {
		t.Errorf("model = %+v", m["spectra"])
	}
	if got := orcImages(t, f.dir)["spectra"]; got != "c:spectra-4.1.0" {
		t.Errorf("compose.orc.yml spectra image = %q", got)
	}
	want := []string{"pull c:spectra-4.1.0", "compose up -d --no-deps spectra"}
	if !slices.Equal(f.calls, want) {
		t.Errorf("docker calls = %q, want %q", f.calls, want)
	}
	log := buf.String()
	for _, s := range []string{`"decision":"service version"`, `"decision":"service image source"`, `"step":"pull c:spectra-4.1.0"`, `"step":"compose up spectra"`, `"step":"wait for spectra"`, `"decision":"service health"`} {
		if !strings.Contains(log, s) {
			t.Errorf("log lacks %s", s)
		}
	}

	// rollback goes back and swaps previous_image; the default image is
	// no pin at all
	f.calls = nil
	res, err = RollbackService("img", "spectra", false)
	if err != nil {
		t.Fatal(err)
	}
	m, _ = core.ServiceModels("img")
	if m["spectra"].Image != "" || m["spectra"].PreviousImage != "c:spectra-4.1.0" || res.To != "c:spectra-4.0.2" {
		t.Errorf("after rollback model = %+v, result %+v", m["spectra"], res)
	}
	if _, ok := orcImages(t, f.dir)["spectra"]; ok {
		t.Error("compose.orc.yml still pins spectra after going back to the default")
	}
}

// eln and worker move together, in one `compose up`; db never moves on its
// own.
func TestChangeServiceVersionCouplesElnAndWorker(t *testing.T) {
	f := newChangeFixture(t)
	if _, err := ChangeServiceVersion("img", "worker", "c:eln-4.0.2b", false); err != nil {
		t.Fatal(err)
	}
	m, _ := core.ServiceModels("img")
	if m["eln"].Image != "c:eln-4.0.2b" || m["worker"].Image != "c:eln-4.0.2b" {
		t.Errorf("eln %+v worker %+v", m["eln"], m["worker"])
	}
	if !slices.Contains(f.calls, "compose up -d --no-deps eln worker") {
		t.Errorf("calls = %q", f.calls)
	}
	// the snapshot comes first, while the settings still name the old image
	if len(f.calls) == 0 || f.calls[0] != "snapshot with eln " {
		t.Errorf("no snapshot before the change: %q", f.calls)
	}
	if _, err := ChangeServiceVersion("img", "db", "c:db-4.0.9", false); err == nil || !strings.Contains(err.Error(), "full ELN upgrade") {
		t.Errorf("db moved on its own: %v", err)
	}
}

// Off the matrix only with unsupported; unknown versions are refused with
// the allowed images.
func TestChangeServiceVersionOffMatrix(t *testing.T) {
	newChangeFixture(t)
	if _, err := ChangeServiceVersion("img", "spectra", "9.9.9", false); err == nil || !strings.Contains(err.Error(), "c:spectra-4.1.0") {
		t.Errorf("unknown version: %v", err)
	}
	if _, err := ChangeServiceVersion("img", "spectra", "c:spectra-9", false); err == nil {
		t.Error("an image outside the matrix was pinned without unsupported")
	}
	if _, err := ChangeServiceVersion("img", "spectra", "c:spectra-9", true); err != nil {
		t.Fatal(err)
	}
	if m, _ := core.ServiceModels("img"); !m["spectra"].Unsupported {
		t.Errorf("model = %+v", m["spectra"])
	}
}

// A service that doesn't get healthy goes back to its previous image on its
// own, and the error says so.
func TestChangeServiceVersionRollsBackWhenUnhealthy(t *testing.T) {
	f := newChangeFixture(t)
	f.states = func(calls []string) map[string]ServiceRuntime {
		ups := 0
		for _, c := range calls {
			if strings.HasPrefix(c, "compose up") {
				ups++
			}
		}
		if ups == 1 { // on the new image
			return map[string]ServiceRuntime{"spectra": {State: "running", Health: "unhealthy"}}
		}
		return map[string]ServiceRuntime{"spectra": {State: "running", Health: "healthy"}}
	}
	_, notified := coretest.CaptureLog(t)
	res, err := ChangeServiceVersion("img", "spectra", "c:spectra-4.1.0", false)
	if err == nil || !strings.Contains(err.Error(), "rolled back to c:spectra-4.0.2") {
		t.Fatalf("err = %v", err)
	}
	if !res.RolledBack || !res.RollbackHealthy || res.Healthy {
		t.Errorf("result = %+v", res)
	}
	m, _ := core.ServiceModels("img")
	if m["spectra"].Image != "" {
		t.Errorf("model kept the failed pin: %+v", m["spectra"])
	}
	if _, ok := orcImages(t, f.dir)["spectra"]; ok {
		t.Error("compose.orc.yml kept the failed image")
	}
	if !strings.Contains(strings.Join(*notified, "\n"), "going back to c:spectra-4.0.2") {
		t.Errorf("the user was not told: %q", *notified)
	}
}

// Without its snapshot the image of eln and worker does not change. Services
// that hold no data get none.
func TestChangeServiceVersionSnapshotsELNOnly(t *testing.T) {
	f := newChangeFixture(t)
	f.snapErr = core.ToError("disk full")
	if _, err := ChangeServiceVersion("img", "eln", "c:eln-4.0.2b", false); err == nil || !strings.Contains(err.Error(), "nothing was changed") {
		t.Fatalf("err = %v", err)
	}
	if m, _ := core.ServiceModels("img"); m["eln"].Image != "" || len(f.calls) != 1 {
		t.Errorf("changed without a snapshot: %+v, %q", m["eln"], f.calls)
	}
	f.calls = nil
	if _, err := ChangeServiceVersion("img", "spectra", "c:spectra-4.1.0", false); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(f.calls, "\n"), "snapshot") {
		t.Errorf("a snapshot for spectra: %q", f.calls)
	}
}

// eln and worker stay on the new image when they don't get healthy: it may
// have changed the database, which an older image must not meet unasked. The
// error says so and how to go on; the image before stays noted.
func TestChangeServiceVersionNeverRollsElnBack(t *testing.T) {
	for _, service := range []string{"eln", "worker"} {
		for _, health := range []string{"unhealthy", "starting"} {
			t.Run(service+" "+health, func(t *testing.T) {
				f := newChangeFixture(t)
				f.states = func([]string) map[string]ServiceRuntime {
					return map[string]ServiceRuntime{"eln": {State: "running", Health: health}, "worker": {State: "running"}}
				}
				res, err := ChangeServiceVersion("img", service, "c:eln-4.0.2b", false)
				if err == nil || !strings.Contains(err.Error(), "not rolled back") || !strings.Contains(err.Error(), "instance backup restore 20261213-200000 --name img") {
					t.Fatalf("err = %v", err)
				}
				if !res.Applied || res.Healthy || res.RolledBack {
					t.Errorf("result = %+v", res)
				}
				m, _ := core.ServiceModels("img")
				for _, s := range []string{"eln", "worker"} {
					if m[s].Image != "c:eln-4.0.2b" || m[s].PreviousImage == "" {
						t.Errorf("%s = %+v", s, m[s])
					}
				}
				ups := 0
				for _, c := range f.calls {
					if strings.HasPrefix(c, "compose up") {
						ups++
					}
				}
				if ups != 1 {
					t.Errorf("recreated %d times: %q", ups, f.calls)
				}
			})
		}
	}
}

// A stopped instance gets the model and the pull, no `compose up`.
func TestChangeServiceVersionStoppedInstance(t *testing.T) {
	f := newChangeFixture(t)
	f.states = func([]string) map[string]ServiceRuntime {
		return map[string]ServiceRuntime{"spectra": {State: "exited"}}
	}
	res, err := ChangeServiceVersion("img", "spectra", "c:spectra-4.1.0", false)
	if err != nil || res.Applied {
		t.Fatalf("res %+v err %v", res, err)
	}
	if !slices.Equal(f.calls, []string{"pull c:spectra-4.1.0"}) {
		t.Errorf("calls = %q", f.calls)
	}
}

// Air-gapped: no pull; a missing image is refused before anything changes.
func TestChangeServiceVersionAirgapped(t *testing.T) {
	f := newChangeFixture(t)
	core.Conf.Set(core.JoinKey(core.StateWord, "airgap"), true)
	_, err := ChangeServiceVersion("img", "spectra", "c:spectra-4.1.0", false)
	if err == nil || !strings.Contains(err.Error(), "parcel image c:spectra-4.1.0") {
		t.Fatalf("err = %v", err)
	}
	if m, _ := core.ServiceModels("img"); m["spectra"].Image != "" {
		t.Errorf("the model changed: %+v", m["spectra"])
	}
	if len(f.calls) != 0 {
		t.Errorf("calls = %q", f.calls)
	}
	f.present["c:spectra-4.1.0"] = true
	if _, err := ChangeServiceVersion("img", "spectra", "c:spectra-4.1.0", false); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.calls, []string{"compose up -d --no-deps spectra"}) {
		t.Errorf("calls = %q", f.calls)
	}
}

// A failed pull leaves the model as it was.
func TestChangeServiceVersionPullFails(t *testing.T) {
	f := newChangeFixture(t)
	f.pullErr = coretest.ErrStubFailed
	if _, err := ChangeServiceVersion("img", "spectra", "c:spectra-4.1.0", false); err == nil {
		t.Fatal("no error")
	}
	if m, _ := core.ServiceModels("img"); m["spectra"].Image != "" {
		t.Errorf("model = %+v", m["spectra"])
	}
	if _, ok := orcImages(t, f.dir)["spectra"]; ok {
		t.Error("compose.orc.yml kept the image that was not pulled")
	}
}

// The list shows image, options with their relation, pin and state.
func TestListServiceDetails(t *testing.T) {
	newChangeFixture(t)
	pin("spectra", "c:spectra-4.1.0", false)
	details, err := ListServiceDetails("img")
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]ServiceDetail{}
	for _, d := range details {
		byName[d.Name] = d
	}
	if _, ok := byName["dbupgrade"]; ok {
		t.Error("dbupgrade is listed")
	}
	sp := byName["spectra"]
	if sp.Image != "c:spectra-4.1.0" || sp.Pin != "c:spectra-4.1.0" || !sp.Movable || sp.Runtime.Health != "healthy" {
		t.Errorf("spectra = %+v", sp)
	}
	if len(sp.Options) != 2 || sp.Options[0].Relation != "older" || sp.Options[1].Relation != "current" {
		t.Errorf("options = %+v", sp.Options)
	}
	if byName["db"].Movable || !slices.Equal(byName["eln"].MovesWith, []string{"eln", "worker"}) {
		t.Errorf("db %+v eln %+v", byName["db"], byName["eln"])
	}
}

// Each service says whether it is optional and which ELN config file it is
// linked to; the optional ones come last, in core.ServiceElnLinks order.
func TestListServiceDetails_LinksAndOrder(t *testing.T) {
	newChangeFixture(t)
	details, err := ListServiceDetails("img")
	if err != nil {
		t.Fatal(err)
	}
	var optional []string
	seenOptional := false
	for _, d := range details {
		link, linked := core.ServiceElnLinkFor(d.Name)
		if d.Optional != linked || d.File != link.File {
			t.Errorf("%s: optional=%v file=%q, want %v %q", d.Name, d.Optional, d.File, linked, link.File)
		}
		if d.Optional {
			seenOptional = true
			optional = append(optional, d.Name)
		} else if seenOptional {
			t.Errorf("core service %s comes after an optional one", d.Name)
		}
	}
	var want []string
	for _, l := range core.ServiceElnLinks {
		for _, d := range details {
			if d.Name == l.Service {
				want = append(want, l.Service)
			}
		}
	}
	if !slices.Equal(optional, want) || len(optional) == 0 {
		t.Errorf("optional order = %v, want %v", optional, want)
	}
}

func TestParseServiceStates(t *testing.T) {
	got := parseServiceStates("eln\trunning\tUp 3 minutes (healthy)\tc0ffee\nspectra\trunning\tUp 1 second (health: starting)\nworker\texited\tExited (1) 2 seconds ago\n")
	if got["eln"] != (ServiceRuntime{"running", "healthy", "c0ffee"}) || got["spectra"].Health != "starting" || got["worker"].State != "exited" {
		t.Errorf("%+v", got)
	}
}

// Minimal privileges with a pinned image warn that its set was not
// determined.
func TestPinWarnings(t *testing.T) {
	newChangeFixture(t)
	orig := core.PrivilegeSets
	t.Cleanup(func() { core.PrivilegeSets = orig })
	core.PrivilegeSets = []core.PrivilegeSet{{Service: "spectra", Image: "c:spectra-4.0.2"}, {Service: "eln", Image: "c:eln-4.0.2"}}
	if got := pinWarnings("img", []string{"spectra", "eln"}); len(got) != 0 {
		t.Errorf("defaults warned: %q", got)
	}
	pin("spectra", "c:spectra-4.1.0", false)
	got := pinWarnings("img", []string{"spectra", "eln"})
	if len(got) != 1 || !strings.Contains(got[0], PinPrivilegesWarning) {
		t.Errorf("warnings = %q", got)
	}
}

// tagVersion reads the version from an image's tag only: a digest after the
// tag is ignored, and a registry's port or a "-" in a repository name is
// not a tag.
func TestTagVersionReadsOnlyTheTag(t *testing.T) {
	for image, want := range map[string]string{
		"complat/chemotion:spectra-4.0.1":               "4.0.1",
		"complat/chemotion:spectra-4.0.1@sha256:abc123": "4.0.1",
		"reg.local:5000/org/spectra:1.2.3":              "1.2.3",
		"reg.local:5000/org/img-1.2.3":                  "",
		"org/img-1.2.3":                                 "",
		"complat/chemotion":                             "",
	} {
		got := ""
		if v := tagVersion(image); v != nil {
			got = v.String()
		}
		if got != want {
			t.Errorf("tagVersion(%q) = %q, want %q", image, got, want)
		}
	}
}

// waitServicesHealthy ends on time: at once for a healthy service, a
// failing one (unhealthy, exited) and, for one that never becomes healthy,
// when the timeout is up; a service without a healthcheck counts once it
// has been running for the settle time.
func TestWaitServicesHealthyEndsOnTime(t *testing.T) {
	origStates := serviceStates
	origSettle, origInterval := core.ServiceRunSettle, core.PingInterval
	t.Cleanup(func() {
		serviceStates = origStates
		core.ServiceRunSettle, core.PingInterval = origSettle, origInterval
	})
	core.PingInterval = time.Millisecond
	core.ServiceRunSettle = 20 * time.Millisecond
	states := map[string]ServiceRuntime{}
	serviceStates = func(string) (map[string]ServiceRuntime, error) { return states, nil }

	run := func(timeout time.Duration, services ...string) (bool, string, time.Duration) {
		start := time.Now()
		ok, why := waitServicesHealthy("web", services, timeout)
		return ok, why, time.Since(start)
	}

	states = map[string]ServiceRuntime{"spectra": {State: "running", Health: "healthy"}, "msconvert": {State: "running", Health: "healthy"}}
	if ok, why, _ := run(time.Second, "spectra", "msconvert"); !ok || why != "" {
		t.Errorf("healthy services: %v %q", ok, why)
	}
	states = map[string]ServiceRuntime{"spectra": {State: "running", Health: "healthy"}, "msconvert": {State: "running", Health: "unhealthy"}}
	if ok, why, took := run(5*time.Second, "spectra", "msconvert"); ok || why != "msconvert is unhealthy" || took > time.Second {
		t.Errorf("an unhealthy service: %v %q after %s", ok, why, took)
	}
	states = map[string]ServiceRuntime{"spectra": {State: "exited"}}
	if ok, why, took := run(5*time.Second, "spectra"); ok || why != "spectra exited" || took > time.Second {
		t.Errorf("an exited service: %v %q after %s", ok, why, took)
	}
	states = map[string]ServiceRuntime{"spectra": {State: "running", Health: "starting"}}
	if ok, why, took := run(60*time.Millisecond, "spectra"); ok || !strings.Contains(why, "not healthy within") || !strings.Contains(why, "spectra is running starting") || took < 60*time.Millisecond || took > 2*time.Second {
		t.Errorf("a service that does not become healthy: %v %q after %s", ok, why, took)
	}
	states = map[string]ServiceRuntime{}
	if ok, why, _ := run(30*time.Millisecond, "spectra"); ok || !strings.Contains(why, "spectra has no container") {
		t.Errorf("a service without a container: %v %q", ok, why)
	}
	states = map[string]ServiceRuntime{"worker": {State: "running"}} // no healthcheck
	if ok, _, took := run(time.Second, "worker"); !ok || took < 20*time.Millisecond {
		t.Errorf("a service without a healthcheck: %v after %s (it must run for the settle time first)", ok, took)
	}
}
