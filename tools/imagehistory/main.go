// Command imagehistory regenerates payload/image-history.yml: every image
// an ELN compose file of chemCLI 0.2 or chemOrc ever named, which
// `system maintain cleanup` may
// offer as a Chemotion image this installation did not use (GitHub #45). Developer-only, run at release time; it only reads git
// history (git log, git show), never writes in either repository.
//
//	go run ./tools/imagehistory -chemcli ../existing_version [-repo .] [-out payload/image-history.yml]
//
// Sources:
//   - chemcli: payload/docker-compose.yml in every commit of the chemCLI 0.2
//     repository (-chemcli, all refs);
//   - chemorc: payload/compose.yml, payload/matrix.yml (image and
//     alternatives) and payload/chemcli/*.yml in
//     every commit of this repository (-repo, all refs).
//
// Only the ELN's compose files count (whatever was explicitly part of
// docker-compose.yml at any point of time): not
// Dozzle's or the proxies' compose files, nor chemOrc's helper images
// (busybox, restic, …), which cleanup offers only when this installation's
// record tracks them.
//
// A reference is normalised as Docker lists it (no docker.io/ or library/,
// ":latest" when untagged); references with an unresolved variable
// (${…}) are left out. docs/development/eln-releases.md, "The image history list",
// has the release step.
package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
)

// schema is the schema of payload/image-history.yml this tool writes
// (core.ImageHistorySchema).
const schema = 1

// chemOrc's payload files that name images, as git pathspecs.
var payloadPaths = []string{"payload/compose.yml", "payload/matrix.yml", "payload/chemcli"}

var (
	imageLine = regexp.MustCompile(`(?:^|[\s{,-])image:\s*["']?([^"'\s#,}]+)`)
	imageRef  = regexp.MustCompile(`^[a-z0-9]+([._/-][a-z0-9]+)*(:[A-Za-z0-9._-]+)?(@sha256:[0-9a-f]{64})?$`)
)

func main() {
	chemcli := flag.String("chemcli", "", "path to a clone of the chemCLI 0.2 repository (required)")
	repo := flag.String("repo", ".", "path to the chemOrc repository")
	out := flag.String("out", "payload/image-history.yml", "file to write (- for stdout)")
	flag.Parse()
	if *chemcli == "" {
		fmt.Fprintln(os.Stderr, "-chemcli is required")
		os.Exit(2)
	}
	sources := map[string]map[string]bool{} // image -> sources
	add := func(source string, refs []string) {
		for _, ref := range refs {
			if ref = Normalise(ref); ref == "" {
				continue
			}
			if sources[ref] == nil {
				sources[ref] = map[string]bool{}
			}
			sources[ref][source] = true
		}
	}
	add("chemcli", must(fileHistoryImages(*chemcli, []string{"payload/docker-compose.yml"})))
	add("chemorc", must(fileHistoryImages(*repo, payloadPaths)))

	content, counts := Render(sources)
	if *out == "-" {
		_, _ = os.Stdout.Write(content)
	} else if err := os.WriteFile(*out, content, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Fprintf(os.Stderr, "%d images (chemcli %d, chemorc %d)\n", len(sources), counts["chemcli"], counts["chemorc"])
}

func must(refs []string, err error) []string {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	return refs
}

// git runs a read-only git command in dir.
func git(dir string, args ...string) ([]byte, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s in %s: %w: %s", strings.Join(args, " "), dir, err, stderr.String())
	}
	return out, nil
}

// fileHistoryImages are the image: values of the files under paths in
// every commit of dir that touched them.
func fileHistoryImages(dir string, paths []string) ([]string, error) {
	commits, err := git(dir, append([]string{"log", "--all", "--format=%H", "--"}, paths...)...)
	if err != nil {
		return nil, err
	}
	var refs []string
	for commit := range strings.FieldsSeq(string(commits)) {
		files, err := git(dir, append([]string{"ls-tree", "-r", "-z", "--name-only", commit, "--"}, paths...)...)
		if err != nil {
			return nil, err
		}
		for file := range strings.SplitSeq(string(files), "\x00") {
			if !strings.HasSuffix(file, ".yml") && !strings.HasSuffix(file, ".yaml") {
				continue
			}
			content, err := git(dir, "show", commit+":"+file)
			if err != nil {
				return nil, err
			}
			refs = append(refs, ImageLines(content)...)
		}
	}
	return refs, nil
}

// ImageLines are the image: values of a YAML file (compose or matrix), also
// those of a mapping on one line ({image: …}).
func ImageLines(content []byte) (refs []string) {
	for line := range strings.SplitSeq(string(content), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		for _, m := range imageLine.FindAllStringSubmatch(line, -1) {
			refs = append(refs, m[1])
		}
	}
	return refs
}

// Normalise writes ref as Docker lists it: no docker.io/ or library/
// prefix, ":latest" when it names neither a tag nor a digest. A reference
// with a variable, or that isn't one, is "".
func Normalise(ref string) string {
	ref = strings.TrimSpace(ref)
	if strings.Contains(ref, "$") {
		return ""
	}
	ref = strings.TrimPrefix(ref, "docker.io/")
	ref = strings.TrimPrefix(ref, "library/")
	name := ref
	if at := strings.Index(name, "@"); at >= 0 {
		name = name[:at]
	}
	if !strings.Contains(name[strings.LastIndex(name, "/")+1:], ":") && !strings.Contains(ref, "@") {
		ref += ":latest"
	}
	if !imageRef.MatchString(ref) {
		return ""
	}
	return ref
}

// Render writes the file: a head, the schema, the images sorted, each
// with the sources that named it. counts are the images per source.
func Render(sources map[string]map[string]bool) ([]byte, map[string]int) {
	images := make([]string, 0, len(sources))
	for ref := range sources {
		images = append(images, ref)
	}
	slices.Sort(images)
	counts := map[string]int{}
	var b strings.Builder
	b.WriteString(`# Every image an ELN compose file of chemCLI 0.2 or chemOrc ever named
# (GitHub #45).
# "system maintain cleanup" may offer an image named here, which no container
# uses and this installation doesn't reference, as a Chemotion image this
# installation did not use (not selected by default). Embedded, and published
# with every release like matrix.yml.
#
# Generated at release time; do not edit by hand:
#   go run ./tools/imagehistory -chemcli <chemCLI 0.2 clone>
# from: chemcli = chemCLI 0.2's payload/docker-compose.yml (all commits),
#       chemorc = chemOrc's payload/compose.yml, matrix.yml and chemcli/*.yml
#                 (all commits).
`)
	fmt.Fprintf(&b, "schema: %d\nimages:\n", schema)
	for _, ref := range images {
		var from []string
		for source := range sources[ref] {
			from = append(from, source)
			counts[source]++
		}
		slices.Sort(from)
		fmt.Fprintf(&b, "  - {image: %s, from: [%s]}\n", ref, strings.Join(from, ", "))
	}
	return []byte(b.String()), counts
}
