// Design: docs/architecture/testing/runner-architecture.md -- the fleet-hub server kind.
// Overview: cmd_web.go -- zeTestRunWebTest, which reserves the ports and picks the server
// Related: ../labconfig/fleet_hub.go -- the configurations of the hub and of its device

package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/config/storage"
	managedhub "github.com/ze-software/ze/internal/component/managed/hub"
	webtesting "github.com/ze-software/ze/internal/component/web/testing"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/test/labconfig"
	"github.com/ze-software/ze/internal/test/runner"
	"github.com/ze-software/ze/internal/test/sessionpath"
	"github.com/ze-software/ze/pkg/fleet"
)

const (
	// fleetHubPorts is the lease of one case: web, SSH, plugin transport and
	// managed listener, in that order.
	fleetHubPorts = 4

	fleetConfigDirEnv = "ze.config.dir="
	// fleetManagedLogEnv shows the sessions the managed listener and the device
	// open and close, which is what a failed start is read from.
	fleetManagedLogEnv = "ze.log.daemon.managed=info"

	// fleetHubPollDelay separates two questions to the hub. Each one is a whole
	// `ze cli` process and an SSH session.
	fleetHubPollDelay = 200 * time.Millisecond
	// fleetDeviceTimeout bounds each wait on the device before the scheduler's
	// factor: it applies the served configuration through a reload.
	fleetDeviceTimeout = time.Minute

	// serverTailMax is the number of octets kept of one daemon's output.
	serverTailMax = 8 << 10

	fleetDeviceQuery = "show fleet device | limit name " + labconfig.FleetDeviceName + " | json compact"
	fleetHealthQuery = "show fleet device health | limit name " + labconfig.FleetDeviceName + " | json compact"
)

// serverTail keeps the end of what one daemon wrote, at most serverTailMax
// octets when it is read. Safe for concurrent use.
type serverTail struct {
	mu   sync.Mutex
	kept []byte
}

func (s *serverTail) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.kept = append(s.kept, p...)
	if len(s.kept) > 2*serverTailMax {
		s.kept = append([]byte(nil), s.kept[len(s.kept)-serverTailMax:]...)
	}
	return len(p), nil
}

// String answers whole lines: a tail that was cut starts at its first line end.
func (s *serverTail) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.kept) == 0 {
		return "(it wrote nothing)\n"
	}
	if len(s.kept) <= serverTailMax {
		return string(s.kept)
	}
	tail := s.kept[len(s.kept)-serverTailMax:]
	if _, whole, cut := bytes.Cut(tail, []byte{'\n'}); cut {
		return string(whole)
	}
	return string(tail)
}

// fleetHubStart is one start of the fleet-hub kind. srv owns every process and
// the directory from the moment each exists, so stopping srv undoes a start
// that failed at any step.
type fleetHubStart struct {
	zeBin     string
	srv       *zeTestWebServer
	hubLog    serverTail
	deviceLog serverTail
	// operator is the environment of a ze command beside the running hub: its
	// SSH address and the login ze init gave it.
	operator  []string
	hubDir    string
	deviceDir string
	ports     labconfig.FleetHubPorts
}

// zeTestStartFleetHubServer starts a hub that serves its web interface on
// listenAddr, and a second ze as its managed device edge-01. It returns when
// the hub answers that the device is connected, applied the configuration the
// hub serves it, and reported its health.
//
// Both are `ze start` on a store of their own that `ze init` made, as on a real
// install. envVars reach the hub alone. The device skips the verification of
// the hub's certificate: the managed suite proves the trust, and a browser case
// reads the pages.
//
// A failure stops both daemons and carries the end of what each one wrote.
func zeTestStartFleetHubServer(ctx context.Context, zeBin, listenAddr string, ports labconfig.FleetHubPorts, envVars []webtesting.WBEnvVar, authUsers []webtesting.WBAuthUser) (*zeTestWebServer, error) {
	hubConfig, err := labconfig.FleetHub(ctx, ports, authUsers)
	if err != nil {
		return nil, err
	}
	binPath, err := resolveWebBinaryPath(zeBin)
	if err != nil {
		return nil, err
	}
	base, err := os.MkdirTemp(sessionpath.DefaultScratchRoot(), "ze-fleet-hub-test-*")
	if err != nil {
		return nil, fmt.Errorf("create temp config dir: %w", err)
	}
	start := &fleetHubStart{
		zeBin:     binPath,
		srv:       &zeTestWebServer{tempDir: base},
		hubDir:    filepath.Join(base, "hub"),
		deviceDir: filepath.Join(base, "device"),
		ports:     ports,
	}
	start.srv.control = start.control
	err = start.startHub(ctx, listenAddr, ports, hubConfig, envVars, authUsers)
	if err == nil {
		err = start.startDevice(ctx)
	}
	if err != nil {
		// Both daemons are reaped before their output is read, so the tails
		// hold their last lines.
		stopErr := start.srv.stop()
		return nil, errors.Join(fmt.Errorf("%w\nend of the hub's output:\n%send of the device's output:\n%s",
			err, start.hubLog.String(), start.deviceLog.String()), stopErr)
	}
	return start.srv, nil
}

// startHub provisions the hub's store, starts it, and waits until it answers
// for the device it declares.
func (f *fleetHubStart) startHub(ctx context.Context, listenAddr string, ports labconfig.FleetHubPorts, config []byte, envVars []webtesting.WBEnvVar, authUsers []webtesting.WBAuthUser) error {
	_, webPort, err := net.SplitHostPort(listenAddr)
	if err != nil {
		return fmt.Errorf("fleet hub web address: %w", err)
	}
	sshPort := textbuf.StringInt(int64(ports.SSH))
	admin := zeTestPickAdmin(authUsers)
	base := zeTestEnv(nil, fleetConfigDirEnv+f.hubDir)
	if err := f.provision(ctx, f.hubDir, base, []string{admin.Name, admin.Password, "127.0.0.1", sshPort, labconfig.FleetHubName}); err != nil {
		return err
	}
	if err := f.importConfig(ctx, f.hubDir, base, labconfig.FleetHubName+".conf", config); err != nil {
		return err
	}
	if err := f.importConfig(ctx, f.hubDir, base, "client-"+labconfig.FleetDeviceName+".conf", labconfig.FleetDeviceServed()); err != nil {
		return err
	}
	if err := seedFleetHubHistory(f.hubDir); err != nil {
		return err
	}
	f.operator = zeTestEnv(nil, fleetConfigDirEnv+f.hubDir,
		"ze.ssh.host=127.0.0.1", "ze.ssh.port="+sshPort,
		"ze.ssh.username="+admin.Name, "ze.ssh.password="+admin.Password)

	args := []string{webDaemonStartCommand, webDaemonPortFlag, webPort}
	if len(authUsers) == 0 {
		args = append(args, "--insecure-web")
	}
	f.srv.cmd, err = f.launch(ctx, f.hubDir, zeTestEnv(envVars, fleetConfigDirEnv+f.hubDir, fleetManagedLogEnv), &f.hubLog, args)
	if err != nil {
		return fmt.Errorf("start the hub: %w", err)
	}
	if err := f.await(ctx, "the hub's web interface", zeTestReadyTimeout(ctx), func(ctx context.Context) error {
		return zeTestProbeReady(ctx, schemeHTTPS, listenAddr, "/", time.Second)
	}); err != nil {
		return err
	}
	// The hub serves its web interface before its managed listener. A device
	// started in that window is refused and waits out its reconnect delay.
	return f.await(ctx, "the hub's managed listener", zeTestReadyTimeout(ctx), func(ctx context.Context) error {
		_, err := f.deviceState(ctx)
		return err
	})
}

func seedFleetHubHistory(hubDir string) (err error) {
	store, err := storage.Open(hubDir)
	if err != nil {
		// Unit tests mock `ze init` as `exit 0` without creating a store.
		if errors.Is(err, storage.ErrNoStore) {
			return nil
		}
		return fmt.Errorf("open hub storage for history seed: %w", err)
	}
	defer func() {
		closeErr := store.Close()
		if closeErr == nil {
			return
		}
		if err == nil {
			err = fmt.Errorf("close hub storage after history seed: %w", closeErr)
		}
	}()

	now := time.Now().UTC().Truncate(time.Minute)
	history := managedhub.NewManagedHistoryStore(managedhub.ManagedHistoryStoreConfig{
		Store: store,
		Now:   func() time.Time { return now },
	})
	// Seed every minute across two 5-minute reduced buckets so the latest
	// Last-day bucket on /fleet/ holds all 5 slots (whole-period=1) regardless
	// of startup wall-clock alignment.
	for minutesAgo := 10; minutesAgo >= 0; minutesAgo-- {
		at := now.Add(-time.Duration(minutesAgo) * time.Minute)
		report := &fleet.SampleReport{
			SchemaVersion: fleet.SampleSchemaVersion,
			Samples: []fleet.SampleReading{
				{Figure: fleet.FigureUptime, Value: 3600 + float64((10-minutesAgo)*60)},
				{Figure: fleet.FigureTrafficIn, Value: 125000},
				{Figure: fleet.FigureTrafficOut, Value: 64000},
				{Figure: fleet.FigureCPUUsed, Value: 12.5},
				{Figure: fleet.FigureLoad1m, Value: 0.25},
				{Figure: fleet.FigureMemoryUsed, Value: 256 << 20},
				{Figure: fleet.FigureMemoryTotal, Value: 1024 << 20},
			},
		}
		if err := history.Ingest(labconfig.FleetDeviceName, report, at); err != nil {
			return fmt.Errorf("seed hub history sample: %w", err)
		}
	}
	if err := history.FlushFinal(); err != nil {
		return fmt.Errorf("flush seeded hub history: %w", err)
	}

	return nil
}

// startDevice provisions the managed device's store, starts it, and waits until
// the hub holds its acknowledgment and its health report.
func (f *fleetHubStart) startDevice(ctx context.Context) error {
	env := zeTestEnv(nil, fleetConfigDirEnv+f.deviceDir)
	// The SSH address is the one ze init records. The device serves no SSH.
	if err := f.provision(ctx, f.deviceDir, env, []string{webAdminUsername, "ze-web-fixture-device", "127.0.0.1", "2222", labconfig.FleetDeviceName}, "--managed"); err != nil {
		return err
	}
	if err := f.importConfig(ctx, f.deviceDir, env, labconfig.FleetDeviceName+".conf", labconfig.FleetDeviceBoot()); err != nil {
		return err
	}
	return f.launchAndAwaitDevice(ctx)
}

func (f *fleetHubStart) launchAndAwaitDevice(ctx context.Context) error {
	hubAddress := textbuf.HostPort("127.0.0.1", uint16(f.ports.Managed))
	env := zeTestEnv(nil, fleetConfigDirEnv+f.deviceDir, fleetManagedLogEnv,
		"ze.managed.server="+hubAddress, "ze.managed.tls.insecure=true")
	proc, err := f.launch(ctx, f.deviceDir, env, &f.deviceLog, []string{webDaemonStartCommand})
	if err != nil {
		return fmt.Errorf("start the managed device: %w", err)
	}
	f.srv.mu.Lock()
	f.srv.aux = proc
	f.srv.mu.Unlock()
	limit := webtesting.Bound(ctx, fleetDeviceTimeout)
	if err := f.await(ctx, "the device to apply the configuration the hub serves", limit, func(ctx context.Context) error {
		state, err := f.deviceState(ctx)
		if err != nil {
			return err
		}
		return state.applied(fleet.VersionHash(labconfig.FleetDeviceServed()))
	}); err != nil {
		return err
	}
	return f.await(ctx, "the device's health report", limit, f.healthReported)
}

func (f *fleetHubStart) control(ctx context.Context, action string, _ map[string]string) error {
	switch action {
	case "stop-device":
		f.srv.mu.Lock()
		proc := f.srv.aux
		f.srv.aux = nil
		f.srv.mu.Unlock()
		if proc != nil {
			if err := proc.Close(); err != nil {
				return fmt.Errorf("stop managed device: %w", err)
			}
		}
		limit := webtesting.Bound(ctx, fleetDeviceTimeout)
		return f.await(ctx, "the hub to observe the device disconnect", limit, func(ctx context.Context) error {
			state, err := f.deviceState(ctx)
			if err != nil {
				return err
			}
			if state.Connected {
				return fmt.Errorf("%s is still connected", state.Name)
			}
			return nil
		})
	case "start-device":
		f.srv.mu.Lock()
		running := f.srv.aux != nil
		f.srv.mu.Unlock()
		if running {
			return errors.New("start-device: managed device is already running")
		}
		return f.launchAndAwaitDevice(ctx)
	case "push-config":
		return f.importConfig(ctx, f.hubDir, zeTestEnv(nil, fleetConfigDirEnv+f.hubDir), "client-"+labconfig.FleetDeviceName+".conf", labconfig.FleetDeviceServedUpdated())
	case "push-rejected-config":
		return f.importConfig(ctx, f.hubDir, zeTestEnv(nil, fleetConfigDirEnv+f.hubDir), "client-"+labconfig.FleetDeviceName+".conf", labconfig.FleetDeviceServedInvalid())
	case "push-relay-config":
		served := labconfig.FleetDeviceServedWithRelay()
		if err := f.importConfig(ctx, f.hubDir, f.operator, "client-"+labconfig.FleetDeviceName+".conf", served); err != nil {
			return err
		}
		limit := webtesting.Bound(ctx, fleetDeviceTimeout)
		wantHash := fleet.VersionHash(served)
		return f.await(ctx, "the device to apply the relay configuration", limit, func(ctx context.Context) error {
			state, err := f.deviceState(ctx)
			if err != nil {
				return err
			}
			return state.applied(wantHash)
		})
	default:
		return fmt.Errorf("unknown fleet-hub control action %q", action)
	}
}

// provision runs ze init on dir with answers, one line each.
func (f *fleetHubStart) provision(ctx context.Context, dir string, env, answers []string, flags ...string) error {
	if err := os.Mkdir(dir, 0o700); err != nil {
		return err
	}
	_, err := f.runZe(ctx, dir, env, strings.Join(answers, "\n")+"\n", append([]string{"init"}, flags...)...)
	return err
}

// importConfig gives the stopped daemon of dir body as the configuration name.
func (f *fleetHubStart) importConfig(ctx context.Context, dir string, env []string, name string, body []byte) error {
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, body, 0o600); err != nil {
		return err
	}
	_, err := f.runZe(ctx, dir, env, "", "data", "--path", filepath.Join(dir, "database"), "import", path)
	return err
}

// runZe runs one ze command to its end and answers its standard output.
func (f *fleetHubStart) runZe(ctx context.Context, dir string, env []string, stdin string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, f.zeBin, args...) //nolint:gosec // test binary path
	cmd.Dir = dir
	cmd.Env = env
	cmd.Stdin = strings.NewReader(stdin)
	cmd.WaitDelay = 2 * time.Second
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			// The end of the case killed the command: "signal: killed" alone
			// would read as a crash of ze.
			err = fmt.Errorf("%w: %w", context.Cause(ctx), err)
		}
		return "", fmt.Errorf("ze %s: %w\n%s%s", strings.Join(args, " "), err, stdout.String(), stderr.String())
	}
	return stdout.String(), nil
}

// launch starts one daemon. The caller MUST store the process in srv at once,
// so that srv.stop reaps it.
func (f *fleetHubStart) launch(ctx context.Context, dir string, env []string, log *serverTail, args []string) (*runner.ServerProcess, error) {
	cmd := exec.CommandContext(ctx, f.zeBin, args...) //nolint:gosec // test binary path
	cmd.Dir = dir
	cmd.Env = env
	cmd.Stdout = log
	cmd.Stderr = log
	return runner.StartServerProcess(cmd)
}

// await asks reached until it answers nil, at most limit long. reached answers
// why the state is not there yet. A daemon that exited ends the wait at once:
// nothing it would have done can still happen. The end of ctx kills the daemons
// too, so it is judged first: an exit it caused is never reported as one.
func (f *fleetHubStart) await(ctx context.Context, what string, limit time.Duration, reached func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	var deviceDone <-chan struct{} // nil, which never answers, before the device runs
	f.srv.mu.Lock()
	aux := f.srv.aux
	f.srv.mu.Unlock()
	if aux != nil {
		deviceDone = aux.Done()
	}
	var last error
	expired := func() error {
		return fmt.Errorf("waited for %s: %w; the last answer was: %w", what, context.Cause(ctx), last)
	}
	exited := func(daemon string) error {
		if ctx.Err() != nil {
			return expired()
		}
		return fmt.Errorf("%s exited while the harness waited for %s: %w", daemon, what, last)
	}
	for {
		err := reached(ctx)
		if err == nil {
			return nil
		}
		// A question the deadline cut short says nothing about the state.
		if last == nil || ctx.Err() == nil {
			last = err
		}
		timer := time.NewTimer(fleetHubPollDelay)
		select {
		case <-f.srv.cmd.Done():
			timer.Stop()
			return exited("the hub")
		case <-deviceDone:
			timer.Stop()
			return exited("the managed device")
		case <-ctx.Done():
			timer.Stop()
			return expired()
		case <-timer.C:
		}
	}
}

// fleetDeviceState is what the start reads of `show fleet device`.
type fleetDeviceState struct {
	Name       string `json:"name"`
	Connected  bool   `json:"connected"`
	AckResult  string `json:"ack-result"`
	AckVersion string `json:"ack-version"`
}

// applied answers nil when the connected device acknowledged version.
func (s fleetDeviceState) applied(version string) error {
	if !s.Connected {
		return fmt.Errorf("%s is not connected", s.Name)
	}
	if s.AckResult != "applied" {
		return fmt.Errorf("%s acknowledged %q, not applied", s.Name, s.AckResult)
	}
	if s.AckVersion != version {
		return fmt.Errorf("%s applied version %s, and the hub serves %s", s.Name, s.AckVersion, version)
	}
	return nil
}

func (f *fleetHubStart) deviceState(ctx context.Context) (fleetDeviceState, error) {
	var state fleetDeviceState
	if err := f.ask(ctx, fleetDeviceQuery, &state); err != nil {
		return state, err
	}
	if state.Name != labconfig.FleetDeviceName {
		return state, fmt.Errorf("%s answered for the device %q", fleetDeviceQuery, state.Name)
	}
	return state, nil
}

// healthReported answers nil when the hub holds a health report of the
// connected device. The command answers a list, with one row for one name.
func (f *fleetHubStart) healthReported(ctx context.Context) error {
	var health struct {
		Data []struct {
			Name      string `json:"name"`
			Connected bool   `json:"connected"`
			Reported  bool   `json:"reported"`
		} `json:"data"`
	}
	if err := f.ask(ctx, fleetHealthQuery, &health); err != nil {
		return err
	}
	if len(health.Data) != 1 {
		return fmt.Errorf("%s answered %d rows, want 1", fleetHealthQuery, len(health.Data))
	}
	row := health.Data[0]
	if row.Name != labconfig.FleetDeviceName {
		return fmt.Errorf("%s answered for the device %q", fleetHealthQuery, row.Name)
	}
	if !row.Connected {
		return fmt.Errorf("%s is not connected", row.Name)
	}
	if !row.Reported {
		return fmt.Errorf("%s has reported no health", row.Name)
	}
	return nil
}

// ask sends command to the running hub over its SSH and decodes the JSON
// document of the answer.
func (f *fleetHubStart) ask(ctx context.Context, command string, into any) error {
	answer, err := f.runZe(ctx, f.hubDir, f.operator, "", "cli", "-c", command)
	if err != nil {
		return err
	}
	if err := json.Unmarshal([]byte(answer), into); err != nil {
		return fmt.Errorf("%s: %w: %s", command, err, answer)
	}
	return nil
}
