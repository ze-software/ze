// Design: docs/architecture/hub-architecture.md -- the answer of a subsystem command reached before its subsystem started
// Related: poststartup.go -- postStartupHeld, the fact SubsystemsStarting reads

package server

import (
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/opererr"
)

// SubsystemPhase is what a command handler can learn about the daemon's
// subsystem start when the subsystem it serves publishes no service.
type SubsystemPhase uint8

const (
	// SubsystemPhaseUnknown: no server was there to ask, so the handler cannot
	// tell a start still in progress from a subsystem that is not configured.
	SubsystemPhaseUnknown SubsystemPhase = iota
	// SubsystemPhaseStarting: the engine has not yet announced that its last
	// subsystem started (SubsystemsStarting).
	SubsystemPhaseStarting
	// SubsystemPhaseStarted: the engine announced that every registered
	// subsystem started, so a missing service is not a start in progress.
	SubsystemPhaseStarted
)

// SubsystemsStarting reports whether the daemon has not yet announced that its
// subsystems started: true from HoldPostStartup until the release the engine
// runs after its last subsystem started (cmd/ze/hub/ready_announcement.go). A
// server whose owner never armed the hold starts no subsystem after its
// plugins, and answers false. It also stays true after a start that failed,
// while the daemon rolls that start back and stops.
//
// Safe for concurrent use.
func (s *Server) SubsystemsStarting() bool {
	return s.postStartupHeld.Load()
}

// SubsystemPhaseOf answers the phase for the command ctx carries. A nil ctx or
// a ctx with no server answers SubsystemPhaseUnknown, never Started: with no
// server to ask, a start in progress cannot be ruled out.
func SubsystemPhaseOf(ctx *CommandContext) SubsystemPhase {
	if ctx == nil {
		return SubsystemPhaseUnknown
	}
	if ctx.Server == nil {
		return SubsystemPhaseUnknown
	}
	if ctx.Server.SubsystemsStarting() {
		return SubsystemPhaseStarting
	}
	return SubsystemPhaseStarted
}

// SubsystemAbsence is how one subsystem explains, to an operator, a command
// that found no running service. Each subsystem declares its own, because only
// it knows how it is enabled and which command shows it once it runs.
type SubsystemAbsence struct {
	// Problem is the first line of every answer, such as
	// "l2tp: subsystem not running".
	Problem string
	// Subject names the subsystem in prose, such as "L2TP".
	Subject string
	// StatusCommand is the command that shows the subsystem once it started,
	// such as "show l2tp". It is the fix while the daemon is starting.
	StatusCommand string
	// NotRunningWhy says why the subsystem does not run once the daemon
	// started, and any step the fix needs after it (a commit, a restart).
	NotRunningWhy string
	// NotRunningFix is the one command that enables the subsystem.
	NotRunningFix string
	// Published reports whether the subsystem's service is published now. It
	// MUST be set: Response calls it.
	// Response reads it again after reading the phase: the engine publishes a
	// service before it releases the hold, so a handler that read no service
	// just before that publish and the phase just after it would otherwise
	// tell a subsystem that has just started that it is not configured.
	Published func() bool
}

// Error answers the operator error for phase: a start in progress names the
// command to run again once the subsystem started; a started daemon names the
// configuration that enables the subsystem; an unknown phase says it cannot
// tell the two apart and names the configuration fix.
func (a *SubsystemAbsence) Error(phase SubsystemPhase) *opererr.Error {
	switch phase {
	case SubsystemPhaseStarting:
		return opererr.New(a.Problem,
			"ze is still starting its subsystems. If "+a.Subject+
				" is configured, it answers once it has started. Run the command again in a few seconds",
			a.StatusCommand)
	case SubsystemPhaseStarted:
		return opererr.New(a.Problem, a.NotRunningWhy, a.NotRunningFix)
	case SubsystemPhaseUnknown:
		return opererr.New(a.Problem,
			"ze cannot tell whether "+a.Subject+" is still starting. If ze has started: "+a.NotRunningWhy,
			a.NotRunningFix)
	}
	// SubsystemPhase is closed and only this package produces it.
	panic("BUG: SubsystemAbsence.Error: unknown SubsystemPhase")
}

// Response answers the operator error response for the command ctx carries,
// whose handler found no published service. A service published since that
// read, after the engine announced its subsystems started, is answered as a
// start still settling: running the command again reaches it.
//
// A subsystem that is down because it refused to start is answered with ze
// doctor, which names the reason and its fix: it is configured already, so the
// configuration that enables it corrects nothing.
func (a *SubsystemAbsence) Response(ctx *CommandContext) *plugin.Response {
	phase := a.phase(ctx)
	if phase == SubsystemPhaseStarted && SubsystemStartRefused(a.Subject) {
		return plugin.OperatorErrorResponse(opererr.New(a.Problem,
			a.Subject+" is configured and could not start. ze doctor reports why and names the fix",
			"ze doctor"))
	}
	return plugin.OperatorErrorResponse(a.Error(phase))
}

// phase answers SubsystemPhaseOf(ctx), read before Published so that a
// service published at the release is seen.
func (a *SubsystemAbsence) phase(ctx *CommandContext) SubsystemPhase {
	phase := SubsystemPhaseOf(ctx)
	if phase != SubsystemPhaseStarted {
		return phase
	}
	if a.Published() {
		return SubsystemPhaseStarting
	}
	return SubsystemPhaseStarted
}
