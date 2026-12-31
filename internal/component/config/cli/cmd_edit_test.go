package cli

import (
	"bytes"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/cli/sshclient"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/resolve"
)

// TestPromptCreateConfigYes verifies that answering "y" creates the file.
//
// VALIDATES: "y" answer creates an empty config file with correct permissions.
//
// PREVENTS: Create prompt accepting "y" but failing to create the file.
func TestPromptCreateConfigYes(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "new.conf")

	in := strings.NewReader("y\n")
	var errBuf bytes.Buffer

	ok := doPromptCreateConfig(path, in, &errBuf, time.Second)

	if !ok {
		t.Fatal("expected true for 'y' answer")
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("file not created: %v", err)
	}

	if info.Size() != 0 {
		t.Errorf("expected empty file, got %d bytes", info.Size())
	}

	if info.Mode().Perm() != 0o600 {
		t.Errorf("expected permissions 0600, got %04o", info.Mode().Perm())
	}
}

// TestPromptCreateConfigYesFull verifies that "yes" (full word) also works.
//
// VALIDATES: "yes" is accepted as affirmative.
//
// PREVENTS: Only single-letter "y" being accepted.
func TestPromptCreateConfigYesFull(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "new.conf")

	in := strings.NewReader("yes\n")
	var errBuf bytes.Buffer

	ok := doPromptCreateConfig(path, in, &errBuf, time.Second)

	if !ok {
		t.Fatal("expected true for 'yes' answer")
	}

	if _, err := os.Stat(path); err != nil {
		t.Fatalf("file not created: %v", err)
	}
}

// TestPromptCreateConfigNo verifies that "n" does not create the file.
//
// VALIDATES: "n" answer returns false without creating file.
//
// PREVENTS: Accidental file creation on negative answer.
func TestPromptCreateConfigNo(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "new.conf")

	in := strings.NewReader("n\n")
	var errBuf bytes.Buffer

	ok := doPromptCreateConfig(path, in, &errBuf, time.Second)

	if ok {
		t.Fatal("expected false for 'n' answer")
	}

	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("file should not exist after 'n' answer")
	}
}

// TestPromptCreateConfigEmpty verifies that empty input (just Enter) is treated as no.
//
// VALIDATES: Default [N] behavior — empty input declines creation.
//
// PREVENTS: Empty input being treated as affirmative.
func TestPromptCreateConfigEmpty(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "new.conf")

	in := strings.NewReader("\n")
	var errBuf bytes.Buffer

	ok := doPromptCreateConfig(path, in, &errBuf, time.Second)

	if ok {
		t.Fatal("expected false for empty answer")
	}
}

// TestPromptCreateConfigTimeout verifies that no input triggers timeout.
//
// VALIDATES: Timeout returns false and prints error message.
//
// PREVENTS: Hanging forever when stdin has no input.
func TestPromptCreateConfigTimeout(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "new.conf")

	// Reader that blocks forever (never returns data)
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close() //nolint:errcheck // test cleanup
	defer w.Close() //nolint:errcheck // test cleanup

	var errBuf bytes.Buffer

	ok := doPromptCreateConfig(path, r, &errBuf, 50*time.Millisecond)

	if ok {
		t.Fatal("expected false on timeout")
	}

	if !strings.Contains(errBuf.String(), "no response") {
		t.Errorf("expected timeout message, got: %s", errBuf.String())
	}
}

// TestPromptCreateConfigCreatesParentDirs verifies that parent directories are created.
//
// VALIDATES: Missing parent directories are created with 0750 permissions.
//
// PREVENTS: Failure when parent directory doesn't exist.
func TestPromptCreateConfigCreatesParentDirs(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sub", "dir", "new.conf")

	in := strings.NewReader("y\n")
	var errBuf bytes.Buffer

	ok := doPromptCreateConfig(path, in, &errBuf, time.Second)

	if !ok {
		t.Fatalf("expected true, stderr: %s", errBuf.String())
	}

	if _, err := os.Stat(path); err != nil {
		t.Fatalf("file not created: %v", err)
	}

	// Check parent dir permissions
	info, err := os.Stat(filepath.Join(dir, "sub"))
	if err != nil {
		t.Fatalf("parent dir not created: %v", err)
	}

	if info.Mode().Perm() != 0o750 {
		t.Errorf("expected dir permissions 0750, got %04o", info.Mode().Perm())
	}
}

// TestPromptCreateConfigCaseInsensitive verifies that "Y" and "YES" are accepted.
//
// VALIDATES: Answer comparison is case-insensitive.
//
// PREVENTS: Uppercase input being rejected.
func TestPromptCreateConfigCaseInsensitive(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  bool
	}{
		{"uppercase Y", "Y\n", true},
		{"uppercase YES", "YES\n", true},
		{"mixed Yes", "Yes\n", true},
		{"no", "no\n", false},
		{"random", "maybe\n", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "new.conf")

			in := strings.NewReader(tt.input)
			var errBuf bytes.Buffer

			got := doPromptCreateConfig(path, in, &errBuf, time.Second)

			if got != tt.want {
				t.Errorf("input %q: got %v, want %v", tt.input, got, tt.want)
			}
		})
	}
}

// TestPromptCreateConfigOutputFormat verifies the prompt message format.
//
// VALIDATES: Prompt includes file path and [y/N] indicator.
//
// PREVENTS: Missing context in the prompt shown to users.
func TestPromptCreateConfigOutputFormat(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "myconfig.conf")

	in := strings.NewReader("n\n")
	var errBuf bytes.Buffer

	doPromptCreateConfig(path, in, &errBuf, time.Second)

	output := errBuf.String()

	if !strings.Contains(output, path) {
		t.Errorf("expected path in output, got: %s", output)
	}

	if !strings.Contains(output, "[y/N]") {
		t.Errorf("expected [y/N] prompt, got: %s", output)
	}
}

// TestDefaultConfigName verifies the default config name fallback and identity-based naming.
//
// VALIDATES: Default config name is ze.conf without identity, <name>.conf with identity.
// PREVENTS: Accidental change of default config name logic.
func TestDefaultConfigName(t *testing.T) {
	if got, err := resolve.DefaultConfig(nil); err != nil || got != "ze.conf" {
		t.Errorf("defaultConfigName(filesystem) = %q, want %q", got, "ze.conf")
	}

	// Blob storage with identity name
	dir := t.TempDir()
	blobStore, err := storage.Create(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer blobStore.Close() //nolint:errcheck // test cleanup

	// No identity set: falls back to ze.conf
	if got, err := resolve.DefaultConfig(blobStore); err != nil || got != "ze.conf" {
		t.Errorf("defaultConfigName(blob, no identity) = %q, want %q", got, "ze.conf")
	}

	// Set identity name
	if err := blobStore.WriteFile("meta/instance/name", []byte("ze-first"), 0); err != nil {
		t.Fatal(err)
	}
	if got, err := resolve.DefaultConfig(blobStore); err != nil || got != "ze-first.conf" {
		t.Errorf("defaultConfigName(blob, identity=ze-first) = %q, want %q", got, "ze-first.conf")
	}
}

// TestSelectConfigAC6 verifies config selection when configs exist but ze.conf is missing (AC-6).
//
// VALIDATES: User can select from available configs when ze.conf is missing.
// PREVENTS: Silent failure when default config doesn't exist but others do.
func TestSelectConfigAC6(t *testing.T) {
	dir := t.TempDir()

	store, err := storage.Create(dir)
	if err != nil {
		t.Fatalf("create store: %v", err)
	}
	defer store.Close() //nolint:errcheck // test cleanup

	// Write two configs into blob (not ze.conf)
	if err := store.WriteFile("site-a.conf", []byte("config-a"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := store.WriteFile("site-b.conf", []byte("config-b"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Simulate user selecting option 1
	in := strings.NewReader("1\n")
	var errBuf bytes.Buffer

	selected := doSelectConfig(store, "ze.conf", in, &errBuf, time.Second)

	if selected == "" {
		t.Fatalf("expected a selection, got empty string. stderr: %s", errBuf.String())
	}

	// Should have selected the first config alphabetically
	if !strings.HasSuffix(selected, "site-a.conf") {
		t.Errorf("expected site-a.conf (first alphabetically), got %q", selected)
	}

	// Verify prompt was shown
	output := errBuf.String()
	if !strings.Contains(output, "not found in store") {
		t.Errorf("expected 'not found in store' in output, got: %s", output)
	}
	if !strings.Contains(output, "site-a.conf") {
		t.Errorf("expected 'site-a.conf' listed, got: %s", output)
	}
}

// TestSelectConfigAC6SecondChoice verifies selecting a different config.
//
// VALIDATES: User can select any numbered option.
// PREVENTS: Always selecting the first config regardless of input.
func TestSelectConfigAC6SecondChoice(t *testing.T) {
	dir := t.TempDir()

	store, err := storage.Create(dir)
	if err != nil {
		t.Fatalf("create store: %v", err)
	}
	defer store.Close() //nolint:errcheck // test cleanup

	if err := store.WriteFile("site-a.conf", []byte("config-a"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := store.WriteFile("site-b.conf", []byte("config-b"), 0o600); err != nil {
		t.Fatal(err)
	}

	in := strings.NewReader("2\n")
	var errBuf bytes.Buffer

	selected := doSelectConfig(store, "ze.conf", in, &errBuf, time.Second)

	if !strings.HasSuffix(selected, "site-b.conf") {
		t.Errorf("expected site-b.conf (second option), got %q", selected)
	}
}

// TestSelectConfigAC7 verifies default config creation when blob is empty (AC-7).
//
// VALIDATES: Empty blob triggers creation of default config.
// PREVENTS: Error or hang when blob has no configs at all.
func TestSelectConfigAC7(t *testing.T) {
	dir := t.TempDir()

	store, err := storage.Create(dir)
	if err != nil {
		t.Fatalf("create store: %v", err)
	}
	defer store.Close() //nolint:errcheck // test cleanup

	// Don't write any configs - blob is empty
	in := strings.NewReader("") // no input needed for AC-7
	var errBuf bytes.Buffer

	selected := doSelectConfig(store, "ze.conf", in, &errBuf, time.Second)

	if selected != "ze.conf" {
		t.Errorf("expected %q (created default config), got %q", "ze.conf", selected)
	}

	// Verify config was created in blob
	if !store.Exists("ze.conf") {
		t.Error("default config should exist in blob after AC-7 creation")
	}

	// Verify creation message
	if !strings.Contains(errBuf.String(), "creating ze.conf") {
		t.Errorf("expected creation message, got: %s", errBuf.String())
	}
}

// TestSelectConfigInvalidInput verifies error on invalid selection.
//
// VALIDATES: Non-numeric and out-of-range input returns empty string.
// PREVENTS: Panic on bad user input.
func TestSelectConfigInvalidInput(t *testing.T) {
	dir := t.TempDir()

	store, err := storage.Create(dir)
	if err != nil {
		t.Fatalf("create store: %v", err)
	}
	defer store.Close() //nolint:errcheck // test cleanup

	if err := store.WriteFile("test.conf", []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name  string
		input string
	}{
		{"non-numeric", "abc\n"},
		{"zero", "0\n"},
		{"out of range", "99\n"},
		{"negative", "-1\n"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := strings.NewReader(tt.input)
			var errBuf bytes.Buffer
			selected := doSelectConfig(store, "ze.conf", in, &errBuf, time.Second)
			if selected != "" {
				t.Errorf("expected empty for %q, got %q", tt.input, selected)
			}
		})
	}
}

// TestSelectConfigTimeout verifies timeout behavior.
//
// VALIDATES: No response within timeout returns empty string.
// PREVENTS: Hanging forever when stdin has no input.
func TestSelectConfigTimeout(t *testing.T) {
	dir := t.TempDir()

	store, err := storage.Create(dir)
	if err != nil {
		t.Fatalf("create store: %v", err)
	}
	defer store.Close() //nolint:errcheck // test cleanup

	if err := store.WriteFile("test.conf", []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Reader that blocks forever
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close() //nolint:errcheck // test cleanup
	defer w.Close() //nolint:errcheck // test cleanup

	var errBuf bytes.Buffer
	selected := doSelectConfig(store, "ze.conf", r, &errBuf, 50*time.Millisecond)

	if selected != "" {
		t.Errorf("expected empty on timeout, got %q", selected)
	}
	if !strings.Contains(errBuf.String(), "no response") {
		t.Errorf("expected timeout message, got: %s", errBuf.String())
	}
}

// TestSelectConfigFiltersNonConf verifies only .conf files are listed.
//
// VALIDATES: Draft files and non-config files are excluded from selection.
// PREVENTS: .draft, .lock, ssh_host_* files appearing in the selection list.
func TestSelectConfigFiltersNonConf(t *testing.T) {
	dir := t.TempDir()

	store, err := storage.Create(dir)
	if err != nil {
		t.Fatalf("create store: %v", err)
	}
	defer store.Close() //nolint:errcheck // test cleanup

	// Write a mix of file types
	if err := store.WriteFile("router.conf", []byte("config"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := store.WriteFile("router.conf.draft", []byte("draft"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := store.WriteFile("router.conf.lock", []byte("lock"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := store.WriteFile("ssh_host_ed25519_key", []byte("key"), 0o600); err != nil {
		t.Fatal(err)
	}

	in := strings.NewReader("1\n")
	var errBuf bytes.Buffer

	selected := doSelectConfig(store, "ze.conf", in, &errBuf, time.Second)

	// Should only show router.conf (the only .conf file)
	if !strings.HasSuffix(selected, "router.conf") {
		t.Errorf("expected router.conf, got %q", selected)
	}

	// Verify non-.conf files not in output
	output := errBuf.String()
	if strings.Contains(output, ".draft") {
		t.Error("draft files should not appear in selection list")
	}
	if strings.Contains(output, "ssh_host") {
		t.Error("ssh host key should not appear in selection list")
	}
}

// VALIDATES: Live SSH port detected, returns true (daemon running)
// PREVENTS: False negative causing unnecessary ephemeral daemon start

func TestLivePortDetection(t *testing.T) {
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close() //nolint:errcheck // test cleanup

	_, port, _ := net.SplitHostPort(ln.Addr().String())

	if !probeDaemonSSH("127.0.0.1", port) {
		t.Error("expected true for live port")
	}
}

// VALIDATES: Dead SSH port detected, returns false (no daemon)
// PREVENTS: False positive causing editor to skip ephemeral daemon

func TestStalePortDetection(t *testing.T) {
	if probeDaemonSSH("127.0.0.1", "1") {
		t.Error("expected false for unreachable port")
	}
}

// TestEditRefusesWithoutStore proves a missing store does not become a loose editor.
func TestEditRefusesWithoutStore(t *testing.T) {
	code := cmdEditWithStorage(nil, []string{filepath.Join(t.TempDir(), "ze.conf")})

	if code != exitError {
		t.Errorf("expected exit code %d, got %d", exitError, code)
	}
}

// TestEditorExecutorAsksForTheDispatcherJSON covers the `ze config edit --daemon`
// call site on the SSH exec channel.
//
// The editor hands its executor to internal/component/cli's Model, and that
// Model renders the residual pipe chain itself (model_mode.go,
// executeOperationalCommand). An answer the daemon already
// rendered in the configured format cannot be rendered a second time, so this
// executor asks for the dispatcher's JSON.
//
// VALIDATES: spec-fixit-cli-format-default-everywhere AC-9, AC-10.
// PREVENTS: `| json` inside the editor's command mode answering whatever
// `environment cli format default` says, and the dashboard failing to parse.
func TestEditorExecutorAsksForTheDispatcherJSON(t *testing.T) {
	var sent []string
	original := execEditorCommand
	execEditorCommand = func(_ sshclient.Credentials, command string, body io.Writer) (sshclient.Answer, error) {
		sent = append(sent, command)
		_, err := io.WriteString(body, `{"version":"1.2.3"}`)
		return sshclient.Answer{}, err
	}
	t.Cleanup(func() { execEditorCommand = original })

	output, err := sshCommandExecutor(sshclient.Credentials{})("show version")
	if err != nil {
		t.Fatalf("editor executor: %v", err)
	}
	if output.Text != `{"version":"1.2.3"}` {
		t.Errorf("editor executor answered %q, want the dispatcher's JSON", output.Text)
	}
	if len(sent) != 1 || sent[0] != "show version | raw" {
		t.Errorf("editor executor sent %v, want [\"show version | raw\"]", sent)
	}
}

// TestEditorExecutorCarriesTheWarnings asks what the editor's session is given
// of a command that warns, when it answers and when it fails.
//
// VALIDATES: the warning text of the answer frame reaches CommandOutput.Warning,
// which the session shows above the answer or the error, and stays out of Text.
// PREVENTS: `ze config edit` showing an answer as clean when `ze <command>`
// prints a warning about it.
// MUTATION: leave Warning out of the CommandOutput; both cases go red.
func TestEditorExecutorCarriesTheWarnings(t *testing.T) {
	const warning = "warning: the store is read-only"
	failure := errors.New("no such peer")
	for name, want := range map[string]error{"answered": nil, "failed": failure} {
		t.Run(name, func(t *testing.T) {
			original := execEditorCommand
			execEditorCommand = func(_ sshclient.Credentials, _ string, body io.Writer) (sshclient.Answer, error) {
				if _, err := io.WriteString(body, "{\"ok\":\"yes\"}\n"); err != nil {
					return sshclient.Answer{}, err
				}
				return sshclient.Answer{Warnings: warning}, want
			}
			t.Cleanup(func() { execEditorCommand = original })

			output, err := sshCommandExecutor(sshclient.Credentials{})("show version")
			if !errors.Is(err, want) {
				t.Fatalf("editor executor error = %v, want %v", err, want)
			}
			if output.Warning != warning {
				t.Errorf("warning = %q, want %q", output.Warning, warning)
			}
			if output.Text != `{"ok":"yes"}` {
				t.Errorf("text = %q, want the answer alone", output.Text)
			}
		})
	}
}

// TestEphemeralDaemonArgvCarriesCommandLinePlugins proves ephemeralDaemonArgv
// forwards every recorded global --plugin selector before `start` in record
// order, and builds today's exact argv when no command-line plugin is recorded.
//
// VALIDATES: AC-18: with recorded plugins, ephemeralDaemonArgv emits one
// `--plugin <name>` pair per entry before `start`, followed by extraArgs and
// optional configPath; with an empty record, it emits `<exe> start ...`.
// PREVENTS: `ze --plugin <name> config edit` spawning an ephemeral daemon whose
// dispatcher records no plugins, causing its SSH editor to judge without them.
func TestEphemeralDaemonArgvCarriesCommandLinePlugins(t *testing.T) {
	saved := config.CommandLinePlugins()
	t.Cleanup(func() { config.RecordCommandLinePlugins(saved) })

	cases := []struct {
		name       string
		plugins    []string
		exe        string
		extraArgs  []string
		configPath string
		want       []string
	}{
		{
			name:       "single plugin with web flags and config path",
			plugins:    []string{"ze.flowspec-firewall"},
			exe:        "/usr/bin/ze",
			extraArgs:  []string{"--web", "3443", "--insecure-web"},
			configPath: "/etc/ze/router.conf",
			want:       []string{"/usr/bin/ze", "--plugin", "ze.flowspec-firewall", "start", "--web", "3443", "--insecure-web", "/etc/ze/router.conf"},
		},
		{
			name:       "multiple plugins preserved in record order before start",
			plugins:    []string{"ze.flowspec-firewall", "ze.hostname"},
			exe:        "/usr/bin/ze",
			extraArgs:  nil,
			configPath: "/etc/ze/router.conf",
			want:       []string{"/usr/bin/ze", "--plugin", "ze.flowspec-firewall", "--plugin", "ze.hostname", "start", "/etc/ze/router.conf"},
		},
		{
			name:       "empty record matches plain argv with extraArgs and path",
			plugins:    nil,
			exe:        "/usr/bin/ze",
			extraArgs:  []string{"--web", "3443"},
			configPath: "/etc/ze/router.conf",
			want:       []string{"/usr/bin/ze", "start", "--web", "3443", "/etc/ze/router.conf"},
		},
		{
			name:       "empty record and empty config path omits path",
			plugins:    nil,
			exe:        "/usr/bin/ze",
			extraArgs:  nil,
			configPath: "",
			want:       []string{"/usr/bin/ze", "start"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			config.RecordCommandLinePlugins(tc.plugins)
			got := ephemeralDaemonArgv(tc.exe, tc.extraArgs, tc.configPath)
			if !slices.Equal(got, tc.want) {
				t.Errorf("ephemeralDaemonArgv = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestEphemeralDaemonEnvOverridesOperatorSpellings proves the ephemeral
// daemon reads the store folder and SSH address file the editor chose, whatever
// spelling of those keys the operator's own environment exports.
//
// VALIDATES: ephemeralDaemonEnv leaves one entry per key, read through
// env.LookupIn exactly as the child daemon reads it: a dotted operator spelling
// (`ze.config.dir`), an underscore one (`ZE_CONFIG_DIR`) and a lower-case one
// all lose to the editor's choice, and unrelated entries are kept.
// PREVENTS: an operator's exported `ze.config.dir` winning over the appended
// `ZE_CONFIG_DIR`, so `ze config edit` drives a daemon serving another store.
func TestEphemeralDaemonEnvOverridesOperatorSpellings(t *testing.T) {
	cases := []struct {
		name    string
		environ []string
	}{
		{name: "no operator setting", environ: []string{"HOME=/home/op"}},
		{name: "dotted spelling", environ: []string{"HOME=/home/op", "ze.config.dir=/other", "ze.ssh.ephemeral=/other.addr"}},
		{name: "underscore spelling", environ: []string{"HOME=/home/op", "ZE_CONFIG_DIR=/other", "ZE_SSH_EPHEMERAL=/other.addr"}},
		{name: "every spelling", environ: []string{"ze.config.dir=/a", "HOME=/home/op", "ZE_CONFIG_DIR=/b", "ze_config_dir=/c", "ze.ssh.ephemeral=/d"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ephemeralDaemonEnv(tc.environ, "tmp/ephemeral-ssh-1.addr", "/srv/edge")
			if dir := env.LookupIn(got, "ze.config.dir"); dir != "/srv/edge" {
				t.Errorf("daemon reads ze.config.dir %q, want %q (environment %v)", dir, "/srv/edge", got)
			}
			if addr := env.LookupIn(got, "ze.ssh.ephemeral"); addr != "tmp/ephemeral-ssh-1.addr" {
				t.Errorf("daemon reads ze.ssh.ephemeral %q, want %q (environment %v)", addr, "tmp/ephemeral-ssh-1.addr", got)
			}
			if home := env.LookupIn(got, "HOME"); home != "/home/op" {
				t.Errorf("unrelated HOME = %q, want it kept (environment %v)", home, got)
			}
			var settings int
			for _, entry := range got {
				name, _, _ := strings.Cut(entry, "=")
				if env.Normalize(name) == env.Normalize("ze.config.dir") {
					settings++
				}
			}
			if settings != 1 {
				t.Errorf("environment carries %d spellings of ze.config.dir, want 1: %v", settings, got)
			}
		})
	}
}
