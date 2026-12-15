package parcel

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"io"
	"slices"
	"strings"

	"github.com/Chemotion/chemOrc/core"
)

// A parcel is written compressed unless a plain one is asked for. How much
// that saves depends on the engine: the classic image store hands its layers
// over as they lie on the disk (a third is left of them), the containerd
// one compressed already. The fastest level costs next to nothing beside
// `docker save` on either.
//
// A parcel is several gigabytes: everything here works on streams with
// small buffers, never on the content as a whole.

// FormatValidate refuses what isn't a format of a parcel; "" is none given.
func FormatValidate(format string) error {
	if format != "" && !slices.Contains(core.ParcelFormats, format) {
		return core.ToError("%q is not a format of a parcel (%s)", format, strings.Join(core.ParcelFormats, " or "))
	}
	return nil
}

// resolveFormat is the format of the parcel outPath: the one asked for, else
// plain for a name that ends with .tar, else compressed.
func resolveFormat(format, outPath string) (string, error) {
	if err := FormatValidate(format); err != nil {
		return "", err
	}
	reason := "asked for"
	if format == "" {
		format, reason = core.ParcelFormatGzip, "default"
		if strings.HasSuffix(strings.ToLower(outPath), "."+core.ParcelFormatTar) {
			format, reason = core.ParcelFormatTar, "the file name ends with .tar"
		}
	}
	core.LogDecision("", "parcel format").Str("choice", format).Str("reason", reason).Str("file", outPath).Msgf("The parcel is written as %s", format)
	return format, nil
}

// compressor is w for the format: what is written to it arrives compressed,
// or as it is. Closing it ends the compressed stream, not w.
func compressor(w io.Writer, format string) (io.WriteCloser, error) {
	if format == core.ParcelFormatGzip {
		return gzip.NewWriterLevel(w, gzip.BestSpeed)
	}
	return plainWriter{w}, nil
}

type plainWriter struct{ io.Writer }

func (plainWriter) Close() error { return nil }

var gzipMagic = []byte{0x1f, 0x8b}

// decompressor reads a parcel of either format from r. The first bytes say
// which it is, whatever the file is called.
func decompressor(r io.Reader) (io.Reader, error) {
	buffered := bufio.NewReader(r)
	start, err := buffered.Peek(len(gzipMagic))
	if err != nil || !bytes.Equal(start, gzipMagic) {
		return buffered, nil // what is wrong with it shows when it is read
	}
	return gzip.NewReader(buffered)
}
