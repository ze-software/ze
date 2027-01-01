// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- SPD dispositions
// Related: ../dataplane/ike_socket_bypass_linux.go -- BypassIKESocket, the IKE bypass, on Ze's own IKE sockets ahead of every SPD entry
// Related: spd_policy.go -- the operator's entries, searched between the two
// Related: final_entry_retry.go -- the timed retry of a catch-all the start could not install
// RFC: standards/rfc/short/rfc4301.md -- Section 5, the disposition of an unmatched packet

package engine

import (
	"errors"
	"fmt"
	"log/slog"
	"net"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/core/opererr"
)

// protoUDP is the IANA protocol number of UDP, the upper-layer selector of a UDP entry.
const protoUDP = 17

// spdFamilies are the address families Ze's SPD-wide entries are installed for: the
// catch-all and an XFRM interface's exemptions and final entries.
//
// Both, unconditionally. They are installed before any peer is configured, so the
// family of the traffic selectors that will eventually be negotiated is not yet
// known, and a family left out would leave that family's traffic with no final
// disposition.
var spdFamilies = []net.IP{net.IPv4zero, net.IPv6zero}

// anyNetFor returns the wildcard prefix of the same address family as sample.
//
// A bypass has to be family-correct rather than family-agnostic: an XFRM selector
// carries a family (vendor netlink library xfrm_policy_linux.go, selFromPolicy derives it
// from the destination prefix), so one wildcard cannot cover both.
func anyNetFor(sample net.IP) *net.IPNet {
	if sample.To4() != nil {
		return &net.IPNet{IP: net.IPv4zero.To4(), Mask: net.CIDRMask(0, 32)}
	}
	return &net.IPNet{IP: net.IPv6zero, Mask: net.CIDRMask(0, 128)}
}

// unmatchedDirections are the three lookups whose final disposition is required.
//
// A security gateway forwards as well as terminates, and the kernel checks a
// forwarded packet against its fwd policies rather than its in policies, so a
// catch-all in and out alone would leave transit traffic with no disposition. A
// ForwardDefaultInstaller supplies FWD through its namespace default instead of
// an explicit entry, preserving the ICMP payload lookup before the final verdict.
// The IKE bypass is no entry here at all: it sits on Ze's own IKE sockets
// (dataplane.BypassIKESocket), which a forwarded packet never reaches.
var unmatchedDirections = [...]dataplane.SADir{
	dataplane.SADirIn, dataplane.SADirOut, dataplane.SADirFwd,
}

// unmatchedPolicies builds the catch-all entry of the SPD in one address family.
//
// RFC 4301 Section 5: "If no policy is found in the SPD that matches a packet (for
// either inbound or outbound traffic), the packet MUST be discarded." The Linux
// kernel does the opposite when no policy matches: it passes the packet in the
// clear. So the discard is not a kernel default Ze can rely on; it is an entry Ze
// installs, ranked last (dataplane.PriorityUnmatched) so that every operator entry
// and every Child SA policy is searched before it.
//
// The selector is the wildcard of the family, any protocol, any port. It is
// family-correct for the reason anyNetFor gives: one selector carries one family.
//
// The disposition is the operator's choice (the `unmatched` leaf, ipsec/config.go
// parseUnmatched). A bypass catch-all reproduces what the kernel did with no entry,
// and it is still an ENTRY: the packet met a policy, so Section 5 has nothing left to
// say about it. PROTECT and any other action is refused rather than installed,
// because a catch-all that hands every unmatched packet to a transform names no
// transform to hand it to.
func unmatchedPolicies(family net.IP, action dataplane.SPAction) ([]dataplane.SPParams, error) {
	if action != dataplane.SPActionDiscard && action != dataplane.SPActionBypass {
		return nil, fmt.Errorf("ike: unmatched disposition %d is neither discard (%d) nor bypass (%d)",
			action, dataplane.SPActionDiscard, dataplane.SPActionBypass)
	}
	return spdCatchAllEntries(family, action, 0), nil
}

// spdCatchAllEntries builds the final entry of ONE SPD in one address family: in, out
// and fwd, the family's wildcard, any protocol and port, ranked last. The SPD is named
// by ifID, which is the kernel's SPD-ID: 0 is the node-wide SPD (unmatchedPolicies),
// and an XFRM interface's if_id is that interface's SPD (interfaceSPDCatchAll). The
// caller has already judged action: this builder checks nothing.
func spdCatchAllEntries(family net.IP, action dataplane.SPAction, ifID uint32) []dataplane.SPParams {
	anyNet := anyNetFor(family)
	// The SPD decides the role: the final entry of the node-wide SPD is the catch-all
	// `unmatched` configures, and one at an interface if_id is that interface's own.
	role := dataplane.PolicyRoleInterfaceCatchAll
	if ifID == 0 {
		role = dataplane.PolicyRoleCatchAll
	}
	out := make([]dataplane.SPParams, 0, len(unmatchedDirections))
	for _, dir := range unmatchedDirections {
		out = append(out, dataplane.SPParams{
			Src:      anyNet,
			Dst:      anyNet,
			Dir:      dir,
			Action:   action,
			Role:     role,
			Priority: dataplane.PriorityUnmatched,
			SrcPort:  dataplane.AnyPortMatch(),
			DstPort:  dataplane.AnyPortMatch(),
			IfID:     ifID,
		})
	}
	return out
}

// installUnmatched installs the final disposition for every address family. A
// ForwardDefaultInstaller claims FWD once per namespace; other directions and
// backends keep explicit catch-all policies.
//
// It runs on every apply: ahead of the operator's entries on the first one, after they are
// reconciled on a reload (applyConfigLocked). The backend upserts a template-free policy
// (xfrmBackend.InstallPolicy), so a changed disposition replaces the entry under the same
// selector rather than adding a second.
//
// Where a peer negotiated the wildcard of a family, its PROTECT policy has the kernel
// identity of this entry, and the kernel holds one of the two. The XFRM backend then
// answers success without writing the entry: the PROTECT policy is that lookup's final
// entry while it is live, and the backend puts this entry back, with the disposition
// last asked for here, in the kernel request that removes the PROTECT policy
// (dataplane/policy_final.go). `show vpn ipsec dataplane policy` names it on the PROTECT
// row (displaced-final-entry).
//
// A catch-all that is not installed is an error, whichever disposition it carries and
// whatever stopped it: no dataplane loaded, a platform without XFRM, or an install that
// failed. RFC 4301 Section 4.4.1: "Since the SPD-I is just a part of the SPD, if a
// packet that is looked up in the SPD-I cannot be matched to an entry there, then the
// packet MUST be discarded." The kernel passes a packet no entry matches, so without
// the entry an inbound packet meets no SPD-I entry at all and is delivered, which is
// neither the discard the MUST names nor a disposition the operator chose. A BYPASS
// entry is still an entry: the packet met a policy. So a reload fails the apply
// rather than report the configuration in force (owner decision 2026-10-20, Q7 A). The
// start is never refused: it installs what it can, logs the rest at Error and
// `ze doctor` says the catch-all is not in force (owner decision 2026-11-20, 5c;
// installUnmatchedAtStart).
//
// One case is not installed and not refused: a BYPASS on a backend that declares,
// ahead of any install, that it cannot hold a catch-all entry (dataplane.ErrNoNodeWideSPD,
// CatchAllSupported). verifyUnmatchedEnforceable refuses a DISCARD there, and a
// bypass is the only disposition such a backend runs under. VPP's bound-WAN SPD
// declares CatchAllSupported() == nil and enforces IN and OUT final entries (`DISCARD`
// or `BYPASS`), skipping SADirFwd because VPP has no separate forward lookup
// (omitsCatchAllForward).
//
// This is the form every reload uses: it stops at the first refusal and takes back the
// namespace FWD claim, because the apply is refused. The daemon's start uses
// installUnmatchedAtStart instead.
func installUnmatched(dp dataplane.Dataplane, action dataplane.SPAction, log *slog.Logger) error {
	return installUnmatchedEntries(dp, action, applyReload, log)
}

// installUnmatchedAtStart is installUnmatched for the configuration the daemon starts
// with, which nothing can refuse (owner decision 2026-11-19, "Install, log, doctor",
// which Thomas extended to the catch-all on 2026-11-20). It tries every entry of the
// catch-all, keeps each one the dataplane accepted and the namespace FWD claim, and
// answers every refusal joined, in one fixed order, nil when the whole catch-all is in
// force. The caller records the answer for the ipsec-spd-install doctor check, logs it at
// Error when it is new, and goes on (assertUnmatched). A retry of a refused catch-all takes
// this form too.
//
// A missing dataplane is still answered alone and at once (errUnmatchedNoDataplane):
// there is nothing to install into, and the start then refuses the configure step as a
// reload does, because the later SPD writers read a nil dataplane as "nothing to do"
// on the strength of this refusal (installXFRMInterfaceEntries,
// installSPDPoliciesAtStart).
func installUnmatchedAtStart(dp dataplane.Dataplane, action dataplane.SPAction, log *slog.Logger) error {
	return installUnmatchedEntries(dp, action, applyStartup, log)
}

// preBindFinalEntries builds the IN/OUT IPv4/IPv6 PolicyRoleCatchAll final
// entries for dp before binding its WAN policy interface. A backend that omits
// SADirFwd (VPP) receives IN and OUT per family only.
func preBindFinalEntries(dp dataplane.Dataplane, action dataplane.SPAction) ([]dataplane.SPParams, error) {
	if dp == nil {
		return nil, errUnmatchedNoDataplane
	}
	_, usesDefault := forwardDefaultInstaller(dp)
	omitFwd := omitsCatchAllForward(dp, usesDefault)
	out := make([]dataplane.SPParams, 0, len(spdFamilies)*len(unmatchedDirections))
	for _, family := range spdFamilies {
		policies, err := unmatchedPolicies(family, action)
		if err != nil {
			return nil, fmt.Errorf("build SPD catch-all entry: %w", err)
		}
		for i := range policies {
			if omitFwd && policies[i].Dir == dataplane.SADirFwd {
				continue
			}
			out = append(out, policies[i])
		}
	}
	return out, nil
}

// installUnmatchedEntries is the one install of the catch-all. phase decides what a
// refused entry does: a reload stops there and takes the namespace FWD claim back, and
// the start tries every other entry and keeps what went in.
func installUnmatchedEntries(dp dataplane.Dataplane, action dataplane.SPAction, phase applyPhase, log *slog.Logger) (err error) {
	if dp == nil {
		return errUnmatchedNoDataplane
	}
	if action == dataplane.SPActionBypass {
		if err := catchAllUnsupported(dp); err != nil {
			log.Warn("ike: this dataplane holds no SPD entry bound to no interface, so no SPD catch-all bypass entry is installed; "+
				"traffic no entry matches crosses the IPsec boundary unchanged", "error", err)
			return nil
		}
	}
	// refused collects the start's refusals; a reload returns at its first one.
	var refused []error
	defaults, usesDefault := forwardDefaultInstaller(dp)
	if usesDefault {
		undo, applyErr := defaults.ApplyForwardDefault(action)
		switch {
		case applyErr != nil && phase == applyReload:
			return fmt.Errorf("ike: %w", applyErr)
		case applyErr != nil:
			refused = append(refused, fmt.Errorf("ike: %w", applyErr))
		case phase == applyReload:
			defer func() {
				if err != nil {
					err = errors.Join(err, undo())
				}
			}()
		default:
			// The start keeps the claim whatever the entries below answer: it is part
			// of the catch-all the start installs as far as it can.
		}
	}
	for _, family := range spdFamilies {
		policies, buildErr := unmatchedPolicies(family, action)
		if buildErr != nil {
			return fmt.Errorf("ike: build the SPD catch-all entry: %w", buildErr)
		}
		for i := range policies {
			p := &policies[i]
			if omitsCatchAllForward(dp, usesDefault) && p.Dir == dataplane.SADirFwd {
				continue
			}
			// RFC 4301 Section 4.4.1: "Every SPD SHOULD have a nominal, final entry
			// that matches anything that is otherwise unmatched, and discards it."
			// RFC 4301 Section 5.2: "If there is no match, discard the traffic." The
			// entry is what makes every inbound packet meet an SPD-I entry, so one that
			// did not reach the dataplane refuses a reload, and is reported by the start.
			installErr := dp.InstallPolicy(*p)
			if installErr == nil {
				continue
			}
			refusal := fmt.Errorf("ike: install the SPD catch-all %s entry (dir %d): %w; %s",
				unmatchedActionName(action), p.Dir, installErr, catchAllInstallHint(installErr, phase))
			if phase == applyReload {
				return refusal
			}
			refused = append(refused, refusal)
		}
	}
	return errors.Join(refused...)
}

// catchAllInstallHint is what the operator is told beside a catch-all entry the
// dataplane refused, by who refused it and why.
//
// The XFRM backend's ownership ledger refuses without asking the kernel
// (dataplane.PolicyOwnedError), and nothing on the host changes that. A peer's PROTECT
// policy on the catch-all's selector is not such a refusal: the backend keeps it as
// the lookup's final entry and answers success (dataplane policyOwners.yieldFinal).
// What is left is a peer's template-free allow on the wildcard, which no Child SA
// builds and the ledger refuses to install. A restart rebuilds the SPD, worded for
// this process by spdInstallFixRestart.
//
// The kernel's own refusals are classified by its errno (xfrmRequest.faultOf). A
// reload is refused with the cause and its fix, which ends in a new commit because a
// refused commit is not kept. The start's refusal names the cause alone: it is joined
// into unmatchedStartRefusal, which carries the fix.
func catchAllInstallHint(cause error, phase applyPhase) string {
	if _, owned := errors.AsType[*dataplane.PolicyOwnedError](cause); owned {
		return "the kernel was not asked: Ze's own record names another entry on the catch-all's selector, one that passes traffic " +
			"and so cannot stand in for the catch-all; this is a Ze defect to report, and a restart of Ze rebuilds the SPD: " +
			spdInstallFixRestart()
	}
	if phase == applyReload {
		return xfrmRequest.cause(cause) + "; to fix it: " + xfrmRequest.fix(cause, "commit again")
	}
	return xfrmRequest.cause(cause)
}

// unmatchedStartRefusal is the operator error for a catch-all the start could not
// install whole: the Error log line and the ipsec-spd-install doctor finding both
// carry it, under codeDoctorIPsecSPDCatchAllMissing. cause is what
// installUnmatchedAtStart answered.
//
// The address worker's timer serves every backend, so it says that Ze tries again by
// itself (retryRefusedFinalEntries). The fix is chosen by the kernel's
// answer (xfrmRequest.fix) and still ends in a restart, because a missing capability or
// kernel feature reaches the running process no other way. cause joins every refused
// entry, and errors.Is reads each, so a missing capability is named when any entry was
// refused for it.
func unmatchedStartRefusal(action dataplane.SPAction, cause error) *opererr.Error {
	name := unmatchedActionName(action)
	problem := "The SPD catch-all `vpn ipsec unmatched " + name + "` is NOT in force: Ze could not install it when the daemon started"
	why := "Traffic that no SPD entry matches meets no final entry, so the kernel passes it in the clear"
	if action == dataplane.SPActionDiscard {
		problem = "The default discard is NOT in force: Ze could not install the SPD catch-all `vpn ipsec unmatched discard` when the daemon started"
		why = "Traffic that no SPD entry matches is not discarded: the kernel passes it in the clear. RFC 4301 Section 5 " +
			"requires it dropped: \"If no policy is found in the SPD that matches a packet (for either inbound or outbound " +
			"traffic), the packet MUST be discarded.\" The final discard entry that ensures it is a SHOULD (Section 4.4.1)"
	}
	why += ". A start never refuses the IPsec block, so Ze installed the rest of the configuration and every catch-all entry the dataplane accepted. " +
		"The cause: " + xfrmRequest.cause(cause) + ". " + finalEntryRetryClause()
	return opererr.Wrap(cause, problem, why, xfrmRequest.fix(cause, ""))
}

// omitsCatchAllForward reports whether dp enforces no separate SADirFwd catch-all
// policy: either a ForwardDefaultInstaller handles FWD via its namespace default, or a
// per-interface policy backend (RequiresPolicyInterface) with no separate forward lookup
// enforces IN and OUT on its bound interface.
//
// RFC 4301 Section 4.4.1: "Every SPD SHOULD have a nominal, final entry that matches
// anything that is otherwise unmatched, and discards it."
func omitsCatchAllForward(dp dataplane.Dataplane, usesDefault bool) bool {
	if usesDefault {
		return true
	}
	return dp.RequiresPolicyInterface() && !dp.RequiresForwardPolicy()
}

// Wrappers may expose this optional interface even when their wrapped backend does
// not use namespace defaults, so the strategy declaration participates in selection.
func forwardDefaultInstaller(dp dataplane.Dataplane) (dataplane.ForwardDefaultInstaller, bool) {
	defaults, ok := dp.(dataplane.ForwardDefaultInstaller)
	return defaults, ok && defaults.UsesForwardDefault()
}

// catchAllUnsupported answers a backend's own declaration that it cannot hold a
// catch-all SPD entry (dataplane.ErrNoNodeWideSPD), and nil otherwise. Any other
// refusal, a platform without XFRM included, is not this declaration: the install is
// attempted and its failure refuses the apply.
func catchAllUnsupported(dp dataplane.Dataplane) error {
	capable, ok := dp.(dataplane.CatchAllInstaller)
	if !ok {
		return nil
	}
	err := capable.CatchAllSupported()
	if errors.Is(err, dataplane.ErrNoNodeWideSPD) {
		return err
	}
	return nil
}

// unmatchedActionName names a catch-all disposition in an error message.
func unmatchedActionName(action dataplane.SPAction) string {
	if action == dataplane.SPActionDiscard {
		return actionDiscard
	}
	return actionBypass
}

// errUnmatchedNoDataplane is the refusal of a catch-all when no dataplane is loaded:
// runEngine logs a failed dataplane.Load and carries on, and the catch-all then has
// nothing to be installed into.
var errUnmatchedNoDataplane = errors.New("ike: the SPD catch-all entry (`vpn ipsec unmatched`, discard or bypass) needs a dataplane to be installed into, and none is loaded: " +
	"the daemon log names why the dataplane failed to load; fix that and commit again")

// verifyUnmatchedEnforceable is the config-verify half of installUnmatched: it refuses
// `unmatched discard` when the loaded dataplane says, ahead of any install, that it
// cannot hold the catch-all, so the operator's commit fails rather than the apply.
// A backend that does not implement dataplane.CatchAllInstaller has declared nothing
// and is treated as unable. A bypass is never refused, for the reason installUnmatched
// gives.
func verifyUnmatchedEnforceable(dp dataplane.Dataplane, action dataplane.SPAction) error {
	if action != dataplane.SPActionDiscard {
		return nil
	}
	if dp == nil {
		return errUnmatchedNoDataplane
	}
	capable, ok := dp.(dataplane.CatchAllInstaller)
	if !ok {
		return fmt.Errorf("ike: `unmatched discard` (written, or the default when the leaf is unset): the dataplane backend %T does not say whether it can hold the SPD catch-all entry; "+
			"`set vpn ipsec unmatched bypass` to run without the entry", dp)
	}
	if err := capable.CatchAllSupported(); err != nil {
		return fmt.Errorf("ike: `unmatched discard` (written, or the default when the leaf is unset) cannot be enforced: %w; "+
			"`set vpn ipsec unmatched bypass` to run without the entry", err)
	}
	return nil
}

// refuseImplicitDiscard is the commit check that guards the default disposition.
//
// RFC 4301 Section 4.4.1: "Every SPD SHOULD have a nominal, final entry that matches
// anything that is otherwise unmatched, and discards it." So `unmatched` defaults to
// discard, and that entry also drops the router's own traffic wherever it crosses in
// the clear (implicitDiscardCuts names it). The flows Ze would have to exempt are spread
// over every component's configuration and the kernel's routes, so an automatic
// exemption list would be incomplete, and what it missed would be cut with nobody
// told. Instead a commit that would turn the discard on WITHOUT the operator writing
// it is refused, and the refusal names what stays open and the two ways forward.
//
// It refuses only that transition: the leaf absent (cfg.UnmatchedByDefault), the
// result discard, and no discard in force already (discardInForce, set by the last
// apply). A written leaf, either value, always passes, and so does a commit to a box
// already discarding, which the operator has seen. A configuration the daemon STARTS
// with is applied without this check, because the reload pipeline alone verifies;
// warnImplicitDiscardAtStart says so at start instead.
func refuseImplicitDiscard(cfg *ipsec.IPsecConfig, discardInForce bool) error {
	if !cfg.UnmatchedByDefault {
		return nil
	}
	if cfg.Unmatched != dataplane.SPActionDiscard {
		return nil
	}
	if discardInForce {
		return nil
	}
	return fmt.Errorf("this commit turns on the SPD catch-all DISCARD without saying so: "+
		"`vpn ipsec unmatched` is not set and its default is discard (RFC 4301 Section 4.4.1). "+
		"Once applied, every packet this router sends, receives or forwards that no SPD entry names is dropped, "+
		"including its "+implicitDiscardCuts+"; "+
		"only IKE (UDP 500 and 4500), the negotiated tunnels and the %d `vpn ipsec policy` bypass entries stay open. "+
		"Fix: add a `vpn ipsec policy <name>` bypass entry for each flow that must stay in the clear "+
		"("+implicitDiscardICMPExample+"), "+
		"then `set vpn ipsec unmatched discard` to confirm; "+
		"or `set vpn ipsec unmatched bypass` to keep passing that traffic"+implicitBypassICMPClause, countBypassEntries(cfg))
}

// implicitDiscardCuts names the router's own traffic the discard catch-all drops
// where it crosses in the clear. It is one string because the commit refusal and the
// start log say the same thing. ICMP is in it because `show mtu`, ping, traceroute
// and the path-MTU errors that size every packet ride it. IPv6 neighbor discovery
// is in it because the catch-all matches every protocol, ICMPv6 included, so an IPv6
// neighbor is never resolved: an unprivileged netns probe with an any-protocol XFRM
// block in and out showed the neighbor FAILED, and REACHABLE once protocol 58 was
// bypassed.
const implicitDiscardCuts = "own BGP, SSH, DNS and NTP traffic, its ICMP (ping, traceroute, " +
	"`show mtu` probes and the path-MTU errors that size its packets) and its IPv6 neighbor discovery, " +
	"outside a tunnel"

// implicitDiscardICMPExample is the bypass that keeps ICMP and IPv6 neighbor
// discovery working under the discard catch-all. Order 3000 ranks it after a
// tunnel's default 2000, so ICMP a tunnel's selectors cover still takes the tunnel.
// The entries carry ICMP errors in clear, which verifyICMPOverlap (icmp_overlap.go)
// refuses beside a site-to-site peer whose icmp-error-check is true and that has no
// `vti bind`, so the recipe names that leaf too: without it, the commit the recipe
// leads to is refused.
const implicitDiscardICMPExample = "for ICMP: `set vpn ipsec policy icmp4 action bypass`, " +
	"`set vpn ipsec policy icmp4 protocol 1`, `set vpn ipsec policy icmp4 order 3000`, " +
	"`set vpn ipsec policy icmp4 local prefix 0.0.0.0/0`, `set vpn ipsec policy icmp4 remote prefix 0.0.0.0/0`, " +
	"and the same `icmp6` entry with protocol 58 and prefix ::/0 for ICMPv6 and neighbor discovery, " +
	"with `set vpn ipsec site-to-site peer <name> icmp-error-check false` on each peer that has no `vti bind`, " +
	"because these entries carry ICMP errors in clear"

// implicitBypassICMPClause completes the `unmatched bypass` way forward: the bypass
// catch-all carries ICMP errors in clear, which verifyICMPOverlap refuses beside a
// site-to-site peer whose icmp-error-check is true and that has no `vti bind`.
const implicitBypassICMPClause = ", with `set vpn ipsec site-to-site peer <name> icmp-error-check false` " +
	"on each peer that has no `vti bind`"

// warnImplicitDiscardAtStart is the start-time half of refuseImplicitDiscard. The
// configuration the daemon starts with is never verified, so a box booting a file
// whose `vpn ipsec` block leaves `unmatched` unset installs the discard with no
// commit to refuse. Such a file may mean the RFC default, and installing bypass
// for it would make the default dead at every boot. So the discard is installed,
// and the start says it, at Error level, with the same facts and commands as the
// refusal. When the start could not install the discard, the timed retry that does says it
// (retryRefusedFinalEntries). `ze doctor` reports the same state under the same code
// (checkIPsecImplicitDiscard).
func warnImplicitDiscardAtStart(cfg *ipsec.IPsecConfig, log *slog.Logger) {
	if !implicitDiscardInForce(cfg) {
		return
	}
	log.Error("ike: "+implicitDiscardInForceText,
		"bypass-entries", countBypassEntries(cfg),
		"code", codeDoctorIPsecImplicitDiscard)
}

// implicitDiscardInForce reports whether cfg runs the discard catch-all only because
// `unmatched` is unset: the state refuseImplicitDiscard refuses to enter by commit,
// which a configuration the daemon starts with enters unverified.
func implicitDiscardInForce(cfg *ipsec.IPsecConfig) bool {
	if !cfg.UnmatchedByDefault {
		return false
	}
	return cfg.Unmatched == dataplane.SPActionDiscard
}

// implicitDiscardInForceText is the one statement of that state, with its fix, which
// the start log and the doctor finding both carry.
const implicitDiscardInForceText = "the SPD catch-all DISCARD is in force because `vpn ipsec unmatched` is not set " +
	"and its default is discard (RFC 4301 Section 4.4.1): every packet no SPD entry names is dropped, " +
	"including this router's " + implicitDiscardCuts + "; " +
	"fix: add a `vpn ipsec policy <name>` bypass entry for each flow that must stay in the clear " +
	"(" + implicitDiscardICMPExample + "), " +
	"then `set vpn ipsec unmatched discard` to confirm, or `set vpn ipsec unmatched bypass` to pass that traffic" + implicitBypassICMPClause

// countBypassEntries counts the operator's `vpn ipsec policy` entries whose action
// is bypass: the flows that stay open under the discard catch-all.
func countBypassEntries(cfg *ipsec.IPsecConfig) int {
	entries := 0
	for name := range cfg.Policies {
		p := cfg.Policies[name]
		if p.Inert {
			continue
		}
		if p.Action == dataplane.SPActionBypass {
			entries++
		}
	}
	return entries
}

// removeUnmatched releases the catch-all for every address family, on every exit
// of the engine, because the entries outlive the process: a DISCARD that outlives
// the process keeps dropping traffic for a daemon that is no longer running.
//
// A namespace FWD claim is restored only after every explicit final entry is gone;
// releaseSPD already withheld this call while another Ze policy remained installed.
// raiser reaches the daemon's report bus, and is nil where none exists (a test).
func removeUnmatched(dp dataplane.Dataplane, log *slog.Logger, raiser espFormIssueRaiser) {
	removeUnmatchedWithAction(dp, dataplane.SPActionBypass, log, raiser)
}

// removeUnmatchedWithAction releases the catch-all using action (falling back to
// SPActionBypass when action is neither discard nor bypass), skipping SADirFwd when
// omitsCatchAllForward(dp, usesDefault) holds.
//
// RFC 4301 Section 4.4.1: "Every SPD SHOULD have a nominal, final entry that matches
// anything that is otherwise unmatched, and discards it."
func removeUnmatchedWithAction(dp dataplane.Dataplane, action dataplane.SPAction, log *slog.Logger, raiser espFormIssueRaiser) {
	if dp == nil {
		return
	}
	if action != dataplane.SPActionDiscard && action != dataplane.SPActionBypass {
		action = dataplane.SPActionBypass
	}
	defaults, usesDefault := forwardDefaultInstaller(dp)
	removed := true
	var refusal *opererr.Error
	for _, family := range spdFamilies {
		policies, err := unmatchedPolicies(family, action)
		if err != nil {
			log.Error("ike: could not build the SPD catch-all entry for removal", "error", err)
			return
		}
		for i := range policies {
			p := &policies[i]
			if omitsCatchAllForward(dp, usesDefault) && p.Dir == dataplane.SADirFwd {
				continue
			}
			if err := dp.RemovePolicyParams(*p); !policyGone(err) {
				removed = false
				why := "The final IPsec entry remains installed until removal succeeds. Remove the entry named below before retrying the IPsec shutdown."
				if usesDefault {
					why += " Ze retains the namespace's forwarding-default claim while the entry remains."
				}
				failure := opererr.Wrap(err, "Ze could not remove a final IPsec policy", why, "sudo "+policyDeleteCommand(dp, p))
				logForwardDefaultRefusal(log, failure)
				if refusal == nil {
					refusal = failure
				}
			}
		}
	}
	if usesDefault && removed {
		if err := defaults.ReleaseForwardDefault(); err != nil {
			failure, ok := errors.AsType[*opererr.Error](err)
			if !ok {
				failure = opererr.Wrap(err, "Ze could not restore its IPsec forwarding default", "The namespace keeps its current forwarding disposition. Inspect its defaults and reconcile any other policy manager before retrying.", "ip xfrm policy getdefault")
			}
			logForwardDefaultRefusal(log, failure)
			refusal = failure
		}
	}
	if refusal != nil {
		raiseForwardDefaultRefusal(log, refusal, raiser)
	}
}
