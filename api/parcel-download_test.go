package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/parcel"
)

// parcelBuildSetup is apiTestSetup with a Docker that pulls every image and
// whose `save` writes a small archive.
func parcelBuildSetup(t *testing.T) {
	t.Helper()
	cleanup := apiTestSetup(t)
	openParcelDownloads() // a test before may have stopped a server
	origVirt, origExec := core.CallVirtualizer, core.ExecCommand
	core.CallVirtualizer = func([]string) error { return nil }
	core.ExecCommand = func(_ io.Reader, _ string, args ...string) ([]byte, error) {
		if out, ok := coretest.AnswerPlatform(args, core.PlatformLinuxAmd64, nil); ok {
			return out, nil
		}
		if len(args) > 2 && args[0] == "save" {
			return nil, os.WriteFile(args[2], []byte(strings.Repeat("image layers ", 1000)), 0o600)
		}
		return nil, nil
	}
	t.Cleanup(func() {
		dropParcels("test over")
		core.CallVirtualizer, core.ExecCommand = origVirt, origExec
		cleanup()
	})
}

type builtDownload struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	KeptMinutes int    `json:"keptMinutes"`
}

// buildForDownload posts a build without an output path and returns the
// download its stream ends with.
func buildForDownload(t *testing.T, route, body string) builtDownload {
	t.Helper()
	rec := doRequest(t, "POST", route, body)
	lines := strings.Split(strings.TrimSpace(rec.Body.String()), "\n")
	var last struct {
		Status, Message string
		Download        builtDownload
	}
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &last); err != nil || last.Status != "success" || last.Download.ID == "" {
		t.Fatalf("POST %s: %s", route, rec.Body.String())
	}
	return last.Download
}

const imageBuild = `{"image":"complat/chemotion:spectra-4.0.1"}`

func downloadPath(id string) string { return "/api/system/parcel/download?id=" + id }

func parcelTempFiles(t *testing.T) int {
	t.Helper()
	entries, err := os.ReadDir(core.WorkDir)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), core.ParcelDownloadPrefix) {
			n++
		}
	}
	return n
}

// testWriter is a browser that stops taking the download: it fails after
// failAfter bytes, or holds the first write until held is closed.
type testWriter struct {
	header    http.Header
	code      int
	failAfter int
	held      chan struct{}
	writing   chan struct{}
	once      sync.Once
	mu        sync.Mutex
	body      []byte
}

func newTestWriter() *testWriter {
	return &testWriter{header: http.Header{}, failAfter: -1, writing: make(chan struct{})}
}

func (w *testWriter) Flush()               {}
func (w *testWriter) Header() http.Header  { return w.header }
func (w *testWriter) WriteHeader(code int) { w.code = code }
func (w *testWriter) Write(b []byte) (int, error) {
	w.once.Do(func() { close(w.writing) })
	if w.held != nil {
		<-w.held
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.failAfter >= 0 && len(w.body)+len(b) > w.failAfter {
		return 0, errors.New("broken pipe")
	}
	w.body = append(w.body, b...)
	return len(b), nil
}

// download runs the download route into w; aborted says the answer was cut
// off.
func download(id string, w http.ResponseWriter) (aborted bool) {
	defer func() {
		if r := recover(); r != nil {
			if r != http.ErrAbortHandler {
				panic(r)
			}
			aborted = true
		}
	}()
	NewServer().ServeHTTP(w, httptest.NewRequest("GET", downloadPath(id), nil))
	return false
}

// A build without `out` keeps nothing but the images archive; the download
// packs a whole parcel from it, under its own name, and then removes it.
func TestParcelBuildAndDownload(t *testing.T) {
	compose := t.TempDir() + "/compose.yml"
	if err := os.WriteFile(compose, []byte("services:\n  eln:\n    image: complat/chemotion:eln-4.0.2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct{ route, body, prefix string }{
		"one image": {"/api/system/parcel/image", imageBuild, "chemotion-spectra-4.0.1-linux-amd64-"},
		"compose":   {"/api/system/parcel/export", `{"use":` + jsonPath(compose) + `}`, "eln-4.0.2-linux-amd64-"},
	} {
		t.Run(name, func(t *testing.T) {
			parcelBuildSetup(t)
			built := buildForDownload(t, c.route, c.body)
			if !strings.HasPrefix(built.Name, c.prefix) || !strings.HasSuffix(built.Name, ".parcel.tar.gz") || built.KeptMinutes != 60 {
				t.Errorf("download = %+v", built)
			}
			if len(built.ID) != 2*core.ParcelDownloadIDBytes || parcelTempFiles(t) != 1 {
				t.Errorf("id %q, %d temporary files", built.ID, parcelTempFiles(t))
			}
			if rec := doRequest(t, "GET", downloadPath(built.ID)+"&check=true", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), built.Name) {
				t.Errorf("check: %d %s", rec.Code, rec.Body.String())
			}

			server := httptest.NewServer(NewServer())
			defer server.Close()
			res, err := http.Get(server.URL + downloadPath(built.ID))
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			body, err := io.ReadAll(res.Body)
			if err != nil || res.StatusCode != 200 {
				t.Fatalf("download: %d %v", res.StatusCode, err)
			}
			if got := res.Header.Get("Content-Disposition"); got != attachmentDisposition(built.Name) {
				t.Errorf("disposition = %q", got)
			}
			file := t.TempDir() + "/" + built.Name
			if err := os.WriteFile(file, body, 0o600); err != nil {
				t.Fatal(err)
			}
			_, images, err := parcel.VerifyParcel(file, "")
			if err != nil {
				t.Fatalf("the downloaded parcel is refused: %v", err)
			}
			_ = os.Remove(images)

			server.Close() // waits for the handler to end
			if parcelTempFiles(t) != 0 {
				t.Error("the temporary file is left after a complete download")
			}
			if rec := doRequest(t, "GET", downloadPath(built.ID), ""); rec.Code != 404 || !strings.Contains(rec.Body.String(), "build it again") {
				t.Errorf("second download: %d %s", rec.Code, rec.Body.String())
			}
		})
	}
}

// A broken-off download keeps the parcel for another try, for a while.
func TestParcelDownloadBrokenOff(t *testing.T) {
	parcelBuildSetup(t)
	built := buildForDownload(t, "/api/system/parcel/image", imageBuild)
	w := newTestWriter()
	w.failAfter = 10
	if !download(built.ID, w) {
		t.Error("a broken-off download was not cut off")
	}
	if parcelTempFiles(t) != 1 {
		t.Fatal("the parcel is gone after a broken-off download")
	}
	if download(built.ID, newTestWriter()) || parcelTempFiles(t) != 0 {
		t.Error("the second try failed, or left its file")
	}
}

func TestParcelDownloadExpiry(t *testing.T) {
	parcelBuildSetup(t)
	orig := core.ParcelDownloadKept
	core.ParcelDownloadKept = 20 * time.Millisecond
	t.Cleanup(func() { core.ParcelDownloadKept = orig })
	built := buildForDownload(t, "/api/system/parcel/image", imageBuild)
	for deadline := time.Now().Add(5 * time.Second); parcelTempFiles(t) != 0; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the parcel did not expire")
		}
	}
	if rec := doRequest(t, "GET", downloadPath(built.ID), ""); rec.Code != 404 {
		t.Errorf("expired: %d", rec.Code)
	}
}

// The next parcel replaces the one kept, but a download under way keeps its
// file until it ends.
func TestParcelDownloadReplaced(t *testing.T) {
	parcelBuildSetup(t)
	first := buildForDownload(t, "/api/system/parcel/image", imageBuild)
	w := newTestWriter()
	w.held = make(chan struct{})
	aborted := make(chan bool)
	go func() { aborted <- download(first.ID, w) }()
	<-w.writing

	second := buildForDownload(t, "/api/system/parcel/image", imageBuild)
	if parcelTempFiles(t) != 2 {
		t.Errorf("%d temporary files while the first is downloaded", parcelTempFiles(t))
	}
	if rec := doRequest(t, "GET", downloadPath(first.ID), ""); rec.Code != 404 {
		t.Errorf("a replaced parcel is offered again: %d", rec.Code)
	}
	close(w.held)
	if <-aborted {
		t.Error("the download under way was cut off")
	}
	if parcelTempFiles(t) != 1 {
		t.Errorf("%d temporary files afterwards", parcelTempFiles(t))
	}
	third := buildForDownload(t, "/api/system/parcel/image", imageBuild)
	if parcelTempFiles(t) != 1 {
		t.Errorf("%d temporary files after the third build", parcelTempFiles(t))
	}
	if rec := doRequest(t, "GET", downloadPath(second.ID), ""); rec.Code != 404 || third.ID == second.ID {
		t.Errorf("second: %d", rec.Code)
	}
}

// Stopping the server breaks off a download and removes every file; the next
// start removes what a crash left.
func TestParcelDownloadServerStop(t *testing.T) {
	parcelBuildSetup(t)
	built := buildForDownload(t, "/api/system/parcel/image", imageBuild)
	w := newTestWriter()
	w.held = make(chan struct{})
	aborted := make(chan bool)
	go func() { aborted <- download(built.ID, w) }()
	<-w.writing

	closed := make(chan struct{})
	go func() { closeParcelDownloads(); close(closed) }()
	select {
	case <-closed:
		t.Fatal("did not wait for the download under way")
	case <-time.After(50 * time.Millisecond):
	}
	close(w.held)
	if !<-aborted {
		t.Error("the download was not broken off")
	}
	<-closed
	if parcelTempFiles(t) != 0 {
		t.Error("a temporary file is left after the server stopped")
	}

	leftover := core.WorkPath(core.ParcelDownloadPrefix + "dead" + core.ParcelDownloadSuffix)
	if err := os.WriteFile(leftover, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	openParcelDownloads()
	if parcelTempFiles(t) != 0 {
		t.Error("the leftover of a crash is still there")
	}
}

// The request can be sent as content; it is read like the file.
func TestParcelRequestContent(t *testing.T) {
	parcelBuildSetup(t)
	request := func(version string) string {
		content := "chemorc_version: " + strconv.Quote(version) + "\ninstance: air\ntarget_eln_version: " + core.LatestForThisCLIRelease +
			"\nplatform: linux/amd64\nservices:\n  eln: complat/chemotion:eln-" + core.LatestForThisCLIRelease + "\n"
		quoted, _ := json.Marshal(content)
		return string(quoted)
	}
	built := buildForDownload(t, "/api/system/parcel/export", `{"requestContent":`+request(core.VersionCLI)+`}`)
	if !strings.HasPrefix(built.Name, "air-"+core.LatestForThisCLIRelease+"-linux-amd64-") {
		t.Errorf("name = %q", built.Name)
	}

	for body, want := range map[string]string{
		`{"requestContent":` + request("9.9.9") + `}`: `the parcel request file was made by ` + core.NameCLI + ` \"9.9.9\"`,
		`{"requestContent":""}`:                       "the parcel request file was made by",
	} {
		rec := doRequest(t, "POST", "/api/system/parcel/export", body)
		if status, _ := streamStatus(t, rec); status != "error" || !strings.Contains(rec.Body.String(), want) {
			t.Errorf("%s: %s", body, rec.Body.String())
		}
	}

	big, _ := json.Marshal(strings.Repeat("#", core.ParcelRequestMaxBytes+1))
	for body, want := range map[string]string{
		`{"requestContent":"x","request":"/r.yml"}`: "not both",
		`{"requestContent":"x","use":"4.0.0"}`:      "can't be combined",
		`{"requestContent":` + string(big) + `}`:    "too large",
	} {
		rec := doRequest(t, "POST", "/api/system/parcel/export", body)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), want) {
			t.Errorf("want 400 with %q: %d %s", want, rec.Code, rec.Body.String())
		}
	}

	out := t.TempDir() + "/sent.parcel"
	rec := doRequest(t, "POST", "/api/system/parcel/export", `{"requestContent":`+request(core.VersionCLI)+`,"out":`+jsonPath(out)+`}`)
	if status, msg := streamStatus(t, rec); status != "success" || !core.ExistingFile(out+core.ParcelChecksumSuffix) {
		t.Errorf("content with out: %s %s", status, msg)
	}
}

// The download needs the same sign-in as every other; a dry run prepares
// nothing.
func TestParcelDownloadGuards(t *testing.T) {
	parcelBuildSetup(t)
	rec := doRequest(t, "POST", "/api/system/parcel/image?dry-run=true", imageBuild)
	if status, msg := streamStatus(t, rec); status != "success" || !strings.Contains(msg, "[DRY-RUN]") || strings.Contains(rec.Body.String(), `"download"`) || parcelTempFiles(t) != 0 {
		t.Errorf("dry run: %s", rec.Body.String())
	}
	built := buildForDownload(t, "/api/system/parcel/image", imageBuild)
	orig := APIToken
	APIToken = "one-two-three-four"
	t.Cleanup(func() { APIToken = orig })
	if rec := doRequest(t, "GET", downloadPath(built.ID), ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("without a token: %d", rec.Code)
	}
}
