// Design: docs/architecture/aaa-tacacs.md -- AAA RADIUS and authentication functional fixture registration
// Detail: plugin_shell_extra_1_daemon.go -- the waits for the start and the end of an extra1Daemon

package fixture

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/component/cli/sshclient"
)

const (
	extra1AdminHash    = `$2a$04$UlwuiuH82Unfsq.XEMPGJeDkXwbm3KW.nvVaVXOd/JeFK8VjMjrQO`
	extra1OperatorHash = `$2a$04$MdupNBXL8iUHgRUDfsFl0ue/.FEH3db8U.LPd/XtMhiBmd4MoRM0m`
)

// extra1Daemon is a daemon in a process group of its own. newExtra1Daemon makes it.
// NOT safe for concurrent use.
type extra1Daemon struct {
	command *exec.Cmd
	ended   chan struct{} // closed when the process was waited for
	log     *os.File
	logPath string
	cached  string
	cleanup func()
}

func init() {
	Register("plugin/aaa-radius-admin", extra1RadiusAdmin)
	Register("plugin/aaa-radius-chap", extra1RadiusChap)
	Register("plugin/aaa-radius-eap", extra1RadiusEap)
	Register("plugin/aaa-radius-fallback", extra1RadiusFallback)
	Register("plugin/aaa-radius-unsigned-accept-legacy", extra1RadiusUnsignedAcceptLegacy)
	Register("plugin/aaa-radius-unsigned-accept-refused", extra1RadiusUnsignedAcceptRefused)
	Register("plugin/answer-unknown-command", extra1AnswerUnknownCommand)
	Register("plugin/as112-probe-anycast-not-loopback", extra1AS112ProbeAnycast)
	Register("plugin/as112-probe-anycast-not-loopback-probe", extra1AS112UnreachableProbe)
	Register("plugin/audit-auth-fail", extra1AuditAuthFail)
	Register("plugin/audit-persistence", extra1AuditPersistence)
	Register("plugin/authz-allow", extra1AuthzAllow)
	Register("plugin/authz-default", extra1AuthzDefault)
	Register("plugin/authz-deny", extra1AuthzDeny)
	Register("plugin/authz-no-applicable-profile", extra1AuthzNoApplicableProfile)
}

func extra1Write(path, body string) error {
	return os.WriteFile(path, []byte(body), 0o600)
}

func extra1Wait(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func extra1Environment(overrides map[string]string) []string {
	return childEnvironment(os.Environ(), overrides)
}

func extra1StartDaemon(ctx context.Context, configPath, logPath string, environment map[string]string) (*extra1Daemon, error) {
	logFile, err := os.Create(logPath) //nolint:gosec // the path is the fixture's own scratch file
	if err != nil {
		return nil, err
	}
	command := exec.CommandContext(ctx, "ze", "start", configPath) //nolint:gosec // the fixture chooses the program and its arguments
	command.Env = extra1Environment(environment)
	command.Stdout = io.Discard
	command.Stderr = logFile
	command.Dir = filepath.Dir(configPath)
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := command.Start(); err != nil {
		_ = logFile.Close()
		return nil, err
	}
	return newExtra1Daemon(command, logFile, logPath), nil
}

func (daemon *extra1Daemon) stop() {
	if daemon == nil {
		return
	}
	if daemon.command != nil && daemon.command.Process != nil {
		_ = syscall.Kill(-daemon.command.Process.Pid, syscall.SIGTERM)
		select {
		case <-daemon.ended:
		case <-time.After(5 * time.Second):
			daemon.kill()
		}
		_ = daemon.log.Sync()
		contents, _ := os.ReadFile(daemon.logPath)
		daemon.cached = string(contents)
		_ = daemon.log.Close()
		daemon.command = nil
	}
	if daemon.cleanup != nil {
		daemon.cleanup()
		daemon.cleanup = nil
	}
}

func (daemon *extra1Daemon) contents() string {
	if daemon == nil {
		return ""
	}
	if daemon.command == nil {
		return daemon.cached
	}
	_ = daemon.log.Sync()
	contents, _ := os.ReadFile(daemon.logPath)
	return string(contents)
}

var extra1SSHAddress = regexp.MustCompile(`127\.0\.0\.1:(\d+)`)

// waitSSH answers the port of the SSH server once the log names it. It waits for a
// fifth of the test's budget, and for 10 seconds at least. An error says whether the
// daemon ended or still ran (awaitStart), and has the log.
func (daemon *extra1Daemon) waitSSH(ctx context.Context) (string, error) {
	const delay = 200 * time.Millisecond
	var port string
	err := daemon.awaitStart(ctx, max(50, WaitAttempts(20, delay, 50)), delay, "started its SSH server", func() bool {
		for line := range strings.SplitSeq(daemon.contents(), "\n") {
			if !strings.Contains(line, "SSH server listening") {
				continue
			}
			match := extra1SSHAddress.FindStringSubmatch(line)
			if len(match) == 2 {
				port = match[1]
				return true
			}
		}
		return false
	})
	if err != nil {
		return "", fmt.Errorf("SSH server did not start: %w\n%s", err, daemon.contents())
	}
	return port, nil
}

func extra1Credentials(port, username, password string) sshclient.Credentials {
	return sshclient.Credentials{Host: addrLoopback, Port: port, Username: username, Auth: password}
}

func extra1Command(port, username, password, command string) (string, error) {
	// le-ci-dispatch: dynamic -- each caller supplies and asserts its own literal command
	return sshclient.ExecCommand(extra1Credentials(port, username, password), command)
}

func extra1InitCLI(ctx context.Context, port string) (string, error) {
	configDir, err := os.MkdirTemp("", "plugin-shell-extra-1-cli-")
	if err != nil {
		return "", err
	}
	command := exec.CommandContext(ctx, "ze", "init")
	command.Env = extra1Environment(map[string]string{envConfigDir: configDir})
	command.Stdin = strings.NewReader(fmt.Sprintf("admin\ntestpass\n127.0.0.1\n%s\n", port))
	output, err := command.CombinedOutput()
	if err != nil {
		_ = os.RemoveAll(configDir)
		return "", fmt.Errorf("ze init: %w\n%s", err, output)
	}
	return configDir, nil
}

func extra1CLI(ctx context.Context, configDir, port, username, password, commandText string) (string, error) {
	arguments := []string{areaCLI, "--remote", net.JoinHostPort("127.0.0.1", port)}
	if username != "" {
		arguments = append(arguments, "--user", username)
	}
	arguments = append(arguments, "-c", commandText)
	command := exec.CommandContext(ctx, "ze", arguments...) //nolint:gosec // the fixture chooses the program and its arguments
	command.Env = extra1Environment(map[string]string{
		envConfigDir:   configDir,
		envSSHPassword: password,
	})
	output, err := command.CombinedOutput()
	return strings.TrimSpace(string(output)), err
}

func extra1TouchReady() error {
	return os.WriteFile("daemon.ready", nil, 0o600)
}

func extra1BGPPort() string {
	return strconv.Itoa(10000 + os.Getpid()%50000)
}

// extra1DaemonLog is the log file every daemon these fixtures start writes to.
const extra1DaemonLog = "daemon.log"

func extra1RunDaemon(ctx context.Context, configPath, config string, environment map[string]string) (*extra1Daemon, string, error) {
	workDir, err := os.MkdirTemp("", "plugin-shell-extra-1-daemon-")
	if err != nil {
		return nil, "", err
	}
	daemon, port, err := extra1RunDaemonIn(ctx, workDir, configPath, extra1DaemonLog, config, environment)
	if err != nil {
		_ = os.RemoveAll(workDir)
		return nil, "", err
	}
	daemon.cleanup = func() { _ = os.RemoveAll(workDir) }
	return daemon, port, nil
}

func extra1RunDaemonIn(ctx context.Context, workDir, configName, logName, config string, environment map[string]string) (*extra1Daemon, string, error) {
	configPath := filepath.Join(workDir, filepath.Base(configName))
	logPath := filepath.Join(workDir, filepath.Base(logName))
	if err := extra1Write(configPath, config); err != nil {
		return nil, "", err
	}
	if environment == nil {
		environment = make(map[string]string)
	}
	environment["ze_test_bgp_port"] = extra1BGPPort()
	daemon, err := extra1StartDaemon(ctx, configPath, logPath, environment)
	if err != nil {
		return nil, "", err
	}
	port, err := daemon.waitSSH(ctx)
	if err != nil {
		daemon.stop()
		return nil, "", err
	}
	return daemon, port, nil
}

func extra1RequireCommand(port, username, password, command string) error {
	if _, err := extra1Command(port, username, password, command); err != nil {
		return fmt.Errorf("%s: %w", command, err)
	}
	return nil
}

func extra1ContainsBoth(output, first, second string) bool {
	return strings.Contains(output, first) && strings.Contains(output, second)
}

type extra1RadiusMock struct {
	command *exec.Cmd
	cancel  context.CancelFunc
	work    string
}

// extra1StartRadiusMock starts `le mock radius` with the fixture's key and
// admin user. mockFlags are appended to its command line, so a fixture can run
// the mock as a legacy server (`--sign-responses=false`).
func extra1StartRadiusMock(ctx context.Context, mockFlags ...string) (*extra1RadiusMock, string, error) {
	executable, err := os.Executable()
	if err != nil {
		return nil, "", err
	}
	work, err := os.MkdirTemp("", "ze-radius-admin-")
	if err != nil {
		return nil, "", err
	}
	logPath := filepath.Join(work, "mock.log")
	addrPath := filepath.Join(work, "mock.addr")
	mockLog, err := os.Create(logPath) //nolint:gosec // the path is the fixture's own scratch file
	if err != nil {
		_ = os.RemoveAll(work)
		return nil, "", err
	}
	mockCtx, cancel := context.WithCancel(ctx)
	mockArgs := append([]string{"mock", mockRadius, "--port", "0", "--key", "ze-mock-key", "--user", "admin:testpass:admin", "--addr-file", addrPath}, mockFlags...)
	command := exec.CommandContext(mockCtx, executable, mockArgs...) //nolint:gosec // the fixture chooses the program and its arguments
	command.Stdout = io.Discard
	command.Stderr = mockLog
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := command.Start(); err != nil {
		cancel()
		_ = mockLog.Close()
		_ = os.RemoveAll(work)
		return nil, "", err
	}
	_ = mockLog.Close()
	mock := &extra1RadiusMock{command: command, cancel: cancel, work: work}
	var address string
	if !Poll(ctx, 30, 100*time.Millisecond, func() bool {
		contents, err := os.ReadFile(addrPath) //nolint:gosec // the path is the fixture's own scratch file
		if err != nil {
			return false
		}
		address = strings.TrimSpace(string(contents))
		return address != ""
	}) {
		logContents, _ := os.ReadFile(logPath) //nolint:gosec // the path is the fixture's own scratch file
		extra1StopRadiusMock(mock)
		return nil, "", fmt.Errorf("RADIUS mock did not report address: %s", logContents)
	}
	return mock, address, nil
}

// contents returns what the RADIUS mock has logged so far, so a fixture can
// assert on the credential the server actually read.
func (m *extra1RadiusMock) contents() (string, error) {
	body, err := os.ReadFile(filepath.Join(m.work, "mock.log")) //nolint:gosec // the path is the fixture's own scratch file
	if err != nil {
		return "", fmt.Errorf("the log of the RADIUS mock: %w", err)
	}
	return string(body), nil
}

// report returns the log for a failure message, or why it cannot be read.
func (m *extra1RadiusMock) report() string {
	contents, err := m.contents()
	if err != nil {
		return err.Error()
	}
	return contents
}

func extra1StopRadiusMock(mock *extra1RadiusMock) {
	if mock == nil {
		return
	}
	mock.cancel()
	if mock.command != nil {
		_ = mock.command.Wait()
	}
	_ = os.RemoveAll(mock.work)
}
