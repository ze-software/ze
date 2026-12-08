// Design: docs/architecture/api/process-protocol.md -- external plugin exit and stop grace bounds.
// Related: exit_grace_norace.go -- production bounds (1s exit grace, 3s stop grace).
// Related: process.go -- superviseExit and stopExitGrace, the callers of pluginExitGrace.
// Related: manager.go -- ProcessManager.stop, the caller of pluginStopGrace.

//go:build race

package process

import "time"

// pluginExitGrace is how long a stopped external plugin gets to exit after its
// connection closes, before superviseExit kills its process group. Only Linux
// grants this grace (stopGivesExitGrace, exitwait_*.go).
//
// Go's race runtime runs racefini() (__tsan::Finalize()) on os.Exit(0) and
// skips it on non-zero exits. Under -race, a forked ze plugin needs headroom
// beyond 1s to finish racefini() and exit cleanly before superviseExit sends
// SIGKILL. Production builds keep 1s in exit_grace_norace.go.
const pluginExitGrace = 5 * time.Second

// pluginStopGrace is how long ProcessManager.Stop waits for all plugin engines
// to finish cleanup once connections close. Under -race, this bound stays
// strictly greater than pluginExitGrace so StopInOrder does not falsely report
// doctor-plugin-stop-cleanup-late. Production builds keep 3s in
// exit_grace_norace.go.
//
// This value is a var rather than a const so unit tests can shorten it to
// exercise the expired branch. Never modify it outside tests.
var pluginStopGrace = 8 * time.Second
