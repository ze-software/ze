// Design: docs/architecture/bgp/healthcheck-plugin.md -- hook execution
// Overview: healthcheck.go -- plugin lifecycle and probe management
package healthcheck

import (
	"context"
	"os"
	"os/exec"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	hookTimeout  = 30 * time.Second
	maxConcHooks = 10 // max concurrent hook goroutines per runHooks call (#5)
)

// runHooks executes hook commands for a state transition.
// State-specific hooks run first (in config order), then on-change hooks.
// Concurrency is bounded by maxConcHooks to prevent goroutine accumulation (#5).
// Hooks do NOT block the FSM (each runs in its own goroutine). Failures are
// logged. Tests observe completion through each hook's own side effect (e.g. a
// marker file), so no completion signal is exposed on the production path.
func runHooks(cfg ProbeConfig, state State) {
	runHooksWithIssues(&cfg, state, nil)
}

// runHooksWithIssues executes hook commands for a state transition and reports
// any failed or timed-out hook through issues.
func runHooksWithIssues(cfg *ProbeConfig, state State, issues *issuequeue.Queue) {
	var stateHooks []string
	switch state {
	case StateUp:
		stateHooks = cfg.OnUp
	case StateDown:
		stateHooks = cfg.OnDown
	case StateDisabled:
		stateHooks = cfg.OnDisabled
	case StateInit, StateRising, StateFalling, StateExit, StateEnd:
		// No state-specific hooks for these states.
	default:
		panic("BUG: invalid healthcheck hook state")
	}

	sName := stateName(state)
	sem := make(chan struct{}, maxConcHooks)

	for _, cmd := range stateHooks {
		sem <- struct{}{}
		go func(c string) {
			defer func() { <-sem }()
			runSingleHookWithTimeout(cfg.Name, c, sName, hookTimeout, issues)
		}(cmd)
	}
	for _, cmd := range cfg.OnChange {
		sem <- struct{}{}
		go func(c string) {
			defer func() { <-sem }()
			runSingleHookWithTimeout(cfg.Name, c, sName, hookTimeout, issues)
		}(cmd)
	}
}

// runSingleHookWithTimeout executes a single hook command with timeout,
// logging under codeDoctorBGPHealthcheckHookFailed and raising a transient
// event through issues on failure or timeout.
func runSingleHookWithTimeout(probeName, command, sName string, timeout time.Duration, issues *issuequeue.Queue) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", command) //nolint:gosec // admin-controlled config value
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	// Minimal environment for hooks (#16): only PATH, HOME, USER, STATE.
	var tb textbuf.Buffer
	cmd.Env = []string{
		tb.Str("PATH=").Str(os.Getenv("PATH")).String(),
		tb.Reset().Str("HOME=").Str(os.Getenv("HOME")).String(),
		tb.Reset().Str("USER=").Str(os.Getenv("USER")).String(),
		tb.Reset().Str("STATE=").Str(sName).String(),
	}

	if err := cmd.Run(); err != nil {
		timedOut := ctx.Err() != nil
		reportHookFailure(issues, probeName, command, sName, timeout, timedOut, err)
	}
}

func reportHookFailure(issues *issuequeue.Queue, probeName, command, sName string, timeout time.Duration, timedOut bool, err error) {
	var subjBuf textbuf.Buffer
	subject := fitReportText(subjBuf.Str(probeName).Byte(':').Str(command).String(), rpc.ReportSubjectMax)

	var msgBuf textbuf.Buffer
	msgBuf.Str(probeMsgPrefix).Str(probeName).Str(" hook ").Quoted(command)
	if timedOut {
		msgBuf.Str(" timed out after ").Str(timeout.String()).Str(" on state ").Str(sName)
	} else {
		msgBuf.Str(" failed on state ").Str(sName).Str(" (").Err(err).Byte(')')
	}
	msgBuf.Str("; external state-transition action did not complete")
	msg := fitReportText(msgBuf.String(), rpc.ReportMessageMax)

	reportErr := issues.RaiseError(codeDoctorBGPHealthcheckHookFailed, subject, msg, fixShowErrors, func(cbErr error) {
		logger().Warn("healthcheck: failed to report hook failure to daemon",
			"code", codeDoctorBGPHealthcheckHookFailed,
			"fix", fixShowErrors,
			"probe", probeName,
			"command", command,
			"error", cbErr)
	})
	if timedOut {
		logger().Warn("hook timed out",
			"code", codeDoctorBGPHealthcheckHookFailed,
			"fix", fixShowErrors,
			"probe", probeName,
			"command", command,
			"state", sName,
			"timeout", timeout,
			issuequeue.Outcome(reportErr))
		return
	}
	logger().Warn("hook failed",
		"code", codeDoctorBGPHealthcheckHookFailed,
		"fix", fixShowErrors,
		"probe", probeName,
		"command", command,
		"state", sName,
		"error", err,
		issuequeue.Outcome(reportErr))
}

func stateName(s State) string {
	switch s {
	case StateInit:
		return "INIT"
	case StateRising:
		return "RISING"
	case StateUp:
		return "UP"
	case StateFalling:
		return "FALLING"
	case StateDown:
		return "DOWN"
	case StateDisabled:
		return "DISABLED"
	case StateExit:
		return "EXIT"
	case StateEnd:
		return "END"
	default:
		panic("BUG: invalid healthcheck state name")
	}
}
