// Design: docs/architecture/gtsm.md -- GTSM kernel-state doctor check
// Design: docs/architecture/doctor-and-health-checks.md -- the readiness check this component owns
// Overview: register.go -- the init() that installs the registration below
// Related: route_linux.go, route_other.go -- hopLimitRouteInstalled and peerRouteResolvable, per platform
//
// A GTSM peer's related ICMP messages are protected by two pieces of kernel
// state this package installs (gtsm.go): the host route carrying hop limit
// 255, and the ze_gtsm table. Both are installed at config apply and both can
// fail there, most often because the peer's interface is not up yet, and the
// daemon then says so on one log line. This check is what asks the kernel
// afterwards, so an operator running `show doctor` sees which peer is short
// of which half.
//
// It answers two different questions, because it runs in two different
// processes and the same question cannot be answered in both:
//
//   - Inside the daemon (`show doctor`, the support bundle), SetPeers has run,
//     so the set this daemon last asked the kernel for is known, whether or not
//     the kernel took it, and the check reads whether the kernel holds it. This
//     is the installed-state question. An update the kernel refused is reported
//     too, because the rules it left can carry the names the check looks for.
//   - In `ze doctor`, an operator's own process, nothing has been published,
//     and the kernel state is legitimately absent before the daemon starts.
//     The check derives the GTSM peer set from the configuration instead, and
//     asks the one thing that can be known before a start: whether the kernel
//     resolves a route to each peer, which is what the route install needs.
//     Reading installed state here would warn on every box before every
//     start, and a warning an operator learns to ignore protects nobody.

package gtsm

import (
	"errors"
	"net/netip"
	"slices"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/infra"
	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/privilege"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// CodeDoctorKernelState names a GTSM peer whose kernel state is missing, or
// could not be read, or cannot be installed.
const CodeDoctorKernelState = "doctor-gtsm-kernel-state"

// ConfigPeersFunc derives the GTSM peer set from a resolved bgp{} tree, the
// map infra.ResolveBGPTree answers with. The BGP reactor owns that derivation,
// because it is the reactor's own peer parse that decides which peer carries
// a `ttl` block and which port its session uses, and a second reading of the
// configuration here would be a second declaration of the same fact.
type ConfigPeersFunc func(bgpTree map[string]any) ([]Peer, error)

// configPeers is the seam the reactor fills at init. It stays nil in a binary
// with no BGP engine, and a bgp{} block cannot exist in that binary either,
// because its schema is gated by the same tag.
var configPeers ConfigPeersFunc

// SetConfigPeers installs the reactor's derivation. Called once, from the
// reactor package's init.
func SetConfigPeers(fn ConfigPeersFunc) { configPeers = fn }

// readKernelTables reads the ze-owned tables the kernel holds, through the
// firewall backend the daemon loaded. It is a var so the unit test can stand
// in a kernel; nothing else assigns it.
var readKernelTables = func() ([]firewall.Table, error) {
	backend := firewall.GetBackend()
	if backend == nil {
		return nil, errNoFirewallBackend
	}
	return backend.ListTables()
}

var errNoFirewallBackend = errors.New("no firewall backend is loaded, so the ze_gtsm table was never applied")

// kernelStateDoctorCheck is the registration register.go installs.
//
// Order 2220 puts it after the BGP cache and collector probes (2200, 2210)
// and before the writable-destination check (2270), with the other checks
// that read what a running configuration reaches.
func kernelStateDoctorCheck() diagnostic.DoctorCheck {
	return diagnostic.DoctorCheck{
		Name:         "gtsm-kernel-state",
		Phase:        diagnostic.DoctorPhasePostConfig,
		Order:        2220,
		Component:    "gtsm",
		Dependencies: []string{"config-tree", "netlink"},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{CodeDoctorKernelState},
		Check:        checkKernelState,
	}
}

// checkKernelState is the check function. The file header says which of the
// two questions it answers and why.
//
// A nil tree is the missing-config phase, which this check does not run in,
// and a context carrying anything else is a runner defect the runner's own
// type assertion reports (doctorTree, internal/component/doctor/registry.go).
func checkKernelState(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	tree, ok := ctx.Tree.(*config.Tree)
	if !ok || tree == nil {
		return nil
	}
	activeSlices, inDaemon := publishedSlices()
	if !hasBGPBlock(tree) {
		// refuse-by-default: guards kernelStateDoctorCheck -- offline and with no bgp block there is no peer to check
		if !inDaemon {
			return nil
		}
		// A reload removed BGP. What its last publication could not withdraw is
		// still in the kernel, and nothing else reports it.
		return unsettledDiagnostics(false)
	}
	if inDaemon {
		return append(unsettledDiagnostics(true), installedStateDiagnosticsForInstances(activeSlices)...)
	}

	var diags []diagnostic.Diagnostic
	if tree.GetContainer("bgp") != nil {
		peers, err := peersFromConfigTree(tree)
		if err != nil {
			diags = append(diags, peerDerivationDiagnostic("", err))
		} else {
			diags = append(diags, resolvableRouteDiagnostics(peers)...)
		}
	}
	for _, name := range configuredInstanceBGPs(tree) {
		peers, err := peersFromInstanceConfigTree(tree, name)
		if err != nil {
			diags = append(diags, peerDerivationDiagnostic(name, err))
			continue
		}
		diags = append(diags, resolvableRouteDiagnosticsInInstance(name, name, peers)...)
	}
	return diags
}

func peerDerivationDiagnostic(instance string, err error) diagnostic.Diagnostic {
	fix := "ze config validate <config-file>"
	if errors.Is(err, errNoPeerDerivation) {
		fix = "ze schema show ze-bgp-conf"
	}
	var tb textbuf.Buffer
	tb.Str("gtsm: ")
	if inst := canonicalInstance(instance); inst != "" {
		tb.Str("network instance ").Str(inst).Str(": ")
	}
	tb.Str("the GTSM peer set could not be derived from the configuration: ").Err(err)
	return diagnostic.Diagnostic{
		Code:     CodeDoctorKernelState,
		Severity: diagnostic.SeverityWarning,
		Message:  tb.String(),
		Fix:      fix,
	}
}

// hasBGPBlock reports whether tree carries a top-level bgp block or a bgp
// block inside any named network instance.
func hasBGPBlock(tree *config.Tree) bool {
	if tree.GetContainer("bgp") != nil {
		return true
	}
	return len(configuredInstanceBGPs(tree)) > 0
}

// configuredInstanceBGPs returns the sorted names of network instances in tree
// that carry a bgp container.
func configuredInstanceBGPs(tree *config.Tree) []string {
	netTree := tree.GetContainer(networkinstance.ConfigRoot)
	if netTree == nil {
		return nil
	}
	instances := netTree.GetList(networkinstance.InstanceListKey)
	if len(instances) == 0 {
		return nil
	}
	var names []string
	for name, entry := range instances {
		if entry == nil {
			continue
		}
		if entry.GetContainer("bgp") == nil {
			continue
		}
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// peersFromInstanceConfigTree resolves the bgp block inside one named network
// instance without mutating tree.
func peersFromInstanceConfigTree(tree *config.Tree, instance string) ([]Peer, error) {
	if configPeers == nil {
		return nil, errNoPeerDerivation
	}
	schema, err := config.YANGSchema()
	if err != nil {
		return nil, err
	}
	clone := tree.Clone()
	config.PruneInactive(clone, schema)
	instBGP := clone.GetContainerPath(networkinstance.ConfigRoot + "/" + networkinstance.InstanceListKey + "/" + instance + "/bgp")
	if instBGP == nil {
		return nil, nil
	}
	synth := config.NewTree()
	synth.SetContainer("bgp", instBGP)
	bgpTree, err := infra.ResolveBGPTree(synth)
	if err != nil {
		return nil, err
	}
	return configPeers(bgpTree)
}

// peersFromConfigTree resolves the bgp{} section the way the engine does and
// hands the map to the reactor's derivation.
//
// The tree is CLONED before it is pruned: PruneInactive modifies in place, and
// the doctor runner shares one tree across every later check.
func peersFromConfigTree(tree *config.Tree) ([]Peer, error) {
	if configPeers == nil {
		return nil, errNoPeerDerivation
	}
	schema, err := config.YANGSchema()
	if err != nil {
		return nil, err
	}
	clone := tree.Clone()
	config.PruneInactive(clone, schema)
	bgpTree, err := infra.ResolveBGPTree(clone)
	if err != nil {
		return nil, err
	}
	return configPeers(bgpTree)
}

var errNoPeerDerivation = errors.New("no BGP engine in this binary derives the GTSM peer set")

// installedStateDiagnostics is the in-daemon answer: one diagnostic for each
// published peer or range whose kernel state is short of what SetPeers asked
// for.
//
// What the kernel should hold is derived from the producer: the terms
// FilterTables builds for the published set, compared by name with the terms
// the kernel's ze_gtsm table carries. No term list is written here.
//
// The table is read once for the whole set, and only when the set owes terms,
// exactly as SetPeers loads the firewall backend only then. A table read that
// fails is reported once, and no term is then also reported as missing,
// because nothing was learned about it.
// installedStateDiagnosticsForInstances is the in-daemon answer across the
// default instance and every active named network instance: one diagnostic for
// each published peer or range whose kernel state is short of what SetPeers /
// SetPeersForInstance asked for.
func installedStateDiagnosticsForInstances(activeSlices []InstanceSlice) []diagnostic.Diagnostic {
	var diags []diagnostic.Diagnostic

	termsKnown := false
	var installed map[string]bool
	if FilterTablesForInstances(activeSlices) != nil {
		tables, err := readKernelTables()
		if err != nil {
			diags = append(diags, diagnostic.Diagnostic{
				Code:     CodeDoctorKernelState,
				Severity: diagnostic.SeverityWarning,
				Message:  "gtsm: the kernel firewall tables could not be read: " + err.Error(),
				Fix:      "ze show firewall ruleset | limit name gtsm",
			})
		} else {
			termsKnown = true
			installed = kernelFilterTermNames(tables)
		}
	}

	for _, s := range activeSlices {
		inst := canonicalInstance(s.Instance)
		tableID := s.TableID
		if tableID == 0 {
			tableID = defaultTableID
		}
		vrfDev := s.VRFDevice
		if inst != "" && vrfDev == "" {
			vrfDev = inst
		}

		for _, p := range s.Peers {
			if p.Floor != 0 {
				if cause := unnamedLink(p.Addr); cause != nil {
					diags = append(diags, unnamedLinkDiagnosticInInstance(inst, p, cause))
				}
			}
			var missing, effects []string
			if p.HopLimit != 0 {
				hasRoute, err := hopLimitRouteInstalledInTable(tableID, p)
				switch {
				case err != nil:
					subject := peerSubject(inst, textbuf.StringAddr(p.Addr))
					diags = append(diags, diagnostic.Diagnostic{
						Code: CodeDoctorKernelState, Severity: diagnostic.SeverityWarning,
						Path: subject, Message: "gtsm: the host route to " + subject + " could not be read: " + err.Error(),
						Fix: routeShowCommandInTable(p.Addr, tableID),
					})
				case !hasRoute:
					if refusal := routeRefusalInInstance(inst, vrfDev, p.Addr); refusal != nil {
						diags = append(diags, refusedRouteDiagnosticInInstance(inst, vrfDev, tableID, p, refusal))
					} else {
						missing = append(missing, "the host route carrying hop limit "+textbuf.StringUint8(p.HopLimit))
						effects = append(effects, noRouteEffect)
					}
				default:
					if refusal := routeInstallErrorInInstance(inst, p.Addr); refusal != nil {
						diags = append(diags, failedMoveDiagnosticInInstance(inst, tableID, p, refusal))
					}
				}
			}
			if termsKnown {
				if terms := missingTerms(instancePeerTerms(inst, vrfDev, p), installed); len(terms) != 0 {
					missing = append(missing, terms...)
					effects = append(effects, noTermEffect)
				}
			}
			if len(missing) == 0 {
				continue
			}
			diags = append(diags, missingPiecesDiagnostic(peerSubject(inst, textbuf.StringAddr(p.Addr)), missing, effects))
		}

		for _, r := range s.Ranges {
			if r.Link != "" {
				if cause := unnamedLink(onInterface(r.Link)); cause != nil {
					diags = append(diags, unnamedRangeLinkDiagnosticInInstance(inst, r, cause))
				}
			}
			if !termsKnown {
				continue
			}
			term, owed := instanceRangeTerm(inst, vrfDev, r)
			if !owed {
				continue
			}
			missing := missingTerms([]firewall.Term{term}, installed)
			if len(missing) == 0 {
				continue
			}
			diags = append(diags, missingPiecesDiagnostic(peerSubject(inst, rangeText(r)), missing, []string{noTermEffect}))
		}
	}
	return diags
}

// unnamedLinkDiagnosticInInstance names a link-local peer that no rule
// protects, because Ze has no interface name to put in one (unnamedLink). The
// operator corrects the interface first, and the next publication then writes
// the rule.
func unnamedLinkDiagnosticInInstance(instance string, p Peer, cause error) diagnostic.Diagnostic {
	return ruleWithoutLinkDiagnostic(peerSubject(instance, textbuf.StringAddr(p.Addr)), "protects this peer", noTermEffect, cause)
}

// unnamedRangeLinkDiagnosticInInstance is unnamedLinkDiagnosticInInstance for a
// range. A range without GTSM is published when a wider one covers it, and its
// rule keeps that one off its neighbors.
func unnamedRangeLinkDiagnosticInInstance(instance string, r Range, cause error) diagnostic.Diagnostic {
	effect := noTermEffect
	if r.Floor == 0 {
		effect = "a neighbor with no TTL security can be blocked"
	}
	return ruleWithoutLinkDiagnostic(peerSubject(instance, rangeText(r)), "applies to this range", effect, cause)
}

// ruleWithoutLinkDiagnostic words the finding for source, a peer or a range. lacks
// says what no rule does for it, and effect what follows from that.
func ruleWithoutLinkDiagnostic(source, lacks, effect string, cause error) diagnostic.Diagnostic {
	const look = "ip link show"
	var tb textbuf.Buffer
	tb.Str("gtsm: ").Str(source).Str(": no ").Str(filterTableName).Str(" rule ").Str(lacks).Str(" (").Err(cause).
		Str("), so ").Str(effect).
		Str("; correct that cause, and Ze tries again at the next commit that changes a BGP peer, or at a restart; list the interfaces with: ").
		Str(look)
	return diagnostic.Diagnostic{
		Code:     CodeDoctorKernelState,
		Severity: diagnostic.SeverityWarning,
		Message:  tb.String(),
		Path:     source,
		Fix:      look,
	}
}

// kernelFilterTermNames answers the names of the terms the kernel's ze_gtsm
// table carries, in the family it is published in. The nftables read-back keeps a
// term's name (its rule user data) and not its body, so a name is what a
// check can compare. A kernel without the table answers an empty set, which
// reports every term missing.
func kernelFilterTermNames(tables []firewall.Table) map[string]bool {
	names := map[string]bool{}
	for i := range tables {
		if tables[i].Name != filterTableName {
			continue
		}
		if tables[i].Family != firewall.FamilyInet {
			continue
		}
		for _, chain := range tables[i].Chains {
			for _, term := range chain.Terms {
				names[term.Name] = true
			}
		}
	}
	return names
}

// missingTerms names each term of want the kernel does not hold.
func missingTerms(want []firewall.Term, installed map[string]bool) []string {
	var missing []string
	for _, term := range want {
		if installed[term.Name] {
			continue
		}
		missing = append(missing, "the "+filterTableName+" term "+term.Name)
	}
	return missing
}

// What the loss of each half of the state means. The host route gives the ICMP
// errors that Ze sends their hop limit, and the filter judges what arrives.
const (
	noRouteEffect = "ICMP errors to this peer leave with the default hop limit"
	noTermEffect  = "a packet below its TTL floor is not dropped before it reaches BGP"
)

// missingPiecesDiagnostic names the peer or range, each piece of its state the
// kernel does not hold, what the operator loses with it, and the restart that
// republishes it. A reload does not once the kernel took the set: SetPeers then
// leaves an unchanged set alone. A restart starts a process whose published set is
// empty, so its first reconcile installs everything. `ze signal restart` exits
// without starting a new process, so privilege.RestartRemedy words the restart for
// this process: systemctl only under ze.service, the stop-and-start steps otherwise.
func missingPiecesDiagnostic(source string, missing, effects []string) diagnostic.Diagnostic {
	restart := privilege.RestartRemedy()
	var tb textbuf.Buffer
	tb.Str("gtsm: ").Str(source).Str(": the kernel does not hold ").Join(missing, " and ").
		Str(", so ").Join(effects, ", and ").
		Str("; restart ze to republish the GTSM kernel state: ").Str(restart)
	return diagnostic.Diagnostic{
		Code:     CodeDoctorKernelState,
		Severity: diagnostic.SeverityWarning,
		Message:  tb.String(),
		Path:     source,
		Fix:      restart,
	}
}

// earlierRunDiagnostics reports the routes and the rules of an earlier process
// that Ze could not read or remove, because they can still be in force. A
// process that has no right to read nftables said so once in the log. It runs no
// GTSM session either, and a warning that no command ends would hide the others.
func earlierRunDiagnostics(bgpRuns bool) []diagnostic.Diagnostic {
	routesErr, tableErr := earlierRunFailures()
	var diags []diagnostic.Diagnostic
	if routesErr != nil {
		var tb textbuf.Buffer
		tb.Str("gtsm: the host routes an earlier ze left could not be read (").Err(routesErr).
			Str("), so packets to an old peer can keep an old next hop;")
		diags = append(diags, leftStateDiagnostic(&tb, bgpRuns, "read them again", removeRoutesCommand))
	}
	switch {
	case tableErr == nil, errors.Is(tableErr, errFilterUnseen):
	case errors.Is(tableErr, errFilterQueued):
		diags = append(diags, queuedDiagnostic(tableErr, "the removal of the "+filterTableName+" rules an earlier ze left",
			"a neighbor with no TTL security can be blocked"))
	default:
		if stays, ok := errors.AsType[*filterStaysError](tableErr); ok {
			diags = append(diags, filterStaysDiagnostic(stays.backend))
			break
		}
		var tb textbuf.Buffer
		tb.Str("gtsm: the ").Str(filterTableName).Str(" rules an earlier ze left could not be checked or removed (").Err(tableErr).
			Str("), so a neighbor with no TTL security can be blocked;")
		diags = append(diags, leftStateDiagnostic(&tb, bgpRuns, "remove them", removeFilterCommand))
	}
	return diags
}

// filterStaysDiagnostic reports a table that the firewall backend does not remove.
// The fix is the command alone: a restart asks the same backend again.
func filterStaysDiagnostic(backend string) diagnostic.Diagnostic {
	var tb textbuf.Buffer
	tb.Str("gtsm: the ").Str(filterTableName).Str(" rules an earlier ze left are still in force, because the firewall backend \"").
		Str(backend).Str("\" does not remove them, so a neighbor with no TTL security can be blocked;").
		Str(" a restart of ze does not remove them either; run: ").Str(removeFilterCommand)
	return diagnostic.Diagnostic{
		Code:     CodeDoctorKernelState,
		Severity: diagnostic.SeverityWarning,
		Message:  tb.String(),
		Fix:      removeFilterCommand,
	}
}

// removeRoutesCommand removes every GTSM host route in the main table (249 is
// rtproto.GTSM). It is for a configuration without BGP, where no peer needs one.
const removeRoutesCommand = "ip -4 route flush table main proto 249; ip -6 route flush table main proto 249"

// removeRoutesCommandInTable removes every GTSM host route in tableID.
func removeRoutesCommandInTable(tableID uint32) string {
	if tableID == 0 {
		return removeRoutesCommand
	}
	if tableID == defaultTableID {
		return removeRoutesCommand
	}
	var tb textbuf.Buffer
	tb.Str("ip -4 route flush table ").Uint32(tableID).Str(" proto 249; ip -6 route flush table ").Uint32(tableID).Str(" proto 249")
	return tb.String()
}

// removeRouteCommandInTable formats the single-route delete command for p in
// tableID.
func removeRouteCommandInTable(addr netip.Addr, tableID uint32) string {
	var tb textbuf.Buffer
	if addr.Is4() {
		tb.Str("ip -4 route del ")
	} else {
		tb.Str("ip -6 route del ")
	}
	tb.Prefix(netip.PrefixFrom(addr, addr.BitLen()))
	// Without the interface, the command removes the first route to a link-local
	// address, which can be the one of a peer on another link.
	if link := routeTarget(addr).Zone(); link != "" {
		tb.Str(" dev ").Str(link)
	}
	if tableID == 0 || tableID == defaultTableID {
		tb.Str(" table main proto 249")
	} else {
		tb.Str(" table ").Uint32(tableID).Str(" proto 249")
	}
	return tb.String()
}

// leftStateDiagnostic ends a message with what the operator does. A restart
// publishes the state again as long as the configuration has BGP. Without it a
// start publishes nothing, so command removes the state by hand.
func leftStateDiagnostic(tb *textbuf.Buffer, bgpRuns bool, purpose, command string) diagnostic.Diagnostic {
	fix := command
	if bgpRuns {
		fix = privilege.RestartRemedy()
		tb.Str(" restart ze to ").Str(purpose).Str(": ").Str(fix)
	} else {
		tb.Str(" the configuration has no bgp block, so a restart of ze does not remove it; run: ").Str(fix)
	}
	return diagnostic.Diagnostic{
		Code:     CodeDoctorKernelState,
		Severity: diagnostic.SeverityWarning,
		Message:  tb.String(),
		Fix:      fix,
	}
}

// queuedDiagnostic reports a change of the rules that the firewall queued. The
// firewall applies it when the restore ends or VPP connects, so the operator only
// looks again.
func queuedDiagnostic(queued error, change, effect string) diagnostic.Diagnostic {
	const fix = "ze show doctor"
	reasonErr := errFilterQueued
	lookAgain := "look again after the restore: "
	if errors.Is(queued, errFilterQueuedNotConnected) {
		reasonErr = errFilterQueuedNotConnected
		lookAgain = "look again once VPP connects: "
	}
	var tb textbuf.Buffer
	tb.Str("gtsm: ").Str(change).Str(" waits: ").Err(reasonErr).
		Str("; until then ").Str(effect).Str("; ").Str(lookAgain).Str(fix)
	return diagnostic.Diagnostic{
		Code:     CodeDoctorKernelState,
		Severity: diagnostic.SeverityWarning,
		Message:  tb.String(),
		Fix:      fix,
	}
}

// unsettledDiagnostics reports what the last publication could not do and
// no missing term or route shows. A kernel that refused the filter still holds
// the rules of an older set. Those can carry the very names the new set wants
// with an older floor, or can judge a source the new set leaves alone. A route
// the kernel did not give up belongs to no published peer.
//
// The restart installs the filter again and withdraws the route, because the
// first publications of a process do both. When its set has no GTSM peer, they
// remove the rules (clearEarlierFilter). bgpRuns is false once the configuration
// has no BGP: no publication follows then, not even after a restart.
func unsettledDiagnostics(bgpRuns bool) []diagnostic.Diagnostic {
	left, filterErr := unsettledState()
	diags := earlierRunDiagnostics(bgpRuns)
	switch {
	case filterErr == nil:
	case errors.Is(filterErr, errFilterQueued):
		diags = append(diags, queuedDiagnostic(filterErr, "the last update of the "+filterTableName+" rules",
			"a packet below a peer's TTL floor can reach BGP, and a peer whose floor was removed or lowered can be blocked"))
	default:
		var tb textbuf.Buffer
		tb.Str("gtsm: the last update of the ").Str(filterTableName).Str(" rules failed (").Err(filterErr).
			Str("), so the kernel can still hold older rules: a packet below a peer's TTL floor can reach BGP,").
			Str(" and a peer whose floor was removed or lowered can be blocked;")
		diags = append(diags, leftStateDiagnostic(&tb, bgpRuns, "publish the rules again", removeFilterCommand))
	}
	for _, p := range left {
		var tb textbuf.Buffer
		tb.Str("gtsm: the kernel still holds the host route to ").Addr(p.Addr).
			Str(", which no GTSM peer needs, so packets to that address can keep an old next hop;")
		diag := leftStateDiagnostic(&tb, bgpRuns, "withdraw it", removeRouteCommandInTable(p.Addr, defaultTableID))
		diag.Path = textbuf.StringAddr(p.Addr)
		diags = append(diags, diag)
	}
	for _, snap := range instanceUnsettledSnapshots() {
		if snap.earlierRoutesFailure != nil {
			var tb textbuf.Buffer
			tb.Str("gtsm: network instance ").Str(snap.instance).Str(": the host routes an earlier ze left in table ").
				Uint32(snap.tableID).Str(" could not be read (").Err(snap.earlierRoutesFailure).
				Str("), so packets to an old peer can keep an old next hop;")
			diags = append(diags, leftStateDiagnostic(&tb, bgpRuns, "read them again", removeRoutesCommandInTable(snap.tableID)))
		}
		for _, p := range snap.routesLeft {
			subject := peerSubject(snap.instance, textbuf.StringAddr(p.Addr))
			var tb textbuf.Buffer
			tb.Str("gtsm: network instance ").Str(snap.instance).Str(": the kernel still holds the host route to ").
				Addr(p.Addr).Str(" in table ").Uint32(snap.tableID).
				Str(", which no GTSM peer needs, so packets to that address can keep an old next hop;")
			diag := leftStateDiagnostic(&tb, bgpRuns, "withdraw it", removeRouteCommandInTable(p.Addr, snap.tableID))
			diag.Path = subject
			diags = append(diags, diag)
		}
	}
	return diags
}

// resolvableRouteDiagnostics is the offline answer for the default instance:
// one diagnostic for each configured peer the kernel resolves no route to,
// because that is the install that will fail when the daemon applies this
// configuration.
func resolvableRouteDiagnostics(peers []Peer) []diagnostic.Diagnostic {
	return resolvableRouteDiagnosticsInInstance("", "", peers)
}

func resolvableRouteDiagnosticsInInstance(instance, vrfDevice string, peers []Peer) []diagnostic.Diagnostic {
	inst := canonicalInstance(instance)
	var diags []diagnostic.Diagnostic
	for _, p := range peers {
		if p.HopLimit == 0 {
			continue
		}
		err := peerRouteResolvableInInstance(vrfDevice, p.Addr)
		if err == nil {
			continue
		}
		subject := peerSubject(inst, textbuf.StringAddr(p.Addr))
		var tb textbuf.Buffer
		tb.Str("gtsm: ")
		if inst != "" {
			tb.Str("network instance ").Str(inst).Byte(' ')
		}
		tb.Str("peer ").Addr(p.Addr).Str(": the kernel resolves no route to it (").Err(err).
			Str("), so the host route carrying hop limit ").Uint(uint64(p.HopLimit)).
			Str(" cannot be installed when the daemon applies this configuration")
		diags = append(diags, diagnostic.Diagnostic{
			Code:     CodeDoctorKernelState,
			Severity: diagnostic.SeverityWarning,
			Message:  tb.String(),
			Path:     subject,
			Fix:      routeGetCommandInInstance(p.Addr, vrfDevice),
		})
	}
	return diags
}
