package engine

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/Chemotion/chemOrc/core"
)

// InstanceLog fetches and outputs docker container logs.
func InstanceLog(givenName string, args []string, logOf *[]string, follow bool) error {
	for _, service := range *logOf {
		core.LogInfo("Printing logs for the instance-service called %s-%s.", givenName, service)
		argv := []string{"logs"}
		argv = append(argv, args...)
		if follow {
			argv = append(argv, "--follow")
		}
		containerName := logContainer(givenName, service)
		argv = append(argv, containerName)
		if follow {
			core.CallVirtualizer(argv)
		} else {
			if res, err := core.ExecCommand(nil, core.Virtualizer, argv...); err == nil {
				if n, errPrint := fmt.Println(string(res)); errPrint == nil {
					core.LogDebug("Printed logs to screen that were %d lines long", n)
				} else {
					core.LogWarn(errPrint, "Error while printing logs for the instance-container called %s-%s.", givenName, service)
				}
			} else {
				return core.Failure(err, "Failed to get logs for the instance-container called %s-%s.", givenName, service)
			}
		}
	}
	return nil
}

// logContainer is the container of a service of an instance, found by its
// labels like every other container query; where none is found (it is not
// there to be logged), the name Compose gives the first one.
func logContainer(givenName, service string) string {
	if containers, err := core.ServiceContainers(givenName, false); err == nil {
		for _, c := range containers {
			if c.Service == service {
				return c.ID
			}
		}
	}
	return core.ToSprintf("%s-%s-%d", core.GetInternalName(givenName), service, core.RollNum)
}

// LogOptions carries the docker-logs filters shared by CLI and API.
type LogOptions struct {
	Tail       string // number of lines, "" or "all" for everything
	Since      string // e.g. "2h", "2026-07-13T10:00:00"
	Until      string
	Timestamps bool
}

// logArgs renders the options as docker-logs arguments.
func (o LogOptions) logArgs() []string {
	var argv []string
	if o.Tail != "" && o.Tail != "all" {
		argv = append(argv, "--tail", o.Tail)
	}
	if o.Since != "" {
		argv = append(argv, "--since", o.Since)
	}
	if o.Until != "" {
		argv = append(argv, "--until", o.Until)
	}
	if o.Timestamps {
		argv = append(argv, "--timestamps")
	}
	return argv
}

// GetServiceLogsOpts retrieves the standard output logs of a container,
// filtered by opts.
func GetServiceLogsOpts(givenName, serviceName string, opts LogOptions) (string, error) {
	name := core.InternalNameOrEmpty(givenName)
	if name == "" {
		return "", core.ToError("invalid instance name")
	}
	services := core.GetServices(givenName)
	if serviceName == "all" {
		var sb strings.Builder
		for _, svc := range services {
			logOut, _ := getSingleServiceLog(givenName, svc, opts)
			sb.WriteString(core.ToSprintf("=== Service: %s ===\n", svc))
			sb.WriteString(logOut)
			sb.WriteString("\n\n")
		}
		return sb.String(), nil
	}
	if core.ElementInSlice(serviceName, &services) == -1 {
		return "", core.ToError("service not found")
	}
	return getSingleServiceLog(givenName, serviceName, opts)
}

// FollowServiceLogs streams a single service's logs to w until the context is
// cancelled (e.g. the HTTP client disconnects). Read-only: bypasses the
// dry-run guard deliberately.
func FollowServiceLogs(ctx context.Context, givenName, serviceName string, opts LogOptions, w io.Writer) error {
	name := core.InternalNameOrEmpty(givenName)
	if name == "" {
		return core.ToError("invalid instance name")
	}
	services := core.GetServices(givenName)
	if core.ElementInSlice(serviceName, &services) == -1 {
		return core.ToError("service not found")
	}
	argv := append([]string{"logs", "--follow"}, opts.logArgs()...)
	argv = append(argv, logContainer(givenName, serviceName))
	cmd := exec.CommandContext(ctx, core.Virtualizer, argv...)
	cmd.Stdout = w
	cmd.Stderr = w
	err := cmd.Run()
	if ctx.Err() != nil {
		return nil // client went away; normal end of a follow
	}
	return err
}

func getSingleServiceLog(givenName, serviceName string, opts LogOptions) (string, error) {
	argv := append([]string{"logs"}, opts.logArgs()...)
	argv = append(argv, logContainer(givenName, serviceName))
	res, err := core.ExecCommand(nil, core.Virtualizer, argv...)
	if err != nil {
		return "", err
	}
	return string(res), nil
}

// DumpInstanceLogs creates a tar.gz archive containing container stdout/stderr logs
// for all services, any files found in the exposed shared/log host directory,
// and chemOrc's own log, chem_orc.log and chem_orc.warn.log with their rotated files (under chemorc/). That
// log covers every instance of the work folder, so the archive is made 0600.
func DumpInstanceLogs(givenName string, destFilePath string) (err error) {
	name := core.InternalNameOrEmpty(givenName)
	if name == "" {
		return core.ToError("invalid instance name")
	}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] would dump the logs of %s into %s", givenName, destFilePath)
		return nil
	}

	// 1. Create the destination file
	f, errOpen := os.OpenFile(destFilePath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if errOpen != nil {
		return core.ToError("failed to create dump file: %w", errOpen)
	}
	_ = f.Chmod(0o600) // an existing file keeps its old mode on open

	// 2. Setup gzip and tar writers; closing them finishes the archive, so a
	// failure there is the dump's failure
	gw := gzip.NewWriter(f)
	tw := tar.NewWriter(gw)
	defer func() {
		for _, closer := range []io.Closer{tw, gw, f} {
			if errClose := closer.Close(); errClose != nil && err == nil {
				err = core.ToError("failed to finish the dump file: %w", errClose)
			}
		}
	}()

	// Helper to add data to tar
	addFileToTar := func(name string, content []byte) error {
		hdr := &tar.Header{
			Name:    name,
			Mode:    0644,
			Size:    int64(len(content)),
			ModTime: time.Now(),
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		_, errWrite := tw.Write(content)
		return errWrite
	}

	// Helper to add actual file to tar
	addDiskFileToTar := func(tarPath, diskPath string) error {
		// the folder is writable by the ELN container: the entry may have
		// become a link since it was listed
		file, info, err := openRegularNoFollow(diskPath)
		if err != nil {
			return err
		}
		defer file.Close()

		hdr, err := tar.FileInfoHeader(info, "")
		if err != nil {
			return err
		}
		hdr.Name = tarPath // Override with desired relative path inside tar

		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		hdrSize := hdr.Size
		_, err = io.Copy(tw, io.LimitReader(file, hdrSize)) // the file may grow while it is read
		return err
	}

	// 3. Add container logs for each service
	services := core.GetServices(givenName)
	for _, svc := range services {
		logContent, _ := getSingleServiceLog(givenName, svc, LogOptions{Tail: "all"})
		tarFileName := core.ToSprintf("containers/%s.container.log", svc)
		if err := addFileToTar(tarFileName, []byte(logContent)); err != nil {
			core.LogWarn(err, "Failed to write container log %s to dump archive", svc)
		}
	}

	// 4. Add files from the exposed shared/log directory
	logDir := core.WorkPath(core.InstancesWord, name, "shared", "log")
	if exists, _ := core.PathExists(logDir); exists {
		files, err := os.ReadDir(logDir)
		if err == nil {
			for _, file := range files {
				// The ELN container writes here: a link would lead out of the folder.
				if !file.Type().IsRegular() {
					if !file.IsDir() {
						core.LogDecision(givenName, "dump-skip-nonregular").Str("file", file.Name()).Str("reason", "not a regular file").Msg("Left an entry of shared/log out of the dump")
					}
					continue
				}
				filePath := filepath.Join(logDir, file.Name())
				tarPath := path.Join("eln", file.Name())
				if err := addDiskFileToTar(tarPath, filePath); err != nil {
					core.LogWarn(err, "Failed to write file %s to dump archive", file.Name())
				}
			}
		}
	}

	// 5. Add chemOrc's own log: the file, the warn file and their rotated
	// files, as they are on disk (the rotated ones stay compressed)
	for _, part := range core.OpenLogParts() {
		hdr, err := tar.FileInfoHeader(part.Info, "")
		if err == nil {
			hdr.Name = "chemorc/" + part.Name
			if err = tw.WriteHeader(hdr); err == nil {
				_, err = io.Copy(tw, io.LimitReader(part.File, part.Info.Size()))
			}
		}
		part.File.Close()
		if err != nil {
			core.LogWarn(err, "Failed to write file %s to dump archive", part.Name)
		}
	}

	return nil
}
