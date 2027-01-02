// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- SPD dispositions
// Related: unmatched.go -- the catch-all these entries are ranked above
// Related: established.go -- resolveIfID, the if_id a bound peer's Child SA policies carry
// Related: dynamic_wan.go -- the address worker that re-reads the interfaces
// Related: final_entry_retry.go -- the timed retry of a refused interface catch-all
// RFC: standards/rfc/short/rfc4301.md -- Section 4.4.1, the SPD selection function of a multi-SPD implementation

package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"net/netip"
	"slices"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/core/opererr"
)

// The DISCARD catch-all (unmatched.go) sits at if_id 0, and a route-based peer's Child
// SA policies sit at the if_id of the XFRM interface it binds (resolveIfID). Linux keeps
// one policy database for each if_id and looks a packet up in the one its path names:
//
//   - IPv6 host output is looked up at if_id 0 before the packet reaches any device
//     (ip6_dst_lookup_flow calls xfrm_lookup_route with if_id 0), and the flow's oif
//     is still 0 unless the socket chose a device. A ping6 routed into vti0 met the
//     catch-all there and was dropped: the lab scenario vti-ipv6-inner-ipv4-outer lost
//     every packet.
//   - IPv4 host output is looked up at if_id 0 too, with the flow's oif already set
//     to the route's device (ip_route_output_key_hash_rcu fills flowi4_oif).
//   - Forwarded traffic of both families is checked at if_id 0, in the fwd and the out
//     direction, with the oif taken from the route's device (decode_session4 and
//     decode_session6).
//
// The holds of policy-based tunnels (tunnel_hold.go) sit at if_id 0 too. A route can send
// the traffic of such a tunnel into an XFRM interface while the tunnel is down, and it would
// meet the hold first, whatever `unmatched` says.
//
// Only once the packet reaches the XFRM interface does xfrmi_xmit look it up again at
// the interface's own if_id, where the Child SA policies are. So under a DISCARD
// catch-all every packet routed into a bound interface is dropped before that second
// lookup, and under either value the packets that a hold names are, unless an if_id 0 entry
// above both lets them through. These entries are that exemption, and they are the SPD selection function RFC 4301 asks of an
// implementation with more than one SPD: they hand the packet on to the interface's
// SPD instead of deciding it in the node-wide one.

// xfrmInterfaceFacts is one bound XFRM interface as the iface resolver reads it: the
// kernel name and index of its device, the if_id that names its SPD, and the addresses
// it holds. readXFRMInterface never answers an ifID of 0 (boundInterfaceIfID).
type xfrmInterfaceFacts struct {
	device    string
	ifIndex   int
	ifID      uint32
	addresses []netip.Addr
}

// xfrmInterfaceEntry is one installed SPD entry Ze holds for a bound XFRM interface,
// the interface it was built for and the job it does, so a failed read of that
// interface keeps its entries rather than removing them, and install and prune run
// the roles in their order (xfrmInterfaceRoleOrder). Maps hold it by pointer, so a
// range over them copies no SPParams; an entry is never changed once built, which is
// what lets a plan and the installed set share one.
type xfrmInterfaceEntry struct {
	iface  string
	role   dataplane.PolicyRole
	params dataplane.SPParams
}

// xfrmInterfaceRoleOrder is the order the roles of a bound interface's entries are
// installed in (placeXFRMInterfaceEntries, one step for each role); removal runs it
// backwards (pruneXFRMInterfaceEntries). The interface's own catch-all goes in
// first, so its SPD has its final entry before the if_id 0 exemption hands any packet
// on to it, and it comes out last, after the exemption stopped handing packets over.
var xfrmInterfaceRoleOrder = [...]dataplane.PolicyRole{
	dataplane.PolicyRoleInterfaceCatchAll,
	dataplane.PolicyRoleInterfaceExemption,
}

// xfrmExemptionDirections are the directions the interface-index entry covers. In is
// absent: a packet that arrives through an XFRM interface is checked at that
// interface's if_id (xfrmi_decode_session), never at if_id 0.
var xfrmExemptionDirections = [...]dataplane.SADir{dataplane.SADirOut, dataplane.SADirFwd}

// xfrmInterfaceExemptions builds the if_id 0 entries that let traffic routed into one
// bound XFRM interface reach the interface's own SPD.
//
// RFC 4301 Section 4.4.1: "However, if an implementation supports multiple SPDs, then
// it MUST include an explicit SPD selection function that is invoked to select the
// appropriate SPD for outbound traffic processing." Each if_id is one SPD, and the
// packet's output device is what selects it, so the entries match that device:
//
//   - out and fwd, both families, any address, the selector naming the interface's
//     index: forwarded traffic and IPv4 host traffic, whose flow carries the device.
//   - out, IPv6 only, each IPv6 address the interface holds as the source: IPv6 host
//     traffic, whose flow carries no device at the if_id 0 lookup. IPv4 needs no
//     such entry, and one would only widen the bypass described below.
//
// Every entry is a BYPASS ranked at dataplane.PriorityUnmatchedXFRMInterface, just
// before the holds, so Child SA policies and operator entries still decide first. It opens
// no way around the tunnel: the interface drops a packet that no SA of its SPD takes.
//
// discards says that the catch-all at if_id 0 discards. The source-address entries exist
// then alone: under a bypass catch-all the guard below is not in place. The source-address entry is wider than the device it stands for: an IPv6
// packet sourced from the interface's address but routed out of another interface
// meets it too. The tunnel-source guard (source_guard.go) closes that path: a source
// entry is installed only while its address is guarded, so a packet from the address
// leaves only through the interface, where its own SPD decides it.
func xfrmInterfaceExemptions(facts xfrmInterfaceFacts, discards bool) []dataplane.SPParams {
	out := make([]dataplane.SPParams, 0, len(spdFamilies)*len(xfrmExemptionDirections)+len(facts.addresses))
	for _, family := range spdFamilies {
		anyNet := anyNetFor(family)
		for _, dir := range xfrmExemptionDirections {
			out = append(out, dataplane.SPParams{
				Src:      anyNet,
				Dst:      anyNet,
				Dir:      dir,
				Action:   dataplane.SPActionBypass,
				Role:     dataplane.PolicyRoleInterfaceExemption,
				Priority: dataplane.PriorityUnmatchedXFRMInterface,
				SrcPort:  dataplane.AnyPortMatch(),
				DstPort:  dataplane.AnyPortMatch(),
				IfIndex:  facts.ifIndex,
			})
		}
	}
	if !discards {
		return out
	}
	for _, addr := range facts.addresses {
		if !addr.Is6() || addr.Is4In6() {
			continue
		}
		out = append(out, dataplane.SPParams{
			Src:      &net.IPNet{IP: addr.AsSlice(), Mask: net.CIDRMask(128, 128)},
			Dst:      anyNetFor(net.IPv6zero),
			Dir:      dataplane.SADirOut,
			Action:   dataplane.SPActionBypass,
			Role:     dataplane.PolicyRoleInterfaceExemption,
			Priority: dataplane.PriorityUnmatchedXFRMInterface,
			SrcPort:  dataplane.AnyPortMatch(),
			DstPort:  dataplane.AnyPortMatch(),
		})
	}
	return out
}

// interfaceSPDCatchAll builds the final entry of one XFRM interface's SPD: in, out
// and fwd for both families, at the interface's if_id, ranked last.
//
// RFC 4301 Section 4.4.1: "Every SPD SHOULD have a nominal, final entry that matches
// anything that is otherwise unmatched, and discards it." RFC 4301 Section 5.2:
// "Every SPD SHOULD have a nominal, final entry that catches anything that is
// otherwise unmatched, and discards it." Each if_id is one SPD, so the interface's
// SPD needs its own entry: the if_id 0 catch-all is never consulted for a packet
// looked up at the interface's if_id.
//
// Every entry it builds discards, under both values of `unmatched`. A BYPASS at an interface if_id
// carries no cleartext: xfrmi_xmit drops a packet whose lookup returns no state, and
// __xfrm_policy_check rejects a tunnel-mode packet a template-free entry matched, so a
// bypass entry would be listed as bypass while the kernel drops what it matches.
// Ranked at dataplane.PriorityUnmatched, it sits below every Child SA policy of the
// interface (dataplane.PriorityChildSA), which the kernel searches first.
//
// The fwd entries are built here but not installed when the backend carries a
// namespace FWD default (interfaceForwardDefault; the XFRM backend always does):
// an explicit fwd entry at the interface's if_id would stop the kernel looking up the
// payload of a forwarded ICMP error before the default applies. The fwd verdict at the
// interface is then the namespace default's, which ApplyForwardDefault sets from
// `unmatched`: block under discard, accept under bypass. Only in and out discard
// under both values there.
func interfaceSPDCatchAll(ifID uint32) []dataplane.SPParams {
	out := make([]dataplane.SPParams, 0, len(spdFamilies)*len(unmatchedDirections))
	for _, family := range spdFamilies {
		out = append(out, spdCatchAllEntries(family, dataplane.SPActionDiscard, ifID)...)
	}
	return out
}

// boundXFRMInterfaces answers the interfaces the configuration's peers bind under
// `vti bind`, each once, sorted so the reads run in a stable order.
func boundXFRMInterfaces(cfg *ipsec.IPsecConfig) []string {
	var names []string
	for name := range cfg.Peers {
		bind := cfg.Peers[name].VTIBind
		if bind == "" {
			continue
		}
		if slices.Contains(names, bind) {
			continue
		}
		names = append(names, bind)
	}
	slices.Sort(names)
	return names
}

// readXFRMInterfaceFn is the read planXFRMInterfaceEntries takes, so a test stands fixed
// facts in its place without an interface backend. Production never replaces it.
//
//nolint:gochecknoglobals // Injection seam, replaced only by tests.
var readXFRMInterfaceFn = readXFRMInterface

// readXFRMInterface reads one bound interface through the shared iface resolver, which
// maps the logical name to its device (docs/architecture/iface/logical-name-resolution.md).
// An address the resolver reports in a form netip cannot parse is an error, never a
// skipped address: a missing source entry drops that address's IPv6 traffic. A zone
// is dropped, because an XFRM selector carries none. The if_id comes from the same
// resolution the peer's Child SA policies use (boundInterfaceIfID), so the interface's
// catch-all sits in the SPD that holds them.
func readXFRMInterface(name string) (xfrmInterfaceFacts, error) {
	// EnsureBackend first, for the reason resolveInterfaceAddr gives: without an
	// `interfaces` block nothing else loads one, and every read then fails.
	_ = iface.EnsureBackend()
	b, err := iface.ResolveForBackend("kernel", name)
	if err != nil {
		return xfrmInterfaceFacts{}, err
	}
	index, err := b.KernelIndex()
	if err != nil {
		return xfrmInterfaceFacts{}, err
	}
	device, err := iface.ResolveDevice(name)
	if err != nil {
		return xfrmInterfaceFacts{}, err
	}
	ifID, err := boundInterfaceIfID(name)
	if err != nil {
		return xfrmInterfaceFacts{}, err
	}
	addrs, err := iface.Addresses(name)
	if err != nil {
		return xfrmInterfaceFacts{}, err
	}
	facts := xfrmInterfaceFacts{device: device, ifIndex: index, ifID: ifID, addresses: make([]netip.Addr, 0, len(addrs))}
	for _, a := range addrs {
		addr, err := netip.ParseAddr(a.Address)
		if err != nil {
			return xfrmInterfaceFacts{}, fmt.Errorf("interface %s reports address %q, which does not parse: %w", name, a.Address, err)
		}
		facts.addresses = append(facts.addresses, addr.WithZone(""))
	}
	return facts, nil
}

// xfrmInterfacePlan is what the bound XFRM interfaces of a configuration need now: their
// SPD entries, and under a DISCARD catch-all the tunnel-source guard of each interface
// that has an IPv6 address to exempt.
type xfrmInterfacePlan struct {
	entries map[spdSelector]*xfrmInterfaceEntry
	guards  map[string]sourceGuardSpec
	// read names each interface whose entries here come from a read. The entries of any
	// other are those Ze already held, so they do not tell whether its final entry is
	// whole, and its refusal stays recorded (placeXFRMInterfaceFinalEntries).
	read map[string]bool
}

func newXFRMInterfacePlan() xfrmInterfacePlan {
	return xfrmInterfacePlan{
		entries: make(map[spdSelector]*xfrmInterfaceEntry),
		guards:  make(map[string]sourceGuardSpec),
		read:    make(map[string]bool),
	}
}

// addFinalEntries adds the final entry of the SPD of the interface name, as facts reads it.
func (p xfrmInterfacePlan) addFinalEntries(name string, facts xfrmInterfaceFacts) {
	p.read[name] = true
	// RFC 4301 Section 4.4.1, Section 5.2: the interface SPD's final entry.
	catchAll := interfaceSPDCatchAll(facts.ifID)
	for i := range catchAll {
		entry := &catchAll[i]
		// The catch-all names its SPD, and every other entry at this if_id (the
		// Child SA policies) is named from it when the dataplane is read.
		entry.SPD = name
		p.entries[selectorOf(entry)] = &xfrmInterfaceEntry{iface: name, role: dataplane.PolicyRoleInterfaceCatchAll, params: *entry}
	}
}

// withRole answers the entries of role in one fixed order: by interface, then direction,
// then address. An install pass keeps the first refusal of each interface, so in map
// order two entries refused for two causes would read as a changed cause on some passes.
func (p xfrmInterfacePlan) withRole(role dataplane.PolicyRole) []*xfrmInterfaceEntry {
	out := make([]*xfrmInterfaceEntry, 0, len(p.entries))
	for _, entry := range p.entries {
		if entry.role == role {
			out = append(out, entry)
		}
	}
	slices.SortFunc(out, func(a, b *xfrmInterfaceEntry) int {
		return cmp.Or(
			cmp.Compare(a.iface, b.iface),
			cmp.Compare(a.params.Dir, b.params.Dir),
			cmp.Compare(a.params.Src.String(), b.params.Src.String()),
			cmp.Compare(a.params.Dst.String(), b.params.Dst.String()),
		)
	})
	return out
}

// readBoundXFRMInterface reads one bound interface for a plan. It answers false when the
// read failed, or answered an if_id of 0, because an entry built for that would sit in the
// node-wide SPD.
//
// A failure is logged at Warn when it is new or its cause changed, and not on every pass:
// the timed retry reads a recorded interface every finalEntryRetry (interfaceReadFailed).
// The caller holds applyMu.
func (s *ikeEngineState) readBoundXFRMInterface(name string) (xfrmInterfaceFacts, bool) {
	facts, err := readXFRMInterfaceFn(name)
	if err == nil && facts.ifID == 0 {
		err = errors.New("the interface reports if_id 0, which is the node-wide SPD")
	}
	if err == nil {
		delete(s.interfaceReadFailed, name)
		return facts, true
	}
	cause := err.Error()
	last, failedBefore := s.interfaceReadFailed[name]
	if !failedBefore || last != cause {
		s.log.Warn("ike: cannot read a bound XFRM interface, keeping its SPD entries as they were; "+
			"until it reads, a new interface SPD has no final entry, and under `unmatched discard` traffic routed into it may meet the DISCARD catch-all; "+
			"fix: make sure the interface `vti bind` names exists and is an XFRM interface (`show interface "+name+"`)",
			"interface", name, "error", err, "code", codeDoctorIPsecSPDCatchAllMissing)
	}
	if s.interfaceReadFailed == nil {
		s.interfaceReadFailed = make(map[string]string)
	}
	s.interfaceReadFailed[name] = cause
	return xfrmInterfaceFacts{}, false
}

// planXFRMInterfaceEntries answers the SPD entries the bound XFRM interfaces of cfg
// need now, and their guards. Every bound interface gets its own SPD's catch-all
// (interfaceSPDCatchAll) and the if_id 0 exemption of its device
// (xfrmInterfaceExemptions), whatever `unmatched` says, because a hold stands behind the
// exemption under both values. Only while the if_id 0 catch-all discards does it also get
// the exemptions of its IPv6 source addresses, with their guard.
//
// A read that fails is not an interface with nothing to hold, so the entries held for
// that interface are kept, those of a source address only while the catch-all still discards.
// Removing them for a transient lookup fault would drop the tunnel's traffic, which is
// what followAddress refuses for the IKE address too. An interface that does not exist
// yet is the same failure; the address worker reads it again when its addresses or its
// link appear, and the timed retry reads it again while its final entry is recorded as
// refused (retryInterfaceFinalEntries). A failed read keeps the interface's guard as held
// too, while the catch-all discards. The caller holds applyMu.
func (s *ikeEngineState) planXFRMInterfaceEntries(cfg *ipsec.IPsecConfig) xfrmInterfacePlan {
	plan := newXFRMInterfacePlan()
	next := plan.entries
	discards := cfg.Unmatched == dataplane.SPActionDiscard
	for _, name := range boundXFRMInterfaces(cfg) {
		facts, read := s.readBoundXFRMInterface(name)
		if !read {
			for sel, held := range s.xfrmEntries {
				if held.iface != name {
					continue
				}
				if held.role == dataplane.PolicyRoleInterfaceExemption && !discards {
					if _, isSource := exemptionSource(&held.params); isSource {
						continue
					}
				}
				next[sel] = held
			}
			if spec, held := guards.heldSpec(name); held && discards {
				plan.guards[name] = spec
			}
			continue
		}
		plan.addFinalEntries(name, facts)
		// RFC 4301 Section 4.4.1: the SPD selection function, by output interface.
		exemptions := xfrmInterfaceExemptions(facts, discards)
		for i := range exemptions {
			p := &exemptions[i]
			next[selectorOf(p)] = &xfrmInterfaceEntry{iface: name, role: dataplane.PolicyRoleInterfaceExemption, params: *p}
		}
		if !discards {
			continue
		}
		if sources := guardSources(name, facts, cfg, s.log); len(sources) > 0 {
			plan.guards[name] = sourceGuardSpec{iface: name, device: facts.device, ifIndex: facts.ifIndex, ifID: facts.ifID, sources: sources}
		}
	}
	return plan
}

// exemptionSource answers the source address of an if_id 0 source exemption entry, and
// false for an interface-index entry, which carries no source.
func exemptionSource(p *dataplane.SPParams) (netip.Addr, bool) {
	if p.IfIndex != 0 {
		return netip.Addr{}, false
	}
	addr, ok := netip.AddrFromSlice(p.Src.IP)
	if !ok {
		return netip.Addr{}, false
	}
	return addr.Unmap(), true
}

// installXFRMInterfaceEntries installs every entry of next the engine does not hold
// yet, role by role in xfrmInterfaceRoleOrder, and records each one the backend took.
// One that failed is left out of xfrmEntries, so the next apply or address event tries
// it again, and the timed retry does too for an interface recorded as refused
// (retryInterfaceFinalEntries). A failed exemption is logged at error level because it
// fails closed: the bound tunnel's traffic meets the DISCARD catch-all.
//
// A failed interface catch-all is an error the caller returns, as installUnmatched's is
// for the node-wide SPD: the interface's SPD then has no final entry. The kernel drops
// most of what reaches such an SPD unmatched for its own reasons (xfrmi_xmit finds no
// state; __xfrm_policy_check rejects a tunnel-mode secpath no entry matched), but not
// all of it: __xfrm_policy_check accepts an unmatched inbound packet whose secpath holds
// only transport-mode states, or a crypto-offload state (net/xfrm/xfrm_policy.c, the
// `if (!pol)` branch). RFC 4301 Section 4.4.1: "Every SPD SHOULD have a nominal, final
// entry that matches anything that is otherwise unmatched, and discards it." So the
// apply fails closed rather than report applied an SPD without it, and no exemption is
// installed for that interface in the same pass: an exemption would hand traffic on to
// the SPD that lacks its final entry.
//
// A backend that binds a single WAN SPD (RequiresPolicyInterface, such as VPP) or
// declares no catch-all support (catchAllUnsupported) keeps no XFRM if_id SPD: VPP
// skips XFRM interface entries without logging warnNoInterfaceCatchAll, and a backend
// returning ErrNoNodeWideSPD skips the interface catch-all with a warning.
//
// The tunnel-source guards go in between the interface catch-alls and the exemptions,
// and a source exemption whose address the guard does not hold is not installed: no
// instant holds a source BYPASS without its guard (source_guard.go). The caller holds
// applyMu.
//
// This is the form a reload uses. The daemon's start and the address worker have no commit
// to refuse: each calls placeXFRMInterfaceEntries itself and records a refused interface
// catch-all instead of returning it (owner decision 2026-11-20, 5c;
// recordInterfaceCatchAllAtStart, followXFRMInterfaces).
func (s *ikeEngineState) installXFRMInterfaceEntries(dp dataplane.Dataplane, plan xfrmInterfacePlan) error {
	return interfaceCatchAllRefused(s.placeXFRMInterfaceEntries(dp, plan))
}

// placeXFRMInterfaceEntries is the install pass of installXFRMInterfaceEntries: the final
// entries, then the guards, then the exemptions. It answers each interface whose SPD
// catch-all the backend refused in this pass, with the backend's answer; nil or empty when
// there is none. The caller holds applyMu.
func (s *ikeEngineState) placeXFRMInterfaceEntries(dp dataplane.Dataplane, plan xfrmInterfacePlan) map[string]error {
	if dp == nil {
		// refuse-by-default: guards installUnmatched -- every apply refuses a missing dataplane there
		return nil
	}
	if dp.RequiresPolicyInterface() {
		// A per-interface WAN SPD backend (such as VPP) keeps no XFRM if_id SPDs,
		// so skip XFRM interface entries cleanly without logging warnNoInterfaceCatchAll.
		clear(s.interfaceCatchAllRefused)
		s.interfaceExemptionRefused = nil
		return nil
	}
	noFinalEntry, waits := s.placeXFRMInterfaceFinalEntries(dp, plan)
	if waits {
		// The guards wait as well: their firewall table can be that of another Ze that runs.
		return noFinalEntry
	}
	guarded := guards.install(plan.guards, s.log)
	// noExemption names each interface with an exemption the backend refused in this
	// pass, with the first refusal.
	noExemption := make(map[string]*opererr.Error)
	for _, entry := range plan.withRole(dataplane.PolicyRoleInterfaceExemption) {
		sel := selectorOf(&entry.params)
		if _, held := s.xfrmEntries[sel]; held {
			continue
		}
		if source, isSource := exemptionSource(&entry.params); isSource && !guarded[source] {
			continue
		}
		if _, refused := noFinalEntry[entry.iface]; refused {
			continue
		}
		err := dp.InstallPolicy(entry.params)
		if err == nil {
			s.xfrmEntries[sel] = entry
			continue
		}
		s.log.Error("ike: could not install an SPD exemption of a bound XFRM interface: "+xfrmRequest.cause(err)+
			". Traffic routed into that interface is dropped when `unmatched` is discard, or when it is the traffic of another tunnel that is down. "+
			"The next commit or address change retries it. To fix it: "+xfrmRequest.fix(err, ""),
			"interface", entry.iface, "dir", entry.params.Dir, "error", err,
			"code", codeDoctorIPsecSPDExemptionMissing)
		if _, seen := noExemption[entry.iface]; !seen {
			noExemption[entry.iface] = interfaceExemptionRefusal(entry, err)
		}
	}
	// Every full pass retries each exemption it does not hold, so this pass's refusals are the
	// whole record: an exemption that went in, or that no plan names any more, is gone
	// from it. One skipped because its interface has no final entry is reported by that
	// interface's catch-all finding instead.
	s.interfaceExemptionRefused = noExemption
	return noFinalEntry
}

// placeXFRMInterfaceFinalEntries installs the final entries of plan the engine does not
// hold yet, and touches no guard, no exemption and no record of either. It answers each
// interface with an entry the backend refused in this pass, and the first refusal in the
// order of withRole. The caller holds applyMu, and dp keeps one SPD for each if_id
// (RequiresPolicyInterface answers false).
//
// An interface recorded as refused (interfaceCatchAllRefused) leaves the record only here,
// once its whole final entry is in, or when an adopted configuration no longer binds it
// (forgetUnboundXFRMInterfaces). So an interface the plan could not read stays recorded,
// and so does one that only a refused commit unbinds.
//
// waits says that the backend takes no entry until the rules from before are taken over. That is
// no refusal: recordTakeoverRefusal reports the wait, and the timed pass that ends it makes the
// whole pass over the interfaces (retryRefusedFinalEntries).
func (s *ikeEngineState) placeXFRMInterfaceFinalEntries(dp dataplane.Dataplane, plan xfrmInterfacePlan) (noFinalEntry map[string]error, waits bool) {
	if s.xfrmEntries == nil {
		s.xfrmEntries = make(map[spdSelector]*xfrmInterfaceEntry)
	}
	noFinalEntry = make(map[string]error)
	if noIfIDSPD := catchAllUnsupported(dp); noIfIDSPD != nil {
		s.warnNoInterfaceCatchAll(plan.entries, noIfIDSPD)
		return noFinalEntry, false
	}
	for _, entry := range plan.withRole(dataplane.PolicyRoleInterfaceCatchAll) {
		if interfaceForwardDefault(dp, entry) {
			continue
		}
		sel := selectorOf(&entry.params)
		if _, held := s.xfrmEntries[sel]; held {
			continue
		}
		err := dp.InstallPolicy(entry.params)
		if err == nil {
			s.xfrmEntries[sel] = entry
			continue
		}
		if takeoverWaits(err) {
			return noFinalEntry, true
		}
		// Answered, not reported here: each caller reports the interface once, the reload
		// as its refusal (interfaceCatchAllRefused), the start and the address worker at
		// Error (recordInterfaceCatchAllRefusals). This line keeps the direction for a
		// debug log.
		s.log.Debug("ike: the backend refused an SPD catch-all entry of a bound XFRM interface",
			"interface", entry.iface, "dir", entry.params.Dir, "error", err)
		if _, seen := noFinalEntry[entry.iface]; seen {
			continue
		}
		noFinalEntry[entry.iface] = err
	}
	for name := range s.interfaceCatchAllRefused {
		if !plan.read[name] {
			continue
		}
		if _, refused := noFinalEntry[name]; refused {
			continue
		}
		delete(s.interfaceCatchAllRefused, name)
	}
	return noFinalEntry, false
}

// forgetUnboundXFRMInterfaces drops what the engine records about each interface cfg does
// not bind: its refused final entry and its last failed read. Its SPD is no longer Ze's.
// It MUST be called only once cfg is adopted, because a commit refused later in its apply
// leaves the running configuration, which may still bind the interface. The caller holds
// applyMu.
func (s *ikeEngineState) forgetUnboundXFRMInterfaces(cfg *ipsec.IPsecConfig) {
	bound := boundXFRMInterfaces(cfg)
	maps.DeleteFunc(s.interfaceCatchAllRefused, func(name string, _ *opererr.Error) bool {
		return !slices.Contains(bound, name)
	})
	s.forgetUnboundReadFailures(cfg)
}

// forgetUnboundReadFailures drops the last failed read of each interface running does not
// bind, so a later configuration that binds it again warns again. running is the
// configuration in force once an apply ended, and nil when there is none, which binds
// nothing. The caller holds applyMu.
func (s *ikeEngineState) forgetUnboundReadFailures(running *ipsec.IPsecConfig) {
	var bound []string
	if running != nil {
		bound = boundXFRMInterfaces(running)
	}
	maps.DeleteFunc(s.interfaceReadFailed, func(name, _ string) bool {
		return !slices.Contains(bound, name)
	})
}

// followXFRMInterfaces is the full pass the address worker makes over the bound XFRM
// interfaces of the running configuration, after an address event and after a timed retry
// put an interface's final entry in: it installs what they need now and removes what they
// no longer need.
//
// There is no commit to refuse, so a refused final entry is recorded for the
// ipsec-spd-install doctor check and the timed retry, as the start does. An interface whose
// final entry went in leaves the record with one Info line, and this same pass placed its
// guard and exemptions after that entry. The caller holds applyMu, after the first apply.
func (s *ikeEngineState) followXFRMInterfaces(dp dataplane.Dataplane) {
	recorded := slices.Sorted(maps.Keys(s.interfaceCatchAllRefused))
	plan := s.planXFRMInterfaceEntries(s.applied)
	noFinalEntry := s.placeXFRMInterfaceEntries(dp, plan)
	s.recordInterfaceCatchAllRefusals(noFinalEntry, interfaceCatchAllLaterRefusal)
	s.logInterfacesRecovered(recorded)
	s.pruneXFRMInterfaceEntries(dp, plan)
}

// logInterfacesRecovered writes one Info line for each interface of recorded, the record
// before an install pass, that the pass took out of it, and reports whether there was one.
// The caller holds applyMu.
func (s *ikeEngineState) logInterfacesRecovered(recorded []string) bool {
	recovered := false
	for _, name := range recorded {
		if _, still := s.interfaceCatchAllRefused[name]; still {
			continue
		}
		recovered = true
		s.log.Info("ike: the SPD catch-all of XFRM interface "+name+" is now installed, the default discard of that interface is in force",
			"interface", name)
	}
	return recovered
}

// interfaceExemptionRefusal is the operator error for an if_id 0 exemption of a bound
// XFRM interface the backend refused, which the ipsec-spd-install doctor check reports
// under codeDoctorIPsecSPDExemptionMissing. A reload is not refused for it,
// because the entry fails closed: the traffic it would hand on is dropped, never passed.
// The fix is chosen by the dataplane's answer (xfrmRequest.fix) and ends in a restart.
func interfaceExemptionRefusal(entry *xfrmInterfaceEntry, cause error) *opererr.Error {
	return opererr.Wrap(cause,
		"Ze could not install the SPD exemption that hands traffic routed into XFRM interface "+entry.iface+
			" on to that interface (direction "+dirLabel(entry.params.Dir)+")",
		"Under `unmatched discard` that traffic meets the node-wide catch-all and is dropped, so the tunnel bound to "+
			entry.iface+" carries none of it. Under `unmatched bypass` the same happens to the traffic of another tunnel that is down. The next commit or address change retries the entry. "+
			"The cause: "+xfrmRequest.cause(cause)+". Once it is gone, a restart of Ze installs the entry",
		xfrmRequest.fix(cause, ""))
}

// recordInterfaceCatchAllAtStart is what the daemon's start does with the interfaces
// whose SPD catch-all the backend refused (placeXFRMInterfaceEntries), where a reload
// refuses the commit: each is logged at Error and recorded for the ipsec-spd-install
// doctor check, in name order, and the apply goes on (owner decision 2026-11-20, 5c,
// the start-up rule of decision 3 (a)). The pass has already installed every other
// entry it could and no exemption of a refused interface. The caller holds applyMu.
func (s *ikeEngineState) recordInterfaceCatchAllAtStart(noFinalEntry map[string]error) {
	s.recordInterfaceCatchAllRefusals(noFinalEntry, interfaceCatchAllStartRefusal)
}

// recordInterfaceCatchAllRefusals records each interface of noFinalEntry as refused, in name
// order, and logs it at Error with the text refusalOf builds. A pass that meets the cause
// already recorded changes nothing and logs nothing, because the timed retry meets it every
// finalEntryRetry. The causes are compared and not the texts, because the start and a later
// pass word one cause differently. The caller holds applyMu.
func (s *ikeEngineState) recordInterfaceCatchAllRefusals(noFinalEntry map[string]error, refusalOf func(name string, cause error) *opererr.Error) {
	for _, name := range slices.Sorted(maps.Keys(noFinalEntry)) {
		cause := noFinalEntry[name]
		if held, recorded := s.interfaceCatchAllRefused[name]; recorded {
			if held.Unwrap().Error() == cause.Error() {
				continue
			}
		}
		refusal := refusalOf(name, cause)
		s.log.LogAttrs(context.Background(), slog.LevelError, "ike: "+refusal.Problem(),
			refusal.LogAttrs(slog.String("code", codeDoctorIPsecSPDCatchAllMissing))...)
		if s.interfaceCatchAllRefused == nil {
			s.interfaceCatchAllRefused = make(map[string]*opererr.Error)
		}
		s.interfaceCatchAllRefused[name] = refusal
	}
}

// interfaceCatchAllStartRefusal is the operator error for one XFRM interface whose SPD
// catch-all, always a discard (interfaceSPDCatchAll), the start could not install. The
// text says that Ze tries again by itself (retryRefusedFinalEntries). No backend that binds
// its SPD to one interface reaches it, because placeXFRMInterfaceEntries installs nothing
// there. The fix is chosen by the dataplane's answer and ends in a restart, for the reason
// unmatchedStartRefusal gives.
func interfaceCatchAllStartRefusal(name string, cause error) *opererr.Error {
	return interfaceCatchAllNotInForce(name, cause, " when the daemon started",
		"A start never refuses the IPsec block, so Ze installed the rest of the configuration and no entry hands traffic on to that interface")
}

// interfaceCatchAllLaterRefusal is interfaceCatchAllStartRefusal for a refusal the address
// worker meets, on an address event or a timed retry.
func interfaceCatchAllLaterRefusal(name string, cause error) *opererr.Error {
	return interfaceCatchAllNotInForce(name, cause, "",
		"The rest of the configuration stays in force, and until the catch-all is in Ze installs no new entry that hands traffic on to that interface")
}

// interfaceCatchAllNotInForce builds both refusals above. when ends the problem, and
// remainder says what stays in force without the entry.
func interfaceCatchAllNotInForce(name string, cause error, when, remainder string) *opererr.Error {
	return opererr.Wrap(cause,
		"The default discard of XFRM interface "+name+" is NOT in force: Ze could not install that interface's SPD catch-all"+when,
		"Traffic that no entry of that interface's SPD matches meets no final entry, and the kernel accepts some of it "+
			"(an inbound packet under a transport-mode or offloaded state). RFC 4301 Section 5 requires it dropped: "+
			"\"If no policy is found in the SPD that matches a packet (for either inbound or outbound traffic), the packet MUST be discarded.\" "+
			"The final discard entry that ensures it is a SHOULD (Section 4.4.1). "+remainder+
			". The cause: "+xfrmRequest.cause(cause)+". "+finalEntryRetryClause(),
		xfrmRequest.fix(cause, ""))
}

// A namespace FWD default also closes every if_id's forward lookup. An explicit
// interface final entry would prevent the ICMP payload lookup before that default.
func interfaceForwardDefault(dp dataplane.Dataplane, entry *xfrmInterfaceEntry) bool {
	_, usesDefault := forwardDefaultInstaller(dp)
	return usesDefault && entry.role == dataplane.PolicyRoleInterfaceCatchAll && entry.params.Dir == dataplane.SADirFwd
}

// interfaceCatchAllRefused answers the error installXFRMInterfaceEntries returns for
// the interfaces whose SPD catch-all the backend refused, naming the first in sorted
// order and how many there are, or nil when there is none. The cause and its fix are
// the first interface's (xfrmRequest), and the fix ends in a new commit because a
// refused commit is not kept.
func interfaceCatchAllRefused(noFinalEntry map[string]error) error {
	if len(noFinalEntry) == 0 {
		return nil
	}
	names := make([]string, 0, len(noFinalEntry))
	for name := range noFinalEntry {
		names = append(names, name)
	}
	slices.Sort(names)
	first := noFinalEntry[names[0]]
	return fmt.Errorf("the SPD of XFRM interface %s (one of %d refused) has no final entry: "+
		"its catch-all could not be installed: %w; %s; to fix it: %s",
		names[0], len(names), first, xfrmRequest.cause(first), xfrmRequest.fix(first, "commit again"))
}

// warnNoInterfaceCatchAll says, once per install pass that has one to place, that the
// backend keeps no if_id SPD, so no interface catch-all is installed.
func (s *ikeEngineState) warnNoInterfaceCatchAll(next map[spdSelector]*xfrmInterfaceEntry, reason error) {
	for _, entry := range next {
		if entry.role != dataplane.PolicyRoleInterfaceCatchAll {
			continue
		}
		s.log.Warn("ike: this dataplane keeps no SPD per XFRM interface, so no interface SPD catch-all is installed",
			"interface", entry.iface, "error", reason)
		return
	}
}

// pruneXFRMInterfaceEntries removes every held entry next no longer names, role by role
// in the reverse of xfrmInterfaceRoleOrder: an interface no peer binds, an address the
// interface lost, a device that moved to another index or if_id, or a source exemption
// under a catch-all that no longer discards. A removal is reported to the SPD ledger
// (removeZePolicy), so a failed one keeps the if_id 0 catch-all in place at exit. The
// caller holds applyMu. The tunnel-source guards come out after the exemptions they
// guard and before the interface catch-alls.
func (s *ikeEngineState) pruneXFRMInterfaceEntries(dp dataplane.Dataplane, plan xfrmInterfacePlan) {
	next := plan.entries
	for i := len(xfrmInterfaceRoleOrder) - 1; i >= 0; i-- {
		role := xfrmInterfaceRoleOrder[i]
		if role == dataplane.PolicyRoleInterfaceCatchAll {
			guards.prune(plan.guards, s.log)
		}
		for sel, held := range s.xfrmEntries {
			if held.role != role {
				continue
			}
			if entry, kept := next[sel]; kept && !interfaceForwardDefault(dp, entry) {
				continue
			}
			if dp != nil {
				err := removeZePolicy(dp, held.params)
				if err != nil && !policyGone(err) {
					s.log.Warn("ike: could not remove an SPD entry of an XFRM interface; "+
						"it keeps acting on what it matches until removed",
						"interface", held.iface, "role", held.role.String(), "dir", held.params.Dir, "error", err)
				}
			}
			delete(s.xfrmEntries, sel)
		}
	}
}
