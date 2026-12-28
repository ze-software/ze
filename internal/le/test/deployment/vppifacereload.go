// Design: docs/architecture/testing/interop.md -- one daemon reloaded in place on real VPP
// Related: vppifaceqos.go -- VLAN QoS maps across reloads
// Related: vppifacedelete.go -- interfaces deleted by a reload

package testdeployment

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"

	"github.com/ze-software/ze/internal/le/interoplab"
)

// startReloadable starts ze on configFile, with a handle whose signals reach
// the daemon inside the container. The caller MUST defer stopVPPProcess.
func (v *vppIface) startReloadable(container, configFile string) (*running, *collector, error) {
	return v.startReloadableWithEnv(container, configFile)
}

// startReloadableWithEnv starts ze on configFile with extra environment
// variables and a handle whose signals reach the daemon inside the container.
// The caller MUST defer stopVPPProcess.
func (v *vppIface) startReloadableWithEnv(container, configFile string, extra ...interoplab.EnvironmentVariable) (*running, *collector, error) {
	seen := newCollector(vppDaemonReadyLine)
	spec := v.daemonExec(container, daemonRel(v.Goarch), configFile)
	spec.Environment = append(spec.Environment, extra...)
	daemon, err := startWatchedExec(v.ctx, v.Docker, spec, "ze> ", seen, v.Progress)
	if err != nil {
		return nil, nil, err
	}
	// The private container and exact argv identify the command this proof
	// started, as in startEvidenceDaemon. Never signal the local docker client.
	pattern := "^" + regexp.QuoteMeta(strings.Join(spec.Command, " ")) + "$"
	daemon.signal = func(signal syscall.Signal) error {
		_, signalErr := v.Docker.ExecAttached(context.WithoutCancel(v.ctx), interoplab.ContainerExec{
			Container: container,
			Command:   []string{"pkill", "-" + strconv.Itoa(int(signal)), "-f", pattern},
			Timeout:   stopGrace,
		})
		return signalErr
	}
	return daemon, seen, nil
}

// reloadConfig replaces the daemon's configuration file and asks it to reload.
func (v *vppIface) reloadConfig(container, configFile, config string, daemon *running) error {
	if daemon.exited() {
		return errors.New("the daemon exited before its reload")
	}
	_, err := v.Docker.ExecAttached(v.ctx, interoplab.ContainerExec{
		Container:   container,
		Command:     []string{"tee", filepath.Join(zeRunDir, configFile, "ze.conf")},
		Interactive: true, Stdin: strings.NewReader(config),
		Stdout: io.Discard, Timeout: vppctlTimeout,
	})
	if err != nil {
		return fmt.Errorf("replace the daemon's configuration: %w", err)
	}
	return daemon.signal(syscall.SIGHUP)
}
