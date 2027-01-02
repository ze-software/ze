// Design: docs/architecture/ike/ipsec-7-ikev2-engine.md -- Tunnel traffic goes through the tunnel or is dropped
// Related: register.go -- runEngine, which hands the drain and the bye to engineEnd
// Related: apply.go -- shutdown, which asks leaveRules what stays, and releaseSPD, which calls takeOldRulesOut
// Related: takeover.go -- what the next engine does with the rules that stay
// Related: ../dataplane/leave_rules.go -- RulesLeaver, the contract behind it

package engine

import (
	"errors"
	"log/slog"
	"strings"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	// byeRemoved is the reason of the `bye` that the daemon sends when a commit deletes `vpn ipsec`
	// (notifyPluginRemoval, internal/component/plugin/server/startup_removal.go). The other reason,
	// `shutdown`, says nothing about the configuration.
	byeRemoved = "removed"
	// codeOldRulesKept is the code of the dataplane package for rules that no engine uses. Its
	// checks report the same rules later.
	codeOldRulesKept = "doctor-ipsec-old-rules-kept"
	// startEngineAgain is the command that puts an engine on the rules that stay.
	startEngineAgain = "ze request plugin restart ike"
)

// engineEnd is what the daemon said about the end of this engine before its connection closed.
// Its zero value is an engine that heard nothing. An engine ends once, so nothing is cleared.
// Safe for concurrent use: the drain has a goroutine of its own in the SDK.
type engineEnd struct {
	removed atomic.Bool
	// asked says that there was a bye, so somebody asked for this end.
	asked atomic.Bool
	// drained is the rpc.DrainKind of the drain of the whole daemon.
	drained atomic.Uint32
}

// heardDrain records how the daemon stops. A drain of some network instances alone is no stop.
func (e *engineEnd) heardDrain(input *rpc.DrainInput) {
	if input.IsInstanceScoped() {
		return
	}
	e.drained.Store(uint32(input.Kind))
}

// heardBye records that somebody asked for the end, and whether the running configuration has no
// IPsec any more.
func (e *engineEnd) heardBye(reason string) {
	e.asked.Store(true)
	if reason == byeRemoved {
		e.removed.Store(true)
	}
}

// noteOldRules records that the dataplane holds rules of an earlier engine, or can hold them
// because it gave no answer: tookOver and err are the answer of a bind or of HoldTunnels. While
// the takeover waits, the final entry and the operator entries wait too (entriesWait). The
// caller holds applyMu.
func (s *ikeEngineState) noteOldRules(tookOver bool, err error) {
	waits := takeoverWaits(err)
	s.oldRulesFound = s.oldRulesFound || tookOver || waits
	s.entriesWait = s.entriesWait || waits
}

// rulesEnd is what an end of the engine does with the rules in the dataplane.
type rulesEnd uint8

const (
	rulesEndUnspecified rulesEnd = iota
	// rulesGo takes every rule out.
	rulesGo
	// rulesStay leaves every rule in force.
	rulesStay
	// oldRulesStay leaves what was there before this engine, and takes out what it added
	// (RulesLeaver.LeaveOldRules).
	oldRulesStay
)

// rulesAtEnd answers what happens to the rules of leaver when this engine ends.
//
// They stay unless somebody said that they have to go, so that an end which nobody announced
// drops the traffic of the tunnels and does not send it in the clear.
//
//	heard before the connection closed        | the rules
//	bye `removed`: no IPsec is configured     | go
//	drain `restart`                           | stay
//	drain `stop`                              | go, and stay where the dataplane ends with Ze
//	nothing, never in service, no old rules   | go: a failed start, or a refused first commit
//	nothing, never in service, old rules      | the old ones stay, and the new ones go
//	nothing                                   | stay: a restart of the plugin, or a failure of it
//
// The caller holds applyMu.
func (s *ikeEngineState) rulesAtEnd(leaver dataplane.RulesLeaver) rulesEnd {
	if s.end.removed.Load() {
		return rulesGo
	}
	switch rpc.DrainKind(s.end.drained.Load()) {
	case rpc.DrainKindRestart:
		return rulesStay
	case rpc.DrainKindStop:
		if leaver.StopLeavesRules() {
			return rulesStay
		}
		return rulesGo
	case rpc.DrainKindUnspecified:
	default: // The set is open: a kind that this engine does not know says nothing to it.
	}
	if s.pluginsReady {
		return rulesStay
	}
	if s.oldRulesFound {
		return oldRulesStay
	}
	return rulesGo
}

// leaveRules tells dp to keep the rules when this end leaves them, and reports whether it does.
// It MUST run before the first peer stops, because a peer takes its tunnel entries out as it
// stops. A dataplane that cannot leave its rules loses them, as at every end of it.
func (s *ikeEngineState) leaveRules(dp dataplane.Dataplane) bool {
	leaver, ok := dp.(dataplane.RulesLeaver)
	if !ok {
		return false
	}
	s.applyMu.Lock()
	defer s.applyMu.Unlock()
	switch s.rulesAtEnd(leaver) {
	case rulesGo:
		return false
	case rulesStay:
		leaver.LeaveRules()
	case oldRulesStay:
		stays, err := leaver.LeaveOldRules()
		if err != nil {
			s.log.Warn("ike: the IPsec engine ended before it was in service, and could not put the IPsec rules in "+rulesPlace(dp)+" back as they were: some of its own can be left, and some of an earlier Ze can be missing, so traffic can be dropped or leave in the clear that was not before",
				"error", err, "code", codeDoctorIPsecSPDUndoIncomplete, "fix", s.leftRulesFix(dp))
		}
		return stays
	case rulesEndUnspecified:
		panic("BUG: an end of the IPsec engine with no answer about its rules")
	default:
		panic("BUG: unknown end of the IPsec rules")
	}
	return true
}

// leaveSPD is releaseSPD for an end that leaves the rules. The entries of the XFRM interfaces
// go, and so does their firewall table. The application override guard goes too: it cannot
// outlive the process, and the next engine attaches its own before it opens an IKE socket.
//
// After an end that nobody asked for, maybe no engine follows, so the log says what the rules do
// meanwhile and how that ends.
func (s *ikeEngineState) leaveSPD(dp dataplane.Dataplane, log *slog.Logger) {
	if !s.spdApplied {
		return
	}
	defer releaseApplicationOverride(dp, log)
	s.pruneXFRMInterfaceEntries(dp, xfrmInterfacePlan{})
	if s.rulesOfAnotherZe() {
		log.Info("ike: the IPsec engine ended, and left the IPsec rules of the other Ze as they are")
		return
	}
	if s.takeoverRefused != nil {
		log.Warn("ike: the IPsec engine ended while it still waited to take over what an earlier Ze left in "+rulesPlace(dp)+
			". If old rules are there, they stay and drop the traffic of their tunnels. If none is there, that traffic leaves in the clear until an IPsec engine has its rules in",
			"error", s.takeoverRefused, "code", codeDoctorIPsecTakeoverWaits, "fix", s.takeoverRefused.Fix())
		return
	}
	if s.engineFollows() {
		log.Info("ike: the IPsec rules stay in force until the next IPsec engine has its own in, so that no traffic of a tunnel leaves in the clear")
		return
	}
	ended := "ike: the IPsec engine ended unannounced, and the IPsec rules stay in "
	if !s.pluginsReady {
		ended = "ike: the IPsec engine ended before it was in service, as after a refused commit, and the IPsec rules of an earlier Ze stay in "
	}
	log.Warn(ended+rulesPlace(dp)+
		", so that no traffic of a tunnel leaves in the clear. If no IPsec engine starts now, they go on dropping that traffic, and with `unmatched discard` all other traffic that no entry lets pass",
		"code", codeOldRulesKept, "fix", s.leftRulesFix(dp))
}

// engineFollows reports whether the daemon announced this end, or somebody asked for it while the
// engine was in service.
func (s *ikeEngineState) engineFollows() bool {
	if rpc.DrainKind(s.end.drained.Load()) != rpc.DrainKindUnspecified {
		return true
	}
	return s.pluginsReady && s.end.asked.Load()
}

// leftRulesFix names the command that ends the time without an engine, and for the Linux kernel
// the one that takes the rules out. An engine that was never in service came with a commit that is
// refused, so the running configuration has no plugin to restart.
func (s *ikeEngineState) leftRulesFix(dp dataplane.Dataplane) string {
	again := startEngineAgain
	if !s.pluginsReady {
		again = "correct `vpn ipsec` and commit"
	}
	if dp.RequiresPolicyInterface() {
		return again
	}
	return again + "\nor, to send this traffic without protection:\n" + dataplane.RemoveKernelRulesCommand
}

// rulesOfAnotherZe reports whether the takeover waits because another Ze uses the rules.
func (s *ikeEngineState) rulesOfAnotherZe() bool {
	if s.takeoverRefused == nil {
		return false
	}
	_, inUse := errors.AsType[*dataplane.RulesInUseError](s.takeoverRefused)
	return inUse
}

// takeOldRulesOut tries once more, at an end that leaves no rule, to remove what an earlier Ze left
// in the Linux kernel: the takeover can still wait, and the settlement for a refused entry. VPP
// does the same when its backend closes. No old entry has a successor to wait for any more, so
// the backend is told of no operator entry. The caller MUST call it before the engine removes its
// own entries.
func takeOldRulesOut(dp dataplane.Dataplane, log *slog.Logger) {
	takeover, ok := dp.(dataplane.TunnelTakeover)
	if !ok {
		return
	}
	if dp.RequiresPolicyInterface() {
		return
	}
	var left []string
	if _, err := takeover.HoldTunnels(nil, nil); err != nil {
		if _, inUse := errors.AsType[*dataplane.RulesInUseError](err); inUse {
			return // They are those of another Ze that runs.
		}
		left = append(left, err.Error())
	} else {
		outcome := takeover.SettleOldRules()
		for _, rule := range outcome.Refused {
			left = append(left, rule.String())
		}
	}
	if len(left) == 0 {
		return
	}
	log.Warn("ike: IPsec rules of an earlier Ze can still be in the Linux kernel after this stop, where they go on dropping or passing traffic",
		"rules", strings.Join(left, " | "), "code", codeDoctorIPsecSPDUndoIncomplete, "fix", dataplane.RemoveKernelRulesCommand)
}
