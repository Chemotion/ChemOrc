package engine

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/backup"
)

// SupportBundle writes one archive (zip, readable by its owner only) at
// dest with what someone helping with a problem needs to see the whole
// installation, every secret removed:
//
//   - chemorc/: chem_orc.log, chem_orc.warn.log and their rotated files, and chem_orc.yml;
//   - instances/<name>/: each instance's three compose files, the output of
//     `docker compose config`, and the last ContainerLogTail lines of
//     each service's container log (logs/<service>.log);
//   - docker/: `docker version`, `docker info`, and `docker ps -a`,
//     `network ls` and `volume ls` of this installation's resources (its
//     InstallationLabel);
//   - host/disk-free.txt: the space left in the work folder and the backups;
//   - <companion>/: each companion's compose file and configuration files
//     (core.Companions, FilePatterns; never keys or certificates), and
//     the last ContainerLogTail lines of each of its containers' logs
//     (logs/<container>.log);
//   - README.txt: what the bundle holds, and what could not be collected.
//
// YAML is redacted by key (core.RedactYAML), everything else as text
// (core.RedactText). What can't be collected is listed in README.txt;
// the bundle is still written. The ELN's own log files are not included:
// they can hold the users' data — unless withPII, the admin's explicit
// choice (--with-pii), adds the last SupportBundleELNLogTail lines of each
// (instances/<name>/eln-logs/<file>); secrets are still redacted.
func SupportBundle(dest string, withPII bool) (err error) {
	done := core.ActionStart("support bundle", "")
	defer func() { done(err, recover()) }()
	core.LogDecision("", "support bundle").Bool("with_pii", withPII).Str("choice", map[bool]string{true: "with the ELN's log files", false: "without personal data"}[withPII]).
		Msgf("The support bundle %s the ELN's own log files", map[bool]string{true: "holds", false: "leaves out"}[withPII])
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] would write a support bundle to %s", dest)
		return nil
	}
	file, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, core.PrivateFileMode)
	if err != nil {
		return core.ToError("could not create the support bundle: %w", err)
	}
	defer func() {
		if errClose := file.Close(); err == nil && errClose != nil {
			err = errClose
		}
		if err != nil {
			_ = os.Remove(dest)
		}
	}()
	b := &bundleWriter{zw: zip.NewWriter(file), now: time.Now(), withPII: withPII}
	b.addLogs()
	b.addConfig()
	for _, givenName := range core.AllInstances() {
		b.addInstance(givenName)
	}
	b.addDocker()
	b.addDiskFree()
	for _, c := range core.Companions {
		b.addCompanion(c)
	}
	b.add("README.txt", []byte(b.readme()))
	if b.err != nil {
		return core.ToError("could not write the support bundle: %w", b.err)
	}
	if err = b.zw.Close(); err != nil {
		return err
	}
	if err = os.Chmod(dest, core.PrivateFileMode); err != nil {
		return err
	}
	core.ZLog.Info().Str("file", dest).Int("members", len(b.members)).Int("missing", len(b.problems)).
		Msg("Wrote the support bundle")
	return nil
}

// bundleWriter collects the members of a support bundle; the first write
// error stops it, a part that can't be collected is a problem.
type bundleWriter struct {
	zw       *zip.Writer
	now      time.Time
	members  []string
	problems []string
	err      error
	// withPII: the ELN's own log files are included (--with-pii)
	withPII bool
}

// add writes one member, owner-readable only.
func (b *bundleWriter) add(name string, content []byte) {
	if b.err != nil {
		return
	}
	name = b.freeName(name)
	hdr := &zip.FileHeader{Name: name, Method: zip.Deflate, Modified: b.now}
	hdr.SetMode(core.PrivateFileMode)
	var w io.Writer
	if w, b.err = b.zw.CreateHeader(hdr); b.err == nil {
		_, b.err = w.Write(content)
	}
	if b.err == nil {
		b.members = append(b.members, name)
	}
}

// freeName is name, or name with -2, -3 ... added when a
// member of that name is already in the bundle (the zip would hold both).
func (b *bundleWriter) freeName(name string) string {
	if !slices.Contains(b.members, name) {
		return name
	}
	for n := 2; ; n++ {
		candidate := core.ToSprintf("%s-%d", name, n)
		if !slices.Contains(b.members, candidate) {
			return candidate
		}
	}
}

// problem records a part that could not be collected, and why.
func (b *bundleWriter) problem(what string, err error) {
	b.problems = append(b.problems, core.RedactText(what+": "+err.Error()))
	core.ZLog.Debug().Err(err).Msgf("Support bundle: %s", what)
}

// addLogs adds chem_orc.log, the warn file and their rotated files, each as
// it was when opened (see core.OpenLogParts). A compressed file is added
// decompressed, under its name without .gz: the redaction needs the text, and
// the bundle is compressed member by member.
func (b *bundleWriter) addLogs() {
	for _, part := range core.OpenLogParts() {
		reader, err := part.Reader()
		var content []byte
		if err == nil {
			content, err = io.ReadAll(reader)
		}
		part.File.Close()
		if err != nil {
			b.problem("reading "+part.Name, err)
			continue
		}
		b.add("chemorc/"+strings.TrimSuffix(part.Name, core.LogGzipSuffix), []byte(core.RedactText(string(content))))
	}
}

func (b *bundleWriter) addConfig() {
	content, err := os.ReadFile(core.Conf.ConfigFileUsed())
	if err != nil {
		b.problem("reading "+core.DefaultConfigFilepath, err)
		return
	}
	b.add("chemorc/"+core.DefaultConfigFilepath, core.RedactYAML(content))
}

// addInstance adds an instance's compose files, what Compose makes of them,
// and the tail of each service's log.
func (b *bundleWriter) addInstance(givenName string) {
	name := core.InternalNameOrEmpty(givenName)
	if name == "" {
		b.problem("instance "+givenName, core.ToError("no internal name"))
		return
	}
	dir := core.WorkPath(core.InstancesWord, name)
	prefix := "instances/" + givenName + "/"
	for _, composeFile := range core.InstanceComposeFiles {
		content, err := os.ReadFile(filepath.Join(dir, composeFile))
		if err != nil {
			if !os.IsNotExist(err) || composeFile != core.AdminComposeFilename {
				b.problem(prefix+composeFile, err)
			}
			continue
		}
		b.add(prefix+composeFile, core.RedactYAML(content))
	}
	if config, err := backup.ComposeConfig(dir, core.WorkDir); err != nil {
		b.problem(prefix+"`docker compose config`", err)
	} else {
		b.add(prefix+core.ComposeConfigFilename, core.RedactYAML(config))
	}
	tail := strconv.Itoa(core.ContainerLogTail)
	for _, service := range core.GetServices(givenName) {
		out, err := getSingleServiceLog(givenName, service, LogOptions{Tail: tail, Timestamps: true})
		if err != nil {
			b.problem(prefix+"logs of "+service, err)
			continue
		}
		b.add(prefix+"logs/"+service+".log", []byte(core.RedactText(out)))
	}
	if b.withPII {
		b.addELNLogs(givenName, name)
	}
}

// addELNLogs adds, with --with-pii, the last SupportBundleELNLogTail lines
// of each of the ELN's own log files of an instance (shared/log), redacted
// of secrets (not of personal data: that is what the admin asked for).
func (b *bundleWriter) addELNLogs(givenName, name string) {
	dir := core.WorkPath(core.InstancesWord, name, "shared", "log")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if !os.IsNotExist(err) {
			b.problem("the ELN's log files of "+givenName, err)
		}
		return
	}
	for _, entry := range entries {
		if entry.IsDir() || !entry.Type().IsRegular() {
			continue
		}
		content, err := tailFile(filepath.Join(dir, entry.Name()), core.SupportBundleELNLogTail)
		if err != nil {
			b.problem("instances/"+givenName+"/eln-logs/"+entry.Name(), err)
			continue
		}
		b.add("instances/"+givenName+"/eln-logs/"+entry.Name(), []byte(core.RedactText(string(content))))
	}
}

// tailFile is the last lines lines of the file at path, read from its end
// in chunks (ELN logs grow large).
func tailFile(path string, lines int) ([]byte, error) {
	return tailFileMax(path, lines, core.SupportBundleELNLogMaxBytes)
}

// tailFileMax is tailFile reading at most maxBytes from the end of the file;
// when that cut the file short the text begins with a line that says so.
func tailFileMax(path string, lines int, maxBytes int64) ([]byte, error) {
	f, info, err := openRegularNoFollow(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	const chunk = 64 * 1024
	end := info.Size()
	var parts [][]byte // from the end of the file backwards
	newlines := 0
	var read int64
	// more newlines than lines: the first, cut line can go
	for end > 0 && newlines <= lines && read < maxBytes {
		start := max(end-chunk, end-(maxBytes-read), 0)
		part := make([]byte, end-start)
		if _, err := f.ReadAt(part, start); err != nil && err != io.EOF {
			return nil, err
		}
		newlines += bytes.Count(part, []byte("\n"))
		parts = append(parts, part)
		read += int64(len(part))
		end = start
	}
	slices.Reverse(parts)
	text := string(bytes.Join(parts, nil))
	trailing := strings.HasSuffix(text, "\n")
	all := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	if end > 0 { // the first line is cut
		all = all[1:]
	}
	if len(all) > lines {
		all = all[len(all)-lines:]
	}
	out := strings.Join(all, "\n")
	if trailing && out != "" {
		out += "\n"
	}
	if end > 0 && read >= maxBytes && newlines <= lines {
		out = core.ToSprintf("[the start of this file is left out: only its last %d bytes are read]\n", read) + out
	}
	return []byte(out), nil
}

// addDocker adds what Docker says about itself and this installation's
// containers, networks and volumes.
func (b *bundleWriter) addDocker() {
	query := func(member string, args ...string) {
		out, err := core.ExecCommand(nil, core.Virtualizer, args...)
		if err != nil {
			b.problem("`"+core.Virtualizer+" "+strings.Join(args, " ")+"`", err)
			if len(out) == 0 {
				return
			}
		}
		b.add("docker/"+member, []byte(core.RedactText(string(out))))
	}
	query("version.txt", "version")
	query("info.txt", "info")
	ids := core.InstallationIDs()
	if len(ids) == 0 {
		b.problem("this installation's containers", core.ToError("the installation has no id yet"))
	}
	for _, id := range ids {
		filter := "label=" + core.InstallationLabel + "=" + id
		query("ps-"+id+".txt", "ps", "-a", "--filter", filter)
		query("networks-"+id+".txt", "network", "ls", "--filter", filter)
		query("volumes-"+id+".txt", "volume", "ls", "--filter", filter)
	}
}

// addDiskFree adds the space left in the work folder and in its instances/ (which holds the backups; another file system when mounted there).
func (b *bundleWriter) addDiskFree() {
	var sb strings.Builder
	for _, dir := range []string{core.WorkDir, core.WorkPath(core.InstancesWord)} {
		if _, err := os.Stat(dir); err != nil {
			continue
		}
		abs, _ := filepath.Abs(dir)
		free, err := core.FreeSpace(dir)
		if err != nil {
			b.problem("free space in "+abs, err)
			continue
		}
		sb.WriteString(core.ToSprintf("%s: %s free (%d bytes)\n", abs, core.HumanBytes(free), free))
	}
	b.add("host/disk-free.txt", []byte(sb.String()))
}

// addCompanion adds a companion's compose and configuration files, never a
// key or a certificate (HistoryNeverTrack), and the tail of its containers'
// logs.
func (b *bundleWriter) addCompanion(c *core.Companion) {
	b.addCompanionFiles(c)
	b.addCompanionLogs(c)
}

// addCompanionLogs adds the tail of the log of each container of c that
// belongs to this installation (by ComponentLabel and InstallationLabel).
func (b *bundleWriter) addCompanionLogs(c *core.Companion) {
	tail := strconv.Itoa(core.ContainerLogTail)
	for _, id := range core.InstallationIDs() {
		for _, component := range c.Components() {
			out, err := core.ExecCommand(nil, core.Virtualizer, "ps", "-a",
				"--filter", "label="+core.ComponentLabel+"="+component,
				"--filter", "label="+core.InstallationLabel+"="+id, "--format", "{{.Names}}")
			if err != nil {
				b.problem("the containers of "+c.Name, err)
				continue
			}
			for container := range strings.FieldsSeq(string(out)) {
				log, err := core.ExecCommand(nil, core.Virtualizer, "logs", "--tail", tail, "--timestamps", container)
				if err != nil {
					b.problem(c.Folder+"/logs of "+container, err)
					continue
				}
				b.add(c.Folder+"/logs/"+container+".log", []byte(core.RedactText(string(log))))
			}
		}
	}
}

// addCompanionFiles adds c's files (FilePatterns).
func (b *bundleWriter) addCompanionFiles(c *core.Companion) {
	for _, pattern := range c.FilePatterns() {
		matches, _ := filepath.Glob(core.WorkPath(filepath.FromSlash(pattern)))
		for _, path := range matches {
			if neverInBundle(filepath.Base(path)) {
				continue
			}
			rel, err := filepath.Rel(core.WorkDir, path)
			if err != nil {
				continue
			}
			content, err := readRegularNoFollow(path)
			if err != nil {
				b.problem(filepath.ToSlash(rel), err)
				continue
			}
			if strings.HasSuffix(path, ".yml") || strings.HasSuffix(path, ".yaml") {
				content = core.RedactYAML(content)
			} else {
				content = []byte(core.RedactText(string(content)))
			}
			b.add(filepath.ToSlash(rel), content)
		}
	}
}

// neverInBundle reports whether a file called name is a key, a certificate
// or a lock (HistoryNeverTrack).
func neverInBundle(name string) bool {
	for _, pattern := range core.HistoryNeverTrack {
		if matched, _ := filepath.Match(pattern, name); matched {
			return true
		}
	}
	return false
}

func (b *bundleWriter) readme() string {
	var sb strings.Builder
	sb.WriteString(core.ToSprintf("%s support bundle\n\n", core.NameCLI))
	sb.WriteString(core.ToSprintf("Made %s by %s %s (run %s), installation %s.\n",
		b.now.Format(time.RFC3339), core.NameCLI, core.VersionCLI, core.RunID(), core.InstallationID()))
	sb.WriteString("Passwords, tokens and keys were replaced by " + core.Redacted + ".\n")
	if b.withPII {
		sb.WriteString(core.ToSprintf("MADE WITH --with-pii: it holds the last %d lines of each of the ELN's own log files (instances/<name>/eln-logs/), which can hold your users' personal data (names, e-mail addresses, IP addresses, what they did). Share it only as your data-protection rules allow, and delete it when it is no longer needed.\n\nMembers:\n", core.SupportBundleELNLogTail))
	} else {
		sb.WriteString("The ELN's own log files are not included; they can hold your users' data (`--with-pii` adds them).\n\nMembers:\n")
	}
	for _, member := range b.members {
		sb.WriteString("  " + member + "\n")
	}
	if len(b.problems) > 0 {
		sb.WriteString("\nCould not be collected:\n")
		for _, problem := range b.problems {
			sb.WriteString("  " + problem + "\n")
		}
	}
	return sb.String()
}

// SupportBundleFilename is the name of a support bundle made now:
// support-bundle[-with-pii]-<installation id>-<stamp>.zip, without the id
// (as long as the installation has none) support-bundle[-with-pii]-<stamp>.zip.
func SupportBundleFilename(withPII bool) string {
	name := core.SupportBundlePrefix
	if withPII {
		name += core.SupportBundlePIIInfix
	}
	if id := core.InstallationID(); id != "" {
		name += "-" + id
	}
	return name + "-" + time.Now().Format(core.FileStampLayout) + core.SupportBundleSuffix
}

// readRegularNoFollow reads the file at path, which must be a regular file
// and not a link: a companion's folder is writable from its containers.
func readRegularNoFollow(path string) ([]byte, error) {
	f, _, err := openRegularNoFollow(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}
