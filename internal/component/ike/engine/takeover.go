// Design: docs/architecture/ike/ipsec-7-ikev2-engine.md -- the settlement between the first apply and the peers
// Related: apply.go -- applyConfigLocked and retryPolicyInterface, which call this around the operator entries
// Related: final_entry_retry.go -- the timer that goes on with a takeover that waits
// Related: doctor_takeover.go -- the doctor check that reports what is recorded here
// Related: engine_end.go -- noteOldRules, which remembers that there were old rules
// Related: tunnel_hold.go -- installHolds, the holds of the Linux kernel, which follow removeOldPasses
// Related: child.go -- installChildSA, which says that the tunnel of a peer is in force
// Related: ../dataplane/takeover.go -- TunnelTakeover, the contract behind it
// RFC: standards/rfc/short/rfc4301.md -- Section 5, an unmatched packet; Section 4.4.2.1, the lifetime of an SA

package engine

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/ike/ipsec"
)

// heldPeersOf answers the configured peers in the form that the dataplane makes holds from:
// each selector in and out at the policy-priority. The entries one rank below it are those
// that a Linux kernel needs for forwarded packets (appendPeerForwardPolicies), and no hold
// stands for them.
func heldPeersOf(cfg *ipsec.IPsecConfig) []dataplane.HeldPeer {
	peers := make([]dataplane.HeldPeer, 0, len(cfg.Peers))
	for _, name := range slices.Sorted(maps.Keys(cfg.Peers)) {
		peer := cfg.Peers[name]
		held := dataplane.HeldPeer{Name: name}
		// A name or `any` does not parse, and leaves the address unknown: it then rules the
		// peer out of nothing.
		if remote, err := netip.ParseAddr(peer.RemoteAddress); err == nil && !remote.IsUnspecified() {
			held.Remote = remote.Unmap()
		}
		policies := peerConfiguredPolicies(&peer)
		for i := range policies {
			if policies[i].Dir == dataplane.SADirFwd {
				continue
			}
			if policies[i].Priority != int(peer.PolicyPriority) {
				continue
			}
			held.Policies = append(held.Policies, policies[i])
		}
		peers = append(peers, held)
	}
	return peers
}

// operatorPoliciesOf answers every entry that `vpn ipsec policy` of cfg installs on dp.
func operatorPoliciesOf(dp dataplane.Dataplane, cfg *ipsec.IPsecConfig) []dataplane.SPParams {
	policies := make([]dataplane.SPParams, 0, 2*len(cfg.Policies))
	for _, name := range slices.Sorted(maps.Keys(cfg.Policies)) {
		policies = append(policies, spdEntryPolicies(dp, cfg.Policies[name])...)
	}
	return policies
}

// rulesPlace names where the rules of dp are, for a message.
func rulesPlace(dp dataplane.Dataplane) string {
	if dp != nil && dp.RequiresPolicyInterface() {
		return "VPP"
	}
	return "the Linux kernel"
}

// holdOldTunnels finds the rules of an earlier engine and, in VPP, puts the holds of cfg in. It
// MUST run after the bind and before any operator entry goes in. The caller holds applyMu.
func (s *ikeEngineState) holdOldTunnels(dp dataplane.Dataplane, cfg *ipsec.IPsecConfig) error {
	takeover, ok := dp.(dataplane.TunnelTakeover)
	// refuse-by-default: guards applyConfigLocked -- a dataplane without the contract leaves no rule behind, so nothing has to be held
	if !ok {
		return nil
	}
	tookOver, err := takeover.HoldTunnels(heldPeersOf(cfg), operatorPoliciesOf(dp, cfg))
	s.noteOldRules(tookOver, err)
	if err != nil {
		return err
	}
	if tookOver {
		s.holdsSince = time.Now()
		s.log.Info("ike: took over the IPsec rules that an earlier ze left in "+rulesPlace(dp), "interface", cfg.Interface)
	}
	return nil
}

// removeOldPasses removes the old entries that let packets pass. It MUST run after the operator
// entries and before the engine puts a hold in. A commit is refused by its error, and a start
// records it (removeOldPassesAtStart). The caller holds applyMu.
func removeOldPasses(dp dataplane.Dataplane) error {
	takeover, ok := dp.(dataplane.TunnelTakeover)
	// refuse-by-default: guards installHoldsForReload -- a dataplane without the contract leaves no rule behind, so none can pass a packet
	if !ok {
		return nil
	}
	return takeover.RemoveOldPasses()
}

// removeOldPassesAtStart is removeOldPasses for the start and for the timed pass, which nothing
// refuses: the takeover then waits, with the operator entries in and each hold that the
// dataplane accepts. It MUST run only once the old rules were found (holdOldTunnels), and it
// ends the wait when nothing is left that passes. The caller holds applyMu.
func (s *ikeEngineState) removeOldPassesAtStart(dp dataplane.Dataplane, ifaceName string) {
	if err := removeOldPasses(dp); err != nil {
		s.recordTakeoverRefusal(ifaceName, err)
		return
	}
	s.takeoverRefused = nil
}

// recordTakeoverRefusal records why the takeover waits, and logs it at Error when the cause
// is new. A refused bind has its own record and its own line already. The caller holds
// applyMu.
//
// The doctor reports the same (takeoverFindings).
func (s *ikeEngineState) recordTakeoverRefusal(ifaceName string, cause error) {
	refusal, _ := policyInterfaceRefusal(ifaceName, cause)
	changed := s.takeoverRefused == nil || s.takeoverRefused.Error() != refusal.Error()
	s.takeoverRefused = refusal
	if !changed {
		return
	}
	if s.policyInterfaceRefused != nil {
		return
	}
	s.log.LogAttrs(context.Background(), slog.LevelError, "ike: "+refusal.Problem(),
		refusal.LogAttrs(slog.String("code", codeDoctorIPsecTakeoverWaits))...)
}

// settleOldRules removes what an earlier ze left and the running configuration does not ask
// for. It MUST run after the operator entries, and it does nothing while the takeover waits.
// What the dataplane refuses to remove is logged once for each cause, holds no peer back, and
// is tried again by the timer (finalEntryRetryDue). The caller holds applyMu.
//
// In the Linux kernel an entry of Ze replaces the old one on its selector. While the kernel
// refuses the final entry or a hold, the old one there is the only one, so every old rule stays
// until the timer put it in. VPP keeps such an entry by itself. An operator entry does not
// count, because the backend knows those (HoldTunnels).
//
// The doctor reports each rule that is left (takeoverFindings).
func (s *ikeEngineState) settleOldRules(dp dataplane.Dataplane) {
	takeover, ok := dp.(dataplane.TunnelTakeover)
	if !ok {
		return
	}
	if s.takeoverRefused != nil {
		return
	}
	if !dp.RequiresPolicyInterface() && (s.unmatchedRefused != nil || len(s.holdRefused) > 0) {
		s.oldRules.Waiting = true
		return
	}
	outcome := takeover.SettleOldRules()
	if outcome.Entries > 0 || outcome.SAs > 0 {
		s.log.Info("ike: removed what the earlier ze left",
			"entries", outcome.Entries, "sas", outcome.SAs, "holds", outcome.Holds)
	}
	left := slices.Concat(outcome.Refused, outcome.Unread)
	logged := slices.Concat(s.oldRules.Refused, s.oldRules.Unread)
	if len(left) > 0 && !slices.Equal(left, logged) {
		rules := make([]string, 0, len(left))
		for _, rule := range left {
			rules = append(rules, rule.String())
		}
		place := rulesPlace(dp)
		s.log.Warn("ike: some IPsec rules are still in "+place+" that the configuration does not ask for",
			"rules", strings.Join(rules, " | "), "code", codeDoctorIPsecSPDUndoIncomplete,
			"fix", "run the command that each rule names; what "+place+" refused to remove, Ze tries again every 10 seconds")
	}
	s.oldRules = outcome
}

// restoreHolds puts the holds back to those of the running configuration, after an apply
// that made others was refused. The caller holds applyMu.
func (s *ikeEngineState) restoreHolds(dp dataplane.Dataplane) {
	if s.applied == nil {
		return
	}
	if err := s.holdOldTunnels(dp, s.applied); err != nil {
		s.log.Warn("ike: Ze could not put the traffic of a tunnel that is away back to the running configuration",
			"error", err, "code", codeDoctorIPsecSPDUndoIncomplete, "fix", spdInstallFixRestart())
		return
	}
	s.settleOldRules(dp)
}

// publishReEstablish hands the operator `clear` what it starts the peers from, and nothing
// while the takeover waits: no peer starts then. The caller holds applyMu.
func (s *ikeEngineState) publishReEstablish(plan *peerPlan) {
	if s.takeoverRefused != nil {
		s.reCtx.Store(nil)
		return
	}
	s.reCtx.Store(&reEstablishCtx{cfg: plan.cfg, sockets: s.socketSnapshot(plan)})
}

// allPluginsReady lets the peers start and releases any interface left from before startup,
// now or once the takeover is done. The caller holds applyMu.
func (s *ikeEngineState) allPluginsReady() {
	// refuse-by-default: guards startPeers -- the one caller is the callback that says so, and it runs once
	s.pluginsReady = true
	// refuse-by-default: guards releaseOldInterfaces -- OnAllPluginsReady ends the startup hold so old interfaces can release
	s.deferStartupRelease = false
	s.endApply()
	s.startPeers()
}

// startPeers starts the peers that the start of the daemon held back, once every plugin is
// ready and the old rules are settled. Whichever comes last calls it. The caller holds
// applyMu.
func (s *ikeEngineState) startPeers() {
	if s.startupCfg == nil {
		return
	}
	if !s.pluginsReady {
		return
	}
	if s.takeoverRefused != nil {
		s.log.Warn("ike: no peer starts yet, because Ze could not put its IPsec rules in force beside those that "+rulesPlace(dataplane.Get())+" can hold from before",
			"peers", len(s.startupCfg.cfg.Peers), "code", codeDoctorIPsecTakeoverWaits, "fix", s.takeoverRefused.Fix())
		return
	}
	plan := s.startupCfg
	s.startupCfg = nil
	s.reconcile(plan)
	s.log.Info("ike peers started", "peers", len(plan.cfg.Peers), "waiting", len(plan.waiting))
}

// tunnelInForce tells the dataplane that every entry of child is in, which ends the holds of
// its peer. It runs on the goroutine of the peer and takes no engine lock.
func tunnelInForce(child *ChildSA, dp dataplane.Dataplane, log *slog.Logger) {
	takeover, ok := dp.(dataplane.TunnelTakeover)
	if !ok {
		return
	}
	if err := takeover.TunnelInForce(child.Owner, childInstalledPolicies(child)); err != nil {
		log.Warn("ike: the tunnel is up, and "+rulesPlace(dp)+" still drops traffic of the peer that the tunnel does not carry",
			"peer", child.Owner, "error", err, "code", codeDoctorIPsecSPDUndoIncomplete,
			"fix", "run the command that the error names; the next commit that changes `vpn ipsec` tries it again")
	}
}

// takeoverWaits reports whether err says that the rules of an earlier ze are not taken over
// yet.
func takeoverWaits(err error) bool { return errors.Is(err, dataplane.ErrTakeoverWaits) }
