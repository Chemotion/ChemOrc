package patchfeed

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"mime"
	"path"
	"regexp"
	"strings"
)

// PatchFile is one `git format-patch` file of the feed.
type PatchFile struct {
	Name    string // <id>/v<n>.patch, below the feed's folder
	Content []byte
	// Read by ParsePatchFile:
	Message  string   // the commit message (subject, blank line, body)
	Paths    []string // the files the diff touches
	Commits  int      // how many format-patch commits the file holds
	Problems []string // why the file is not a single format-patch commit
}

var (
	formatPatchStart = regexp.MustCompile(`(?m)^From [0-9a-f]{40} Mon Sep 17 00:00:00 2001$`)
	diffLine         = regexp.MustCompile(`(?m)^diff --git a/(\S+) b/(\S+)$`)
	subjectPrefix    = regexp.MustCompile(`^\[PATCH[^\]]*\]\s*`)
	wordDecoder      = new(mime.WordDecoder)
)

// SHA256 is the hex sha256 of the file, as the index keeps it.
func SHA256(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

// ParsePatchFile reads the commit message and the touched paths of a
// format-patch file.
func ParsePatchFile(name string, content []byte) PatchFile {
	f := PatchFile{Name: name, Content: content}
	text := strings.ReplaceAll(string(content), "\r\n", "\n")
	f.Commits = len(formatPatchStart.FindAllStringIndex(text, -1))
	if !strings.HasPrefix(text, "From ") || f.Commits != 1 {
		f.Problems = append(f.Problems, fmt.Sprintf("it holds %d `git format-patch` commits; it must hold exactly one", f.Commits))
	}
	header, rest, found := strings.Cut(text, "\n\n")
	if !found {
		f.Problems = append(f.Problems, "it has no mail header")
		return f
	}
	subject := ""
	inSubject := false
	for line := range strings.SplitSeq(header, "\n") {
		switch {
		case strings.HasPrefix(line, "Subject: "):
			subject, inSubject = strings.TrimPrefix(line, "Subject: "), true
		case inSubject && (strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t")):
			subject += " " + strings.TrimSpace(line) // a folded header line
		default:
			inSubject = false
		}
	}
	if decoded, err := wordDecoder.DecodeHeader(subject); err == nil {
		subject = decoded
	}
	subject = subjectPrefix.ReplaceAllString(strings.TrimSpace(subject), "")
	if subject == "" {
		f.Problems = append(f.Problems, "it has no Subject: header")
	}
	body := rest
	if before, _, ok := strings.Cut(rest, "\n---\n"); ok {
		body = before
	} else if strings.HasPrefix(rest, "---\n") {
		body = ""
	} else {
		f.Problems = append(f.Problems, "it has no \"---\" line after the message")
	}
	f.Message = strings.TrimSpace(subject + "\n\n" + strings.TrimSpace(body))
	for _, m := range diffLine.FindAllStringSubmatch(text, -1) {
		f.Paths = append(f.Paths, m[1])
		if m[2] != m[1] {
			f.Paths = append(f.Paths, m[2])
		}
	}
	if len(f.Paths) == 0 {
		f.Problems = append(f.Problems, "it changes no file")
	}
	return f
}

// DependencyFiles are the paths of f that need a new image: Gemfile*,
// package.json and yarn.lock, in any folder. `chemotion patch` refuses
// them; the feed refuses them earlier.
func (f PatchFile) DependencyFiles() []string {
	var out []string
	for _, p := range f.Paths {
		base := path.Base(p)
		if strings.HasPrefix(base, "Gemfile") || base == "package.json" || base == "yarn.lock" {
			out = append(out, p)
		}
	}
	return out
}

// NormalizeMessage makes two copies of a commit message comparable: no
// trailing spaces, no trailing blank lines, Unix line ends.
func NormalizeMessage(m string) string {
	lines := strings.Split(strings.ReplaceAll(m, "\r\n", "\n"), "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " \t")
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}
