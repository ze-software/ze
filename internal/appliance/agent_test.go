// Design: docs/architecture/appliance/builder.md -- passphrase agent tests

package appliance

import (
	"bytes"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/creack/pty"

	"github.com/ze-software/ze/internal/core/env"
)

// agentTestWait bounds every wait on an agent. It is far above the agent's own
// socket check, so only an agent that never ends reaches it.
const agentTestWait = 20 * time.Second

// useAgentDir points the agent socket at a directory of this test. The path
// stays short for the sun_path limit, which t.TempDir exceeds on macOS.
func useAgentDir(t *testing.T) {
	t.Helper()
	dir, err := os.MkdirTemp("", "ze-agent-") //nolint:usetesting // the socket path must stay short
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) }) //nolint:errcheck // test cleanup
	t.Setenv("XDG_RUNTIME_DIR", dir)
}

// setPassphraseVariable sets the environment source for one test.
func setPassphraseVariable(t *testing.T, value string) {
	t.Helper()
	t.Setenv("ZE_APPLIANCE_PASSPHRASE", value)
	env.ResetCache()
}

// startUnlock runs `appliance unlock` as an operator does: the command reads
// the passphrase from a terminal, then serves it. It returns once the agent
// accepts a connection. The returned channel is closed when the command ends.
func startUnlock(t *testing.T, passphrase string) <-chan struct{} {
	t.Helper()
	ptmx, tty, err := pty.Open()
	if err != nil {
		t.Fatalf("open pty: %v", err)
	}
	// Absent before the first agent, the first agent's socket before a second.
	before, _ := os.Lstat(agentSocketPath()) //nolint:errcheck // nil means absent

	stdin := os.Stdin
	os.Stdin = tty
	ended := make(chan struct{})
	code := exitError
	go func() {
		defer close(ended)
		code = runUnlock([]string{"--duration", "5m"})
	}()
	t.Cleanup(func() {
		StopAgent() //nolint:errcheck // the test may have stopped it already
		waitUnlockEnd(t, ended)
		os.Stdin = stdin
		ptmx.Close() //nolint:errcheck // test cleanup
		tty.Close()  //nolint:errcheck // test cleanup
		if code != exitOK {
			t.Errorf("unlock returned %d, want %d", code, exitOK)
		}
	})

	if _, err := ptmx.WriteString(passphrase + "\n"); err != nil {
		t.Fatalf("type the passphrase: %v", err)
	}
	deadline := time.Now().Add(agentTestWait)
	for time.Now().Before(deadline) {
		select {
		case <-ended:
			t.Fatal("unlock ended before it served the passphrase")
		default:
		}
		now, err := os.Lstat(agentSocketPath())
		if err == nil && (before == nil || !os.SameFile(before, now)) {
			var dialer net.Dialer
			conn, dialErr := dialer.DialContext(t.Context(), "unix", agentSocketPath())
			if dialErr == nil {
				// Reading the answer orders this goroutine after the agent's
				// own read of os.Stdin, which the next call replaces.
				_, readErr := io.ReadAll(conn)
				conn.Close() //nolint:errcheck // probe only
				if readErr != nil {
					t.Fatalf("read the agent's answer: %v", readErr)
				}
				return ended
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("unlock never served its socket")
	return ended
}

func waitUnlockEnd(t *testing.T, ended <-chan struct{}) {
	t.Helper()
	select {
	case <-ended:
	case <-time.After(agentTestWait):
		t.Fatal("the agent still runs after it was stopped or replaced")
	}
}

// serveAgentAnswer listens on the agent socket and gives every caller the same
// raw answer, so a test controls the bytes a client reads.
func serveAgentAnswer(t *testing.T, answer string) {
	t.Helper()
	useAgentDir(t)
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: agentSocketPath(), Net: "unix"})
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			conn.Write([]byte(answer)) //nolint:errcheck // the client reports a short answer
			conn.Close()               //nolint:errcheck // test server
		}
	}()
	t.Cleanup(func() {
		listener.Close() //nolint:errcheck // test cleanup
		<-ended
	})
}

// secretFiles reads every file under an appliance's secrets directory.
func secretFiles(t *testing.T, dir, name string) map[string][]byte {
	t.Helper()
	files := map[string][]byte{}
	err := filepath.WalkDir(SecretsDir(dir, name), func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		data, readErr := os.ReadFile(path) //nolint:gosec // test directory
		files[path] = data
		return readErr
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// VALIDATES: a command opens an appliance encrypted with the passphrase typed
// at `appliance unlock`, whatever the passphrase's length.
// PREVENTS: the agent handing out a value derived from the passphrase, which
// opens nothing. The variable holds another value, so only the agent can serve.
func TestUnlockedAgentOpensTheAppliance(t *testing.T) {
	for _, tc := range []struct{ name, passphrase string }{
		{"shorter than a key", "pw"},
		{"longer than a key", strings.Repeat("correct horse ", 6)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := initTestAppliance(t, "lab", []byte(tc.passphrase))
			useAgentDir(t)
			t.Setenv("ZE_APPLIANCE_NEW_PASSPHRASE", "new-pass")
			setPassphraseVariable(t, "not-the-passphrase")
			startUnlock(t, tc.passphrase)

			if code := runRekey([]string{"lab"}); code != exitOK {
				t.Fatalf("rekey with the agent running returned %d, want %d", code, exitOK)
			}
			if _, err := readSecret(secretFilePath(dir, "lab", "password.hash"), []byte("new-pass")); err != nil {
				t.Fatalf("password.hash after rekey: %v", err)
			}
		})
	}
}

// VALIDATES: an archive exported with the agent running opens with the
// passphrase the operator typed at `appliance unlock`.
// PREVENTS: a disaster-recovery archive sealed with a value nobody can type.
func TestExportWithAgentOpensWithTheTypedPassphrase(t *testing.T) {
	const typed = "typed-passphrase"
	initTestAppliance(t, "lab", []byte(typed))
	useAgentDir(t)
	setPassphraseVariable(t, "")
	startUnlock(t, typed)

	out := t.TempDir()
	t.Chdir(out)
	if code := runExport([]string{"lab"}); code != exitOK {
		t.Fatalf("export returned %d, want %d", code, exitOK)
	}

	names, err := importArchive(filepath.Join(out, "lab.ze.enc"), []byte(typed), t.TempDir(), false)
	if err != nil {
		t.Fatalf("the archive does not open with the typed passphrase: %v", err)
	}
	if len(names) != 1 {
		t.Fatalf("imported %v, want [lab]", names)
	}
	if names[0] != "lab" {
		t.Errorf("imported %v, want [lab]", names)
	}
}

// VALIDATES: `unlock --stop` ends the agent, and a second `unlock` replaces
// the first, whose exit leaves the second agent's socket in place.
// PREVENTS: an agent that keeps the passphrase in memory after it was stopped.
func TestUnlockStopAndReplaceEndTheAgent(t *testing.T) {
	useAgentDir(t)
	setPassphraseVariable(t, "")

	first := startUnlock(t, "first")
	second := startUnlock(t, "second")
	waitUnlockEnd(t, first)

	got, source, err := ResolvePassphrase(nil)
	if err != nil {
		t.Fatalf("resolve after the first agent ended: %v", err)
	}
	if string(got) != "second" {
		t.Errorf("resolved %q, want %q", got, "second")
	}
	if source != passphraseFromAgent {
		t.Errorf("source = %q, want %q", source, passphraseFromAgent)
	}

	if code := runUnlock([]string{"--stop"}); code != exitOK {
		t.Fatalf("unlock --stop returned %d, want %d", code, exitOK)
	}
	waitUnlockEnd(t, second)
}

// VALIDATES: an empty or cut answer from a running agent is an error that
// names the agent and the command that replaces it.
// PREVENTS: an empty passphrase, or a silent use of the variable or the prompt
// while an agent runs.
func TestAgentShortAnswerIsAnError(t *testing.T) {
	for _, tc := range []struct{ name, answer string }{
		{"nothing", ""},
		{"empty passphrase", "\n"},
		{"cut passphrase", "typed-pa"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			serveAgentAnswer(t, tc.answer)
			setPassphraseVariable(t, "from-the-variable")

			got, source, err := ResolvePassphrase(func() ([]byte, error) {
				t.Error("the prompt was asked while an agent runs")
				return []byte("from-the-prompt"), nil
			})
			if err == nil {
				t.Fatalf("resolved %q from %q, want an error", got, source)
			}
			if len(got) != 0 {
				t.Errorf("the error carries passphrase %q", got)
			}
			assertAgentRefusal(t, err.Error())
		})
	}
}

// VALIDATES: export shows the operator the agent's failure and writes nothing.
// PREVENTS: the export command replacing that failure with its own message.
func TestExportReportsTheAgentFailure(t *testing.T) {
	initTestAppliance(t, "lab", []byte("typed"))
	serveAgentAnswer(t, "typ")
	out := t.TempDir()
	t.Chdir(out)

	code := exitOK
	stderr := captureStderr(t, func() { code = runExport([]string{"lab"}) })
	if code != exitError {
		t.Errorf("export returned %d, want %d", code, exitError)
	}
	assertAgentRefusal(t, stderr)
	if _, err := os.Stat(filepath.Join(out, "lab.ze.enc")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("export wrote an archive (stat error %v)", err)
	}
}

func assertAgentRefusal(t *testing.T, text string) {
	t.Helper()
	for _, want := range []string{
		"the passphrase agent did not hand over a passphrase",
		agentSocketPath(),
		"\nfix: ./bin/ze-host appliance unlock",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the refusal lacks %q:\n%s", want, text)
		}
	}
}

// VALIDATES: a command that finds no passphrase says what is missing, why it
// needs it, and what to run or set, for the commands with a prompt as well.
// PREVENTS: a refusal that names no fix.
func TestNoPassphraseRefusalNamesTheFix(t *testing.T) {
	initTestAppliance(t, "lab", []byte("typed"))
	useAgentDir(t)
	setPassphraseVariable(t, "")

	devNull, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	stdin := os.Stdin
	os.Stdin = devNull
	t.Cleanup(func() {
		os.Stdin = stdin
		devNull.Close() //nolint:errcheck // test cleanup
	})
	t.Chdir(t.TempDir())

	for _, tc := range []struct {
		name string
		run  func() int
	}{
		{"assemble", func() int { return runAssemble([]string{"lab"}) }},
		{"passwd", func() int { return runPasswd([]string{"lab"}) }},
		{"export", func() int { return runExport([]string{"lab"}) }},
		{"import", func() int { return runImport([]string{"lab.ze.enc"}) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code := exitOK
			stderr := captureStderr(t, func() { code = tc.run() })
			if code != exitError {
				t.Errorf("returned %d, want %d", code, exitError)
			}
			for _, want := range []string{
				"no appliance passphrase is available",
				"no passphrase agent is running",
				"ZE_APPLIANCE_PASSPHRASE",
				"\nfix: ./bin/ze-host appliance unlock\n",
			} {
				if !strings.Contains(stderr, want) {
					t.Errorf("the refusal lacks %q:\n%s", want, stderr)
				}
			}
		})
	}
}

// VALIDATES: when the agent holds a passphrase that does not open the
// appliance, each command says so and changes nothing. The first three write a
// secret without reading one, and export seals an archive.
// PREVENTS: a secret or an archive sealed under a mistyped passphrase.
func TestAgentPassphraseThatDoesNotOpenTheAppliance(t *testing.T) {
	dir := initTestAppliance(t, "lab", []byte("typed"))
	certFile, keyFile := filepath.Join(dir, "own.pem"), filepath.Join(dir, "own.key")
	certPEM, err := os.ReadFile(filepath.Join(tLSDir(dir, "lab"), "cert.pem")) //nolint:gosec // test directory
	if err != nil {
		t.Fatal(err)
	}
	keyPEM, err := readSecret(filepath.Join(tLSDir(dir, "lab"), "key.pem"), []byte("typed"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(certFile, certPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyFile, keyPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	serveAgentAnswer(t, "mistyped\n")
	setPassphraseVariable(t, "")
	out := t.TempDir()
	t.Chdir(out)

	for _, tc := range []struct {
		name string
		run  func() int
	}{
		{"passwd", func() int { return runPasswd([]string{"lab"}) }},
		{"key generate", func() int { return runKeyGenerate([]string{"lab"}) }},
		{"replace-cert", func() int { return runReplaceCert([]string{"--cert", certFile, "--key", keyFile, "lab"}) }},
		{"assemble", func() int { return runAssemble([]string{"lab"}) }},
		{"export", func() int { return runExport([]string{"lab"}) }},
		{"export all", func() int { return runExport([]string{"--all"}) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := secretFiles(t, dir, "lab")
			code := exitOK
			stderr := captureStderr(t, func() { code = tc.run() })
			if code != exitError {
				t.Errorf("returned %d, want %d", code, exitError)
			}
			for _, want := range []string{"decryption failed", "passphrase agent", "\nfix: ./bin/ze-host appliance unlock\n"} {
				if !strings.Contains(stderr, want) {
					t.Errorf("the refusal lacks %q:\n%s", want, stderr)
				}
			}
			after := secretFiles(t, dir, "lab")
			if len(after) != len(before) {
				t.Errorf("the secrets directory holds %d files, want %d", len(after), len(before))
			}
			for path, data := range before {
				if !bytes.Equal(after[path], data) {
					t.Errorf("%s changed", path)
				}
			}
			archives, globErr := filepath.Glob(filepath.Join(out, "*.ze.enc"))
			if globErr != nil {
				t.Fatal(globErr)
			}
			if len(archives) != 0 {
				t.Errorf("wrote %v", archives)
			}
		})
	}
}
