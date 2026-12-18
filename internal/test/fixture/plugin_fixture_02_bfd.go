// Design: docs/architecture/bfd.md -- BFD authentication functional fixtures

package fixture

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/component/config/storage"
)

// bfdSimplePasswordTooLong02 is the substring parseAuthConfig
// (internal/component/bfd/config.go) writes when a Simple Password exceeds the
// sixteen bytes RFC 5880 Section 6.7.2 allows.
const bfdSimplePasswordTooLong02 = "simple-password secret is 17 bytes"

// bfdRunBudget02 answers how long one daemon run may take to reach a state the
// scenario waits for, and bfdShutdownBudget02 how long it may take to exit on
// SIGTERM. Both derive from the test budget: the scenario runs two daemons and
// stops each, so 2x35% plus 2x10% stays inside it. A fresh daemon creates and
// fsyncs its store before it starts any plugin, and on a machine whose disk is
// saturated that alone was measured past a fixed 12s.
func bfdRunBudget02() time.Duration { return WaitBudget(35, 12*time.Second) }

func bfdShutdownBudget02() time.Duration { return WaitBudget(10, 5*time.Second) }

func init() {
	Register("plugin/bfd-auth-meticulous-persist", bfdAuthMeticulousPersist02)
	Register("plugin/bfd-auth-mismatch", bfdAuthMismatch02)
}

type syncBuffer02 struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *syncBuffer02) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *syncBuffer02) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

type bfdDaemon02 struct {
	cmd     *exec.Cmd
	log     syncBuffer02
	started time.Time
	done    chan error
}

func bfdConfig02(stateDir string) string {
	return fmt.Sprintf(`environment {
}

bfd {
	enabled true;
	persist-dir %q;
	profile fast-meticulous {
		detect-multiplier 3
		desired-min-tx-us 50000
		required-min-rx-us 50000
		auth {
			type meticulous-keyed-sha1
			key-id 1
			secret "k-persist"
		}
	}
	single-hop-session 203.0.113.9 {
		profile fast-meticulous
	}
}
`, stateDir)
}

func startBFDDaemon02(ctx context.Context, stateDir string) (*bfdDaemon02, error) {
	d := &bfdDaemon02{started: time.Now(), done: make(chan error, 1)}
	configPath := filepath.Join(stateDir, "ze.conf")
	if err := os.WriteFile(configPath, []byte(bfdConfig02(stateDir)), 0o600); err != nil {
		return nil, err
	}
	d.cmd = exec.CommandContext(ctx, "ze", "start", configPath) //nolint:gosec // the fixture chooses the program and its arguments
	d.cmd.Stdout = &d.log
	d.cmd.Stderr = &d.log
	d.cmd.Env = append(os.Environ(), "ze.log.bfd=debug", "ze.bfd.test-parallel=true")
	if err := d.cmd.Start(); err != nil {
		return nil, err
	}
	go func() { d.done <- d.cmd.Wait() }()
	return d, nil
}

func (d *bfdDaemon02) waitFor02(ctx context.Context, what string, interval time.Duration, predicate func() bool) error {
	deadline := d.started.Add(bfdRunBudget02())
	for time.Now().Before(deadline) {
		if predicate() {
			return nil
		}
		select {
		case err := <-d.done:
			d.done <- err
			if err != nil {
				return fmt.Errorf("ze exited (%w) before %s\n%s", err, what, d.log.String())
			}
			return fmt.Errorf("ze exited (<nil>) before %s\n%s", what, d.log.String())
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(interval):
		}
	}
	_ = d.abandon02()
	return fmt.Errorf("gave up after %s waiting for %s\n%s", bfdRunBudget02(), what, d.log.String())
}

func (d *bfdDaemon02) stop02() (string, error) {
	if err := d.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		return d.log.String(), err
	}
	select {
	case err := <-d.done:
		captured := d.log.String()
		if captured != "" {
			fmt.Fprint(os.Stderr, captured)
		}
		if err != nil {
			return captured, fmt.Errorf("ze exited after SIGTERM: %w", err)
		}
		return captured, nil
	case <-time.After(bfdShutdownBudget02()):
		captured := d.log.String()
		_ = d.abandon02()
		return captured, fmt.Errorf("ze did not exit within %s of SIGTERM\n%s", bfdShutdownBudget02(), captured)
	}
}

func (d *bfdDaemon02) abandon02() error {
	if d.cmd.ProcessState != nil && d.cmd.ProcessState.Exited() {
		return nil
	}
	if err := d.cmd.Process.Kill(); err != nil {
		return err
	}
	select {
	case <-d.done: //nolint:errcheck // This stops the daemon; only its exit matters.
	case <-time.After(2 * time.Second):
	}
	return nil
}

type storeProbe02 struct {
	store string
	key   string
}

func (p *storeProbe02) seq02(deadline time.Time) int {
	if time.Now().After(deadline) {
		return 0
	}
	store, err := storage.OpenReadOnly(p.store, p.store)
	if err != nil {
		return 0
	}
	defer func() { _ = store.Close() }()
	if p.key == "" {
		keys, err := store.ListKeys("meta/bfd/auth/")
		if err != nil {
			return 0
		}
		for _, key := range keys {
			p.key = key
			break
		}
		if p.key == "" {
			return 0
		}
	}
	got, err := store.ReadKey(p.key)
	if err != nil {
		return 0
	}
	seq, err := strconv.Atoi(strings.TrimSpace(string(got)))
	if err != nil {
		return 0
	}
	return seq
}

var restoredSequence02 = regexp.MustCompile(`bfd auth sequence restored.*?seq=(\d+)`)

func restoredSeq02(log string) int {
	match := restoredSequence02.FindStringSubmatch(log)
	if len(match) != 2 {
		return 0
	}
	seq, _ := strconv.Atoi(match[1])
	return seq
}

func bfdAuthMeticulousPersist02(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("bfd persistence fixture takes no arguments")
	}
	stateDir, err := os.MkdirTemp(".", "ze-bfd-auth-persist-")
	if err != nil {
		return err
	}
	stateDir, err = filepath.Abs(stateDir)
	if err != nil {
		return err
	}
	probe := &storeProbe02{store: stateDir}
	first, err := startBFDDaemon02(ctx, stateDir)
	if err != nil {
		return err
	}
	if err := first.waitFor02(ctx, "'bfd plugin running'", 50*time.Millisecond, func() bool {
		return strings.Contains(first.log.String(), "bfd plugin running")
	}); err != nil {
		return fmt.Errorf("first run did not reach 'bfd plugin running': %w", err)
	}
	if err := first.waitFor02(ctx, "a sequence reached the state tree", 250*time.Millisecond, func() bool {
		return probe.seq02(first.started.Add(bfdRunBudget02())) > 0
	}); err != nil {
		return fmt.Errorf("first run never persisted a sequence: %w", err)
	}
	captured1, err := first.stop02()
	if err != nil {
		return err
	}
	if restoredSeq02(captured1) != 0 {
		return fmt.Errorf("first (fresh) run restored a sequence unexpectedly")
	}

	second, err := startBFDDaemon02(ctx, stateDir)
	if err != nil {
		return err
	}
	if err := second.waitFor02(ctx, "'bfd plugin running'", 50*time.Millisecond, func() bool {
		return strings.Contains(second.log.String(), "bfd plugin running")
	}); err != nil {
		return fmt.Errorf("second run did not reach 'bfd plugin running': %w", err)
	}
	if err := second.waitFor02(ctx, "the restored-sequence log line", 50*time.Millisecond, func() bool {
		return restoredSeq02(second.log.String()) > 0
	}); err != nil {
		return fmt.Errorf("second run did not restore a persisted sequence from the state tree: %w", err)
	}
	captured2, err := second.stop02()
	if err != nil {
		return err
	}
	seq := restoredSeq02(captured2)
	if seq <= 0 {
		return fmt.Errorf("restored sequence vanished from the second run log")
	}
	fmt.Fprintf(os.Stderr, "OK: TX sequence persisted and restored across restart (seq=%d)\n", seq)
	return nil
}

// bfdAuthMismatch02 drives the one auth configuration the parser refuses on a
// length ground: a Simple Password of seventeen bytes. RFC 5880 Section 6.7.2
// bounds the password at 1 to 16 bytes, because the Auth Len field carries the
// password length plus three, so a longer password has no wire encoding.
func bfdAuthMismatch02(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("bfd auth mismatch fixture takes no arguments")
	}
	config := `environment {
}

bfd {
	enabled true;
	profile too-long {
		auth {
			type simple-password
			key-id 1
			secret "seventeen bytes!!"
		}
	}
}
`
	cmd := exec.CommandContext(ctx, "ze", "-")
	cmd.Stdin = strings.NewReader(config)
	var stdout, stderr syncBuffer02
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	cmd.Env = append(os.Environ(), "ze.log.bfd=debug")
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	deadline := time.Now().Add(8 * time.Second)
	for !strings.Contains(stderr.String(), bfdSimplePasswordTooLong02) && time.Now().Before(deadline) {
		select {
		case <-done: //nolint:errcheck // The refusal on stderr is the verdict; only the exit matters here.
			deadline = time.Now()
		case <-ctx.Done():
			_ = cmd.Process.Kill()
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
	if cmd.ProcessState == nil || !cmd.ProcessState.Exited() {
		_ = cmd.Process.Signal(syscall.SIGTERM)
		select {
		case <-done: //nolint:errcheck // The refusal on stderr is the verdict; only the exit matters here.
		case <-time.After(3 * time.Second):
			_ = cmd.Process.Kill()
			select {
			case <-done: //nolint:errcheck // The refusal on stderr is the verdict; only the exit matters here.
			case <-time.After(2 * time.Second):
			}
		}
	}
	captured := stderr.String()
	if captured != "" {
		fmt.Fprint(os.Stderr, captured)
	}
	if !strings.Contains(captured, bfdSimplePasswordTooLong02) {
		return fmt.Errorf("missing required pattern: %s", bfdSimplePasswordTooLong02)
	}
	fmt.Fprintln(os.Stderr, "OK: over-long simple-password rejection observed")
	return nil
}
