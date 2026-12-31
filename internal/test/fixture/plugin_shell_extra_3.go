// Design: docs/architecture/testing/ci-format.md -- dynamic peer, graceful-restart marker, and mgmt-guard functional fixtures

package fixture

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/ze-software/ze/internal/component/cli/sshclient"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func init() {
	Register("plugin/dynamic-peer-negotiates-configured-families-trigger", delayedDaemonStopExtra3(5*time.Second))
	Register("plugin/gr-marker-expired-create", writeGRMarkerExtra3(1_000_000_000))
	Register("plugin/gr-marker-restart-create", writeGRMarkerExtra3(4_070_910_976))
	Register("plugin/mgmt-guard-web-dormant-insecure-warns-probe", webListenerProbeExtra3)
	Register("plugin/mgmt-guard-web-env-started-address-binds-probe", webListenerProbeExtra3)
	Register("plugin/peer-local-port-listener-trigger", delayedDaemonStopExtra3(3*time.Second))
	Register("plugin/peer-port-listener-direct-route-trigger", delayedDaemonStopExtra3(3*time.Second))
	Register("plugin/plugin-cli-debug", pluginCLIDebugExtra3)
	Register("plugin/rbac-ssh-only-enforced", rbacSSHOnlyExtra3)
	Register("plugin/ssh-cli-status-error-exit-code", sshCLIStatusExtra3)
	Register("plugin/ssh-pubkey-auth-setup", sshPubkeySetupExtra3)
	Register("plugin/ssh-pubkey-auth", sshPubkeyAuthExtra3)
}

func delayedDaemonStopExtra3(delay time.Duration) Driver {
	return func(ctx context.Context, _ []string) error {
		for _, name := range []string{fileDaemonPID, fileDaemonReady} {
			if !Poll(ctx, 300, 100*time.Millisecond, func() bool {
				_, err := os.Stat(name)
				return err == nil
			}) {
				if ctx.Err() != nil {
					return nil
				}
				return fmt.Errorf("wait for %s", name)
			}
		}
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return nil
		case <-timer.C:
		}
		raw, err := os.ReadFile("daemon.pid")
		if err != nil {
			return fmt.Errorf("read daemon pid: %w", err)
		}
		pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
		if err != nil {
			return fmt.Errorf("parse daemon pid: %w", err)
		}
		if err := syscall.Kill(pid, syscall.SIGTERM); err != nil {
			return fmt.Errorf("stop daemon %d: %w", pid, err)
		}
		return nil
	}
}

func writeGRMarkerExtra3(timestamp int64) Driver {
	return func(_ context.Context, _ []string) error {
		store, err := createDaemonStore(os.Environ(), ".")
		if err != nil {
			return fmt.Errorf("create marker store: %w", err)
		}
		defer store.Close() //nolint:errcheck // fixture cleanup
		owner, err := storage.RestartMarkerFor(store)
		if err != nil {
			return err
		}
		if err := owner.ReserveRestartMarker(); err != nil {
			return err
		}
		// The window of the default table ends at timestamp. No routes are retained.
		routesFailure, err := owner.PrepareRestartMarkerTables(time.Unix(timestamp-1, 0),
			map[uint32]uint32{networkinstance.DefaultTableID: 1}, nil, "")
		return errors.Join(err, routesFailure)
	}
}

func fixturePortExtra3(args []string) (string, error) {
	if len(args) != 1 {
		return "", fmt.Errorf("expected one port argument, got %d", len(args))
	}
	if _, err := strconv.ParseUint(args[0], 10, 16); err != nil {
		return "", fmt.Errorf("invalid port %q: %w", args[0], err)
	}
	return args[0], nil
}

func waitExtra3(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func environmentExtra3(overrides map[string]string) []string {
	environment := make([]string, 0, len(os.Environ())+len(overrides))
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if _, replaced := overrides[key]; !replaced {
			environment = append(environment, entry)
		}
	}
	for key, value := range overrides {
		environment = append(environment, key+"="+value)
	}
	return environment
}

func webListenerProbeExtra3(ctx context.Context, args []string) error {
	port, err := fixturePortExtra3(args)
	if err != nil {
		return err
	}
	address := net.JoinHostPort("127.0.0.1", port)
	var lastErr error
	if !Poll(ctx, 120, 250*time.Millisecond, func() bool {
		conn, dialErr := (&net.Dialer{Timeout: 250 * time.Millisecond}).DialContext(ctx, "tcp", address)
		lastErr = dialErr
		if dialErr == nil {
			_ = conn.Close()
			return true
		}
		return false
	}) {
		return fmt.Errorf("web server never listened on %s: %w", address, lastErr)
	}
	return nil
}

func passwordCredentialsExtra3(port, username, password string) sshclient.Credentials {
	return sshclient.Credentials{Host: addrLoopback, Port: port, Username: username, Auth: password}
}

func waitSSHCommandExtra3(ctx context.Context, creds sshclient.Credentials, command string) (string, error) {
	var output string
	var lastErr error
	if !Poll(ctx, 75, 200*time.Millisecond, func() bool {
		output, lastErr = sshclient.ExecCommand(creds, command)
		return lastErr == nil
	}) {
		return "", fmt.Errorf("SSH command %q never succeeded: %w", command, lastErr)
	}
	return output, nil
}

func rawPasswordSSHCommandExtra3(port, username, password, command string) (string, error) {
	config := &ssh.ClientConfig{
		User:            username,
		Auth:            []ssh.AuthMethod{ssh.Password(password)},
		HostKeyCallback: ssh.InsecureIgnoreHostKey(), //nolint:gosec // isolated loopback fixture
		Timeout:         2 * time.Second,
	}
	client, err := ssh.Dial("tcp", net.JoinHostPort("127.0.0.1", port), config)
	if err != nil {
		return "", fmt.Errorf("connect SSH: %w", err)
	}
	defer client.Close() //nolint:errcheck // fixture cleanup
	session, err := client.NewSession()
	if err != nil {
		return "", fmt.Errorf("create SSH session: %w", err)
	}
	defer session.Close() //nolint:errcheck // fixture cleanup
	var stdout, stderr bytes.Buffer
	session.Stdout = &stdout
	session.Stderr = &stderr
	runErr := session.Run(command)
	return stdout.String() + stderr.String(), runErr
}

func rbacSSHOnlyExtra3(ctx context.Context, args []string) error {
	port, err := fixturePortExtra3(args)
	if err != nil {
		return err
	}
	creds := passwordCredentialsExtra3(port, "noc", "noc-secret")
	output, err := waitSSHCommandExtra3(ctx, creds, "show version")
	if err != nil {
		return fmt.Errorf("show version should be allowed: %w", err)
	}
	fmt.Fprintf(os.Stderr, "OK: 'show version' allowed: %s\n", output)

	// The bare prefix names no target, so it is refused as incomplete and
	// the refusal names the explicit form; only `all` reaches every interface.
	bare, err := rawPasswordSSHCommandExtra3(port, "noc", "noc-secret", "clear interface counters")
	if err == nil {
		return errors.New("'clear interface counters' must be refused: it names no target")
	}
	if !strings.Contains(bare, "is not a whole command") {
		return fmt.Errorf("bare clear interface counters must be refused naming clear interface counters all: %s", bare)
	}
	if !strings.Contains(bare, "clear interface counters all") {
		return fmt.Errorf("bare clear interface counters must be refused naming clear interface counters all: %s", bare)
	}
	fmt.Fprintln(os.Stderr, "OK: bare clear interface counters refused, names clear interface counters all")

	message, err := rawPasswordSSHCommandExtra3(port, "noc", "noc-secret", "clear interface counters all")
	if err == nil {
		return errors.New("'clear interface counters all' must be refused")
	}
	fmt.Fprintf(os.Stderr, "DENIED-OUTPUT: %s\n", message)
	if !strings.Contains(message, "command restricted by access control") {
		return fmt.Errorf("refusal must name access control: %s", message)
	}
	fmt.Fprintln(os.Stderr, "OK: refusal names access control")
	if strings.Contains(message, "error: error:") {
		return fmt.Errorf("doubled error prefix in: %s", message)
	}
	if !strings.Contains(message, "error: command restricted by access control") {
		return fmt.Errorf("refusal did not carry one error prefix: %s", message)
	}
	fmt.Fprintln(os.Stderr, "OK: single error prefix")

	message, err = rawPasswordSSHCommandExtra3(port, "noc", "noc-secret", "show no-such-command-anywhere")
	if err == nil {
		return errors.New("nonexistent command unexpectedly succeeded")
	}
	if !strings.Contains(message, "unknown command") {
		return fmt.Errorf("nonexistent command did not report unknown command: %s", message)
	}
	fmt.Fprintln(os.Stderr, "OK: nonexistent command reports unknown command")
	return nil
}

func sshCLIStatusExtra3(ctx context.Context, args []string) error {
	port, err := fixturePortExtra3(args)
	if err != nil {
		return err
	}
	configDir, err := os.MkdirTemp("", "ssh-cli-status-extra-3-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(configDir) //nolint:errcheck // fixture cleanup

	// The client reaches the fixture port through the ze.ssh.* overrides
	// rather than `ze init`. Init creates and fills a store, measured at 36
	// fsyncs and 6-10s on a loaded disk, and none of it is the subject here:
	// the subject is the exit code of `ze cli -c`.
	run := func(commandText string) (string, error) {
		command := exec.CommandContext(ctx, "ze", "cli", "-c", commandText) //nolint:gosec // the fixture chooses the program and its arguments
		command.Env = environmentExtra3(map[string]string{
			envConfigDir:   configDir,
			envSSHHost:     addrLoopback,
			envSSHPort:     port,
			envSSHUsername: valueTestUser,
			envSSHPassword: valueTestPassword,
		})
		output, commandErr := command.CombinedOutput()
		return strings.TrimSpace(string(output)), commandErr
	}

	// A daemon that is not listening yet also makes `ze cli` exit non-zero,
	// so the StatusError check below would pass without reaching the
	// handler. The success path is the readiness barrier, and the failure
	// check then asserts the handler's own message.
	var output string
	var runErr error
	if !Poll(ctx, WaitAttempts(70, 250*time.Millisecond, 60), 250*time.Millisecond, func() bool {
		output, runErr = run("show version")
		return runErr == nil
	}) {
		return fmt.Errorf("show version should exit 0: %w\n%s", runErr, output)
	}
	fmt.Fprintln(os.Stderr, "OK: 'show version' exited 0 as expected")
	output, runErr = run("request as112 healthcheck")
	if runErr == nil {
		return fmt.Errorf("request as112 healthcheck exited 0 for StatusError: %s", output)
	}
	if !strings.Contains(output, "as112 healthcheck:") {
		return fmt.Errorf("request as112 healthcheck failed before the handler answered: %w\n%s", runErr, output)
	}
	fmt.Fprintln(os.Stderr, "OK: 'request as112 healthcheck' exited non-zero as expected (Status:StatusError mapped to exit code)")
	fmt.Fprintln(os.Stderr, "OK: all ssh-cli-status-error-exit-code tests passed")
	return nil
}

func pluginCLIDebugExtra3(ctx context.Context, args []string) error {
	port, err := fixturePortExtra3(args)
	if err != nil {
		return err
	}
	creds := passwordCredentialsExtra3(port, "admin", "testpass")
	if err := waitExtra3(ctx, time.Second); err != nil {
		return err
	}
	var session *sshclient.ProtocolSession
	var lastErr error
	if !Poll(ctx, 75, 200*time.Millisecond, func() bool {
		session, lastErr = sshclient.OpenProtocolSession(creds, "plugin protocol")
		return lastErr == nil
	}) {
		return fmt.Errorf("open plugin protocol SSH session: %w", lastErr)
	}
	defer session.Close() //nolint:errcheck // fixture cleanup

	plugin := sdk.NewWithIO("bgp-cli-debug", io.NopCloser(session.Stdout), session.Stdin)
	defer plugin.Close() //nolint:errcheck // fixture cleanup
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	result := make(chan error, 1)
	plugin.OnStarted(func(_ context.Context) error {
		go func() {
			defer cancel()
			_, commands, commandErr := plugin.DispatchCommand(runCtx, "system command list")
			if commandErr != nil {
				result <- fmt.Errorf("dispatch system command list: %w", commandErr)
				return
			}
			if !strings.Contains(string(commands), `"commands"`) {
				result <- fmt.Errorf("system command list omitted commands: %s", commands)
				return
			}
			_, help, helpErr := plugin.DispatchCommand(runCtx, "help")
			if helpErr != nil {
				result <- fmt.Errorf("dispatch help: %w", helpErr)
				return
			}
			if !strings.Contains(string(help), "system command list") {
				result <- fmt.Errorf("help omitted system command list: %s", help)
				return
			}
			fmt.Fprintln(os.Stderr, "OK: handshake completed")
			fmt.Fprintln(os.Stderr, "OK: dispatch-command returned command data")
			fmt.Fprintln(os.Stderr, "OK: help command returned command descriptions")
			fmt.Fprintln(os.Stderr, "OK: plugin debug shell test passed")
			result <- nil
		}()
		return nil
	})
	// Like the shell, the session declares no send. runObserver would declare the
	// sends of a managed plugin, which the daemon refuses to a person.
	runErr := plugin.Run(runCtx, &sdk.Registration{})
	select {
	case scenarioErr := <-result:
		if scenarioErr != nil {
			return scenarioErr
		}
		if runErr != nil && runCtx.Err() == nil {
			return runErr
		}
		return pluginCLIShellExtra3(ctx, port)
	default:
		if runErr == nil {
			return errors.New("plugin protocol ended before the handshake scenario ran")
		}
		return runErr
	}
}

// pluginCLIShellExtra3 runs "ze bgp plugin cli" itself, as an administrator types
// in it: a command that answers data, then an event subscription, which the
// session refuses with the command that shows events.
func pluginCLIShellExtra3(ctx context.Context, port string) error {
	environment := overrideEnv04(os.Environ(),
		"ZE_SSH_HOST="+addrLoopback, "ZE_SSH_PORT="+port, "ZE_SSH_PASSWORD=testpass", "NO_COLOR=1")
	typed := strings.NewReader("system command list\nrequest subscribe bgp event update\nbye\n")
	output, err := runCommandProcess04(ctx, environment, typed, "bgp", "plugin", "cli", "--name", "shell-test", "--user", "admin")
	if err != nil {
		return fmt.Errorf("run the plugin debug shell: %w", err)
	}
	for _, want := range []string{
		`"commands"`,
		`user "admin" may not subscribe to events in a plugin debug session`,
		`fix: ze cli -c "monitor event"`,
		"goodbye",
	} {
		if !strings.Contains(output, want) {
			return fmt.Errorf("the plugin debug shell did not write %q: %s", want, output)
		}
	}
	fmt.Fprintln(os.Stderr, "OK: the plugin debug shell ran a command and refused a subscription")
	return nil
}

const sshPubkeyConfigExtra3 = `bgp {
	router-id 203.0.113.253;
	peer peer1 {
		connection { remote { ip 127.0.0.1 } local { ip 127.0.0.1; accept false } }
		session { asn { local 65533; remote 65533 } }
	}
}
system {
	authentication {
		user keyuser {
			password "$2a$04$UlwuiuH82Unfsq.XEMPGJeDkXwbm3KW.nvVaVXOd/JeFK8VjMjrQO"
			profile admin
			public-keys testkey { type ssh-ed25519; key %s }
		}
	}
	authorization {
		profile admin { run { default-action allow; } edit { default-action allow; } }
	}
}
environment { ssh { enabled true; server main { ip 127.0.0.1; port %s } } }
`

func sshPubkeySetupExtra3(_ context.Context, args []string) error {
	port, err := fixturePortExtra3(args)
	if err != nil {
		return err
	}
	_, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return fmt.Errorf("generate ed25519 key: %w", err)
	}
	signer, err := ssh.NewSignerFromKey(privateKey)
	if err != nil {
		return fmt.Errorf("create SSH signer: %w", err)
	}
	block, err := ssh.MarshalPrivateKey(privateKey, "fixture")
	if err != nil {
		return fmt.Errorf("marshal private key: %w", err)
	}
	if err := os.WriteFile("ssh-pubkey-testkey", pem.EncodeToMemory(block), 0o600); err != nil {
		return fmt.Errorf("write private key: %w", err)
	}
	fields := strings.Fields(string(ssh.MarshalAuthorizedKey(signer.PublicKey())))
	if len(fields) < 2 {
		return errors.New("marshal public key returned no key data")
	}
	config := fmt.Sprintf(sshPubkeyConfigExtra3, fields[1], port)
	if err := os.WriteFile("ssh-pubkey.conf", []byte(config), 0o600); err != nil {
		return fmt.Errorf("write SSH pubkey config: %w", err)
	}
	return nil
}

func dialPublicKeyExtra3(ctx context.Context, port, username string, signer ssh.Signer) (*ssh.Client, error) {
	config := &ssh.ClientConfig{
		User:            username,
		Auth:            []ssh.AuthMethod{ssh.PublicKeys(signer)},
		HostKeyCallback: ssh.InsecureIgnoreHostKey(), //nolint:gosec // isolated loopback fixture
		Timeout:         2 * time.Second,
	}
	var client *ssh.Client
	var lastErr error
	if !Poll(ctx, 75, 200*time.Millisecond, func() bool {
		client, lastErr = ssh.Dial("tcp", net.JoinHostPort("127.0.0.1", port), config)
		return lastErr == nil
	}) {
		return nil, lastErr
	}
	return client, nil
}

func sshPubkeyAuthExtra3(ctx context.Context, args []string) error {
	port, err := fixturePortExtra3(args)
	if err != nil {
		return err
	}
	raw, err := os.ReadFile("ssh-pubkey-testkey")
	if err != nil {
		return fmt.Errorf("read private key: %w", err)
	}
	signer, err := ssh.ParsePrivateKey(raw)
	if err != nil {
		return fmt.Errorf("parse private key: %w", err)
	}
	if err := waitExtra3(ctx, 500*time.Millisecond); err != nil {
		return err
	}
	client, err := dialPublicKeyExtra3(ctx, port, "keyuser", signer)
	if err != nil {
		return fmt.Errorf("matching public key did not authenticate: %w", err)
	}
	session, err := client.NewSession()
	if err != nil {
		_ = client.Close()
		return fmt.Errorf("create matching-key session: %w", err)
	}
	_, commandErr := session.CombinedOutput("show bgp peer")
	_ = session.Close()
	_ = client.Close()
	if commandErr != nil {
		return fmt.Errorf("matching-key command failed: %w", commandErr)
	}
	fmt.Fprintln(os.Stderr, "OK: public key authentication succeeded")

	_, wrongPrivate, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return fmt.Errorf("generate wrong key: %w", err)
	}
	wrongSigner, err := ssh.NewSignerFromKey(wrongPrivate)
	if err != nil {
		return fmt.Errorf("create wrong signer: %w", err)
	}
	wrongConfig := &ssh.ClientConfig{
		User:            "keyuser",
		Auth:            []ssh.AuthMethod{ssh.PublicKeys(wrongSigner)},
		HostKeyCallback: ssh.InsecureIgnoreHostKey(), //nolint:gosec // isolated loopback fixture
		Timeout:         2 * time.Second,
	}
	wrong, err := ssh.Dial("tcp", net.JoinHostPort("127.0.0.1", port), wrongConfig)
	if err == nil {
		_ = wrong.Close()
		return errors.New("wrong public key authenticated")
	}
	fmt.Fprintln(os.Stderr, "OK: wrong key rejected")
	fmt.Fprintln(os.Stderr, "OK: all SSH public key auth tests passed")
	return nil
}
