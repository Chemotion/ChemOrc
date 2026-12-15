package core

import (
	"io"
	"regexp"

	"github.com/rs/zerolog"
)

// ansiInJSON matches an ANSI escape sequence as zerolog writes it into a JSON
// string: the ESC byte is always escaped as \u001b.
var ansiInJSON = regexp.MustCompile(`\\u001b\[[0-9;?]*[A-Za-z]`)

// plainLogWriter drops ANSI colour codes from log lines before they reach
// chem_orc.log: coloured console messages (the instance name in "currently
// managing") and the ELN's own task output would otherwise land in the file
// as escape codes. The terminal keeps its colours; only the file is plain.
type plainLogWriter struct{ w io.Writer }

// plain drops the colour codes and any backup key (an age secret key) from a
// line: neither may reach the file, whatever field it is in.
func plain(b []byte) []byte {
	out := ansiInJSON.ReplaceAll(b, nil)
	return ageSecretKey.ReplaceAllLiteral(out, []byte(ageSecretKeyRedacted))
}

// WriteLevel is Write that passes the level on to a writer that wants it (the
// split writer, which sends warnings to a second file).
func (p plainLogWriter) WriteLevel(level zerolog.Level, b []byte) (int, error) {
	out := plain(b)
	var err error
	if lw, ok := p.w.(zerolog.LevelWriter); ok {
		_, err = lw.WriteLevel(level, out)
	} else {
		_, err = p.w.Write(out)
	}
	if err != nil {
		return 0, err
	}
	return len(b), nil
}

func (p plainLogWriter) Write(b []byte) (int, error) {
	if _, err := p.w.Write(plain(b)); err != nil {
		return 0, err
	}
	return len(b), nil
}
