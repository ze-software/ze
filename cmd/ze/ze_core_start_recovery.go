//go:build ze_core

// Design: docs/architecture/hub-architecture.md -- the outer store ownership boundary.
// Related: ze_core_start.go -- every daemon run borrows this lifetime-owned store.
package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/ze-software/ze/cmd/ze/hub"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/crashlog"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// Test seams for single-exec rescue verification (TestRescueRunsOnce).
var (
	rescueExecFn       = crashlog.Exec
	rescueExecutableFn = os.Executable
	rescueReadFn       = storage.ReadRecoveryConfig
	rescueGetuidFn     = os.Getuid
	rescueArgsFn       = func() []string { return os.Args }
)

type rescueCandidate struct {
	data  []byte
	stamp time.Time
	ok    bool
	err   error
}

func loadRescueCandidate(store storage.Storage, configPath string) rescueCandidate {
	data, stamp, ok, err := rescueReadFn(store, configPath)
	return rescueCandidate{
		data:  data,
		stamp: stamp,
		ok:    ok,
		err:   err,
	}
}

// execRescueOrReport validates every condition before replacing this process
// with itself to run the earlier accepted configuration. When any condition
// refuses rescue, it prints the operator explanation and returns without
// calling rescueExecFn so the caller keeps exit status 1.
func execRescueOrReport(req hub.RescueRequest, candidate rescueCandidate) {
	mark := hub.BuildRescueMark(req)
	if active := hub.ActiveRescue(); active != nil {
		why := "it also refuses the last configuration that ran on this router."
		if active.HasRunning() {
			why = "it also refuses the last configuration that ran on this router (" + active.RunningStamp.Format("2006-01-02 15:04:05") + ")."
		}
		printNoRescue(mark, why)
		return
	}
	if req.ConfigPath == "-" {
		printNoRescue(mark, "stdin has no earlier configuration recorded.")
		return
	}
	if candidate.err != nil {
		printNoRescue(mark, "the last configuration that ran on this router could not be read.")
		return
	}
	if !candidate.ok {
		printNoRescue(mark, "no earlier configuration is recorded on this router.")
		return
	}
	if len(req.RefusedData) > 0 && bytes.Equal(req.RefusedData, candidate.data) {
		printNoRescue(mark, "the last configuration that ran on this router ("+candidate.stamp.Format("2006-01-02 15:04:05")+") is the same text.")
		return
	}
	exe, exeErr := rescueExecutableFn()
	if exeErr != nil {
		printNoRescue(mark, "Ze could not locate its own executable to restart from the earlier configuration.")
		return
	}
	dropUser := ""
	if rescueGetuidFn() == 0 {
		dropUser = earlyDropConfigFromBytes(candidate.data, req.ConfigPath).User
	}
	nextEnv, envErr := hub.BuildRescueEnv(env.StartupEnviron(), mark, dropUser)
	if envErr != nil {
		printNoRescue(mark, "Ze could not prepare the environment to start the earlier configuration.")
		return
	}
	if execErr := rescueExecFn(exe, rescueArgsFn(), nextEnv); execErr != nil {
		printNoRescue(mark, fmt.Sprintf("Ze could not execute itself to start the earlier configuration: %v", execErr))
	}
}

func printNoRescue(mark hub.RescueMark, why string) {
	var tb textbuf.Buffer
	tb.Str("error: ").Err(hub.NoRescueError(mark, why)).Byte('\n')
	tb.StdErr() //nolint:errcheck // stderr of a process that is exiting
}

// execAfterRefusedTry replaces this process with itself after the boot refused
// the text of a pushed file. The new process is an ordinary start: it carries
// no mark, finds the taken file, keeps it as the refused one and runs the
// stored configuration, which nobody refused. It returns only when Ze could not
// execute itself, after saying why.
func execAfterRefusedTry(req hub.RescueRequest) {
	const next = "the next start runs the configuration that Ze already had"
	exe, err := rescueExecutableFn()
	if err != nil {
		printStartAgainFailure(opererr.Wrap(err, "Ze could not find its own program to start again", next, "ze start"))
		return
	}
	reportPushed(pushedRefusedAtBoot(pushedConfigPath, hub.BuildRescueMark(req)), hub.CodeDoctorConfigPushNotApplied)
	if err := rescueExecFn(exe, rescueArgsFn(), env.StartupEnviron()); err != nil {
		printStartAgainFailure(opererr.Wrap(err, "Ze could not execute itself to start again", next, "ze start"))
	}
}

func printStartAgainFailure(failure *opererr.Error) {
	var tb textbuf.Buffer
	tb.Str("error: ").Err(failure).Byte('\n').StdErr() //nolint:errcheck // stderr of a process that is exiting
}

// runOwnedDaemonStore runs the daemon on source (runDaemonStore), then reports
// a pushed file whose try this start did not finish. hub.PushedTry.Served is
// what tells: once Ze served with the text, a later end of Ze is no failed try,
// and the text stays the stored configuration.
func runOwnedDaemonStore(source storage.Storage, run func(storage.Storage) int) int {
	previousTake := hub.TakePushedConfig
	defer func() {
		hub.TakePushedConfig = previousTake
		hub.SetActivePushedTry(nil)
	}()
	code := runDaemonStore(source, run)
	if try := hub.ActivePushedTry(); try != nil {
		if !try.Served() {
			reportPushed(pushedTryEnded(pushedConfigPath), hub.CodeDoctorConfigPushNotApplied)
		}
	}
	return code
}

// runDaemonStore owns the bound store until run and every borrower defer
// finish. run MUST finish all store users before returning and MUST NOT close
// its borrowed handle. Only a clean restart may apply an accepted recovery.
// When run reports a startup text refusal with no cleanup error and no waiting
// stop signal, the earlier recovery version is read before closing the store
// and exec happens only after the store closes cleanly. A refused text of a
// pushed file needs no earlier version: the new process runs the stored one.
// Not safe for concurrent use of the same source lifetime.
func runDaemonStore(source storage.Storage, run func(storage.Storage) int) int {
	if source == nil {
		return daemonStoreFailure(opererr.New("the daemon has no store owner",
			"a recovery lifetime requires the bound store opened by ze start", "ze doctor"))
	}
	owner, err := storage.NewDaemonRecovery(source)
	if err != nil {
		return daemonStoreFailure(errors.Join(err, source.Close()))
	}
	var pendingRescue *hub.RescueRequest
	prevRescue := hub.ConfigRescue
	hub.ConfigRescue = func(req hub.RescueRequest) {
		copyReq := req
		pendingRescue = &copyReq
	}
	defer func() { hub.ConfigRescue = prevRescue }()

	code := run(owner.Borrow())

	var candidate rescueCandidate
	if pendingRescue != nil && !pendingRescue.Pushed {
		if hub.ActiveRescue() == nil {
			candidate = loadRescueCandidate(owner.Borrow(), pendingRescue.ConfigPath)
		}
	}

	closed, err := owner.Close()
	if err != nil {
		return daemonStoreFailure(err)
	}
	if code == rpc.DaemonRestartExitStatus {
		err = closed.Apply()
	} else {
		err = closed.Discard()
	}
	if err != nil {
		return daemonStoreFailure(err)
	}
	if pendingRescue == nil {
		return code
	}
	if pendingRescue.Pushed {
		execAfterRefusedTry(*pendingRescue)
		return code
	}
	execRescueOrReport(*pendingRescue, candidate)
	return code
}

func daemonStoreFailure(cause error) int {
	refusal := cause
	operatorError, found := errors.AsType[*opererr.Error](cause)
	if !found || cause != operatorError { //nolint:errorlint // Identity keeps wrapped or joined causes in the recovery diagnostic.
		fix := "ze doctor"
		if found {
			fix = operatorError.Fix()
		}
		refusal = opererr.Wrap(cause, "the daemon store could not finish its owned lifetime",
			"the daemon did not complete a clean shutdown and recovery is not confirmed", fix)
	}
	var output textbuf.Buffer
	output.Str("error: ").Err(refusal).Byte('\n').StdErr() //nolint:errcheck // The daemon exits with failure after attempting its final diagnostic.
	return 1
}
