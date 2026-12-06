package signal

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/cli/sshclient"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/pkg/zefs"
)

// withoutStore points ze.config.dir at an empty folder, so the address
// resolution finds no credential store whatever this machine holds.
func withoutStore(t *testing.T) {
	t.Helper()
	resetResolveEnv(t, "ze.config.dir")
	t.Setenv("ze_config_dir", t.TempDir())
	env.ResetCache()
}

// targetHost answers the host half of the address `ze status` dials.
func targetHost(t *testing.T, flagHost string) string {
	t.Helper()
	host, _, err := daemonTarget(flagHost, "")
	if err != nil {
		t.Fatalf("daemonTarget(%q, \"\"): %v", flagHost, err)
	}
	return host
}

// targetPort answers the port half of the address `ze status` dials.
func targetPort(t *testing.T, flagPort string) string {
	t.Helper()
	_, port, err := daemonTarget("", flagPort)
	if err != nil {
		t.Fatalf("daemonTarget(\"\", %q): %v", flagPort, err)
	}
	return port
}

// resetResolveEnv removes all spellings of the requested exact keys. Call it
// before t.Setenv: cleanup restores inherited values before resetting the cache.
func resetResolveEnv(t *testing.T, keys ...string) {
	t.Helper()
	t.Cleanup(env.ResetCache)
	if len(keys) == 0 {
		env.ResetCache()
		return
	}
	environ := os.Environ()
	kept := env.Without(environ, keys...)
	remaining := len(kept)
	// Reverse removal makes LIFO cleanup restore same-kind alias precedence.
	for _, entry := range slices.Backward(environ) {
		if remaining > 0 {
			if entry == kept[remaining-1] {
				remaining--
				continue
			}
		}
		name, value, _ := strings.Cut(entry, "=")
		t.Setenv(name, value)
		if err := os.Unsetenv(name); err != nil {
			t.Fatalf("unset %s: %v", name, err)
		}
	}
	env.ResetCache()
}

// TestResetResolveEnvRestoresAliases verifies exact-key isolation and that
// cleanup restores inherited spellings before invalidating a populated cache.
func TestResetResolveEnvRestoresAliases(t *testing.T) {
	withoutStore(t)
	resetResolveEnv(t, "ze.ssh.host")
	t.Setenv("ze.ssh.host", "10.0.0.7")
	t.Setenv("Ze.SsH_hOsT", "10.0.0.9")
	t.Setenv("ZE_SSH_HOST", "10.0.0.8")
	t.Setenv("Ze.SsH_hOsT.extra", "untouched")
	if got := targetHost(t, ""); got != "10.0.0.9" {
		t.Fatalf("inherited host: got %q, want 10.0.0.9", got)
	}

	t.Run("isolated", func(t *testing.T) {
		resetResolveEnv(t, "ze.ssh.host")
		for _, name := range []string{"ze.ssh.host", "Ze.SsH_hOsT", "ZE_SSH_HOST"} {
			if _, present := os.LookupEnv(name); present {
				t.Errorf("%s must be absent", name)
			}
		}
		if value, _ := os.LookupEnv("Ze.SsH_hOsT.extra"); value != "untouched" {
			t.Errorf("neighboring key: got %q, want untouched", value)
		}
		t.Setenv("ZE_SSH_HOST", "10.0.0.5")
		if got := targetHost(t, ""); got != "10.0.0.5" {
			t.Errorf("isolated host: got %q, want 10.0.0.5", got)
		}
	})

	for name, want := range map[string]string{
		"ze.ssh.host": "10.0.0.7",
		"Ze.SsH_hOsT": "10.0.0.9",
		"ZE_SSH_HOST": "10.0.0.8",
	} {
		if value, _ := os.LookupEnv(name); value != want {
			t.Errorf("restored %s: got %q, want %q", name, value, want)
		}
	}
	if got := targetHost(t, ""); got != "10.0.0.9" {
		t.Errorf("restored cached host: got %q, want 10.0.0.9", got)
	}
}

// VALIDATES: the --host flag sets the host `ze status` dials
// PREVENTS: env vars overriding explicit flag

func TestResolveHostFlag(t *testing.T) {
	withoutStore(t)
	got := targetHost(t, "10.0.0.1")
	if got != "10.0.0.1" {
		t.Errorf("host with flag: got %q, want %q", got, "10.0.0.1")
	}
}

// VALIDATES: the host falls back to the ze.ssh.host env var
// PREVENTS: env var not being read

func TestResolveHostEnv(t *testing.T) {
	withoutStore(t)
	resetResolveEnv(t, "ze.ssh.host")
	t.Setenv("ze_ssh_host", "10.0.0.2")

	got := targetHost(t, "")
	if got != "10.0.0.2" {
		t.Errorf("host with env: got %q, want %q", got, "10.0.0.2")
	}
}

// VALIDATES: the host is 127.0.0.1 with no flag, env or store
// PREVENTS: empty host causing connection failure

func TestResolveHostDefault(t *testing.T) {
	withoutStore(t)
	resetResolveEnv(t, "ze.ssh.host")

	got := targetHost(t, "")
	if got != "127.0.0.1" {
		t.Errorf("host default: got %q, want %q", got, "127.0.0.1")
	}
}

// VALIDATES: the --port flag sets the port `ze status` dials
// PREVENTS: env vars overriding explicit flag

func TestResolvePortFlag(t *testing.T) {
	withoutStore(t)
	got := targetPort(t, "3333")
	if got != "3333" {
		t.Errorf("port with flag: got %q, want %q", got, "3333")
	}
}

// VALIDATES: the port falls back to the ze.ssh.port env var
// PREVENTS: env var not being read

func TestResolvePortEnv(t *testing.T) {
	withoutStore(t)
	resetResolveEnv(t, "ze.ssh.port")
	t.Setenv("ze_ssh_port", "4444")

	got := targetPort(t, "")
	if got != "4444" {
		t.Errorf("port with env: got %q, want %q", got, "4444")
	}
}

// VALIDATES: the port is 2222 with no flag, env or store
// PREVENTS: empty port causing connection failure

func TestResolvePortDefault(t *testing.T) {
	withoutStore(t)
	resetResolveEnv(t, "ze.ssh.port")

	got := targetPort(t, "")
	if got != "2222" {
		t.Errorf("port default: got %q, want %q", got, "2222")
	}
}

// VALIDATES: RunStatus detects running daemon by TCP dial
// PREVENTS: false negative when daemon is reachable

func TestRunStatusDaemonRunning(t *testing.T) {
	// Start a TCP listener to simulate a running daemon
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close() //nolint:errcheck // test cleanup

	_, port, _ := net.SplitHostPort(ln.Addr().String())

	code := RunStatus([]string{"--host", "127.0.0.1", "--port", port})
	if code != ExitSuccess {
		t.Errorf("expected ExitSuccess (0), got %d", code)
	}
}

// VALIDATES: RunStatus detects no daemon by TCP dial failure
// PREVENTS: false positive when daemon is not running

func TestRunStatusDaemonNotRunning(t *testing.T) {
	// Use a port that's definitely not listening
	code := RunStatus([]string{"--host", "127.0.0.1", "--port", "1"})
	if code != ExitNotRunning {
		t.Errorf("expected ExitNotRunning (1), got %d", code)
	}
}

// VALIDATES: Run requires at least one argument (command)
// PREVENTS: panic on empty args

func TestSignalCommandMissingArgs(t *testing.T) {
	code := Run([]string{})
	if code != ExitNotRunning {
		t.Errorf("expected ExitNotRunning, got %d", code)
	}
}

// VALIDATES: Run rejects unknown commands
// PREVENTS: silent failure on typos

func TestSignalCommandUnknown(t *testing.T) {
	// Set env to avoid actual connections
	resetResolveEnv(t, "ze.ssh.host", "ze.ssh.port")
	t.Setenv("ze_ssh_host", "127.0.0.1")
	t.Setenv("ze_ssh_port", "1")

	code := Run([]string{"unknown"})
	if code != ExitNotRunning {
		t.Errorf("expected ExitNotRunning, got %d", code)
	}
}

// VALIDATES: Commands registry contains all expected signal subcommands
// PREVENTS: missing command after refactor

func TestCommandsRegistryComplete(t *testing.T) {
	expected := []string{"reload", "stop", "restart", "reboot", "status", "quit"}
	names := Names()
	if len(names) != len(expected) {
		t.Fatalf("Commands count: got %d, want %d", len(names), len(expected))
	}
	for _, want := range expected {
		if !slices.Contains(names, want) {
			t.Errorf("missing command %q in Commands registry", want)
		}
	}
}

// VALIDATES: lookup returns correct ExecCommand for each signal name
// PREVENTS: wrong SSH exec string sent to daemon

func TestCommandExecMapping(t *testing.T) {
	tests := []struct {
		name string
		exec string
	}{
		{"reload", "request reload"},
		{"stop", "stop"},
		{"restart", "restart"},
		{"reboot", "reboot"},
		{"status", "show status"},
		{"quit", "request halt"},
	}
	for _, tt := range tests {
		cmd := lookup(tt.name)
		if cmd == nil {
			t.Errorf("lookup(%q) returned nil", tt.name)
			continue
		}
		if cmd.ExecCommand != tt.exec {
			t.Errorf("lookup(%q).ExecCommand = %q, want %q", tt.name, cmd.ExecCommand, tt.exec)
		}
	}
}

// sshLifecycleVerbs are the exec strings the SSH server intercepts in
// execMiddleware (internal/component/ssh/ssh.go) BEFORE the command dispatcher
// sees them. The dispatcher deliberately registers no key for these, so they
// are the one legitimate exception to the verb-first rule below.
var sshLifecycleVerbs = map[string]bool{"stop": true, "restart": true, "reboot": true}

// VALIDATES: every ExecCommand is a surface the daemon actually answers -- an
// SSH lifecycle verb, or a command whose first token is a registered CLI verb
// (command.Verbs, the canonical vocabulary the grammar gate derives from).
// PREVENTS: the table drifting back to a noun-first spelling the verb-first
// migration removed from the command tree ("daemon reload", "daemon status",
// "daemon quit"), which the dispatcher answers with ErrUnknownCommand while
// the exec-mapping table above still passes.

func TestCommandExecReachesRealSurface(t *testing.T) {
	for _, c := range Commands() {
		if sshLifecycleVerbs[c.ExecCommand] {
			continue
		}
		verb, _, ok := strings.Cut(c.ExecCommand, " ")
		if !ok {
			t.Errorf("signal %q: ExecCommand %q is a single token and is not an SSH lifecycle verb; it cannot reach the dispatcher", c.Name, c.ExecCommand)
			continue
		}
		if !command.IsVerb(verb) {
			t.Errorf("signal %q: ExecCommand %q starts with %q, which is not a registered CLI verb (internal/component/command.Verbs); the dispatcher has no such key", c.Name, c.ExecCommand, verb)
		}
	}
}

// VALIDATES: Commands() returns a defensive copy
// PREVENTS: callers mutating the internal registry

func TestCommandsReturnsCopy(t *testing.T) {
	cmds := Commands()
	cmds[0].Name = "MUTATED"
	if lookup("MUTATED") != nil {
		t.Error("Commands() returned a reference to the internal slice, not a copy")
	}
}

// VALIDATES: lookup returns nil for unknown command
// PREVENTS: panic on invalid input

func TestLookupUnknown(t *testing.T) {
	if cmd := lookup("nonexistent"); cmd != nil {
		t.Errorf("lookup(nonexistent) = %v, want nil", cmd)
	}
}

// VALIDATES: AC-8 -- env var with uppercase ZE_SSH_HOST works via env.Get normalization
// PREVENTS: only lowercase or dot notation being recognized

func TestResolveHostUppercaseEnv(t *testing.T) {
	withoutStore(t)
	resetResolveEnv(t, "ze.ssh.host")
	t.Setenv("ZE_SSH_HOST", "10.0.0.5")

	got := targetHost(t, "")
	if got != "10.0.0.5" {
		t.Errorf("host uppercase env: got %q, want %q", got, "10.0.0.5")
	}
}

// VALIDATES: AC-8 -- env var with uppercase ZE_SSH_PORT works via env.Get normalization
// PREVENTS: only lowercase or dot notation being recognized

func TestResolvePortUppercaseEnv(t *testing.T) {
	withoutStore(t)
	resetResolveEnv(t, "ze.ssh.port")
	t.Setenv("ZE_SSH_PORT", "2223")

	got := targetPort(t, "")
	if got != "2223" {
		t.Errorf("port uppercase env: got %q, want %q", got, "2223")
	}
}

// isolateAddress removes every setting the address and login resolution
// reads, so a test sees only the store and env it sets itself.
func isolateAddress(t *testing.T) {
	t.Helper()
	resetResolveEnv(t, "ze.config.dir", "ze.ssh.host", "ze.ssh.port", "ze.ssh.username", "ze.ssh.password")
}

// seedStore writes the login `ze init` stores for each address in logins
// ("host/port") into a new store, points the stored default at the first, and
// points ze.config.dir at that store. Call it after isolateAddress.
func seedStore(t *testing.T, logins ...string) {
	t.Helper()
	dir := t.TempDir()
	store, err := storage.Create(dir)
	if err != nil {
		t.Fatalf("create store: %v", err)
	}
	keys := map[string]string{zefs.KeySSHDefault.Pattern: logins[0]}
	for _, login := range logins {
		host, port, _ := strings.Cut(login, "/")
		keys[zefs.KeySSHUsername.Key(host, port)] = "admin"
		keys[zefs.KeySSHPassword.Key(host, port)] = "token-" + port
	}
	for key, value := range keys {
		if err := store.WriteKey(key, []byte(value)); err != nil {
			t.Fatalf("write %s: %v", key, err)
		}
	}
	if err := store.Close(); err != nil {
		t.Fatalf("close store: %v", err)
	}
	t.Setenv("ze_config_dir", dir)
	env.ResetCache()
}

// stubExec replaces the SSH exec seam for one test and records the
// credentials, address included, that each command was sent with.
func stubExec(t *testing.T) *[]sshclient.Credentials {
	t.Helper()
	var sent []sshclient.Credentials
	saved := execCommand
	execCommand = func(creds sshclient.Credentials, _ string) (string, error) {
		sent = append(sent, creds)
		return "", nil
	}
	t.Cleanup(func() { execCommand = saved })
	return &sent
}

// stubProbe replaces the TCP probe seam for one test, records each address
// probed, and answers answer.
func stubProbe(t *testing.T, answer error) *[]string {
	t.Helper()
	var probed []string
	saved := probeDaemon
	probeDaemon = func(address string) error {
		probed = append(probed, address)
		return answer
	}
	t.Cleanup(func() { probeDaemon = saved })
	return &probed
}

// sentTo answers the one address a stubbed exec was sent to.
func sentTo(t *testing.T, sent []sshclient.Credentials) string {
	t.Helper()
	if len(sent) != 1 {
		t.Fatalf("exec calls: got %d, want 1 (%+v)", len(sent), sent)
	}
	return net.JoinHostPort(sent[0].Host, sent[0].Port)
}

// VALIDATES: `ze signal stop` with no flag or env dials the address `ze init`
// stored with the login, and logs in with that login.
// PREVENTS: the stored address being overwritten by 127.0.0.1:2222, which
// refused every signal to a daemon on another port.

func TestSignalDialsStoredAddress(t *testing.T) {
	isolateAddress(t)
	seedStore(t, "192.0.2.1/7022")
	sent := stubExec(t)

	if code := Run([]string{"stop"}); code != ExitSuccess {
		t.Fatalf("exit: got %d, want %d", code, ExitSuccess)
	}
	want := sshclient.Credentials{Host: "192.0.2.1", Port: "7022", Username: "admin", Auth: "token-7022"}
	if len(*sent) != 1 {
		t.Fatalf("exec calls: got %d, want 1", len(*sent))
	}
	if (*sent)[0] != want {
		t.Errorf("sent with %+v, want %+v", (*sent)[0], want)
	}
}

// VALIDATES: `ze signal` resolves its address as flag, then the ze.ssh env
// pair, then the stored address; each flag replaces only its own half.
// PREVENTS: a flag, the env or the store silently losing to a lower source.

func TestSignalAddressPrecedence(t *testing.T) {
	tests := []struct {
		name    string
		envHost string
		envPort string
		args    []string
		want    string
	}{
		{"stored", "", "", []string{"stop"}, "192.0.2.1:7022"},
		{"env beats stored", "192.0.2.2", "8022", []string{"stop"}, "192.0.2.2:8022"},
		{"flag beats env", "192.0.2.2", "8022", []string{"--port", "9022", "stop"}, "192.0.2.2:9022"},
		{"host flag keeps stored port", "", "", []string{"--host", "192.0.2.3", "stop"}, "192.0.2.3:7022"},
		{"port flag keeps stored host", "", "", []string{"--port", "9022", "stop"}, "192.0.2.1:9022"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			isolateAddress(t)
			seedStore(t, "192.0.2.1/7022", "192.0.2.2/8022")
			t.Setenv("ze_ssh_host", tt.envHost)
			t.Setenv("ze_ssh_port", tt.envPort)
			env.ResetCache()
			sent := stubExec(t)

			if code := Run(tt.args); code != ExitSuccess {
				t.Fatalf("exit: got %d, want %d", code, ExitSuccess)
			}
			if got := sentTo(t, *sent); got != tt.want {
				t.Errorf("dialed %s, want %s", got, tt.want)
			}
		})
	}
}

// VALIDATES: options typed after the signal command are honored, alone or
// mixed with options before it.
// PREVENTS: `ze signal stop --port 7022` dropping --port in silence because
// the flag package stops at the first word that is not an option.

func TestSignalFlagsAfterCommand(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"both after", []string{"stop", "--host", "192.0.2.3", "--port", "9022"}, "192.0.2.3:9022"},
		{"one before one after", []string{"--host", "192.0.2.3", "stop", "--port", "9022"}, "192.0.2.3:9022"},
		{"after wins over before", []string{"--port", "8022", "stop", "--port", "9022"}, "192.0.2.1:9022"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			isolateAddress(t)
			seedStore(t, "192.0.2.1/7022")
			sent := stubExec(t)

			if code := Run(tt.args); code != ExitSuccess {
				t.Fatalf("exit: got %d, want %d", code, ExitSuccess)
			}
			if got := sentTo(t, *sent); got != tt.want {
				t.Errorf("dialed %s, want %s", got, tt.want)
			}
		})
	}
}

// VALIDATES: a word left over after the signal command and its options is
// refused, and nothing is sent to the daemon.
// PREVENTS: a stray word being ignored while the command still runs.

func TestSignalRefusesExtraArgument(t *testing.T) {
	for _, args := range [][]string{
		{"stop", "extra"},
		{"stop", "--port", "9022", "extra"},
		{"stop", "extra", "--port", "9022"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			isolateAddress(t)
			seedStore(t, "192.0.2.1/7022")
			sent := stubExec(t)

			if code := Run(args); code != ExitNotRunning {
				t.Errorf("exit: got %d, want %d", code, ExitNotRunning)
			}
			if len(*sent) != 0 {
				t.Errorf("refused command was sent: %+v", *sent)
			}
		})
	}
}

// VALIDATES: `ze status` with no flag or env dials the address `ze init`
// stored with the login, and flag then env then stored decide each half.
// PREVENTS: `ze status` reporting a running daemon on another port as not
// running because it dialed 127.0.0.1:2222.

func TestStatusDialsStoredAddress(t *testing.T) {
	tests := []struct {
		name    string
		envHost string
		envPort string
		args    []string
		want    string
	}{
		{"stored", "", "", nil, "192.0.2.1:7022"},
		{"env beats stored", "192.0.2.2", "8022", nil, "192.0.2.2:8022"},
		{"flag beats env", "192.0.2.2", "8022", []string{"--port", "9022"}, "192.0.2.2:9022"},
		{"host flag keeps stored port", "", "", []string{"--host", "192.0.2.3"}, "192.0.2.3:7022"},
		{"port flag keeps stored host", "", "", []string{"--port", "9022"}, "192.0.2.1:9022"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			isolateAddress(t)
			seedStore(t, "192.0.2.1/7022")
			t.Setenv("ze_ssh_host", tt.envHost)
			t.Setenv("ze_ssh_port", tt.envPort)
			env.ResetCache()
			probed := stubProbe(t, nil)

			if code := RunStatus(tt.args); code != ExitSuccess {
				t.Fatalf("exit: got %d, want %d", code, ExitSuccess)
			}
			if !slices.Equal(*probed, []string{tt.want}) {
				t.Errorf("probed %v, want [%s]", *probed, tt.want)
			}
		})
	}
}

// VALIDATES: `ze status` with no store, flag or env dials 127.0.0.1:2222 and
// reports the daemon not running when nothing answers.
// PREVENTS: a missing store turning into an error instead of the default.

func TestStatusWithoutStore(t *testing.T) {
	isolateAddress(t)
	withoutStore(t)
	probed := stubProbe(t, errors.New("connection refused"))

	if code := RunStatus(nil); code != ExitNotRunning {
		t.Errorf("exit: got %d, want %d", code, ExitNotRunning)
	}
	if !slices.Equal(*probed, []string{"127.0.0.1:2222"}) {
		t.Errorf("probed %v, want [127.0.0.1:2222]", *probed)
	}
}

// VALIDATES: a store that cannot be read is reported with exit 2 and no probe,
// and --host with --port still answers without reading it.
// PREVENTS: an unreadable store being read as "no daemon" (exit 1 after a
// probe of the default), and the documented way around it reading the store.

func TestStatusUnreadableStore(t *testing.T) {
	isolateAddress(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "database"), []byte("not a tree"), 0o600); err != nil {
		t.Fatalf("write corrupt store: %v", err)
	}
	t.Setenv("ze_config_dir", dir)
	env.ResetCache()

	probed := stubProbe(t, nil)
	if code := RunStatus(nil); code != ExitNoCredentials {
		t.Errorf("no flags: exit got %d, want %d", code, ExitNoCredentials)
	}
	if len(*probed) != 0 {
		t.Errorf("no flags: probed %v with an unreadable store", *probed)
	}

	if code := RunStatus([]string{"--host", "192.0.2.3", "--port", "9022"}); code != ExitSuccess {
		t.Errorf("both flags: exit got %d, want %d", code, ExitSuccess)
	}
	if !slices.Equal(*probed, []string{"192.0.2.3:9022"}) {
		t.Errorf("both flags: probed %v, want [192.0.2.3:9022]", *probed)
	}
}

// VALIDATES: a word left over after `ze status` and its options is refused,
// and nothing is probed.
// PREVENTS: `ze status extra --port 7022` dropping --port in silence and
// answering for the default address.

func TestStatusRefusesExtraArgument(t *testing.T) {
	for _, args := range [][]string{
		{"extra"},
		{"--port", "9022", "extra"},
		{"extra", "--port", "9022"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			isolateAddress(t)
			withoutStore(t)
			probed := stubProbe(t, nil)

			if code := RunStatus(args); code != ExitNotRunning {
				t.Errorf("exit: got %d, want %d", code, ExitNotRunning)
			}
			if len(*probed) != 0 {
				t.Errorf("refused command probed %v", *probed)
			}
		})
	}
}
