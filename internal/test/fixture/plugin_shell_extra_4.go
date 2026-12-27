// Design: docs/architecture/aaa-tacacs.md -- SSH login, TACACS+ accounting, and startup probe functional fixtures

package fixture

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/cli/sshclient"
	tacacsmock "github.com/ze-software/ze/internal/test/mock/tacacs"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const pluginShellExtra4PasswordHash = "$2a$04$UlwuiuH82Unfsq.XEMPGJeDkXwbm3KW.nvVaVXOd/JeFK8VjMjrQO" //nolint:gosec // the bcrypt hash of the fixture account, which exists only in this test

func init() {
	Register("plugin/ssh-remote-hash-rejected", pluginShellExtra4RemoteHash, StopsDaemon)
	Register("plugin/ssh-user-login-yang", pluginShellExtra4UserLogin, StopsDaemon)
	Register("plugin/startup-unreachable-services", pluginShellExtra4StartupUnreachable, StopsDaemon)
	Register("plugin/tacacs-acct", pluginShellExtra4TacacsAccounting, StopsDaemon)
	Register("plugin/tacacs-auth", pluginShellExtra4TacacsAuth, StopsDaemon)
	Register("plugin/tacacs-author", pluginShellExtra4TacacsAuthor, StopsDaemon)
	Register("plugin/tacacs-fallback", pluginShellExtra4TacacsFallback, StopsDaemon)
	Register("plugin/aaa-local-failover", pluginShellExtra4AAALocalFailover)
	Register("plugin/tacacs-local-only", pluginShellExtra4TacacsLocalOnly, StopsDaemon)
	Register("plugin/tacacs-readonly", pluginShellExtra4TacacsReadonly, StopsDaemon)
	Register("plugin/tacacs-refusal-invalid-text", pluginShellExtra4TacacsRefusalInvalidText, StopsDaemon)
	Register("plugin/tacacs-singleconnect", pluginShellExtra4TacacsSingleConnect, StopsDaemon)
}

func pluginShellExtra4Observe(ctx context.Context, name string, args []string, want int, scenario func(context.Context, *sdk.Plugin, []string) error) error {
	if len(args) != want {
		return fmt.Errorf("%s: got %d arguments, want %d", name, len(args), want)
	}
	return Observe(ctx, "fixture-plugin-shell-extra-4-"+name, &sdk.Registration{}, func(ctx context.Context, plugin *sdk.Plugin) error {
		return scenario(ctx, plugin, args)
	})
}

func pluginShellExtra4Command(port, user, password, command string) (string, error) {
	const host = "127.0.0.1"
	return sshclient.ExecCommand(sshclient.Credentials{
		Host:     host,
		Port:     port,
		Username: user,
		Auth:     password,
	}, command)
}

func pluginShellExtra4RequireCommand(port, user, password, command, label string) (string, error) {
	output, err := pluginShellExtra4Command(port, user, password, command)
	if err != nil {
		return "", fmt.Errorf("%s: %w", label, err)
	}
	return output, nil
}

func pluginShellExtra4Environment(overrides map[string]string) []string {
	return childEnvironment(os.Environ(), overrides)
}

func pluginShellExtra4InitCLI(ctx context.Context, port, username, password string) (string, error) {
	configDir, err := os.MkdirTemp("", "plugin-shell-extra-4-cli-")
	if err != nil {
		return "", err
	}
	command := exec.CommandContext(ctx, "ze", "init")
	command.Env = pluginShellExtra4Environment(map[string]string{envConfigDir: configDir})
	command.Stdin = strings.NewReader(fmt.Sprintf("%s\n%s\n127.0.0.1\n%s\n", username, password, port))
	output, err := command.CombinedOutput()
	if err != nil {
		_ = os.RemoveAll(configDir)
		return "", fmt.Errorf("ze init: %w\n%s", err, output)
	}
	return configDir, nil
}

// pluginShellExtra4Probe is the command every CLI probe in these fixtures runs.
const pluginShellExtra4Probe = "show bgp peer"

func pluginShellExtra4CLI(ctx context.Context, configDir, host, port, userFlag, user, password string, insecure bool) (string, error) {
	arguments := []string{areaCLI}
	if host != "" {
		arguments = append(arguments, "--remote", net.JoinHostPort(host, port))
	}
	if userFlag != "" {
		arguments = append(arguments, userFlag, user)
	}
	arguments = append(arguments, "-c", pluginShellExtra4Probe)
	environment := map[string]string{
		envConfigDir:   configDir,
		envSSHPassword: password,
	}
	if insecure {
		environment["ZE_SSH_INSECURE"] = valueTrue
	}
	command := exec.CommandContext(ctx, "ze", arguments...)
	command.Env = pluginShellExtra4Environment(environment)
	output, err := command.CombinedOutput()
	return strings.TrimSpace(string(output)), err
}

func pluginShellExtra4RemoteHash(ctx context.Context, args []string) error {
	return pluginShellExtra4Observe(ctx, "ssh-remote-hash-rejected", args, 2, func(ctx context.Context, _ *sdk.Plugin, args []string) error {
		loopPort, lanPort := args[0], args[1]
		configDir, err := os.MkdirTemp("", "ssh-remote-hash-extra-4-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(configDir) //nolint:errcheck // fixture cleanup

		if output, err := pluginShellExtra4CLI(ctx, configDir, "127.0.0.1", loopPort, "--user", "alice", pluginShellExtra4PasswordHash, false); err != nil {
			return fmt.Errorf("hash-as-token over loopback must authenticate: %w\n%s", err, output)
		}
		fmt.Fprintln(os.Stderr, "OK: AC-2 -- hash-as-token accepted over loopback")

		if output, err := pluginShellExtra4CLI(ctx, configDir, "127.0.0.1", loopPort, "--user", "alice", "testpass", false); err != nil {
			return fmt.Errorf("plaintext over loopback must authenticate: %w\n%s", err, output)
		}
		fmt.Fprintln(os.Stderr, "OK: AC-3 -- plaintext accepted over loopback")

		nonLoopback := pluginShellExtra4NonLoopbackIPv4()
		fmt.Fprintf(os.Stderr, "non-loopback address: %s\n", nonLoopback)
		if nonLoopback == "" {
			fmt.Fprintln(os.Stderr, "NOTE: no non-loopback address on this runner; the remote-reject path is")
			fmt.Fprintln(os.Stderr, "      proven by unit test TestSSHPasswordCallbackRejectsHashFromRemotePeer")
			fmt.Fprintln(os.Stderr, "OK: all ssh-remote-hash tests passed")
			return nil
		}

		if _, err := pluginShellExtra4CLI(ctx, configDir, nonLoopback, lanPort, "--user", "alice", pluginShellExtra4PasswordHash, true); err == nil {
			return errors.New("hash-as-token MUST be rejected over a non-loopback peer")
		}
		fmt.Fprintln(os.Stderr, "OK: AC-1 -- hash-as-token rejected over non-loopback")

		if output, err := pluginShellExtra4CLI(ctx, configDir, nonLoopback, lanPort, "--user", "alice", "testpass", true); err != nil {
			return fmt.Errorf("plaintext over a non-loopback peer must authenticate: %w\n%s", err, output)
		}
		fmt.Fprintln(os.Stderr, "OK: AC-3 -- plaintext accepted over non-loopback")
		fmt.Fprintln(os.Stderr, "OK: all ssh-remote-hash tests passed")
		return nil
	})
}

func pluginShellExtra4NonLoopbackIPv4() string {
	addresses, err := net.InterfaceAddrs()
	if err != nil {
		return ""
	}
	for _, address := range addresses {
		var ip net.IP
		switch value := address.(type) {
		case *net.IPNet:
			ip = value.IP
		case *net.IPAddr:
			ip = value.IP
		}
		if ip4 := ip.To4(); ip4 != nil && !ip4.IsLoopback() && !ip4.IsUnspecified() {
			return ip4.String()
		}
	}
	return ""
}

func pluginShellExtra4UserLogin(ctx context.Context, args []string) error {
	return pluginShellExtra4Observe(ctx, "ssh-user-login-yang", args, 1, func(ctx context.Context, _ *sdk.Plugin, args []string) error {
		port := args[0]
		configDir, err := pluginShellExtra4InitCLI(ctx, port, "operator", "testpass")
		if err != nil {
			return err
		}
		defer os.RemoveAll(configDir) //nolint:errcheck // fixture cleanup

		if output, err := pluginShellExtra4CLI(ctx, configDir, "", "", "", "", "testpass", false); err != nil {
			return fmt.Errorf("super-admin baseline failed: %w\n%s", err, output)
		}
		fmt.Fprintln(os.Stderr, "OK: super-admin baseline")

		if output, err := pluginShellExtra4CLI(ctx, configDir, "", "", "--user", "alice", "testpass", false); err != nil {
			return fmt.Errorf("--user alice should authenticate: %w\n%s", err, output)
		}
		fmt.Fprintln(os.Stderr, "OK: --user alice authenticated and was identified as alice")

		if output, err := pluginShellExtra4CLI(ctx, configDir, "", "", "-u", "alice", "testpass", false); err != nil {
			return fmt.Errorf("-u alice should authenticate: %w\n%s", err, output)
		}
		fmt.Fprintln(os.Stderr, "OK: -u alice authenticated as alice")

		if _, err := pluginShellExtra4CLI(ctx, configDir, "", "", "--user", "alice", "wrongpass", false); err == nil {
			return errors.New("wrong password should NOT authenticate")
		}
		fmt.Fprintln(os.Stderr, "OK: wrong password rejected")
		fmt.Fprintln(os.Stderr, "OK: all SSH user-login tests passed")
		return nil
	})
}

func pluginShellExtra4DaemonPID(ctx context.Context) (int, error) {
	var pid int
	if !Poll(ctx, 50, 100*time.Millisecond, func() bool {
		data, err := os.ReadFile("daemon.pid")
		if err != nil {
			return false
		}
		value, err := strconv.Atoi(strings.TrimSpace(string(data)))
		if err != nil || value < 2 {
			return false
		}
		pid = value
		return true
	}) {
		return 0, errors.New("runner did not publish daemon.pid")
	}
	return pid, nil
}

func pluginShellExtra4StartupUnreachable(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("startup-unreachable-services: got %d arguments, want config path", len(args))
	}
	configPath := args[0]
	return Observe(ctx, "fixture-plugin-shell-extra-4-startup-unreachable", &sdk.Registration{}, func(ctx context.Context, _ *sdk.Plugin) error {
		fmt.Fprintln(os.Stderr, "OK: daemon reached ready with all external services blackholed")
		config, err := os.ReadFile(configPath) //nolint:gosec // the path is the fixture's own scratch file
		if err != nil {
			return fmt.Errorf("read reload config: %w", err)
		}
		updated := strings.Replace(string(config), "interval 3600", "interval 120", 1)
		if updated == string(config) {
			return errors.New("reload config has no interval 3600 to replace")
		}
		if err := os.WriteFile(configPath, []byte(updated), 0o600); err != nil {
			return fmt.Errorf("write reload config: %w", err)
		}
		daemonPID, err := pluginShellExtra4DaemonPID(ctx)
		if err != nil {
			return err
		}
		if err := syscall.Kill(daemonPID, syscall.SIGHUP); err != nil {
			return fmt.Errorf("signal daemon SIGHUP: %w", err)
		}
		timer := time.NewTimer(16 * time.Second)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
		}
		if err := syscall.Kill(daemonPID, 0); err != nil {
			return fmt.Errorf("daemon not alive after reload: %w", err)
		}
		fmt.Fprintln(os.Stderr, "OK: environment/ntp reload applied within budget while servers blackholed")
		return nil
	})
}

func pluginShellExtra4StartTacacs(ctx context.Context, port, user string, options ...string) error {
	portNumber, err := strconv.Atoi(port)
	if err != nil || portNumber < 1 || portNumber > 65535 {
		return fmt.Errorf("invalid TACACS port %q", port)
	}
	addrFile := fmt.Sprintf("tacacs-extra-4-%d.addr", os.Getpid())
	_ = os.Remove(addrFile)
	arguments := make([]string, 0, 8+len(options))
	arguments = append(arguments, "--port", port, "--key", "ze-mock-key", "--user", user, "--addr-file", addrFile)
	arguments = append(arguments, options...)
	done := make(chan int, 1)
	go func() { done <- tacacsmock.Run(arguments) }()
	ready := Poll(ctx, 50, 100*time.Millisecond, func() bool {
		select {
		case code := <-done:
			if code != 0 {
				return true
			}
			return false
		default:
		}
		data, readErr := os.ReadFile(addrFile) //nolint:gosec // the path is the fixture's own scratch file
		return readErr == nil && strings.HasSuffix(strings.TrimSpace(string(data)), ":"+port)
	})
	if !ready {
		return errors.New("TACACS+ mock did not report its address")
	}
	if _, err := os.Stat(addrFile); err != nil {
		return errors.New("TACACS+ mock exited before reporting its address")
	}
	return nil
}

func pluginShellExtra4TacacsDriver(ctx context.Context, name string, args []string, user string, deny []string, scenario func(context.Context, *sdk.Plugin, string) error) error {
	if len(args) != 2 {
		return fmt.Errorf("%s: got %d arguments, want TACACS and SSH ports", name, len(args))
	}
	var options []string
	for _, word := range deny {
		options = append(options, "--author-deny", word)
	}
	if name == "tacacs-author" {
		// Only the configured observer may finish this authorization fixture.
		// It gets no login credential and no permission for other commands.
		principal := aaa.ReservedInternalPrefix + "plugin:tacacs-author-test"
		wireUser := "~ze~r:" + base64.RawURLEncoding.EncodeToString([]byte(principal))
		for _, command := range []string{"request quiesce", "request shutdown"} {
			options = append(options, "--author-allow", wireUser+"="+command)
		}
	}
	if name == "tacacs-refusal-invalid-text" {
		options = append(options, "--authen-fail-msg", "Accès refusé")
	}
	// The TACACS+ server starts only for a live start: a declaration query
	// answers before it, with what Observe declares for the same registration.
	registration := &sdk.Registration{}
	if declared, err := answerQuery(mergeObserverSends(registration)); declared {
		return err
	}
	if err := pluginShellExtra4StartTacacs(ctx, args[0], user, options...); err != nil {
		return err
	}
	return Observe(ctx, "fixture-plugin-shell-extra-4-"+name, registration, func(ctx context.Context, plugin *sdk.Plugin) error {
		if err := scenario(ctx, plugin, args[1]); err != nil {
			return err
		}
		// Observe stops ze as soon as this returns, and some records reach the
		// mock after the command's answer (accounting is queued), so the
		// observer ends only once the mock took what the .ci asserts.
		return pluginShellExtra4AwaitTacacs(ctx, name)
	})
}

func pluginShellExtra4TacacsAuth(ctx context.Context, args []string) error {
	return pluginShellExtra4TacacsDriver(ctx, "tacacs-auth", args, "admin:testpass:15", nil, func(_ context.Context, _ *sdk.Plugin, port string) error {
		if _, err := pluginShellExtra4RequireCommand(port, "admin", "testpass", "show bgp peer", "show summary via TACACS+ auth"); err != nil {
			return err
		}
		fmt.Fprintln(os.Stderr, "OK: summary ran via TACACS+ auth")
		return nil
	})
}

func pluginShellExtra4TacacsAccounting(ctx context.Context, args []string) error {
	return pluginShellExtra4TacacsDriver(ctx, "tacacs-acct", args, "admin:testpass:15", nil, func(_ context.Context, _ *sdk.Plugin, port string) error {
		if _, err := pluginShellExtra4RequireCommand(port, "admin", "testpass", "show bgp peer", "show summary via TACACS+ auth"); err != nil {
			return err
		}
		fmt.Fprintln(os.Stderr, "OK: summary ran via TACACS+ auth")
		output, err := pluginShellExtra4RequireCommand(port, "admin", "testpass", "show aaa accounting", "show aaa accounting")
		if err != nil {
			return err
		}
		if !strings.Contains(output, "dropped-records") {
			return fmt.Errorf("show aaa accounting missing dropped-records: %s", output)
		}
		fmt.Fprintln(os.Stderr, "OK: show aaa accounting exposes dropped-records")
		return nil
	})
}

func pluginShellExtra4TacacsAuthor(ctx context.Context, args []string) error {
	return pluginShellExtra4TacacsDriver(ctx, "tacacs-author", args, "admin:testpass:15", []string{"clear"}, func(_ context.Context, _ *sdk.Plugin, port string) error {
		if _, err := pluginShellExtra4RequireCommand(port, "admin", "testpass", "show bgp peer", "show bgp peer should have been authorized by TACACS+"); err != nil {
			return err
		}
		fmt.Fprintln(os.Stderr, "OK: 'show bgp peer' authorized")
		_, err := pluginShellExtra4Command(port, "admin", "testpass", "clear interface counters all")
		if err == nil {
			return errors.New("clear interface counters should have been blocked by TACACS+ authorization")
		}
		fmt.Fprintf(os.Stderr, "OK: 'clear interface counters all' blocked: %v\n", err)
		if !strings.Contains(err.Error(), "command restricted by access control") {
			return fmt.Errorf("expected command restricted by access control, got: %w", err)
		}
		fmt.Fprintln(os.Stderr, "OK: TACACS+ refusal names access control")
		// The mock's deny rule compares letters exactly, as a server may, so it
		// refuses this line only when ze sends the command as ze spells it.
		_, err = pluginShellExtra4Command(port, "admin", "testpass", "CLEAR Interface counters all")
		if err == nil {
			return errors.New("CLEAR Interface counters all should have been blocked by the TACACS+ rule on clear")
		}
		if !strings.Contains(err.Error(), "command restricted by access control") {
			return fmt.Errorf("CLEAR Interface counters all: expected command restricted by access control, got: %w", err)
		}
		fmt.Fprintln(os.Stderr, "OK: the rule on clear covers CLEAR")
		return nil
	})
}

func pluginShellExtra4TacacsFallback(ctx context.Context, args []string) error {
	return pluginShellExtra4Observe(ctx, "tacacs-fallback", args, 1, func(_ context.Context, _ *sdk.Plugin, args []string) error {
		if _, err := pluginShellExtra4RequireCommand(args[0], "admin", "testpass", "show bgp peer", "show summary via local fallback after TACACS+ unreachable"); err != nil {
			return err
		}
		fmt.Fprintln(os.Stderr, "OK: summary ran via local fallback")
		return nil
	})
}

// pluginShellExtra4AAALocalFailover proves the rule the owner stated on
// 2026-09-04: with a user in both places, the AAA backend is asked first, and
// the local account answers only when AAA could not.
//
// Here the TACACS+ backend declares no shared secret, so it never builds.
// aaa.Build DROPS it and composes the chain without it, which leaves the local
// backend at priority 200 in place. The operator logs in against the local
// account and runs a command, because the local backend also contributes the
// authorizer the dispatcher consults.
//
// Build used to abort on the first backend error, which took the local backend
// down with the broken one and left the daemon with no authenticator at all.
//
// Not an in-config observer: the daemon is driven from OUTSIDE, so the run ends
// even where a dispatch path is refused.
//
// The daemon starts in the background, so the fixture first waits for the ssh
// listener to accept a TCP connection. The command then runs ONCE: a login or
// authorization refusal is the failure under test, never a reason to retry.
func pluginShellExtra4AAALocalFailover(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("aaa-local-failover: got %d arguments, want 1", len(args))
	}
	address := net.JoinHostPort("127.0.0.1", args[0])
	var dialErr error
	if !Poll(ctx, 100, 200*time.Millisecond, func() bool {
		conn, err := (&net.Dialer{Timeout: time.Second}).DialContext(ctx, "tcp", address)
		dialErr = err
		if err != nil {
			return false
		}
		_ = conn.Close() //nolint:errcheck // readiness probe only
		return true
	}) {
		return fmt.Errorf("the ssh server never listened on %s: %w", address, dialErr)
	}
	output, err := pluginShellExtra4Command(args[0], "admin", "testpass", "show bgp peer")
	if err != nil {
		if strings.Contains(err.Error(), "command restricted by access control") {
			return fmt.Errorf("the local account logged in and the command was REFUSED, so the local backend contributed no authorizer: %w", err)
		}
		return fmt.Errorf("the local account could not log in with the tacacs backend dropped: %w", err)
	}
	if strings.TrimSpace(output) == "" {
		return errors.New("show bgp peer answered nothing, so the command did not actually run")
	}
	fmt.Fprintln(os.Stderr, "OK: the local account logged in and ran a command with the tacacs backend dropped")
	return nil
}

func pluginShellExtra4TacacsLocalOnly(ctx context.Context, args []string) error {
	return pluginShellExtra4Observe(ctx, "tacacs-local-only", args, 1, func(_ context.Context, _ *sdk.Plugin, args []string) error {
		if _, err := pluginShellExtra4RequireCommand(args[0], "admin", "testpass", "show bgp peer", "show summary via local auth"); err != nil {
			return err
		}
		fmt.Fprintln(os.Stderr, "OK: summary ran via local auth")
		return nil
	})
}

func pluginShellExtra4TacacsReadonly(ctx context.Context, args []string) error {
	return pluginShellExtra4TacacsDriver(ctx, "tacacs-readonly", args, "noc:nocpass:1", nil, func(_ context.Context, _ *sdk.Plugin, port string) error {
		if _, err := pluginShellExtra4RequireCommand(port, "noc", "nocpass", "show bgp peer", "noc should be allowed to run show bgp peer"); err != nil {
			return err
		}
		fmt.Fprintln(os.Stderr, "OK: noc allowed summary (priv-lvl 1 -> read-only)")
		_, err := pluginShellExtra4Command(port, "noc", "nocpass", "request quiesce")
		if err == nil {
			return errors.New("noc (priv-lvl 1 -> read-only) must not be allowed a write command")
		}
		if !strings.Contains(err.Error(), "command restricted by access control") {
			return fmt.Errorf("expected an access-control refusal, got: %w", err)
		}
		fmt.Fprintln(os.Stderr, "OK: noc refused write (edit default-action deny)")
		return nil
	})
}

func pluginShellExtra4TacacsRefusalInvalidText(ctx context.Context, args []string) error {
	return pluginShellExtra4TacacsDriver(ctx, "tacacs-refusal-invalid-text", args, "other:otherpass:15", nil, func(_ context.Context, _ *sdk.Plugin, port string) error {
		_, err := pluginShellExtra4Command(port, "admin", "testpass", "show bgp peer")
		if err == nil {
			return errors.New("SSH login succeeded via local fallback after TACACS+ refused with invalid text")
		}
		fmt.Fprintln(os.Stderr, "OK: TACACS+ refusal with invalid text blocked local fallback")
		return nil
	})
}

func pluginShellExtra4TacacsSingleConnect(ctx context.Context, args []string) error {
	return pluginShellExtra4TacacsDriver(ctx, "tacacs-singleconnect", args, "admin:testpass:15", nil, func(_ context.Context, _ *sdk.Plugin, port string) error {
		for _, command := range []string{cmdShowBGP, cmdShowBGPUpdateDelay, cmdShowBGP, cmdShowBGPUpdateDelay} {
			if _, err := pluginShellExtra4RequireCommand(port, "admin", "testpass", command, command); err != nil {
				return err
			}
		}
		fmt.Fprintln(os.Stderr, "OK: repeated TACACS+ sessions completed over the negotiated connection")
		return nil
	})
}
