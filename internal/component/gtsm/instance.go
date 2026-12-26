// Design: docs/architecture/gtsm.md -- per-instance GTSM publisher slices, VRF rule ordering, and prerouting link-local isolation
// Design: standards/rfc/short/rfc5082.md -- RFC 5082 Section 3 Trusted/Unknown isolation across network instances
// Overview: gtsm.go -- default-instance SetPeers, SetFilter, and FilterTables
// Related: route_linux.go -- per-table RTAX_HOPLIMIT host routes
// Related: doctor.go -- per-instance GTSM kernel-state doctor checks

package gtsm

import (
	"cmp"
	"errors"
	"maps"
	"net/netip"
	"slices"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// InstanceSlice holds the GTSM peers, dynamic-group ranges, and VRF kernel
// binding for one network instance. Instance is "" for the default instance
// (TableID 254, VRFDevice "").
type InstanceSlice struct {
	Instance  string
	TableID   uint32
	VRFDevice string
	Peers     []Peer
	Ranges    []Range
}

// instanceEntry holds the per-instance route and publication records for one
// named network instance inside the single GTSM publisher.
type instanceEntry struct {
	tableID              uint32
	vrfDevice            string
	peers                []Peer
	ranges               []Range
	routesLeft           []Peer
	routesMissing        []Peer
	routeErrors          map[netip.Addr]error
	earlierRoutesSwept   bool
	earlierRoutesFailure error
	removed              bool
}

// instanceUnsettled carries unsettled route state for one named network
// instance, copied under mu for the doctor check.
type instanceUnsettled struct {
	instance             string
	tableID              uint32
	routesLeft           []Peer
	earlierRoutesFailure error
}

// canonicalInstance normalizes the default instance spelling ("default" or "")
// to "" and leaves named instances unchanged.
func canonicalInstance(instance string) string {
	if instance == "" {
		return ""
	}
	if instance == networkinstance.DefaultName {
		return ""
	}
	return instance
}

// SetPeersForInstance reconciles the kernel GTSM host routes in tableID and
// this instance's slice of the shared ze_gtsm nftables table. Passing "" or
// "default" reconciles the default instance in table 254 identically to
// SetPeers.
//
// Safe for concurrent use: serializes on the package mutex.
func SetPeersForInstance(instance string, tableID uint32, vrfDevice string, peers []Peer, ranges []Range) error {
	inst := canonicalInstance(instance)
	if inst == "" {
		return SetPeers(peers, ranges)
	}
	if err := networkinstance.ValidateTableID(inst, tableID); err != nil {
		return err
	}
	if vrfDevice == "" {
		vrfDevice = inst
	}

	mu.Lock()
	defer mu.Unlock()

	st := ensureInstanceLocked(inst, tableID, vrfDevice)
	var oldTableErr error
	if st.tableID != tableID {
		oldTableErr = reconcileInstanceRoutesLocked(st, nil, len(st.peers) > 0)
		st.peers = nil
		st.routesLeft = nil
		st.routesMissing = nil
		st.routeErrors = nil
		st.earlierRoutesSwept = false
		st.earlierRoutesFailure = nil
		st.tableID = tableID
	}
	vrfChanged := st.vrfDevice != vrfDevice || st.removed
	st.vrfDevice = vrfDevice

	set := nextSetFor(st.peers, st.ranges, peers, ranges)
	if vrfChanged {
		set.changed = true
	}
	routeErr := reconcileInstanceRoutesLocked(st, set.peers, set.changed)
	st.peers, st.ranges, st.removed = set.peers, set.ranges, false
	return errors.Join(oldTableErr, routeErr, set.linkErr, reconcileFilter(set.changed))
}

// SetFilterForInstance reconciles this instance's slice of ze_gtsm and leaves
// its per-table host routes owed until the caller invokes SetPeersForInstance.
// Passing "" or "default" reconciles the default instance identically to
// SetFilter.
//
// Safe for concurrent use: serializes on the package mutex.
func SetFilterForInstance(instance string, tableID uint32, vrfDevice string, peers []Peer, ranges []Range) error {
	inst := canonicalInstance(instance)
	if inst == "" {
		return SetFilter(peers, ranges)
	}
	if err := networkinstance.ValidateTableID(inst, tableID); err != nil {
		return err
	}
	if vrfDevice == "" {
		vrfDevice = inst
	}

	mu.Lock()
	defer mu.Unlock()

	st := ensureInstanceLocked(inst, tableID, vrfDevice)
	vrfChanged := st.vrfDevice != vrfDevice || st.tableID != tableID || st.removed
	st.tableID = tableID
	st.vrfDevice = vrfDevice

	set := nextSetFor(st.peers, st.ranges, peers, ranges)
	if vrfChanged {
		set.changed = true
	}
	for _, p := range st.peers {
		if p.HopLimit == 0 {
			continue // no route was installed for it
		}
		if !wantsRoute(set.peers, p.Addr) {
			st.routesLeft = append(st.routesLeft, p)
		}
	}
	st.routesMissing, st.routeErrors = set.peers, nil
	st.peers, st.ranges, st.removed = set.peers, set.ranges, false
	return errors.Join(set.linkErr, reconcileFilter(set.changed))
}

// RemoveInstance withdraws only instance's host routes (from its routing table)
// and its rules in ze_gtsm. ze_gtsm is withdrawn from the kernel only when
// every remaining instance (default and all named instances) owes no rules.
//
// Safe for concurrent use: serializes on the package mutex.
func RemoveInstance(instance string) error {
	inst := canonicalInstance(instance)
	if inst == "" {
		return SetPeers(nil, nil)
	}

	mu.Lock()
	defer mu.Unlock()

	st := instances[inst]
	// refuse-by-default: guards SetPeersForInstance -- an instance never published to GTSM holds no host routes or ze_gtsm rules to withdraw
	if st == nil {
		return nil
	}
	hadRules := len(st.peers) > 0 || len(st.ranges) > 0 || !st.removed
	routeErr := reconcileInstanceRoutesLocked(st, nil, len(st.peers) > 0)
	st.peers, st.ranges, st.removed = nil, nil, true
	if len(st.routesLeft) == 0 && st.earlierRoutesFailure == nil {
		delete(instances, inst)
	}
	return errors.Join(routeErr, reconcileFilter(hadRules))
}

func ensureInstanceLocked(inst string, tableID uint32, vrfDevice string) *instanceEntry {
	if instances == nil {
		instances = make(map[string]*instanceEntry)
	}
	st := instances[inst]
	if st == nil {
		st = &instanceEntry{tableID: tableID, vrfDevice: vrfDevice}
		instances[inst] = st
	}
	return st
}

// previousInstanceRoutes answers the peers of st whose host route the kernel
// can hold in st.tableID. The caller MUST hold mu.
func previousInstanceRoutes(st *instanceEntry, wanted []Peer) []Peer {
	previous := make([]Peer, 0, len(st.peers)+len(st.routesLeft))
	for _, p := range st.peers {
		if slices.Contains(st.routesMissing, p) && wantsRoute(wanted, p.Addr) {
			continue
		}
		previous = append(previous, p)
	}
	for _, p := range st.routesLeft {
		if wantsRoute(wanted, p.Addr) {
			continue
		}
		previous = append(previous, p)
	}
	return previous
}

// reconcileInstanceRoutesLocked reconciles host routes in st.tableID for one
// named network instance. The caller MUST hold mu and MUST NOT have replaced
// st.peers yet.
func reconcileInstanceRoutesLocked(st *instanceEntry, wanted []Peer, changed bool) error {
	if !st.earlierRoutesSwept {
		held, err := listRoutesInTable(st.tableID)
		st.earlierRoutesFailure = err
		if err == nil {
			st.earlierRoutesSwept = true
			st.routesLeft = append(st.routesLeft, held...)
		}
	}
	var routeErr error
	if changed || len(st.routesMissing) != 0 || len(st.routesLeft) != 0 {
		routeErr = applyRoutesInTable(st.tableID, st.vrfDevice, wanted, previousInstanceRoutes(st, wanted))
		st.routesLeft, st.routesMissing, st.routeErrors = nil, nil, nil
		left, kept := errors.AsType[*routesLeftError](routeErr)
		if kept {
			st.routesLeft = left.peers
		}
		missing, named := errors.AsType[*routesMissingError](routeErr)
		switch {
		case named:
			st.routesMissing, st.routeErrors = missing.peers, missing.byAddr
		case routeErr != nil && !kept:
			st.routesMissing = wanted
		}
	}
	return errors.Join(st.earlierRoutesFailure, routeErr)
}

// currentSlicesLocked builds a deterministic snapshot of the default slice and
// every active (non-removed) named instance slice. The caller MUST hold mu.
func currentSlicesLocked() []InstanceSlice {
	result := make([]InstanceSlice, 0, 1+len(instances))
	result = append(result, InstanceSlice{
		Instance: "",
		TableID:  defaultTableID,
		Peers:    slices.Clone(current),
		Ranges:   slices.Clone(currentRanges),
	})
	if len(instances) == 0 {
		return result
	}
	names := slices.Sorted(maps.Keys(instances))
	for _, name := range names {
		st := instances[name]
		if st.removed {
			continue
		}
		result = append(result, InstanceSlice{
			Instance:  name,
			TableID:   st.tableID,
			VRFDevice: st.vrfDevice,
			Peers:     slices.Clone(st.peers),
			Ranges:    slices.Clone(st.ranges),
		})
	}
	return result
}

// publishedSlices answers every active instance slice and whether this process
// has ever published GTSM state. Safe for concurrent use.
func publishedSlices() ([]InstanceSlice, bool) {
	mu.Lock()
	defer mu.Unlock()
	return currentSlicesLocked(), published
}

// instanceUnsettledSnapshots returns copies of unsettled route state for every
// named instance, sorted by instance name. Safe for concurrent use.
func instanceUnsettledSnapshots() []instanceUnsettled {
	mu.Lock()
	defer mu.Unlock()
	if len(instances) == 0 {
		return nil
	}
	names := slices.Sorted(maps.Keys(instances))
	out := make([]instanceUnsettled, 0, len(names))
	for _, name := range names {
		st := instances[name]
		if len(st.routesLeft) == 0 && st.earlierRoutesFailure == nil {
			continue
		}
		out = append(out, instanceUnsettled{
			instance:             name,
			tableID:              st.tableID,
			routesLeft:           slices.Clone(st.routesLeft),
			earlierRoutesFailure: st.earlierRoutesFailure,
		})
	}
	return out
}

// routeInstallErrorInInstance answers why the last route step could not install
// the host route of addr in instance, or nil when no failure was recorded.
func routeInstallErrorInInstance(instance string, addr netip.Addr) error {
	inst := canonicalInstance(instance)
	if inst == "" {
		return routeInstallError(addr)
	}
	mu.Lock()
	defer mu.Unlock()
	st := instances[inst]
	// refuse-by-default: guards routeRefusalInInstance -- an instance with no published GTSM slice has no recorded route-install error
	if st == nil {
		return nil
	}
	return st.routeErrors[addr]
}

// FilterTablesForInstances builds the shared ze_gtsm nftables table for every
// active network instance.
//
// When only the default instance is present (zero named instances), it returns
// the exact byte-identical table that FilterTables produces.
//
// When one or more named instances are present:
//   - The input chain orders: (1) named-instance non-link-local rules in sorted
//     instance order (MatchProtocol("tcp") / MatchICMPType first for the IKE
//     ESP fast path, followed by MatchInputInterface(vrfDevice)), (2) one
//     vrf-accept term matching MatchInputInterfaceKind("vrf") so default rules
//     below never judge named-instance traffic, and (3) unchanged
//     default-instance rules.
//   - Link-local peers and link-local dynamic-group ranges inside a named VRF
//     are emitted in a mark-free inet prerouting filter base chain matching
//     MatchProtocol("tcp") + MatchInputInterface(portName) so identical
//     fe80::1 peers on two enslaved ports of one VRF stay isolated before
//     vrf_ip6_rcv rewrites iifname to the VRF device.
//
// Returns nil when no instance owes any input or prerouting terms.
func FilterTablesForInstances(instanceSlices []InstanceSlice) []firewall.Table {
	var defPeers []Peer
	var defRanges []Range
	named := make([]InstanceSlice, 0, len(instanceSlices))

	for _, s := range instanceSlices {
		inst := canonicalInstance(s.Instance)
		if inst == "" {
			defPeers = append(defPeers, s.Peers...)
			defRanges = append(defRanges, s.Ranges...)
			continue
		}
		vrfDev := s.VRFDevice
		if vrfDev == "" {
			vrfDev = inst
		}
		named = append(named, InstanceSlice{
			Instance:  inst,
			TableID:   s.TableID,
			VRFDevice: vrfDev,
			Peers:     s.Peers,
			Ranges:    s.Ranges,
		})
	}
	if len(named) == 0 {
		return FilterTables(defPeers, defRanges)
	}

	slices.SortFunc(named, func(a, b InstanceSlice) int {
		return cmp.Compare(a.Instance, b.Instance)
	})

	var namedInputTerms, preroutingTerms []firewall.Term
	for _, ns := range named {
		inTerms, preTerms := namedInstanceTerms(ns)
		namedInputTerms = append(namedInputTerms, inTerms...)
		preroutingTerms = append(preroutingTerms, preTerms...)
	}

	defTerms := defaultInputTerms(defPeers, defRanges)

	var chains []firewall.Chain
	if len(namedInputTerms) > 0 || len(defTerms) > 0 {
		inputTerms := make([]firewall.Term, 0, len(namedInputTerms)+1+len(defTerms))
		inputTerms = append(inputTerms, namedInputTerms...)
		// RFC 5082 Section 3: "MUST NOT drop (as part of GTSM processing)
		// packets classified as Trusted or Unknown." Ending ze_gtsm's input
		// chain for any VRF device guarantees default-instance drop rules
		// below never judge packets belonging to a named network instance.
		inputTerms = append(inputTerms, firewall.Term{
			Name:    vrfAcceptTermName,
			Matches: []firewall.Match{firewall.MatchInputInterfaceKind{Kind: vrfDeviceKind}},
			Actions: []firewall.Action{firewall.Accept{}},
		})
		inputTerms = append(inputTerms, defTerms...)
		chains = append(chains, firewall.Chain{
			Name:     filterChainName,
			IsBase:   true,
			Type:     firewall.ChainFilter,
			Hook:     firewall.HookInput,
			Priority: 0,
			Policy:   firewall.PolicyAccept,
			Terms:    inputTerms,
		})
	}

	if len(preroutingTerms) > 0 {
		// Mark-free inet prerouting filter base chain (priority 0): Linux
		// vrf_ip6_rcv rewrites iifname to the VRF device before the input hook,
		// so enslaved-port link-local isolation runs at prerouting where
		// iifname is still the enslaved port.
		chains = append(chains, firewall.Chain{
			Name:     preroutingChainName,
			IsBase:   true,
			Type:     firewall.ChainFilter,
			Hook:     firewall.HookPrerouting,
			Priority: 0,
			Policy:   firewall.PolicyAccept,
			Terms:    preroutingTerms,
		})
	}

	if len(chains) == 0 {
		return nil
	}
	return []firewall.Table{{
		Name:   filterTableName,
		Family: firewall.FamilyInet,
		Chains: chains,
	}}
}

// namedInstanceTerms splits one named instance's rules between the input chain
// (non-link-local peers and ranges, matched on the VRF device) and the
// prerouting chain (link-local peers and ranges, matched on their enslaved port).
func namedInstanceTerms(ns InstanceSlice) (inputTerms, preroutingTerms []firewall.Term) {
	var inPeers, prePeers []Peer
	for _, p := range ns.Peers {
		if isLinkLocalSource(p.Addr) {
			prePeers = append(prePeers, p)
			continue
		}
		inPeers = append(inPeers, p)
	}
	var inRanges, preRanges []Range
	for _, r := range ns.Ranges {
		if r.Link != "" {
			preRanges = append(preRanges, r)
			continue
		}
		inRanges = append(inRanges, r)
	}

	for _, p := range inPeers {
		inputTerms = append(inputTerms, instancePeerTerms(ns.Instance, ns.VRFDevice, p)...)
		source := Range{Prefix: netip.PrefixFrom(p.Addr, p.Addr.BitLen()), Port: p.Port}
		if claim, ok := claimTerm(source, inRanges); ok {
			inputTerms = append(inputTerms, scopeTermToVRF(ns.Instance, ns.VRFDevice, claim))
		}
	}
	for _, r := range narrowestFirst(inRanges) {
		if term, ok := instanceRangeTerm(ns.Instance, ns.VRFDevice, r); ok {
			inputTerms = append(inputTerms, term)
		}
		if claim, ok := claimTerm(r, inRanges); ok {
			inputTerms = append(inputTerms, scopeTermToVRF(ns.Instance, ns.VRFDevice, claim))
		}
	}

	for _, p := range prePeers {
		if withoutLink(p.Addr) {
			continue
		}
		preroutingTerms = append(preroutingTerms, instancePeerTerms(ns.Instance, ns.VRFDevice, p)...)
		source := Range{Prefix: netip.PrefixFrom(p.Addr, p.Addr.BitLen()), Link: linkOf(p.Addr), Port: p.Port}
		if claim, ok := claimTerm(source, preRanges); ok {
			claim.Name = vrfTermName(ns.Instance, claim.Name)
			preroutingTerms = append(preroutingTerms, claim)
		}
	}
	for _, r := range narrowestFirst(preRanges) {
		if term, ok := instanceRangeTerm(ns.Instance, ns.VRFDevice, r); ok {
			preroutingTerms = append(preroutingTerms, term)
		}
		if claim, ok := claimTerm(r, preRanges); ok {
			claim.Name = vrfTermName(ns.Instance, claim.Name)
			preroutingTerms = append(preroutingTerms, claim)
		}
	}
	return inputTerms, preroutingTerms
}

// instancePeerTerms builds the firewall terms for peer p inside instance. For
// the default instance ("") it returns peerTerms(p) verbatim. For a named
// instance, non-link-local terms carry MatchInputInterface(vrfDevice) at index
// 1 and link-local terms keep their enslaved-port MatchInputInterface for the
// prerouting chain; every named-instance term name carries the instance prefix.
func instancePeerTerms(instance, vrfDevice string, p Peer) []firewall.Term {
	inst := canonicalInstance(instance)
	terms := peerTerms(p)
	if inst == "" {
		return terms
	}
	if isLinkLocalSource(p.Addr) {
		for i := range terms {
			terms[i].Name = vrfTermName(inst, terms[i].Name)
		}
		return terms
	}
	for i := range terms {
		terms[i] = scopeTermToVRF(inst, vrfDevice, terms[i])
	}
	return terms
}

// instanceRangeTerm builds the firewall term for range r inside instance. For
// the default instance ("") it returns rangeTerm(r) verbatim.
func instanceRangeTerm(instance, vrfDevice string, r Range) (firewall.Term, bool) {
	inst := canonicalInstance(instance)
	term, ok := rangeTerm(r)
	if !ok {
		return firewall.Term{}, false
	}
	if inst == "" {
		return term, true
	}
	if r.Link != "" {
		term.Name = vrfTermName(inst, term.Name)
		return term, true
	}
	return scopeTermToVRF(inst, vrfDevice, term), true
}

// isLinkLocalSource reports whether addr is an IPv6 link-local unicast address
// (excluding IPv4-mapped IPv6 addresses), which is scoped to an enslaved port
// inside a VRF.
func isLinkLocalSource(addr netip.Addr) bool {
	if !addr.Is6() {
		return false
	}
	if addr.Is4In6() {
		return false
	}
	return addr.IsLinkLocalUnicast()
}

// scopeTermToVRF prefixes term's name with instance and inserts
// MatchInputInterface(vrfDevice) directly after index 0, keeping
// MatchProtocol("tcp") or MatchICMPType first so the IKE ESP fast-path
// analyzer continues to exclude GTSM drop rules.
func scopeTermToVRF(instance, vrfDevice string, term firewall.Term) firewall.Term {
	term.Name = vrfTermName(instance, term.Name)
	term.Matches = slices.Insert(term.Matches, 1, firewall.Match(firewall.MatchInputInterface{Name: vrfDevice}))
	return term
}

// vrfTermName namespaces a rule name to a named network instance so identical
// peers or ranges in two VRFs keep distinct, collision-free rule names.
func vrfTermName(instance, base string) string {
	const hexDigits = "0123456789abcdef"
	var tb textbuf.Buffer
	tb.Str("vrf-")
	for i := range len(instance) {
		c := instance[i]
		plain := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '.'
		if plain {
			tb.Byte(c)
			continue
		}
		tb.Byte('_').Byte(hexDigits[c>>4]).Byte(hexDigits[c&0x0f])
	}
	tb.Str("__").Str(base)
	return tb.String()
}
