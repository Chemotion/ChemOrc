package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/parcel"
	"github.com/gomarten/marten"
)

// A parcel built in the dashboard is not stored: its images archive stays in
// the work folder until the browser has downloaded the parcel, which is
// packed while it is sent. The temporary file is removed after a download
// that sent everything, core.ParcelDownloadKept after the last one that did
// not, when the next parcel is about to be saved, and when the server stops;
// a download under way keeps its file until it ends.

// parcelDownload is one prepared parcel; parcelDownloads guards its fields.
type parcelDownload struct {
	id       string
	prepared *parcel.Prepared
	expiry   *time.Timer
	cancels  map[int]context.CancelFunc // the downloads under way
	runs     int
	dropped  string // why it goes once no download is under way
}

var parcelDownloads = struct {
	sync.Mutex
	byID    map[string]*parcelDownload
	stopped bool
	idle    *sync.Cond // a download ended
}{byID: map[string]*parcelDownload{}}

func init() { parcelDownloads.idle = sync.NewCond(&parcelDownloads.Mutex) }

func shortDownloadID(id string) string { return id[:core.ParcelDownloadIDShown] }

// openParcelDownloads removes what an earlier run left behind and lets
// parcels be kept; the server calls it once it has its address.
func openParcelDownloads() {
	parcel.RemoveLeftoverDownloads()
	parcelDownloads.Lock()
	parcelDownloads.stopped = false
	parcelDownloads.Unlock()
}

// keepParcel keeps a prepared parcel for download and returns its id.
func keepParcel(p *parcel.Prepared) (string, error) {
	buf := make([]byte, core.ParcelDownloadIDBytes)
	if _, err := rand.Read(buf); err != nil {
		_ = p.Close()
		return "", core.ToError("failed to make the download's id: %w", err)
	}
	d := &parcelDownload{id: hex.EncodeToString(buf), prepared: p, cancels: map[int]context.CancelFunc{}}

	parcelDownloads.Lock()
	defer parcelDownloads.Unlock()
	if parcelDownloads.stopped {
		_ = p.Close()
		return "", core.ToError("the dashboard's server is stopping; build the parcel again")
	}
	parcelDownloads.byID[d.id] = d
	d.expireLater()
	core.ZLog.Info().Str("download", shortDownloadID(d.id)).Str("file", p.Name).Strs("images", p.Images).
		Str("platform", p.Platform).Int64("bytes", p.Size).Msg("Prepared a parcel for download")
	return d.id, nil
}

// expireLater (re)starts the time the parcel is kept; the lock is held.
func (d *parcelDownload) expireLater() {
	if d.expiry != nil {
		d.expiry.Stop()
	}
	var timer *time.Timer
	timer = time.AfterFunc(core.ParcelDownloadKept, func() {
		parcelDownloads.Lock()
		defer parcelDownloads.Unlock()
		if d.expiry == timer && len(d.cancels) == 0 {
			d.drop("not downloaded in time")
		}
	})
	d.expiry = timer
}

// drop forgets the parcel and removes its file, or leaves both to the end of
// the last download under way; the lock is held.
func (d *parcelDownload) drop(reason string) {
	d.dropped = reason
	if d.expiry != nil {
		d.expiry.Stop()
	}
	if len(d.cancels) > 0 || parcelDownloads.byID[d.id] != d {
		return
	}
	delete(parcelDownloads.byID, d.id)
	log := core.ZLog.Info()
	if err := d.prepared.Close(); err != nil {
		log = core.ZLog.Warn().Err(err)
	}
	log.Str("download", shortDownloadID(d.id)).Str("reason", reason).Msg("Removed a prepared parcel")
}

// dropParcels drops every prepared parcel.
func dropParcels(reason string) {
	parcelDownloads.Lock()
	defer parcelDownloads.Unlock()
	for _, d := range parcelDownloads.byID {
		d.drop(reason)
	}
}

// closeParcelDownloads drops every prepared parcel when the server stops:
// downloads under way are broken off and waited for, so that their files go
// too.
func closeParcelDownloads() {
	parcelDownloads.Lock()
	defer parcelDownloads.Unlock()
	parcelDownloads.stopped = true
	for _, d := range parcelDownloads.byID {
		for _, cancel := range d.cancels {
			cancel()
		}
		d.drop("the dashboard's server stops")
	}
	for len(parcelDownloads.byID) > 0 {
		parcelDownloads.idle.Wait()
	}
}

// startParcelDownload registers a download of the parcel id. ok is false
// when there is no such parcel. end says whether everything was sent.
func startParcelDownload(ctx context.Context, id string) (p *parcel.Prepared, running context.Context, end func(complete bool), ok bool) {
	parcelDownloads.Lock()
	defer parcelDownloads.Unlock()
	d := parcelDownloads.byID[id]
	if d == nil || d.dropped != "" {
		return nil, nil, nil, false
	}
	d.expiry.Stop()
	running, cancel := context.WithCancel(ctx)
	d.runs++
	run := d.runs
	d.cancels[run] = cancel
	return d.prepared, running, func(complete bool) {
		parcelDownloads.Lock()
		defer parcelDownloads.Unlock()
		defer parcelDownloads.idle.Broadcast()
		delete(d.cancels, run)
		cancel()
		switch {
		case d.dropped != "":
			d.drop(d.dropped)
		case complete:
			d.drop("downloaded")
		case len(d.cancels) == 0:
			d.expireLater()
		}
	}, true
}

// parcelDownloadName is the file name of the parcel id, "" for none.
func parcelDownloadName(id string) string {
	parcelDownloads.Lock()
	defer parcelDownloads.Unlock()
	if d := parcelDownloads.byID[id]; d != nil && d.dropped == "" {
		return d.prepared.Name
	}
	return ""
}

// downloadWriter counts what is sent and stops once the download is over.
type downloadWriter struct {
	ctx  context.Context
	w    io.Writer
	sent int64
}

func (w *downloadWriter) Write(b []byte) (int, error) {
	if err := w.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := w.w.Write(b)
	w.sent += int64(n)
	return n, err
}

var parcelContentTypes = map[string]string{core.ParcelFormatGzip: "application/gzip", core.ParcelFormatTar: "application/x-tar"}

// handleDownloadParcel: GET /api/system/parcel/download?id=<id> sends a
// parcel prepared by the export routes as a download. With check=true it only
// says whether the parcel is still there: {"name"}. The id is in the query,
// which the request log leaves out.
func handleDownloadParcel(c *marten.Ctx) error {
	id := c.Query("id")
	gone := marten.M{"error": "this parcel is no longer kept here; build it again"}
	name := parcelDownloadName(id)
	if name == "" {
		return c.JSON(http.StatusNotFound, gone)
	}
	if c.QueryBool("check") {
		return c.OK(marten.M{"name": name})
	}
	if core.DryRun() {
		return c.OK(marten.M{"status": "success", "message": "[DRY-RUN] would send the parcel " + name})
	}

	controller := http.NewResponseController(c.Writer)
	p, running, end, ok := startParcelDownload(c.Request.Context(), id)
	if !ok {
		return c.JSON(http.StatusNotFound, gone)
	}
	defer trackActiveOp()()
	complete := false
	defer func() { end(complete) }()
	if !p.Ready() {
		parcelDownloads.Lock()
		if d := parcelDownloads.byID[id]; d != nil {
			d.drop("its file is gone")
		}
		parcelDownloads.Unlock()
		return c.JSON(http.StatusNotFound, gone)
	}
	// a write that waits for a client that stopped reading ends with the
	// download
	stop := context.AfterFunc(running, func() { _ = controller.SetWriteDeadline(time.Now()) })
	defer stop()

	header := c.Writer.Header()
	header.Set("Content-Type", parcelContentTypes[p.Format])
	header.Set("Content-Disposition", attachmentDisposition(p.Name))
	header.Set("Cache-Control", "no-store")
	c.Writer.WriteHeader(http.StatusOK)

	log := core.ZLog.With().Str("download", shortDownloadID(id)).Str("file", p.Name).Logger()
	log.Info().Msg("A parcel download started")
	started := time.Now()
	out := &downloadWriter{ctx: running, w: c.Writer}
	err := p.Pack(out)
	if err == nil {
		err = controller.Flush()
	}
	if err != nil {
		log.Info().Err(err).Int64("bytes", out.sent).Int64("duration_ms", time.Since(started).Milliseconds()).
			Msg("A parcel download broke off")
		stop()
		// the answer must not look whole to the client
		panic(http.ErrAbortHandler)
	}
	stop()
	complete = true
	log.Info().Int64("bytes", out.sent).Int64("duration_ms", time.Since(started).Milliseconds()).
		Msg("A parcel download is complete")
	return nil
}
