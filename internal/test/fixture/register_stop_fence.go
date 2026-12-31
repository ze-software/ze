// Design: docs/architecture/api/process-protocol.md -- stop fact and post-fence drain seal (AC-8, AC-15)
// Overview: fixture.go -- fixture registry and observer helpers
// Related: register_drain_signal.go -- drain-exits and signal-during-drain fixtures
// Related: register_drain_protocol.go -- config-fence and drain-commit-refused fixtures

package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/test/plugins/fakedrain/drain"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func init() {
	// Both drivers stop the daemon with SIGTERM, not `request shutdown`, so
	// neither declares StopsDaemon: their .ci files assert ze's exit code, and
	// the runner already waits for that foreground daemon to exit on its own.
	Register("plugin/stop-fence-holder", stopFenceHolder)
	Register("plugin/stop-fence-exits", stopFenceExits)
	Register("plugin/drain-reload-refused", drainReloadRefused)
}

const (
	stopFenceExitsName     = "stop-fence-exits"
	stopFenceExitsMarker   = "stop-fence-exits.generation"
	stopFenceProbeCmd      = "show test stop-fence-exits probe"
	stopFenceLogPrefix     = "stop-fence-fixture: "
	stopFenceLogFailPrefix = "stop-fence-fixture: FAIL "
	stopFenceRouterIDOld   = "router-id 1.2.3.4"
	stopFenceRouterIDNew   = "router-id 2.2.2.2"
	stopFencePollAttempts  = 100
	stopFencePollInterval  = 20 * time.Millisecond

	drainReloadLogPrefix      = "drain-reload-fixture: "
	drainReloadLogFailPrefix  = "drain-reload-fixture: FAIL "
	drainReloadIgnoreMarker   = "fake-lifecycle-ignore.generation"
	drainReloadIgnoreExitCmd  = "request test lifecycle-ignore exit"
	drainReloadIgnoreProbeCmd = "show test lifecycle-ignore status"
)

var errStopFenceExitsLeft = errors.New("stop-fence-exits left during the config fence")

// stopFenceExits declares failure-policy restart and subscribes to BGP peer
// signal events. When the daemon announces SIGTERM (which runs right after
// SignalShutdownRequested and before awaitReloadWorker finishes the config
// fence), it closes its connection and exits. Starting a second generation
// fails the test (AC-8).
func stopFenceExits(ctx context.Context, _ []string) error {
	generation, err := bumpStopFenceExitsGeneration()
	if err != nil {
		return err
	}
	if generation > 1 {
		msg := stopFenceExitsName + " generation " + strconv.Itoa(generation) + " started"
		drain.Log(stopFenceLogFailPrefix + msg)
		err := errors.New(msg)
		ReportFailure(err)
		return err
	}

	declaration := &sdk.Registration{
		FailurePolicy: sdk.FailureRestart,
		Receives:      bgpReceiveDecls([]string{eventSignal}, nil),
		Commands:      []sdk.CommandDecl{{Name: stopFenceProbeCmd}},
	}
	declaration.Schemas = fixtureCommandSchemas(stopFenceExitsName, declaration.Commands)
	if declared, err := answerQuery(mergeObserverSends(declaration)); declared {
		return err
	}
	plugin, err := newObserver(stopFenceExitsName)
	if err != nil {
		return err
	}
	defer plugin.Close() //nolint:errcheck // may already be closed when exiting during the fence

	plugin.OnExecuteCommand(func(_ string, command string, _ []string, _ string, _ []sdk.PipeOperation) (string, any, error) {
		if command != stopFenceProbeCmd {
			return statusError, nil, fmt.Errorf("unknown command %q", command)
		}
		return statusDone, map[string]any{"generation": generation}, nil
	})

	var exitedOnFence atomic.Bool
	var exitOnce sync.Once
	plugin.OnEvent(func(event string) error {
		if !isSIGTERMEvent(event) {
			return nil
		}
		exitOnce.Do(func() {
			exitedOnFence.Store(true)
			drain.Log(stopFenceLogPrefix + "SIGTERM announced during config fence, exiting")
			plugin.Close() //nolint:errcheck,gosec // closing is the exit under test; its error changes no assertion
		})
		return errStopFenceExitsLeft
	})

	runErr := runObserver(ctx, plugin, declaration)
	if exitedOnFence.Load() {
		return nil
	}
	return runErr
}

// stopFenceHolder holds a SIGHUP reload open inside OnConfigApply, sends
// SIGTERM to enter the config fence, waits for stop-fence-exits to crash and
// be refused without retiring or writing a stop record while the fence is
// still open (before BeginDrain), releases OnConfigApply, and answers the
// subsequent drain round (AC-8, AC-2).
func stopFenceHolder(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: plugin/stop-fence-holder <config-file>")
	}
	configFile := args[0]

	declaration := &sdk.Registration{
		DrainHandler: true,
		WantsConfig:  []string{namespaceBGP},
		ApplyBudget:  drainFenceApplyBudget,
		DrainBudget:  drain.Budget,
	}
	if declared, err := answerQuery(mergeObserverSends(declaration)); declared {
		return err
	}
	plugin, err := newObserver("stop-fence-holder")
	if err != nil {
		return err
	}
	defer plugin.Close() //nolint:errcheck // fixture teardown; close error changes no assertion

	var reloadArmed atomic.Bool
	var applyHandled atomic.Bool
	var drainAnswered atomic.Bool

	plugin.OnConfigVerify(func([]sdk.ConfigSection) error {
		return nil
	})
	plugin.OnConfigApply(func([]sdk.ConfigDiffSection) error {
		if !reloadArmed.Load() {
			return nil
		}
		applyHandled.Store(true)
		drain.Log(stopFenceLogPrefix + "holding config apply")
		if err := sendDaemonSignal(syscall.SIGTERM); err != nil {
			failStopFence(err)
			return err
		}
		drain.Log(stopFenceLogPrefix + "sent SIGTERM during config apply")

		if err := verifyStopFenceState(ctx, plugin); err != nil {
			failStopFence(err)
			return err
		}
		drain.Log(stopFenceLogPrefix + "verified no retire and no stop record during fence")
		return nil
	})
	plugin.OnDrain(func(_ context.Context, input rpc.DrainInput) error {
		drain.Log(stopFenceLogPrefix + "drain received kind=" + input.Kind.String())
		if err := requireSingleGeneration(stopFenceExitsMarker, "stop-fence-exits during drain"); err != nil {
			failStopFence(err)
			return err
		}
		drainAnswered.Store(true)
		drain.Log(stopFenceLogPrefix + "drain answered")
		return nil
	})
	plugin.OnAllPluginsReady(func() error {
		go triggerStopFenceReload(ctx, configFile, &reloadArmed)
		return nil
	})

	runErr := runObserver(ctx, plugin, declaration)
	if !applyHandled.Load() {
		err := errors.New("config apply was never reached during stop-fence test")
		failStopFence(err)
		return errors.Join(err, runErr)
	}
	if !drainAnswered.Load() {
		err := errors.New("drain round did not reach stop-fence-holder after config fence")
		failStopFence(err)
		return errors.Join(err, runErr)
	}
	return runErr
}

func triggerStopFenceReload(ctx context.Context, configFile string, reloadArmed *atomic.Bool) {
	if err := p12AwaitDaemonReady(ctx); err != nil {
		failStopFence(err)
		return
	}
	if err := rewriteRouterID(configFile); err != nil {
		failStopFence(err)
		return
	}
	reloadArmed.Store(true)
	if err := sendDaemonSignal(syscall.SIGHUP); err != nil {
		failStopFence(err)
		return
	}
	drain.Log(stopFenceLogPrefix + "sent SIGHUP to enter config apply")
}

func verifyStopFenceState(ctx context.Context, plugin *sdk.Plugin) error {
	crashed := Poll(ctx, stopFencePollAttempts, stopFencePollInterval, func() bool {
		callCtx, cancel := context.WithTimeout(ctx, drainCommandTimeout)
		defer cancel()
		status, raw, err := plugin.DispatchCommand(callCtx, "show errors")
		if err != nil {
			return false
		}
		if status != statusDone {
			return false
		}
		text := string(raw)
		return strings.Contains(text, "doctor-plugin-crashed") && strings.Contains(text, stopFenceExitsName)
	})
	if !crashed {
		return errors.New("doctor-plugin-crashed for " + stopFenceExitsName + " never appeared during config fence")
	}

	callCtx, cancel := context.WithTimeout(ctx, drainCommandTimeout)
	defer cancel()
	status, warnRaw, err := plugin.DispatchCommand(callCtx, "show warnings")
	if err != nil {
		return fmt.Errorf("show warnings during fence: %w", err)
	}
	if status != statusDone {
		return fmt.Errorf("show warnings during fence status=%s", status)
	}
	warnText := string(warnRaw)
	if strings.Contains(warnText, "doctor-plugin-stopped") && strings.Contains(warnText, stopFenceExitsName) {
		return fmt.Errorf("unexpected doctor-plugin-stopped warning during config fence: %s", warnText)
	}

	status, subRaw, err := plugin.DispatchCommand(callCtx, "show system subsystem list")
	if err != nil {
		return fmt.Errorf("show system subsystem list during fence: %w", err)
	}
	if status != statusDone {
		return fmt.Errorf("show system subsystem list during fence status=%s", status)
	}
	if !strings.Contains(string(subRaw), stopFenceExitsName) {
		return fmt.Errorf("%s was retired during config fence; subsystems=%s", stopFenceExitsName, string(subRaw))
	}

	return requireSingleGeneration(stopFenceExitsMarker, stopFenceExitsName+" during fence")
}

// drainReloadRefused retires fake-lifecycle-ignore before shutdown, edits the
// config file, sends SIGTERM so BeginDrain runs, then sends `request reload`
// and SIGHUP while OnDrain holds the stop open. The reload MUST be refused as
// shutting down and MUST NOT restart fake-lifecycle-ignore (AC-15).
func drainReloadRefused(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: plugin/drain-reload-refused <config-file>")
	}
	configFile := args[0]

	declaration := &sdk.Registration{DrainHandler: true, DrainBudget: drain.Budget}
	if declared, err := answerQuery(mergeObserverSends(declaration)); declared {
		return err
	}
	plugin, err := newObserver("drain-reload-refused")
	if err != nil {
		return err
	}
	defer plugin.Close() //nolint:errcheck // fixture teardown; close error changes no assertion

	var drainAnswered atomic.Bool
	plugin.OnDrain(func(drainCtx context.Context, input rpc.DrainInput) error {
		drain.Log(drainReloadLogPrefix + "drain received kind=" + input.Kind.String())
		if err := assertReloadRefusedDuringDrain(drainCtx, plugin); err != nil {
			failDrainReload(err)
			return err
		}
		drainAnswered.Store(true)
		drain.Log(drainReloadLogPrefix + "reload refused during drain and down plugin stayed down")
		drain.Log(drainReloadLogPrefix + "drain answered")
		return nil
	})
	plugin.OnAllPluginsReady(func() error {
		go driveDownPluginThenStop(ctx, plugin, configFile)
		return nil
	})

	runErr := runObserver(ctx, plugin, declaration)
	if !drainAnswered.Load() {
		err := errors.New("drain round did not reach drain-reload-refused")
		failDrainReload(err)
		return errors.Join(err, runErr)
	}
	return runErr
}

func driveDownPluginThenStop(ctx context.Context, plugin *sdk.Plugin, configFile string) {
	if err := p12AwaitDaemonReady(ctx); err != nil {
		failDrainReload(err)
		return
	}
	callCtx, cancel := context.WithTimeout(ctx, drainCommandTimeout)
	status, _, err := plugin.DispatchCommand(callCtx, drainReloadIgnoreExitCmd)
	cancel()
	if err != nil {
		failDrainReload(fmt.Errorf("trigger fake-lifecycle-ignore exit: %w", err))
		return
	}
	if status != statusDone {
		failDrainReload(fmt.Errorf("trigger fake-lifecycle-ignore exit status=%s", status))
		return
	}

	retired := Poll(ctx, drainReadyPollAttempts, drainPollInterval, func() bool {
		pollCtx, pollCancel := context.WithTimeout(ctx, drainCommandTimeout)
		defer pollCancel()
		st, raw, pollErr := plugin.DispatchCommand(pollCtx, "show warnings")
		if pollErr != nil {
			return false
		}
		if st != statusDone {
			return false
		}
		text := string(raw)
		return strings.Contains(text, "doctor-plugin-stopped") && strings.Contains(text, "fake-lifecycle-ignore")
	})
	if !retired {
		failDrainReload(errors.New("fake-lifecycle-ignore never retired with doctor-plugin-stopped before stop"))
		return
	}
	if err := rewriteRouterID(configFile); err != nil {
		failDrainReload(err)
		return
	}
	if err := sendDaemonSignal(syscall.SIGTERM); err != nil {
		failDrainReload(err)
		return
	}
	drain.Log(drainReloadLogPrefix + "down plugin retired, sent SIGTERM")
}

func assertReloadRefusedDuringDrain(ctx context.Context, plugin *sdk.Plugin) error {
	callCtx, cancel := context.WithTimeout(ctx, drainCommandTimeout)
	defer cancel()

	status, raw, err := plugin.DispatchCommand(callCtx, "request reload")
	if err == nil && status == statusDone {
		return fmt.Errorf("request reload succeeded during stop drain: %s", string(raw))
	}
	refusalText := string(raw)
	if err != nil {
		refusalText = err.Error() + " " + refusalText
	}
	if !strings.Contains(refusalText, "shutting down") {
		return fmt.Errorf("request reload during drain did not report shutting down (status=%s): %s", status, refusalText)
	}

	// Also send SIGHUP during the drain to verify it starts nothing either.
	if sigErr := sendDaemonSignal(syscall.SIGHUP); sigErr != nil {
		return sigErr
	}

	if err := requireSingleGeneration(drainReloadIgnoreMarker, "fake-lifecycle-ignore during drain"); err != nil {
		return err
	}

	probeStatus, probeRaw, probeErr := plugin.DispatchCommand(callCtx, drainReloadIgnoreProbeCmd)
	if probeErr == nil && probeStatus == statusDone {
		return fmt.Errorf("fake-lifecycle-ignore was restarted during stop drain: %s", string(probeRaw))
	}
	return nil
}

func bumpStopFenceExitsGeneration() (int, error) {
	previous, err := os.ReadFile(stopFenceExitsMarker) //nolint:gosec // test fixture working-directory marker
	if err != nil && !os.IsNotExist(err) {
		return 0, fmt.Errorf("read %s: %w", stopFenceExitsMarker, err)
	}
	generation := len(previous) + 1
	if err := os.WriteFile(stopFenceExitsMarker, append(previous, 'x'), 0o600); err != nil { //nolint:gosec // test fixture working-directory marker
		return 0, fmt.Errorf("write %s: %w", stopFenceExitsMarker, err)
	}
	return generation, nil
}

func requireSingleGeneration(path, label string) error {
	raw, err := os.ReadFile(path) //nolint:gosec // test fixture working-directory marker
	if err != nil {
		return fmt.Errorf("read generation marker for %s: %w", label, err)
	}
	if len(raw) != 1 {
		return fmt.Errorf("%s started %d generations, want 1", label, len(raw))
	}
	return nil
}

func rewriteRouterID(configFile string) error {
	raw, err := os.ReadFile(configFile) //nolint:gosec // test fixture working-directory config
	if err != nil {
		return fmt.Errorf("read %s: %w", configFile, err)
	}
	updated := strings.Replace(string(raw), stopFenceRouterIDOld, stopFenceRouterIDNew, 1)
	if updated == string(raw) {
		return fmt.Errorf("%s did not contain %q", configFile, stopFenceRouterIDOld)
	}
	if err := os.WriteFile(configFile, []byte(updated), 0o600); err != nil { //nolint:gosec // test fixture working-directory config
		return fmt.Errorf("write %s: %w", configFile, err)
	}
	return nil
}

func sendDaemonSignal(sig syscall.Signal) error {
	pid, err := daemonPID()
	if err != nil {
		return err
	}
	if err := syscall.Kill(pid, sig); err != nil {
		return fmt.Errorf("signal daemon (%s): %w", sig, err)
	}
	return nil
}

func isSIGTERMEvent(event string) bool {
	var decoded struct {
		BGP struct {
			Message struct {
				Type string `json:"type"`
			} `json:"message"`
			Signal struct {
				Code int    `json:"code"`
				Name string `json:"name"`
			} `json:"signal"`
		} `json:"bgp"`
	}
	if json.Unmarshal([]byte(event), &decoded) != nil {
		return false
	}
	if decoded.BGP.Message.Type != eventSignal {
		return false
	}
	if decoded.BGP.Signal.Code != int(syscall.SIGTERM) {
		return false
	}
	return decoded.BGP.Signal.Name == signalTermName
}

func failStopFence(err error) {
	if err == nil {
		return
	}
	drain.Log(stopFenceLogFailPrefix + err.Error())
	ReportFailure(err)
}

func failDrainReload(err error) {
	if err == nil {
		return
	}
	drain.Log(drainReloadLogFailPrefix + err.Error())
	ReportFailure(err)
}
