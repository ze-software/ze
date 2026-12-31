// Design: docs/contributing/gh-pages.md -- check published examples with the Linux distribution
// Related: actions.go -- the site check runs before publication
package site

import (
	"archive/tar"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	buildcompile "github.com/ze-software/ze/internal/le/build/compile"
	"github.com/ze-software/ze/internal/le/interoplab"
)

// The validator runs the docker command with this process's environment and
// streams the binary and the examples to the container, with no mount. Any
// daemon DOCKER_HOST names can therefore judge them, on this machine or not.
const (
	exampleDaemonFix = "start Docker. If it runs behind another socket or on another machine, set DOCKER_HOST to that daemon, " +
		"such as DOCKER_HOST=unix:///path/to/docker.sock or DOCKER_HOST=ssh://user@host (`docker context ls` lists the endpoints), and run the check again"
	exampleImageFix = "if Docker says it has no such image, run `docker pull " + interoplab.StaticBinaryImage +
		"` with the same DOCKER_HOST as the check, then run the check again; otherwise correct what Docker reports first"
)

// validateSiteExamples returns one diagnostic for each input, empty on success.
// Validation can query external plugins, so even a local preview must keep
// example content away from the host filesystem and network.
func validateSiteExamples(ctx context.Context, repository string, samples, rootSamples []string) (_ []string, err error) {
	if len(samples)+len(rootSamples) == 0 {
		return nil, errors.New("no configuration examples to validate")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	docker := interoplab.NewBuildToolDocker()
	arch, err := docker.ServerArchitecture(ctx)
	if err != nil {
		return nil, opererr.Wrap(err, "no Docker daemon answered, so no configuration example was checked",
			"Ze validates the examples inside a Linux container", exampleDaemonFix)
	}
	dir, err := os.MkdirTemp("", "ze-site-examples-*")
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()
	binary := filepath.Join(dir, "ze")
	if err := buildcompile.BuildDaemon(ctx, repository, buildcompile.DaemonBuild{Arch: arch, Output: binary, Version: "site-check"}); err != nil {
		return nil, fmt.Errorf("build Linux Ze to validate the configuration examples: %w", err)
	}

	ordinary, err := runSiteExampleBatch(ctx, docker, binary, arch, samples, false)
	if err != nil {
		return nil, err
	}
	containers, err := runSiteExampleBatch(ctx, docker, binary, arch, rootSamples, true)
	if err != nil {
		return nil, err
	}
	return append(ordinary, containers...), nil
}

func runSiteExampleBatch(ctx context.Context, docker *interoplab.Docker, binary, arch string, samples []string, asRoot bool) ([]string, error) {
	if len(samples) == 0 {
		return nil, nil
	}
	// Stream the binary once per batch. If Docker refuses the run before reading stdin,
	// close the reader before joining the writer so it cannot block on a write.
	reader, writer := io.Pipe()
	done := make(chan error, 1)
	go streamExampleArchive(writer, binary, samples, done)
	result, runErr := docker.RunOneShot(ctx, exampleContainer(reader, arch, len(samples), asRoot))
	if err := errors.Join(runErr, reader.Close(), <-done); err != nil {
		return nil, opererr.Wrap(err, "the validation container did not finish, so the configuration examples were not checked",
			"an example that no Ze judged can be one that Ze refuses", exampleImageFix)
	}
	return readExampleResults(result.Stdout, len(samples))
}

// The caller closes the reader and waits on done even if Docker never starts.
func streamExampleArchive(writer *io.PipeWriter, binary string, samples []string, done chan<- error) {
	err := writeExampleArchive(writer, binary, samples, siteBusPrograms()...)
	done <- errors.Join(err, writer.CloseWithError(err))
}

func exampleContainer(input io.Reader, arch string, count int, asRoot bool) interoplab.OneShotContainer {
	uid := "65534"
	if asRoot {
		uid = "0"
	}
	return interoplab.OneShotContainer{
		Image:   interoplab.StaticBinaryImage,
		Network: "none",
		Arguments: []string{
			"--pull=never", "-i", "--read-only", "--cap-drop=ALL",
			"--security-opt=no-new-privileges", "--user=" + uid + ":" + uid,
			"--tmpfs=/etc/ze/local-ca:rw,noexec,nosuid,nodev,size=1m,mode=0700,uid=" + uid + ",gid=" + uid,
			"--tmpfs=/work:exec,size=256m,mode=1777", "--pids-limit=128",
			"--memory=1g", "--platform=linux/" + arch,
		},
		Command: []string{"sh", "-ec", siteExampleBatch, "ze-site", strconv.Itoa(count)},
		Stdin:   input,
		Timeout: 3 * time.Minute,
	}
}

// The shell receives only the count. Encode multiline diagnostics so no text
// echoed by Ze can become a second result. Bound each check and its report.
const siteExampleBatch = `
cd /work
tar xf -
i=0
while [ "$i" -lt "$1" ]; do
    code=0
    timeout -s KILL 20 ./ze config validate - < "$i.conf" >diagnostic 2>&1 || code=$?
    printf '%s:%s:' "$i" "$code"
    if [ "$code" -ne 0 ]; then
        head -c 8192 diagnostic | base64 -w 0
    fi
    printf '\n'
    i=$((i+1))
done
`

func writeExampleArchive(dst io.Writer, binary string, samples []string, programs ...siteBusProgram) (err error) {
	file, err := os.Open(binary) //nolint:gosec // The check built this file in its private directory.
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	archive := tar.NewWriter(dst)
	defer func() { err = errors.Join(err, archive.Close()) }()
	if err := archive.WriteHeader(&tar.Header{Name: "ze", Mode: 0o500, Size: info.Size()}); err != nil {
		return err
	}
	if _, err := io.Copy(archive, file); err != nil {
		return err
	}
	for i, sample := range samples {
		header := tar.Header{Name: strconv.Itoa(i) + ".conf", Mode: 0o400, Size: int64(len(sample))}
		if err := archive.WriteHeader(&header); err != nil {
			return err
		}
		if _, err := io.WriteString(archive, sample); err != nil {
			return err
		}
	}
	for _, program := range programs {
		if err := writeSiteBusProgram(archive, program); err != nil {
			return err
		}
	}
	return nil
}

// readExampleResults requires exactly one ordered, newline-terminated record
// per input. Only Ze's normal validation failure carries a page diagnostic.
func readExampleResults(output string, count int) ([]string, error) {
	results := make([]string, count)
	for i := range count {
		line, rest, complete := strings.Cut(output, "\n")
		if !complete {
			return nil, fmt.Errorf("missing website validation result %d of %d", i+1, count)
		}
		output = rest
		index, record, _ := strings.Cut(line, ":")
		if index != strconv.Itoa(i) {
			return nil, fmt.Errorf("unexpected website validation index %q, expected %d", index, i)
		}
		status, body, ok := strings.Cut(record, ":")
		if !ok {
			return nil, fmt.Errorf("malformed website validation result %d", i+1)
		}
		switch status {
		case "0":
			if body != "" {
				return nil, fmt.Errorf("unexpected diagnostic on successful website validation %d", i+1)
			}
		case "1":
			data, err := base64.StdEncoding.DecodeString(body)
			if err != nil {
				return nil, fmt.Errorf("decode website validation result %d: %w", i+1, err)
			}
			results[i] = strings.TrimSpace(string(data))
			if results[i] == "" {
				return nil, fmt.Errorf("website validation %d failed without a diagnostic", i+1)
			}
		default:
			return nil, fmt.Errorf("website validator exited with unexpected status %q for sample %d", status, i+1)
		}
	}
	if output != "" {
		return nil, errors.New("unexpected extra website validation results")
	}
	return results, nil
}
