// Design: docs/functional-tests.md -- the show rib checks, a receive store that stops answering
// Related: register_show_rib_silent_store.go -- the registration of this check
// Related: show_rib_answer.go -- the single `ze cli` runs it judges
// Related: signal_plugin_fixture.go -- pluginProcessID, which reads the store's pid from the daemon

package fixture

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// showRIBSilentStorePlugin is the endpoint name of the forked receive store.
	showRIBSilentStorePlugin   = "adj-rib-in"
	showRIBSilentStoreRefused  = "show rib bgp | limit rpki invalid"
	showRIBSilentStoreRecovers = "show rib bgp | limit rpki invalid | json compact"
	showRIBSilentStorePrefix   = `"prefix":"10.0.3.0/24"`
	// showRIBSilentStoreRun ends a client that hangs on the silent store.
	showRIBSilentStoreRun = 25 * time.Second
	// showRIBSilentStoreBound is the longest a refusal may take. The daemon
	// gives the store ribevents.GateLookupTimeout, 5 seconds, and the rest is
	// the client's start on a loaded host.
	showRIBSilentStoreBound = 20 * time.Second
)

// showRIBSilentStoreTexts are what the refusal must tell the operator: the
// problem, the command that did not answer, and where to look.
var showRIBSilentStoreTexts = [...]string{
	"the RFC 6811 validation state could not be read",
	"request bgp adj-rib-in eligibility",
	"ze doctor",
}

// silentStoreRefusal is how one client run ended while the store was stopped.
type silentStoreRefusal struct {
	code    int
	stdout  string
	stderr  string
	elapsed time.Duration
}

// showRIBSilentStore implements `le test fixture plugin/show-rib-silent-store`.
// It stops the forked receive store with SIGSTOP, so its connection stays open
// and its answers do not come, and requires `show rib bgp | limit rpki` to
// refuse the whole answer in time. It then resumes the store and requires the
// route to be answered again, in one run.
func showRIBSilentStore(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("usage: plugin/show-rib-silent-store")
	}
	checkCtx, cancel := showRIBCheckContext(ctx)
	defer cancel()
	list, err := showRIBAnswer(checkCtx, signalPluginCommand)
	if err != nil {
		return err
	}
	pid, err := pluginProcessID(list, showRIBSilentStorePlugin)
	if err != nil {
		return err
	}
	refusal, err := askSilentStore(checkCtx, pid)
	if err != nil {
		return err
	}
	if err := judgeSilentStoreRefusal(&refusal); err != nil {
		return fmt.Errorf("`ze cli -c %s` with %s stopped: %w; stdout: %q; stderr: %q", showRIBSilentStoreRefused,
			showRIBSilentStorePlugin, err, awaitAnswerTail(refusal.stdout), awaitAnswerTail(refusal.stderr))
	}
	if err := showRIBCheck(checkCtx, showRIBSilentStoreRecovers, func(answer string) error {
		if !strings.Contains(answer, showRIBSilentStorePrefix) {
			return fmt.Errorf("%s resumed, and the answer still lacks %s", showRIBSilentStorePlugin, showRIBSilentStorePrefix)
		}
		return nil
	}); err != nil {
		return err
	}
	var tb textbuf.Buffer
	return tb.Str("OK: silent forked adj-rib-in refused within ").Float2(refusal.elapsed.Seconds()).
		Str("s and recovered after SIGCONT\n").StdOut()
}

// askSilentStore runs the client once while pid is stopped, and resumes pid
// before it returns, whatever the client did.
func askSilentStore(ctx context.Context, pid int) (refusal silentStoreRefusal, err error) {
	if err := syscall.Kill(pid, syscall.SIGSTOP); err != nil {
		return silentStoreRefusal{}, fmt.Errorf("stop %s, pid %d: %w", showRIBSilentStorePlugin, pid, err)
	}
	defer func() {
		if resumeErr := syscall.Kill(pid, syscall.SIGCONT); resumeErr != nil {
			err = errors.Join(err, fmt.Errorf("resume %s, pid %d: %w", showRIBSilentStorePlugin, pid, resumeErr))
		}
	}()
	runCtx, cancel := context.WithTimeout(ctx, showRIBSilentStoreRun)
	defer cancel()
	start := time.Now()
	code, stdout, stderr, err := runZeCLICaptured(runCtx, showRIBSilentStoreRefused)
	refusal = silentStoreRefusal{code: code, stdout: stdout, stderr: stderr, elapsed: time.Since(start)}
	// A client the deadline killed has an exit status too, and it is no refusal.
	if runCtx.Err() != nil {
		return refusal, fmt.Errorf("`ze cli -c %s` had not answered after %s with %s stopped: %w",
			showRIBSilentStoreRefused, refusal.elapsed.Round(time.Millisecond), showRIBSilentStorePlugin, runCtx.Err())
	}
	if err != nil {
		return refusal, fmt.Errorf("run `ze cli -c %s`: %w", showRIBSilentStoreRefused, err)
	}
	return refusal, nil
}

// judgeSilentStoreRefusal requires a refusal of the whole answer, with its
// three texts on stderr, inside the bound.
func judgeSilentStoreRefusal(refusal *silentStoreRefusal) error {
	if refusal.code == 0 {
		return errors.New("the client exited 0, want a refusal")
	}
	if refusal.code < 0 {
		return errors.New("a signal ended the client, want a refusal")
	}
	if strings.Contains(refusal.stdout, `"routes"`) {
		return errors.New("the refusal carries a routes list")
	}
	for _, text := range showRIBSilentStoreTexts {
		if !strings.Contains(refusal.stderr, text) {
			return fmt.Errorf("the refusal does not say %q", text)
		}
	}
	if refusal.elapsed > showRIBSilentStoreBound {
		return fmt.Errorf("the refusal took %s, want at most %s",
			refusal.elapsed.Round(time.Millisecond), showRIBSilentStoreBound)
	}
	return nil
}
