// Design: docs/architecture/api/process-protocol.md — protocol drain observation and stop-drain fixtures
// Overview: fixture.go — fixture registry and observer helpers
// Related: register_drain.go — basic drain responder and requester fixtures
// Related: register_drain_signal.go — signal, SSH restart, and show-during-drain fixtures

package fixture

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/creack/pty"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/test/plugins/fakedrain/drain"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func init() {
	Register("plugin/drain-observe", drainObserve)
	Register("plugin/drain-observe-reactorless", drainObserveReactorless, StopsDaemon)
	Register("plugin/drain-commit-refused", drainCommitRefused)
	Register("plugin/drain-fence-delay", drainFenceDelay)
	Register("plugin/drain-bgp-barrier", drainBGPBarrier)
	Register("plugin/drain-no-rib", drainNoRIB)
	Register("plugin/drain-gate", drainGate)
	Register("plugin/drain-await-peer", drainAwaitPeer)
}

const (
	drainObserveModeOSPFStub        = "ospf-stub"
	drainObserveModeOSPFv3RouterLSA = "ospfv3-router-lsa"
	drainObserveModeOSPFGR          = "ospf-gr"
	drainObserveModeISISOverload    = "isis-overload"

	drainShowOSPF           = "show ospf"
	drainShowOSPFGR         = "show ospf graceful-restart"
	drainShowOSPFv3Router   = "show ospf ipv6 database | limit type router | recursive"
	drainShowISISDatabase   = "show isis database"
	drainLogReady           = "drain-fixture: ready"
	drainLogFailPrefix      = "drain-fixture: FAIL "
	drainLogReceivedKind    = "drain-fixture: drain received kind="
	drainLogAnswered        = "drain-fixture: drain answered"
	drainStatusPrefix       = "status="
	drainCommitRefusalText  = "daemon is shutting down; config reload refused"
	drainSetRouterIDCmd     = "set bgp router-id 2.2.2.2"
	drainCommitNowCmd       = "commit now"
	drainMaxLinkMetric      = 65535
	drainGRSoftwareRestart  = 1
	drainPollInterval       = 50 * time.Millisecond
	drainReadyPollAttempts  = 200
	drainCommitHoldDuration = 4 * time.Second
	drainCommitRefusalWait  = 3500 * time.Millisecond
	drainEditorStepTimeout  = 10 * time.Second
	drainFenceApplyBudget   = 15
	drainNoRIBOriginDelay   = 500 * time.Millisecond
	drainGateOpenDelay      = 300 * time.Millisecond
	drainCommandTimeout     = 5 * time.Second
	drainRRNextHopInstance  = 8326
	drainRRNextHopIface     = "drain-rr0"
)

// ospfShowSummary is the subset of `show ospf` JSON checked by drain-observe.
type ospfShowSummary struct {
	StubRouter struct {
		Active          bool   `json:"active"`
		DrainOnShutdown uint32 `json:"drain-on-shutdown-seconds"`
	} `json:"stub-router"`
}

// ospfGRShowSummary is the subset of `show ospf graceful-restart` JSON checked
// by drain-observe.
type ospfGRShowSummary struct {
	RestarterEnabled bool  `json:"restarter-enabled"`
	Restarting       bool  `json:"restarting"`
	Reason           uint8 `json:"reason"`
}

// ospfv3DatabaseEnvelope is the named JSON envelope returned by
// `show ospf ipv6 database | limit type router | recursive`.
type ospfv3DatabaseEnvelope struct {
	Databases []ospfv3DatabaseView `json:"databases"`
}

// ospfv3DatabaseView is one address-family database entry returned inside
// `show ospf ipv6 database | limit type router | recursive`.
type ospfv3DatabaseView struct {
	LSAs []ospfv3RouterLSARow `json:"lsas"`
}

// ospfv3RouterLSARow is one LSA row inside `show ospf ipv6 database | limit type router | recursive`.
type ospfv3RouterLSARow struct {
	LocalOriginated bool                   `json:"local-originated"`
	Age             uint16                 `json:"age"`
	Decoded         ospfv3RouterLSADecoded `json:"decoded"`
}

// ospfv3RouterLSADecoded holds the Links slice of a decoded OSPFv3 Router-LSA.
type ospfv3RouterLSADecoded struct {
	Links []ospfv3RouterLinkView `json:"links"`
}

// ospfv3RouterLinkView holds the Metric field of one OSPFv3 Router-LSA link.
type ospfv3RouterLinkView struct {
	Metric uint16 `json:"metric"`
}

// isisDatabaseEnvelope is the named JSON envelope returned by `show isis database`.
type isisDatabaseEnvelope struct {
	LSPs []isisDatabaseRow `json:"lsps"`
}

// isisDatabaseRow is one row of `show isis database`.
type isisDatabaseRow struct {
	LSPID    string `json:"lsp-id"`
	Overload bool   `json:"overload"`
	Own      bool   `json:"own"`
}

// drainObserve observes OSPF, OSPFv3, OSPF GR, or IS-IS drain state from inside
// its own OnDrain handler over plugin.DispatchCommand, without stopping the
// daemon itself.
func drainObserve(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: plugin/drain-observe <ospf-stub|ospfv3-router-lsa|ospf-gr|isis-overload>")
	}
	return runDrainObserve(ctx, "drain-observe", args[0], nil)
}

// drainObserveReactorless observes OSPF stub-router drain state on a
// reactorless daemon and triggers `request shutdown` once the pre-drain state
// is verified (AC-8).
func drainObserveReactorless(ctx context.Context, args []string) error {
	mode := drainObserveModeOSPFStub
	if len(args) > 1 {
		return errors.New("usage: plugin/drain-observe-reactorless [ospf-stub]")
	}
	if len(args) == 1 {
		mode = args[0]
	}
	return runDrainObserve(ctx, "drain-observe-reactorless", mode, func(p *sdk.Plugin) {
		stopCtx, cancel := context.WithTimeout(context.Background(), drainCommandTimeout)
		defer cancel()
		status, _, err := p.DispatchCommand(stopCtx, "request shutdown")
		drain.Log("drain-fixture: sent request shutdown status=" + status + " error=" + errorText(err))
	})
}

// runDrainObserve connects as a drain-registered observer, waits for the
// protocol's pre-drain state on OnAllPluginsReady, runs afterReady (if non-nil),
// and polls the protocol's drain state from inside OnDrain before replying.
func runDrainObserve(ctx context.Context, name, mode string, afterReady func(*sdk.Plugin)) error {
	if err := validateDrainObserveMode(mode); err != nil {
		return err
	}
	declaration := &sdk.Registration{DrainHandler: true, DrainBudget: drain.Budget}
	if declared, err := answerQuery(mergeObserverSends(declaration)); declared {
		return err
	}
	plugin, err := newObserver(name)
	if err != nil {
		return err
	}
	defer plugin.Close() //nolint:errcheck // fixture teardown; close error changes no assertion

	var answered atomic.Bool
	plugin.OnDrain(func(drainCtx context.Context, input rpc.DrainInput) error {
		line := drainLogReceivedKind + input.Kind.String()
		if input.RestartCause != "" {
			line += " cause=" + string(input.RestartCause)
		}
		drain.Log(line)
		obsErr := observeDrainState(drainCtx, plugin, mode, input.Deadline)
		if obsErr != nil {
			drain.Log(drainLogFailPrefix + obsErr.Error())
			ReportFailure(obsErr)
			return obsErr
		}
		answered.Store(true)
		drain.Log(drainLogAnswered)
		return nil
	})
	plugin.OnAllPluginsReady(func() error {
		go awaitDrainObserveReady(ctx, plugin, mode, afterReady)
		return nil
	})
	return drainAnsweredOrFail(answered.Load, runObserver(ctx, plugin, declaration))
}

func awaitDrainObserveReady(ctx context.Context, plugin *sdk.Plugin, mode string, afterReady func(*sdk.Plugin)) {
	if readyErr := awaitPreDrainState(ctx, plugin, mode); readyErr != nil {
		drain.Log(drainLogFailPrefix + readyErr.Error())
		ReportFailure(readyErr)
		return
	}
	drain.Log(drainLogReady)
	if afterReady != nil {
		afterReady(plugin)
	}
}

func validateDrainObserveMode(mode string) error {
	switch mode {
	case drainObserveModeOSPFStub, drainObserveModeOSPFv3RouterLSA, drainObserveModeOSPFGR, drainObserveModeISISOverload:
		return nil
	default:
		return errors.New("unknown drain-observe mode " + mode)
	}
}

func awaitPreDrainState(ctx context.Context, plugin *sdk.Plugin, mode string) error {
	attempts := drainReadyPollAttempts
	if mode == drainObserveModeOSPFv3RouterLSA {
		// DR election can change the initial Router-LSA inside MinLSInterval.
		// Allow for the deferred linked LSA and its own interval before SIGTERM.
		attempts = int(20 * time.Second / drainPollInterval)
	}
	var last string
	ok := Poll(ctx, attempts, drainPollInterval, func() bool {
		ready, detail := checkPreDrainState(ctx, plugin, mode)
		last = detail
		return ready
	})
	if !ok {
		return errors.New("pre-drain state not reached for " + mode + ": " + last)
	}
	if mode == drainObserveModeOSPFv3RouterLSA {
		drain.Log("drain-fixture: before " + mode + " " + last)
	}
	return nil
}

func checkPreDrainState(ctx context.Context, plugin *sdk.Plugin, mode string) (bool, string) {
	cmdCtx, cancel := context.WithTimeout(ctx, drainCommandTimeout)
	defer cancel()
	switch mode {
	case drainObserveModeOSPFStub:
		var summary ospfShowSummary
		status, err := Dispatch(cmdCtx, plugin, drainShowOSPF, &summary)
		if err != nil {
			return false, err.Error()
		}
		if status != statusDone {
			return false, drainStatusPrefix + status
		}
		if summary.StubRouter.Active {
			return false, "stub-router already active before drain"
		}
		return true, ""
	case drainObserveModeOSPFv3RouterLSA:
		return inspectOSPFv3RouterLSA(cmdCtx, plugin, false)
	case drainObserveModeOSPFGR:
		var gr ospfGRShowSummary
		status, err := Dispatch(cmdCtx, plugin, drainShowOSPFGR, &gr)
		if err != nil {
			return false, err.Error()
		}
		if status != statusDone {
			return false, drainStatusPrefix + status
		}
		if !gr.RestarterEnabled {
			return false, "restarter-enabled is false"
		}
		if gr.Restarting {
			return false, "restarting already true before restart"
		}
		return true, ""
	case drainObserveModeISISOverload:
		found, overloaded, err := inspectISISOwnLSP0(cmdCtx, plugin)
		if err != nil {
			return false, err.Error()
		}
		if !found {
			return false, "own IS-IS LSP 0 not present yet"
		}
		if overloaded {
			return false, "own IS-IS LSP 0 already overloaded before drain"
		}
		return true, ""
	default:
		return false, "unknown mode " + mode
	}
}

func observeDrainState(ctx context.Context, plugin *sdk.Plugin, mode string, deadline time.Time) error {
	obsCtx := ctx
	var cancel context.CancelFunc
	if !deadline.IsZero() {
		obsCtx, cancel = context.WithDeadline(ctx, deadline)
		defer cancel()
	}
	var last string
	ok := Poll(obsCtx, drainReadyPollAttempts, drainPollInterval, func() bool {
		matched, detail := checkDrainingState(obsCtx, plugin, mode)
		last = detail
		return matched
	})
	if !ok {
		return errors.New("drain state not observed for " + mode + ": " + last)
	}
	drain.Log("drain-fixture: observed " + mode + " " + last)
	return nil
}

func checkDrainingState(ctx context.Context, plugin *sdk.Plugin, mode string) (bool, string) {
	cmdCtx, cancel := context.WithTimeout(ctx, drainCommandTimeout)
	defer cancel()
	switch mode {
	case drainObserveModeOSPFStub:
		var summary ospfShowSummary
		status, err := Dispatch(cmdCtx, plugin, drainShowOSPF, &summary)
		if err != nil {
			return false, err.Error()
		}
		if status != statusDone {
			return false, drainStatusPrefix + status
		}
		if !summary.StubRouter.Active {
			return false, "stub-router active=false"
		}
		return true, "stub-router active=true"
	case drainObserveModeOSPFv3RouterLSA:
		return inspectOSPFv3RouterLSA(cmdCtx, plugin, true)
	case drainObserveModeOSPFGR:
		var gr ospfGRShowSummary
		status, err := Dispatch(cmdCtx, plugin, drainShowOSPFGR, &gr)
		if err != nil {
			return false, err.Error()
		}
		if status != statusDone {
			return false, "gr status=" + status
		}
		if !gr.Restarting {
			return false, "restarting=false"
		}
		if gr.Reason != drainGRSoftwareRestart {
			var tb textbuf.Buffer
			return false, tb.Str("reason=").Uint8(gr.Reason).Str(" want 1").String()
		}
		var summary ospfShowSummary
		sumStatus, sumErr := Dispatch(cmdCtx, plugin, drainShowOSPF, &summary)
		if sumErr != nil {
			return false, sumErr.Error()
		}
		if sumStatus != statusDone {
			return false, "show ospf status=" + sumStatus
		}
		if summary.StubRouter.Active {
			return false, "stub-router unexpectedly active during GR restart"
		}
		return true, "restarting=true reason=1 stub-router=false"
	case drainObserveModeISISOverload:
		found, overloaded, err := inspectISISOwnLSP0(cmdCtx, plugin)
		if err != nil {
			return false, err.Error()
		}
		if !found {
			return false, "own LSP 0 absent"
		}
		if !overloaded {
			return false, "own LSP 0 overload=false"
		}
		return true, "own-lsp0 overload=true"
	default:
		return false, "unknown mode " + mode
	}
}

func inspectOSPFv3RouterLSA(ctx context.Context, plugin *sdk.Plugin, draining bool) (bool, string) {
	var envelope ospfv3DatabaseEnvelope
	status, err := Dispatch(ctx, plugin, drainShowOSPFv3Router, &envelope)
	if err != nil {
		return false, err.Error()
	}
	if status != statusDone {
		return false, drainShowOSPFv3Router + " status=" + status
	}
	return envelope.drainState(draining)
}

// The single broadcast link in ospfv3-drain-on-shutdown starts at cost 10.
// The CLI reports whole seconds since origination. Only the pre-drain LSA
// must have reached the default MinLSInterval before the two-second drain.
func (envelope ospfv3DatabaseEnvelope) drainState(draining bool) (bool, string) {
	if envelope.Databases == nil {
		return false, drainShowOSPFv3Router + ": missing databases key"
	}
	var age, metric uint16
	count := 0
	for _, db := range envelope.Databases {
		for _, row := range db.LSAs {
			if !row.LocalOriginated {
				continue
			}
			for _, link := range row.Decoded.Links {
				count++
				age, metric = row.Age, link.Metric
			}
		}
	}
	var detail textbuf.Buffer
	detail.Str("links=").Int(int64(count))
	if count != 1 {
		return false, detail.String()
	}
	detail.Str(" metric=").Uint16(metric).Str(" age=").Uint16(age).Str("s")
	if draining {
		return metric == drainMaxLinkMetric, detail.String()
	}
	const minLSIntervalSeconds = 5
	return metric == 10 && age >= minLSIntervalSeconds, detail.String()
}

func inspectISISOwnLSP0(ctx context.Context, plugin *sdk.Plugin) (found, overloaded bool, err error) {
	var envelope isisDatabaseEnvelope
	status, err := Dispatch(ctx, plugin, drainShowISISDatabase, &envelope)
	if err != nil {
		return false, false, err
	}
	if status != statusDone {
		return false, false, errors.New("show isis database status=" + status)
	}
	if envelope.LSPs == nil {
		return false, false, errors.New("show isis database: missing lsps key")
	}
	for _, row := range envelope.LSPs {
		if !row.Own {
			continue
		}
		if !strings.HasSuffix(row.LSPID, "-00") {
			continue
		}
		found = true
		if row.Overload {
			overloaded = true
		}
	}
	return found, overloaded, nil
}

// drainCommitRefused holds a 3 s drain while attempting a real CLI config
// commit over SSH and asserts the commit is refused with
// "daemon is shutting down; config reload refused" (AC-14).
func drainCommitRefused(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return errors.New("usage: plugin/drain-commit-refused <ssh-port> <config-file>")
	}
	port, configFile := args[0], args[1]
	declaration := &sdk.Registration{DrainHandler: true, DrainBudget: drain.Budget}
	if declared, err := answerQuery(mergeObserverSends(declaration)); declared {
		return err
	}
	plugin, err := newObserver("drain-commit-refused")
	if err != nil {
		return err
	}
	defer plugin.Close() //nolint:errcheck // fixture teardown; close error changes no assertion

	drainEntered := make(chan struct{})
	commitResult := make(chan error, 1)
	var enteredOnce atomic.Bool
	var answered atomic.Bool

	plugin.OnDrain(func(drainCtx context.Context, input rpc.DrainInput) error {
		drain.Log(drainLogReceivedKind + input.Kind.String())
		if enteredOnce.CompareAndSwap(false, true) {
			close(drainEntered)
		}
		timer := time.NewTimer(drainCommitHoldDuration)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-drainCtx.Done():
			drain.Log(drainLogFailPrefix + "drain canceled before hold completed")
			ReportFailure(drainCtx.Err())
			return drainCtx.Err()
		}
		select {
		case commitErr := <-commitResult:
			if commitErr != nil {
				drain.Log(drainLogFailPrefix + commitErr.Error())
				ReportFailure(commitErr)
				return commitErr
			}
		default:
			timeoutErr := errors.New("CLI commit did not finish during the 3s drain")
			drain.Log(drainLogFailPrefix + timeoutErr.Error())
			ReportFailure(timeoutErr)
			return timeoutErr
		}
		answered.Store(true)
		drain.Log(drainLogAnswered)
		return nil
	})

	plugin.OnAllPluginsReady(func() error {
		go driveCommitDuringDrain(ctx, plugin, port, configFile, drainEntered, commitResult)
		return nil
	})
	return drainAnsweredOrFail(answered.Load, runObserver(ctx, plugin, declaration))
}

func driveCommitDuringDrain(ctx context.Context, plugin *sdk.Plugin, port, configFile string, drainEntered <-chan struct{}, commitResult chan<- error) {
	commitResult <- runCommitDuringDrain(ctx, plugin, port, configFile, drainEntered)
}

// runCommitDuringDrain stages an edit, sends the daemon SIGTERM and, once the
// drain holds, commits. The .ci peer expects ze's End-of-RIB before the
// Cease the stop sends, so the SIGTERM waits until ze has sent peer1 its
// End-of-RIB. Only the drain handler reads the returned error, and a failed
// wait sends no SIGTERM, so that failure is also reported here.
func runCommitDuringDrain(ctx context.Context, plugin *sdk.Plugin, port, configFile string, drainEntered <-chan struct{}) error {
	if !plugin01WaitCounter(ctx, plugin, peerNameOne, "eor-sent", 1, 40) {
		err := errors.New("ze never sent its End-of-RIB to " + peerNameOne + " before the stop")
		drain.Log(drainLogFailPrefix + err.Error())
		ReportFailure(err)
		return err
	}
	clientEnv, err := sessionEditorClientEnv(ctx, port, valueTestUser)
	if err != nil {
		return fmt.Errorf("init SSH editor client: %w", err)
	}
	cmd := exec.CommandContext(ctx, "ze", "config", argEdit, configFile) //nolint:gosec // fixture controls arguments
	cmd.Env = clientEnv
	terminal, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: 30, Cols: 160})
	if err != nil {
		return fmt.Errorf("start config editor PTY: %w", err)
	}
	defer terminal.Close() //nolint:errcheck // PTY teardown
	defer func() {
		if cmd.ProcessState == nil {
			_, _ = killSessionEditor(cmd, terminal) //nolint:errcheck // teardown after test step
		}
	}()

	var transcript bytes.Buffer
	stepCtx, cancelStep := context.WithTimeout(ctx, drainEditorStepTimeout)
	pending, err := sessionEditorWaitFor(stepCtx, terminal, nil, &transcript, "\x1b[?1049h")
	cancelStep()
	if err != nil {
		return fmt.Errorf("editor first frame: %w\n%s", err, transcript.String())
	}
	if _, err := terminal.WriteString(drainSetRouterIDCmd + "\r"); err != nil {
		return fmt.Errorf("stage edit: %w", err)
	}
	stepCtx, cancelStep = context.WithTimeout(ctx, drainEditorStepTimeout)
	pending, err = sessionEditorWaitFor(stepCtx, terminal, pending, &transcript, drainSetRouterIDCmd)
	cancelStep()
	if err != nil {
		return fmt.Errorf("await staged edit: %w\n%s", err, transcript.String())
	}

	pid, err := daemonPID()
	if err != nil {
		return err
	}
	if err := syscall.Kill(pid, syscall.SIGTERM); err != nil {
		return fmt.Errorf("send SIGTERM to daemon: %w", err)
	}
	drain.Log("drain-fixture: staged edit and sent SIGTERM")

	select {
	case <-drainEntered:
	case <-ctx.Done():
		return ctx.Err()
	}

	if _, err := terminal.WriteString(drainCommitNowCmd + "\r"); err != nil {
		return fmt.Errorf("send commit now during drain: %w", err)
	}
	refusalCtx, cancel := context.WithTimeout(ctx, drainCommitRefusalWait)
	defer cancel()
	pending, err = sessionEditorWaitFor(refusalCtx, terminal, pending, &transcript, "commit failed:")
	if err != nil {
		return fmt.Errorf("expected commit failed during drain: %w\n%s", err, transcript.String())
	}
	if _, err := terminal.WriteString("show | errors\r"); err != nil {
		return fmt.Errorf("send show | errors during drain: %w", err)
	}
	_, err = sessionEditorWaitFor(refusalCtx, terminal, pending, &transcript, drainCommitRefusalText)
	if err != nil {
		return fmt.Errorf("expected refusal %q during drain: %w\n%s", drainCommitRefusalText, err, transcript.String())
	}
	drain.Log("drain-fixture: commit refused with " + drainCommitRefusalText)
	_, _ = terminal.WriteString("discard all\rquit\r") //nolint:errcheck // best-effort editor exit
	return nil
}

// drainFenceDelay holds a live CLI config apply open for applyDelay, sends
// SIGTERM to enter the config fence, sends a second SIGTERM during the fence,
// and fails if any drain RPC arrives afterward (AC-6 row 3).
func drainFenceDelay(ctx context.Context, args []string) error {
	if len(args) != 3 {
		return errors.New("usage: plugin/drain-fence-delay <ssh-port> <config-file> <apply-delay>")
	}
	port, configFile := args[0], args[1]
	applyDelay, err := time.ParseDuration(args[2])
	if err != nil {
		return fmt.Errorf("parse apply-delay %q: %w", args[2], err)
	}
	if applyDelay <= 0 {
		return errors.New("apply-delay must be positive")
	}

	declaration := &sdk.Registration{
		DrainHandler: true,
		WantsConfig:  []string{namespaceBGP},
		ApplyBudget:  drainFenceApplyBudget,
		DrainBudget:  drain.Budget,
	}
	if declared, err := answerQuery(mergeObserverSends(declaration)); declared {
		return err
	}
	plugin, err := newObserver("drain-fence-delay")
	if err != nil {
		return err
	}
	defer plugin.Close() //nolint:errcheck // fixture teardown; close error changes no assertion

	var reloadArmed atomic.Bool
	var applyHandled atomic.Bool
	var drainCalled atomic.Bool
	applyEntered := make(chan struct{})
	var applyEnteredOnce atomic.Bool

	plugin.OnConfigVerify(func([]sdk.ConfigSection) error {
		return nil
	})
	plugin.OnConfigApply(func([]sdk.ConfigDiffSection) error {
		if !reloadArmed.Load() {
			return nil
		}
		applyHandled.Store(true)
		if applyEnteredOnce.CompareAndSwap(false, true) {
			close(applyEntered)
		}
		drain.Log("drain-fixture: holding config apply for " + applyDelay.String())
		pid, pidErr := daemonPID()
		if pidErr != nil {
			drain.Log(drainLogFailPrefix + pidErr.Error())
			ReportFailure(pidErr)
			return pidErr
		}
		if sigErr := syscall.Kill(pid, syscall.SIGTERM); sigErr != nil {
			drain.Log(drainLogFailPrefix + "first SIGTERM: " + sigErr.Error())
			ReportFailure(sigErr)
			return sigErr
		}
		drain.Log("drain-fixture: sent first SIGTERM during apply")
		half := applyDelay / 2
		time.Sleep(half)
		if sigErr := syscall.Kill(pid, syscall.SIGTERM); sigErr != nil {
			drain.Log(drainLogFailPrefix + "second SIGTERM: " + sigErr.Error())
			ReportFailure(sigErr)
			return sigErr
		}
		drain.Log("drain-fixture: sent second SIGTERM during config fence")
		time.Sleep(applyDelay - half)
		drain.Log("drain-fixture: releasing config apply")
		return nil
	})
	plugin.OnDrain(func(context.Context, rpc.DrainInput) error {
		drainCalled.Store(true)
		err := errors.New("drain RPC arrived despite SIGTERM during config fence")
		drain.Log(drainLogFailPrefix + err.Error())
		ReportFailure(err)
		return err
	})
	editorCtx, cancelEditor := context.WithCancel(ctx)
	defer cancelEditor()

	plugin.OnAllPluginsReady(func() error {
		go driveFenceCommit(editorCtx, plugin, port, configFile, &reloadArmed, applyEntered)
		return nil
	})

	runErr := runObserver(ctx, plugin, declaration)
	cancelEditor()
	if drainCalled.Load() {
		return errors.New("drain RPC arrived despite SIGTERM during config fence")
	}
	if !applyHandled.Load() {
		err := errors.New("config apply was never reached during fence test")
		drain.Log(drainLogFailPrefix + err.Error())
		return errors.Join(err, runErr)
	}
	return runErr
}

func driveFenceCommit(ctx context.Context, plugin *sdk.Plugin, port, configFile string, reloadArmed *atomic.Bool, applyEntered <-chan struct{}) {
	if err := triggerFenceCommit(ctx, plugin, port, configFile, reloadArmed, applyEntered); err != nil {
		drain.Log(drainLogFailPrefix + err.Error())
		ReportFailure(err)
	}
}

func triggerFenceCommit(ctx context.Context, plugin *sdk.Plugin, port, configFile string, reloadArmed *atomic.Bool, applyEntered <-chan struct{}) error {
	if err := awaitBGPPeerReady(ctx, plugin, "peer1", 1); err != nil {
		return err
	}
	clientEnv, err := sessionEditorClientEnv(ctx, port, valueTestUser)
	if err != nil {
		return fmt.Errorf("init SSH editor client: %w", err)
	}
	cmd := exec.CommandContext(ctx, "ze", "config", argEdit, configFile) //nolint:gosec // fixture controls arguments
	cmd.Env = clientEnv
	terminal, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: 30, Cols: 160})
	if err != nil {
		return fmt.Errorf("start config editor PTY: %w", err)
	}
	defer terminal.Close() //nolint:errcheck // PTY teardown
	defer func() {
		if cmd.ProcessState == nil {
			_, _ = killSessionEditor(cmd, terminal) //nolint:errcheck // teardown after commit
		}
	}()

	var transcript bytes.Buffer
	stepCtx, cancelStep := context.WithTimeout(ctx, drainEditorStepTimeout)
	pending, err := sessionEditorWaitFor(stepCtx, terminal, nil, &transcript, "\x1b[?1049h")
	cancelStep()
	if err != nil {
		return fmt.Errorf("editor first frame: %w\n%s", err, transcript.String())
	}
	if _, err := terminal.WriteString(drainSetRouterIDCmd + "\r"); err != nil {
		return fmt.Errorf("stage edit: %w", err)
	}
	stepCtx, cancelStep = context.WithTimeout(ctx, drainEditorStepTimeout)
	_, err = sessionEditorWaitFor(stepCtx, terminal, pending, &transcript, drainSetRouterIDCmd)
	cancelStep()
	if err != nil {
		return fmt.Errorf("await staged edit: %w\n%s", err, transcript.String())
	}
	reloadArmed.Store(true)
	if _, err := terminal.WriteString(drainCommitNowCmd + "\r"); err != nil {
		return fmt.Errorf("send commit now: %w", err)
	}
	applyTimer := time.NewTimer(drainEditorStepTimeout)
	defer applyTimer.Stop()
	select {
	case <-applyEntered:
	case <-ctx.Done():
		return nil
	case <-applyTimer.C:
		snapCtx, cancelSnap := context.WithTimeout(ctx, 200*time.Millisecond)
		tail, _ := readPTYUntilContext04(snapCtx, terminal, nil, true) //nolint:errcheck // best-effort diagnostic snapshot
		cancelSnap()
		transcript.WriteString(tail)
		return fmt.Errorf("config apply did not start within %s after commit now\n%s", drainEditorStepTimeout, transcript.String())
	}
	// Hold the PTY open until the daemon stops after releasing the fence.
	<-ctx.Done()
	return nil
}

// drainBGPBarrier waits until every named BGP peer is Established with EOR sent
// and at least the required number of sent UPDATEs, then signals the daemon
// with SIGTERM. Optional nhop=<prefix> arguments install terminal next-hop
// routes into system-RIB before waiting so bgp-rib resolves eBGP/iBGP next hops
// portably across Linux and darwin. It declares no DrainBudget so BGP's own
// drain controls timing.
func drainBGPBarrier(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: plugin/drain-bgp-barrier <peer>=<min-updates> [nhop=<prefix>] [...]")
	}
	wants := make([]drainPeerExpect, 0, len(args))
	var nhopPrefixes []string
	for _, arg := range args {
		key, val, ok := strings.Cut(arg, "=")
		if !ok {
			return errors.New("drain-bgp-barrier argument must be <peer>=<min-updates> or nhop=<prefix>, got " + arg)
		}
		if key == "" {
			return errors.New("drain-bgp-barrier empty key in " + arg)
		}
		if key == "nhop" {
			if val == "" {
				return errors.New("drain-bgp-barrier empty nhop prefix in " + arg)
			}
			nhopPrefixes = append(nhopPrefixes, val)
			continue
		}
		n, err := strconv.ParseUint(val, 10, 64)
		if err != nil {
			return fmt.Errorf("drain-bgp-barrier invalid count in %q: %w", arg, err)
		}
		wants = append(wants, drainPeerExpect{name: key, minUpdates: n})
	}

	declaration := &sdk.Registration{}
	if declared, err := answerQuery(mergeObserverSends(declaration)); declared {
		return err
	}
	plugin, err := newObserver("drain-bgp-barrier")
	if err != nil {
		return err
	}
	defer plugin.Close() //nolint:errcheck // fixture teardown; close error changes no assertion

	plugin.OnAllPluginsReady(func() error {
		go driveBGPBarrier(ctx, plugin, nhopPrefixes, wants)
		return nil
	})
	return runObserver(ctx, plugin, declaration)
}

type drainPeerExpect struct {
	name       string
	minUpdates uint64
}

func driveBGPBarrier(ctx context.Context, plugin *sdk.Plugin, nhopPrefixes []string, wants []drainPeerExpect) {
	if len(nhopPrefixes) > 0 {
		if installErr := installTerminalNextHops(ctx, plugin, nhopPrefixes); installErr != nil {
			drain.Log(drainLogFailPrefix + installErr.Error())
			ReportFailure(installErr)
			return
		}
	}
	for _, want := range wants {
		if waitErr := awaitBGPPeerReady(ctx, plugin, want.name, want.minUpdates); waitErr != nil {
			drain.Log(drainLogFailPrefix + waitErr.Error())
			ReportFailure(waitErr)
			return
		}
	}
	pid, pidErr := daemonPID()
	if pidErr != nil {
		drain.Log(drainLogFailPrefix + pidErr.Error())
		ReportFailure(pidErr)
		return
	}
	if sigErr := syscall.Kill(pid, syscall.SIGTERM); sigErr != nil {
		drain.Log(drainLogFailPrefix + sigErr.Error())
		ReportFailure(sigErr)
		return
	}
	drain.Log("drain-fixture: barrier reached, sent SIGTERM")
}

// installTerminalNextHops installs terminal IPv4 routes into system-RIB and
// verifies each host address resolves in Loc-RIB, so bgp-rib forwards routes
// carrying those next hops on both Linux and darwin.
func installTerminalNextHops(ctx context.Context, plugin *sdk.Plugin, prefixes []string) error {
	entries := make([]rpc.RouteInstallEntry, 0, len(prefixes))
	addresses := make([]string, 0, len(prefixes))
	for _, prefix := range prefixes {
		entries = append(entries, rpc.RouteInstallEntry{
			TableID:   networkinstance.DefaultTableID,
			Protocol:  protocolStatic,
			Instance:  drainRRNextHopInstance,
			AFI:       1,
			SAFI:      1,
			Prefix:    prefix,
			Interface: drainRRNextHopIface,
			RouteType: 1,
		})
		addr, _, _ := strings.Cut(prefix, "/")
		addresses = append(addresses, addr)
	}
	if err := sysribInstall(ctx, plugin, entries...); err != nil {
		return fmt.Errorf("install terminal next hops: %w", err)
	}
	metrics, err := plugin.RouteMetrics(ctx, rpc.DefaultRouteTableID, addresses)
	if err != nil {
		return fmt.Errorf("query terminal next hop metrics: %w", err)
	}
	if len(metrics.Distances) != len(addresses) {
		return fmt.Errorf("terminal next hop metrics returned %d entries, want %d", len(metrics.Distances), len(addresses))
	}
	for i, address := range addresses {
		if !metrics.Distances[i].Resolved {
			return fmt.Errorf("terminal next hop %s did not resolve: %+v", address, metrics.Distances[i])
		}
	}
	return nil
}

func awaitBGPPeerReady(ctx context.Context, plugin *sdk.Plugin, peerName string, minUpdates uint64) error {
	var last string
	ok := Poll(ctx, drainReadyPollAttempts, drainPollInterval, func() bool {
		cmdCtx, cancel := context.WithTimeout(ctx, drainCommandTimeout)
		defer cancel()
		detail, err := peerDetail(cmdCtx, plugin, peerName)
		if err != nil {
			last = err.Error()
			return false
		}
		state, _ := detail[fieldPeerState].(string)
		if state != stateEstablished {
			last = peerName + " peer-state=" + state
			return false
		}
		eorRaw, _ := detail["eor-sent"].(float64)
		if uint64(eorRaw) < 1 {
			last = peerName + " eor-sent=0"
			return false
		}
		sentRaw, _ := detail["updates-sent"].(float64)
		sent := uint64(sentRaw)
		if sent < minUpdates {
			var tb textbuf.Buffer
			last = tb.Str(peerName).Str(" updates-sent=").Uint(sent).Str(" want>=").Uint(minUpdates).String()
			return false
		}
		return true
	})
	if !ok {
		return errors.New("peer barrier not reached for " + peerName + ": " + last)
	}
	return nil
}

// drainNoRIB runs as external endpoint `bgp-rib` so the compiled bgp-rib plugin
// is not loaded (AC-26). During OnDrain it originates one route over the bus so
// the test proves live originations during the drain still carry 65535:0 even
// without Adj-RIB-Out replay.
func drainNoRIB(ctx context.Context, _ []string) error {
	declaration := &sdk.Registration{DrainHandler: true, DrainBudget: drain.Budget}
	if declared, err := answerQuery(mergeObserverSends(declaration)); declared {
		return err
	}
	plugin, err := newObserver("bgp-rib")
	if err != nil {
		return err
	}
	defer plugin.Close() //nolint:errcheck // fixture teardown; close error changes no assertion

	var answered atomic.Bool
	plugin.OnDrain(func(drainCtx context.Context, input rpc.DrainInput) error {
		drain.Log(drainLogReceivedKind + input.Kind.String())
		// Give the in-daemon BGP plugin's parallel OnDrain handler time to
		// publish its drain scope before originating the route during the wait.
		timer := time.NewTimer(drainNoRIBOriginDelay)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-drainCtx.Done():
			return drainCtx.Err()
		}
		cmdCtx, cancel := context.WithTimeout(drainCtx, drainCommandTimeout)
		defer cancel()
		status, _, err := plugin.DispatchCommand(cmdCtx, "send bgp * update text origin igp next-hop 192.0.2.254 nlri add 198.51.100.0/24")
		if err != nil {
			drain.Log(drainLogFailPrefix + "originate during drain: " + err.Error())
			ReportFailure(err)
			return err
		}
		if status != statusDone {
			statusErr := errors.New("originate during drain status=" + status)
			drain.Log(drainLogFailPrefix + statusErr.Error())
			ReportFailure(statusErr)
			return statusErr
		}
		drain.Log("drain-fixture: originated route during drain")
		answered.Store(true)
		drain.Log(drainLogAnswered)
		return nil
	})
	return drainAnsweredOrFail(answered.Load, runObserver(ctx, plugin, declaration))
}

// drainGate writes a marker file once the stop drain is underway so a waiting
// peer can dial Ze and reach Established during the drain (AC-21).
func drainGate(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: plugin/drain-gate <marker-file>")
	}
	marker := args[0]
	declaration := &sdk.Registration{DrainHandler: true, DrainBudget: drain.Budget}
	if declared, err := answerQuery(mergeObserverSends(declaration)); declared {
		return err
	}
	plugin, err := newObserver("drain-gate")
	if err != nil {
		return err
	}
	defer plugin.Close() //nolint:errcheck // fixture teardown; close error changes no assertion

	var answered atomic.Bool
	plugin.OnDrain(func(drainCtx context.Context, input rpc.DrainInput) error {
		drain.Log(drainLogReceivedKind + input.Kind.String())
		// Give the in-daemon BGP plugin's parallel OnDrain handler time to
		// publish its drain scope before releasing the late-connecting peer.
		timer := time.NewTimer(drainGateOpenDelay)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-drainCtx.Done():
			return drainCtx.Err()
		}
		if writeErr := os.WriteFile(marker, []byte("drain\n"), 0o600); writeErr != nil {
			drain.Log(drainLogFailPrefix + "write marker: " + writeErr.Error())
			ReportFailure(writeErr)
			return writeErr
		}
		drain.Log("drain-fixture: drain gate opened")
		answered.Store(true)
		drain.Log(drainLogAnswered)
		return nil
	})
	return drainAnsweredOrFail(answered.Load, runObserver(ctx, plugin, declaration))
}

// drainAwaitPeer waits until markerFile appears (created by drain-gate once the
// drain is active) and then runs `le test peer --dial <addr> <peer-script>` so
// the peer reaches Established during the drain (AC-21).
func drainAwaitPeer(ctx context.Context, args []string) error {
	if len(args) != 3 {
		return errors.New("usage: plugin/drain-await-peer <marker-file> <dial-addr> <peer-script>")
	}
	marker, dialAddr, scriptPath := args[0], args[1], args[2]
	if err := waitMarkerFile(ctx, marker); err != nil {
		return err
	}
	selfExe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("locate le executable: %w", err)
	}
	cmd := exec.CommandContext(ctx, selfExe, "test", "peer", "--dial", dialAddr, scriptPath) //nolint:gosec // runs the active le test peer binary
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("late peer %s failed: %w\n%s", dialAddr, err, out.String())
	}
	drain.Log("drain-fixture: late peer verified initial table and cease")
	return nil
}

func waitMarkerFile(ctx context.Context, marker string) error {
	for range drainReadyPollAttempts {
		_, err := os.Stat(marker)
		if err == nil {
			return nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("stat drain marker %s: %w", marker, err)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("drain marker %s: %w", marker, ctx.Err())
		case <-time.After(drainPollInterval):
		}
	}
	return errors.New("drain marker file never appeared: " + marker)
}
