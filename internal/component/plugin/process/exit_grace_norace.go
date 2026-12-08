// Design: docs/architecture/api/process-protocol.md -- external plugin exit and stop grace bounds.
// Related: exit_grace_race.go -- widened bounds under the race detector.
// Related: process.go -- superviseExit and stopExitGrace, the callers of pluginExitGrace.
// Related: manager.go -- ProcessManager.stop, the caller of pluginStopGrace.

//go:build !race

package process

import "time"

// pluginExitGrace is how long a stopped external plugin gets to exit after its
// connection closes, before superviseExit kills its process group. Only Linux
// grants this grace (stopGivesExitGrace, exitwait_*.go).
//
// Each ze process redirects os.Stderr to a pipe that a goroutine copies out
// (crashlog.Init). Only an orderly exit flushes that relay (crashlog.Flush).
// A plugin whose SDK Run returns on the closed connection exits in milliseconds.
// Only a plugin that keeps running pays the full second before SIGKILL.
//
// Production keeps 1s here. Race-instrumented builds widen this bound in
// exit_grace_race.go so Go's racefini() can finish on os.Exit(0).
const pluginExitGrace = time.Second

// pluginStopGrace is how long ProcessManager.Stop waits for all plugin engines
// to finish cleanup once connections close. Production keeps 3s to match the
// daemon shutdown budget in cmd/ze/hub/main.go.
//
// Race-instrumented builds widen this bound in exit_grace_race.go so it stays
// strictly greater than pluginExitGrace.
//
// This value is a var rather than a const so unit tests can shorten it to
// exercise the expired branch. Never modify it outside tests.
var pluginStopGrace = 3 * time.Second
