package backup

import (
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/compose"
)

// pgDumpProbeSize is how much of a dump's start and end verifyPgDump keeps
// to look for pg_dump's header and trailer comments.
const pgDumpProbeSize = 8192

// restoreSchemaResetSQL empties the ELN database before a dump is loaded.
// It runs in the same transaction as the dump (see RestoreDB), so a dump that
// fails part-way leaves the old schema in place.
const restoreSchemaResetSQL = `DROP SCHEMA public CASCADE; CREATE SCHEMA public; GRANT ALL ON SCHEMA public TO postgres; GRANT ALL ON SCHEMA public TO public; CREATE EXTENSION IF NOT EXISTS "pg_trgm"; CREATE EXTENSION IF NOT EXISTS "hstore"; CREATE EXTENSION IF NOT EXISTS "uuid-ossp"; CREATE EXTENSION IF NOT EXISTS "plpgsql";`

// RestorePausedServices are the services that use the database or the data
// volume and must not run while either is being replaced.
var RestorePausedServices = []string{core.PrimaryService, core.ServiceWorker}

// pgDumpProbe is an io.Writer that keeps the first and the last
// pgDumpProbeSize bytes written to it, and counts them all.
type pgDumpProbe struct {
	n    int64
	head []byte
	tail []byte
}

func (p *pgDumpProbe) Write(b []byte) (int, error) {
	p.n += int64(len(b))
	if need := pgDumpProbeSize - len(p.head); need > 0 {
		if need > len(b) {
			need = len(b)
		}
		p.head = append(p.head, b[:need]...)
	}
	if len(b) >= pgDumpProbeSize {
		p.tail = append(p.tail[:0], b[len(b)-pgDumpProbeSize:]...)
	} else {
		if keep := pgDumpProbeSize - len(b); keep < len(p.tail) {
			p.tail = append(p.tail[:0], p.tail[len(p.tail)-keep:]...)
		}
		p.tail = append(p.tail, b...)
	}
	return len(b), nil
}

// VerifyPgDump reads a whole .sql.gz before anything is changed: it must
// decompress to the end (gzip's checksum catches a corrupt or cut-off file),
// must not be empty, must be a plain-format pg_dump (the header comment), and
// must end with pg_dump's completion comment (a dump cut short while it was
// being written can still be a valid gzip stream, but has no trailer).
func VerifyPgDump(path string) error {
	f, err := openSetFile(path)
	if err != nil {
		return core.ToError("cannot open it: %w", err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return core.ToError("it is not a gzip file: %w", err)
	}
	defer gz.Close()
	return verifyPgDumpStream(gz)
}

// verifyPgDumpStream is VerifyPgDump's check of the decompressed dump gz.
func verifyPgDumpStream(gz io.Reader) error {
	probe := &pgDumpProbe{}
	if _, err := io.Copy(probe, gz); err != nil {
		return core.ToError("it does not decompress completely (corrupt or truncated): %w", err)
	}
	if len(bytes.TrimSpace(probe.head)) == 0 {
		return core.ToError("it is empty")
	}
	if bytes.HasPrefix(probe.head, []byte("PGDMP")) {
		return core.ToError("it is a custom-format pg_dump; only plain SQL dumps (what `chemotion backup` writes) can be restored")
	}
	if !bytes.Contains(probe.head, []byte(core.PgDumpHeader)) {
		return core.ToError("it does not look like a PostgreSQL dump (no %q header)", core.PgDumpHeader)
	}
	if !bytes.Contains(probe.tail, []byte(core.PgDumpTrailer)) {
		return core.ToError("it is incomplete: pg_dump's closing %q line is missing", core.PgDumpTrailer)
	}
	return nil
}

// pauseForRestore stops those of restorePausedServices that are running, so
// nothing reads or writes the database or the data volume while a restore
// replaces them. The returned resume func starts exactly those services again
// and, if db was not running before, stops db again (restores start it): the
// instance then runs what it ran before. Call resume whether the restore
// succeeded or not.
func pauseForRestore(givenName, instanceDir string) (dbRuns bool, resume func() error, err error) {
	running, err := core.RunningComposeServices(instanceDir)
	if err != nil {
		return false, nil, err
	}
	var paused []string
	for _, svc := range RestorePausedServices {
		if running[svc] {
			paused = append(paused, svc)
		}
	}
	dbWasRunning := running[core.ServiceDB]
	if len(paused) > 0 {
		core.LogInfo("Stopping %s for the restore...", strings.Join(paused, ", "))
		stop := append([]string{"compose", "stop", "--timeout", core.StopTimeoutSeconds}, paused...)
		if err := core.CallVirtualizerDir(instanceDir, stop); err != nil {
			// Some may have stopped: start them again before giving up.
			_ = core.CallVirtualizerDir(instanceDir, append([]string{"compose", "start"}, paused...))
			return dbWasRunning, nil, core.ToError("could not stop %s: %w", strings.Join(paused, ", "), err)
		}
	}
	resume = func() error {
		var failed []string
		var errs []error
		if !dbWasRunning {
			if err := core.CallVirtualizerDir(instanceDir, []string{"compose", "stop", "--timeout", core.StopTimeoutSeconds, core.ServiceDB}); err != nil {
				failed, errs = append(failed, "stop "+core.ServiceDB), append(errs, err)
			}
		}
		if len(paused) > 0 {
			core.LogInfo("Starting %s again...", strings.Join(paused, ", "))
			if err := core.CallVirtualizerDir(instanceDir, append([]string{"compose", "start"}, paused...)); err != nil {
				failed, errs = append(failed, "start "+strings.Join(paused, ", ")), append(errs, err)
			} else if running[core.PrimaryService] {
				compose.WaitWhileStarting(givenName)
			}
		}
		if len(failed) > 0 {
			return core.ToError("could not %s after the restore: %w", strings.Join(failed, " or "), errors.Join(errs...))
		}
		return nil
	}
	return dbWasRunning, resume, nil
}

// RestoreDBFromFile is RestoreDB for a dump at any path: InstanceRestore
// loads a dump from outside backups/<name>/ with it.
func RestoreDBFromFile(givenName, backupFilePath string) (err error) {
	name := core.InternalNameOrEmpty(givenName)
	if name == "" {
		return fmt.Errorf("instance name is invalid")
	}
	instanceDir := core.WorkPath(core.InstancesWord, name)
	backupFilename := filepath.Base(backupFilePath)

	// Verify before destroy: the whole file, not just its gzip header.
	core.LogInfo("Verifying %s...", backupFilename)
	if err := VerifyPgDump(backupFilePath); err != nil {
		return core.ToError("%s cannot be restored, the database was left untouched: %w", backupFilename, err)
	}

	if core.DryRun() {
		core.LogInfo("[DRY-RUN] RestoreDB would correct compose.orc.yml, stop %s of %s (those running), "+
			"load %s into database %s in one transaction, rebuild rdkit.mols (`chemotion %s`, images that have it) and start them again",
			strings.Join(RestorePausedServices, "/"), givenName, backupFilename, core.ElnDatabaseName, core.RdkitRebuildCommand)
		return nil
	}

	// Update/correct compose.orc.yml before starting if compose.yml exists
	composePath := core.WorkPath(core.InstancesWord, name, core.ComposeFilename)
	if exists, _ := core.PathExists(composePath); exists {
		accessAddr := ""
		if inst, errInst := core.GetInstance(givenName); errInst == nil {
			accessAddr = inst.AccessAddress
		} else {
			accessAddr = core.Conf.GetString(core.JoinKey(core.InstancesWord, givenName, "accessAddress"))
		}
		details := map[string]string{
			"name":          name,
			"accessAddress": accessAddr,
		}
		if err := compose.WriteOverrideCompose(givenName, details); err != nil {
			core.LogWarn(err, "Failed to write/correct compose.orc.yml for %s", givenName)
		}
	}

	dbRuns, resume, err := pauseForRestore(givenName, instanceDir)
	if err != nil {
		return core.ToError("database left untouched: %w", err)
	}
	defer func() {
		if errResume := resume(); errResume != nil {
			if err == nil {
				err = errResume
			} else {
				core.LogWarn(errResume, "Also failed to bring the instance back to its state before the restore")
			}
		}
	}()

	// The dump is loaded into a running database
	if err := startDB(instanceDir, dbRuns); err != nil {
		return core.ToError("failed to start the database container: %w", err)
	}

	// Wait for db ready
	dbReady := false
	for range 15 {
		_, err := core.ExecCommandDir(instanceDir, nil, core.Virtualizer, "compose", "exec", "-T", core.ServiceDB, "pg_isready", "-U", "postgres")
		if err == nil {
			dbReady = true
			break
		}
		time.Sleep(2 * time.Second)
	}
	if !dbReady {
		return fmt.Errorf("database was not ready in time")
	}

	// A fresh db container has no ELN database yet: create it, outside the
	// restore's transaction (CREATE DATABASE can't run inside one).
	out, err := core.ExecCommandDir(instanceDir, nil, core.Virtualizer, "compose", "exec", "-T", core.ServiceDB,
		"psql", "-X", "-U", "postgres", "-d", "postgres", "-tA",
		"-c", core.ToSprintf("SELECT 1 FROM pg_database WHERE datname = '%s'", core.ElnDatabaseName))
	if err != nil {
		return core.ToError("could not query the database server: %w\n%s", err, core.LastLines(out, 10))
	}
	if strings.TrimSpace(string(out)) != "1" {
		core.LogInfo("Database %s does not exist yet, creating it...", core.ElnDatabaseName)
		if out, err := core.ExecCommandDir(instanceDir, nil, core.Virtualizer, "compose", "exec", "-T", core.ServiceDB,
			"psql", "-X", "-U", "postgres", "-d", "postgres", "-v", "ON_ERROR_STOP=1",
			"-c", core.ToSprintf("CREATE DATABASE %s;", core.ElnDatabaseName)); err != nil {
			return core.ToError("could not create database %s: %w\n%s", core.ElnDatabaseName, err, core.LastLines(out, 10))
		}
	}

	f, err := OpenSetFile(backupFilePath) // an encrypted dump is decrypted on the way into psql
	if err != nil {
		return core.ToError("failed to open database backup file: %w", err)
	}
	defer f.Close()
	gzReader, err := gzip.NewReader(f)
	if err != nil {
		return core.ToError("backup file is not a valid gzip archive, database left untouched: %w", err)
	}
	defer gzReader.Close()

	// One psql session, one transaction: schema reset, then the dump.
	// ON_ERROR_STOP stops psql at the first error with a non-zero exit, and
	// the open transaction is then rolled back - the DROP SCHEMA included.
	var dump io.Reader = gzReader
	if out, err := core.ExecCommandDir(instanceDir, nil, core.Virtualizer, "compose", "exec", "-T", core.ServiceDB, "psql", "--version"); err != nil || !psqlKnowsRestrict(string(out)) {
		core.LogDebug("The database's psql (%s) doesn't know \\restrict; leaving those lines of the dump out.", strings.TrimSpace(string(out)))
		filtered := dropRestrictLines(gzReader)
		defer filtered.Close()
		dump = filtered
	}
	// rdkit.mols is rebuilt from the samples afterwards (rebuildRdkitMols): a
	// row of it RDKit can't read back would otherwise stop the whole restore
	if version := core.GetELNVersion(givenName); rdkitMolsRebuilt(version) {
		core.LogDecision(givenName, "rdkit.mols rows").Str("choice", "left out").Str("eln", version).
			Msg("The dump's rows of rdkit.mols are left out; the table is rebuilt from the samples after the restore.")
		withoutMols := dropRdkitMolsRows(dump)
		defer withoutMols.Close()
		dump = withoutMols
	}
	core.LogInfo("Restoring database from %s (one transaction: on any error nothing changes)...", backupFilename)
	stdin := inOneTransaction(io.MultiReader(strings.NewReader(restoreSchemaResetSQL+"\n"), dump))
	timed := core.TimeStep(givenName, "database restore")
	out, err = core.ExecCommandDir(instanceDir, stdin, core.Virtualizer, "compose", "exec", "-T", core.ServiceDB,
		"psql", "-X", "-q", "-U", "postgres", "-d", core.ElnDatabaseName,
		"-v", "ON_ERROR_STOP=1", "-f", "-")
	timed(err)
	if err != nil {
		return core.ToError("database restore failed and was rolled back, the previous database is unchanged: %w\n%s", err, core.LastLines(out, 20))
	}

	core.LogInfo("Database restore completed successfully.")
	rebuildRdkitMols(givenName, instanceDir)
	return nil
}

// inOneTransaction puts sql between BEGIN and COMMIT. psql's own
// --single-transaction would commit at the end of its input, also when that
// end is only chemOrc having been stopped in the middle of the dump; here the
// COMMIT is sent only after sql was read to its end, and an input that ends
// earlier is rolled back.
func inOneTransaction(sql io.Reader) io.Reader {
	return io.MultiReader(strings.NewReader("BEGIN;\n"), sql, strings.NewReader("\nCOMMIT;\n"))
}

// rebuildRdkitMols rebuilds rdkit.mols, the structure-search table, after a
// restore. A dump stores its mol column as CXSMILES text, which RDKit can't
// always read back: one such row fails the table's COPY, the table stays
// empty and structure search finds nothing. The image's own command rebuilds
// it from the samples. It runs in a one-off eln container while eln is still
// stopped and db is up (the restore's pause has not been undone yet). Images
// without the command (before ELN 4.0.2) answer RdkitRebuildUnsupportedMarker,
// and are left as they are. A failure is only a warning: the restore itself
// succeeded.
func rebuildRdkitMols(givenName, instanceDir string) {
	core.LogInfo("Rebuilding the structure-search table (rdkit.mols) of %s...", givenName)
	out, err := core.ExecCommandDir(instanceDir, nil, core.Virtualizer, compose.ElnOneOffArgv([]string{"-T"}, "chemotion", core.RdkitRebuildCommand)...)
	text := core.CleanPatchOutput(string(out))
	switch {
	case strings.Contains(text, core.RdkitRebuildUnsupportedMarker):
		core.LogInfo("This image has no `chemotion %s` (it came with ELN 4.0.2); the structure-search table was not rebuilt.", core.RdkitRebuildCommand)
	case err != nil:
		core.LogWarn(err, "The database was restored, but rebuilding rdkit.mols failed, so structure search may miss molecules; "+
			"run `chemotion %s` in the eln container to try again:\n%s", core.RdkitRebuildCommand, core.LastLines([]byte(text), 10))
	default:
		core.LogInfo("Structure-search table rebuilt.")
	}
}
