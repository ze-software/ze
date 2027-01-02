// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- Shared NAT44-ED planner and commit-time refusals
// Related: verify.go -- calls planNAT during Verify
// Related: interface_roles.go -- calls planNATFromTree to report the outside interface role
// Related: tree_check.go -- calls planNATFromTree to check masquerade interface addresses
// Related: nat_linux.go -- applies the planned NAT state to VPP
//
// Pure functions: no VPP call and no build tag, so the verifier, tree check,
// interface role provider, and apply all ask one planner and cannot disagree.

package firewallvpp

import (
	"errors"
	"net/netip"
	"slices"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	natActionSNAT       = "snat"
	natActionMasquerade = "masquerade"
	natActionDNAT       = "dnat"

	natHookPostrouting = "postrouting"
	natHookPrerouting  = "prerouting"

	natLeafInputInterface       = "input-interface"
	natLeafOutputInterface      = "output-interface"
	natLeafInputNetworkInstance = "input-network-instance"
	natLeafOutputNetworkInst    = "output-network-instance"

	natFilterPreroutingPriorityLimit = -100
	natFilterPostroutingPriorityMin  = 100

	natOIFWhy                = "VPP translates per interface, and two translated interfaces translate each other's replies"
	natOIFFixPrefix          = "Name one interface in output-interface, or "
	natSourcePortMethodWhy   = "VPP NAT44 chooses source ports by its own method"
	natDNATOneIfaceWhy       = "a VPP NAT44 static mapping needs one interface"
	natDNATIIFFixPrefix      = "Name one interface in input-interface, or "
	natDNATOneAddrWhy        = "a VPP NAT44 static mapping needs one /32 IPv4 external address"
	natDNATOnePortWhy        = "a VPP NAT44 static mapping has one port on each side"
	natDNATOnePortFixPrefix  = "write one term for each port, or "
	natDNATRequiredWhy       = "a VPP NAT44 static mapping needs one interface, one /32 destination-address, one protocol, and one destination-port"
	natDNATWiderSuffix       = " (the term then takes more connections)"
	natSourceTranslateAllWhy = "VPP NAT44 translates every new connection that leaves by the interface, so this match would do nothing"
)

// natSourceKind names which source NAT mode the planned NAT configuration uses.
type natSourceKind uint8

const (
	// Zero value represents no source NAT action configured.
	_ natSourceKind = iota
	// natSourceMasquerade translates leaving connections to the outside interface's IPv4 address.
	natSourceMasquerade
	// natSourceSNAT translates leaving connections to addresses in [SNATStart, SNATEnd].
	natSourceSNAT
)

// plannedDNAT holds one validated VPP NAT44-ED static mapping for arriving TCP
// or UDP connections on the outside interface.
type plannedDNAT struct {
	Tag       string
	Location  string
	Iface     string
	ExtAddr   netip.Addr
	Protocol  uint8
	ExtPort   uint16
	LocalAddr netip.Addr
	LocalPort uint16
}

// natInstancePlan is the desired VPP NAT44-ED state for one routing
// instance (VRF 0 for "default", or 1000..1999 for named network instances).
type natInstancePlan struct {
	InstanceName        string
	VrfID               uint32
	OutsideInterface    string // As the configuration names it.
	OutsideDevice       string // What VPP calls it, or empty when VPP has no such interface.
	OutsideTermLocation string
	SourceKind          natSourceKind
	SNATStart           netip.Addr
	SNATEnd             netip.Addr
	DNATs               []plannedDNAT
}

// natPlan is the desired VPP NAT44-ED state partitioned across all instances.
type natPlan struct {
	Active    bool
	Instances []natInstancePlan
}

// DefaultOnly reports whether NAT is planned solely for the default instance
// (VRF 0), where VPP's legacy global pool/interface-addr bindings apply.
func (p natPlan) DefaultOnly() bool {
	return len(p.Instances) == 1 && p.Instances[0].VrfID == 0
}

// OutsideInterfaces returns all planned NAT outside interface names in order.
func (p natPlan) OutsideInterfaces() []string {
	var out []string
	for i := range p.Instances {
		if p.Instances[i].OutsideInterface != "" {
			out = append(out, p.Instances[i].OutsideInterface)
		}
	}
	return out
}

// HasMasquerade reports whether any instance plans a masquerade source action.
func (p natPlan) HasMasquerade() bool {
	for i := range p.Instances {
		if p.Instances[i].SourceKind == natSourceMasquerade {
			return true
		}
	}
	return false
}

// FirstTermLocation returns the first planned source NAT term location, if any.
func (p natPlan) FirstTermLocation() string {
	for i := range p.Instances {
		if p.Instances[i].OutsideTermLocation != "" {
			return p.Instances[i].OutsideTermLocation
		}
	}
	return ""
}

type srcNATCandidate struct {
	location   string
	actionName string
	kind       natSourceKind
	oif        string
	outNetInst string
	snatStart  netip.Addr
	snatEnd    netip.Addr
}

type dnatMatches struct {
	iif       string
	inNetInst string
	extAddr   netip.Addr
	proto     uint8
	extPort   uint16
	ok        bool
}

type dnatCandidate struct {
	planned   plannedDNAT
	iif       string
	inNetInst string
	valid     bool
}

type dnatKey struct {
	vrfID   uint32
	extAddr netip.Addr
	proto   uint8
	extPort uint16
}

// planNAT validates every NAT chain across desired and answers the
// per-instance desired VPP NAT44-ED plans or every refusal collected across all
// tables. Verify, interfaceRoleUsages, verifyVPPNATTree, and the apply path all
// call planNAT so none of them can disagree about accepted or refused NAT forms.
//
// Even when an error is returned, plan carries Instances whenever source NAT
// terms with exact output-interfaces were found, so tree checks and role
// validation can still surface interface issues in the same commit.
func planNAT(desired []firewall.Table) (natPlan, error) {
	var (
		plan         natPlan
		errs         []error
		srcActions   []srcNATCandidate
		dnatEntries  []dnatCandidate
		firstNATLoc  string
		hasNATAction bool
	)

	for i := range desired {
		tbl := &desired[i]
		for j := range tbl.Chains {
			ch := &tbl.Chains[j]
			if !ch.IsBase {
				continue
			}
			if ch.Type != firewall.ChainNAT {
				continue
			}
			if ch.Policy != firewall.PolicyAccept {
				errs = append(errs, refuseNATChainPolicy(tbl, ch))
			}
			for k := range ch.Terms {
				term := &ch.Terms[k]
				loc := termLocation(tbl, ch, term)
				if firstNATLoc == "" {
					firstNATLoc = loc
				}
				termSrc, termDNAT, termHasNAT, termErrs := planNATTerm(tbl, ch, term, loc)
				if termHasNAT {
					hasNATAction = true
				}
				srcActions = append(srcActions, termSrc...)
				dnatEntries = append(dnatEntries, termDNAT...)
				errs = append(errs, termErrs...)
			}
		}
	}

	byVrf := make(map[uint32]*natInstancePlan)
	srcByVrf := make(map[uint32][]srcNATCandidate)

	for _, src := range srcActions {
		if src.oif == "" {
			continue
		}
		instName, vrfID := interfaceInstanceInfo(desired, src.oif)
		if src.outNetInst != "" {
			if !desiredHasInstance(desired, src.outNetInst) || src.outNetInst != instName {
				errs = append(errs, refuseNATNetworkInstanceMatch(src.location, src.actionName, natLeafOutputNetworkInst, src.outNetInst))
			}
		}
		srcByVrf[vrfID] = append(srcByVrf[vrfID], src)
		if len(srcByVrf[vrfID]) == 1 {
			instPlan := &natInstancePlan{
				InstanceName:        instName,
				VrfID:               vrfID,
				OutsideInterface:    src.oif,
				OutsideDevice:       boundDevice(desired, src.oif),
				OutsideTermLocation: src.location,
				SourceKind:          src.kind,
			}
			if src.kind == natSourceSNAT {
				instPlan.SNATStart = src.snatStart
				instPlan.SNATEnd = src.snatEnd
			}
			byVrf[vrfID] = instPlan
		} else {
			errs = append(errs, refuseSecondSourceNAT(srcByVrf[vrfID][0], src))
		}
	}

	seenDNAT := make(map[dnatKey]string, len(dnatEntries))
	for _, entry := range dnatEntries {
		var entryInstName string
		var entryVrfID uint32
		if entry.iif != "" {
			entryInstName, entryVrfID = interfaceInstanceInfo(desired, entry.iif)
			if entry.inNetInst != "" {
				if !desiredHasInstance(desired, entry.inNetInst) || entry.inNetInst != entryInstName {
					errs = append(errs, refuseNATNetworkInstanceMatch(entry.planned.Location, natActionDNAT, natLeafInputNetworkInstance, entry.inNetInst))
				}
			}
		} else if entry.inNetInst != "" {
			errs = append(errs, refuseNATNetworkInstanceMatch(entry.planned.Location, natActionDNAT, natLeafInputNetworkInstance, entry.inNetInst))
		}

		vrfSrcs := srcByVrf[entryVrfID]
		switch {
		case len(srcActions) == 0:
			errs = append(errs, refuseDNATWithoutSourceNAT(entry.planned.Location, entry.iif))
		case entry.iif != "" && len(vrfSrcs) == 0:
			errs = append(errs, refuseDNATWithoutInstanceSourceNAT(entry.planned.Location, entry.iif, entryInstName))
		case len(vrfSrcs) == 1 && entry.iif != "" && entry.iif != vrfSrcs[0].oif:
			errs = append(errs, refuseDNATInterfaceMismatch(entry.planned.Location, entry.iif, vrfSrcs[0]))
		}
		if !entry.valid {
			continue
		}
		key := dnatKey{
			vrfID:   entryVrfID,
			extAddr: entry.planned.ExtAddr,
			proto:   entry.planned.Protocol,
			extPort: entry.planned.ExtPort,
		}
		if prevLoc, dup := seenDNAT[key]; dup {
			errs = append(errs, refuseDuplicateDNAT(entry.planned, prevLoc))
			continue
		}
		seenDNAT[key] = entry.planned.Location
		if instPlan, ok := byVrf[entryVrfID]; ok {
			instPlan.DNATs = append(instPlan.DNATs, entry.planned)
		}
	}

	vrfIDs := make([]uint32, 0, len(byVrf))
	for vrfID := range byVrf {
		vrfIDs = append(vrfIDs, vrfID)
	}
	slices.Sort(vrfIDs)
	for _, vrfID := range vrfIDs {
		plan.Instances = append(plan.Instances, *byVrf[vrfID])
	}
	plan.Active = len(plan.Instances) > 0

	if plan.Active || hasNATAction {
		natRef := plan.FirstTermLocation()
		if natRef == "" {
			natRef = firstNATLoc
		}
		errs = append(errs, refuseFilterChainsBesideNAT(desired, natRef)...)
	}

	return plan, errors.Join(errs...)
}

func planNATTerm(
	tbl *firewall.Table,
	ch *firewall.Chain,
	term *firewall.Term,
	loc string,
) ([]srcNATCandidate, []dnatCandidate, bool, []error) {
	var (
		errs           []error
		snats          []firewall.SNAT
		masqs          []firewall.Masquerade
		dnats          []firewall.DNAT
		hasUnsupported bool
	)

	tag := natTag(tbl.Name, ch.Name, term.Name)
	if len(tag) > aclTagMaxLen {
		var tb textbuf.Buffer
		errs = append(errs, opererr.New(
			tb.Str(loc).Str(": NAT tag ").Quoted(tag).Str(" exceeds VPP's ").Int(aclTagMaxLen).Str("-byte limit").String(),
			"VPP truncates or refuses static mapping tags longer than 63 bytes",
			"shorten the table, chain, or term name",
		))
	}

	for _, a := range term.Actions {
		switch v := a.(type) {
		case firewall.SNAT:
			snats = append(snats, v)
		case firewall.Masquerade:
			masqs = append(masqs, v)
		case firewall.DNAT:
			dnats = append(dnats, v)
		case firewall.Accept:
			// Accept is harmless beside a NAT action; a term with Accept alone
			// is caught below because it has no NAT action.
		case firewall.Drop:
			hasUnsupported = true
			errs = append(errs, opererr.New(
				loc+": drop action is not supported in NAT chain by backend vpp",
				"a VPP NAT44 chain cannot drop packets",
				"move the drop rule to a filter chain, or "+kernelFix,
			))
		case firewall.FlowOffload:
			hasUnsupported = true
			errs = append(errs, opererr.New(
				loc+": flow-offload action is not supported in NAT chain by backend vpp",
				"a VPP NAT44 chain cannot run flow-offload",
				"move flow-offload to a filter chain, or "+kernelFix,
			))
		case firewall.Redirect:
			hasUnsupported = true
			errs = append(errs, opererr.New(
				loc+": redirect action is not supported in NAT chain by backend vpp",
				"VPP NAT44 has no exact form that this backend writes for redirect",
				"delete redirect from this term, or "+kernelFix,
			))
		case firewall.Return:
			hasUnsupported = true
			errs = append(errs, opererr.New(
				loc+": exclude (return) action is not supported in NAT chain by backend vpp",
				"VPP NAT44 has no exact form that this backend writes for NAT exclude",
				"delete exclude from this term, or "+kernelFix,
			))
		default:
			hasUnsupported = true
			name := natActionDisplayName(a)
			errs = append(errs, opererr.New(
				loc+": "+name+" action is not supported in NAT chain by backend vpp",
				"VPP NAT44 only accepts snat, masquerade, and dnat actions in a NAT chain",
				"delete the "+name+" action from this term, or "+kernelFix,
			))
		}
	}

	hasNAT := len(snats) > 0 || len(masqs) > 0 || len(dnats) > 0
	if !hasNAT {
		if !hasUnsupported {
			errs = append(errs, opererr.New(
				loc+": NAT chain term has no NAT action (snat, dnat, or masquerade)",
				"every term in a VPP NAT chain must specify snat, dnat, or masquerade",
				"add snat, dnat, or masquerade to this term, delete the term, or "+kernelFix,
			))
		}
		return nil, nil, false, errs
	}

	var srcOut []srcNATCandidate
	if len(snats) > 0 || len(masqs) > 0 {
		primaryAction := natActionSNAT
		if len(snats) == 0 {
			primaryAction = natActionMasquerade
		}
		oif, outNetInst, matchErrs := validateNATSourceMatches(loc, primaryAction, term.Matches)
		errs = append(errs, matchErrs...)

		for _, s := range snats {
			start, end, snatErrs := validateSNATAction(tbl, ch, loc, s)
			errs = append(errs, snatErrs...)
			srcOut = append(srcOut, srcNATCandidate{
				location:   loc,
				actionName: natActionSNAT,
				kind:       natSourceSNAT,
				oif:        oif,
				outNetInst: outNetInst,
				snatStart:  start,
				snatEnd:    end,
			})
		}
		for _, m := range masqs {
			masqErrs := validateMasqueradeAction(tbl, ch, loc, m)
			errs = append(errs, masqErrs...)
			srcOut = append(srcOut, srcNATCandidate{
				location:   loc,
				actionName: natActionMasquerade,
				kind:       natSourceMasquerade,
				oif:        oif,
				outNetInst: outNetInst,
			})
		}
	}

	var dnatOut []dnatCandidate
	if len(dnats) > 0 {
		matched, matchErrs := validateNATDestMatches(loc, term.Matches)
		errs = append(errs, matchErrs...)
		for _, d := range dnats {
			localAddr, localPort, actOK, actErrs := validateDNATAction(tbl, ch, loc, d)
			errs = append(errs, actErrs...)
			dnatOut = append(dnatOut, dnatCandidate{
				iif:       matched.iif,
				inNetInst: matched.inNetInst,
				valid:     matched.ok && actOK && len(tag) <= aclTagMaxLen,
				planned: plannedDNAT{
					Tag:       tag,
					Location:  loc,
					Iface:     matched.iif,
					ExtAddr:   matched.extAddr,
					Protocol:  matched.proto,
					ExtPort:   matched.extPort,
					LocalAddr: localAddr,
					LocalPort: localPort,
				},
			})
		}
	}

	return srcOut, dnatOut, true, errs
}

func validateSNATAction(tbl *firewall.Table, ch *firewall.Chain, loc string, s firewall.SNAT) (netip.Addr, netip.Addr, []error) {
	var errs []error
	if tbl.Family != firewall.FamilyIP {
		errs = append(errs, refuseNATTableFamily(loc, natActionSNAT, tbl.Family))
	}
	if ch.Hook != firewall.HookPostrouting {
		errs = append(errs, refuseNATHook(loc, natActionSNAT, ch.Hook, natHookPostrouting))
	}
	if s.Port != 0 || s.PortEnd != 0 {
		errs = append(errs, opererr.New(
			loc+": snat port mapping is not supported by backend vpp",
			natSourcePortMethodWhy,
			"remove the port from snat to, or "+kernelFix,
		))
	}
	if s.Flags != 0 {
		errs = append(errs, opererr.New(
			loc+": snat flags are not supported by backend vpp",
			natSourcePortMethodWhy,
			"remove the flags from snat, or "+kernelFix,
		))
	}

	start := s.Address.Unmap()
	end := s.AddressEnd.Unmap()
	if !start.IsValid() {
		errs = append(errs, opererr.New(
			loc+": snat requires an IPv4 target address with backend vpp",
			"VPP NAT44 needs one IPv4 address or range for the SNAT pool",
			"set an IPv4 address in snat to, or "+kernelFix,
		))
		return netip.Addr{}, netip.Addr{}, errs
	}
	if start.Is6() {
		errs = append(errs, refuseNATIPv6Addr(loc, natActionSNAT, start))
		return netip.Addr{}, netip.Addr{}, errs
	}
	if !end.IsValid() {
		return start, start, errs
	}
	if end.Is6() {
		errs = append(errs, refuseNATIPv6Addr(loc, natActionSNAT, end))
		return netip.Addr{}, netip.Addr{}, errs
	}
	if end.Less(start) {
		var tb textbuf.Buffer
		errs = append(errs, opererr.New(
			tb.Str(loc).Str(": snat address range ").Str(start.String()).Byte('-').Str(end.String()).
				Str(" has end address below start address").String(),
			"an SNAT address range must have its start address at or before its end address",
			"write the lower IPv4 address first in snat to",
		))
		return netip.Addr{}, netip.Addr{}, errs
	}
	return start, end, errs
}

func validateMasqueradeAction(tbl *firewall.Table, ch *firewall.Chain, loc string, m firewall.Masquerade) []error {
	var errs []error
	if tbl.Family != firewall.FamilyIP {
		errs = append(errs, refuseNATTableFamily(loc, natActionMasquerade, tbl.Family))
	}
	if ch.Hook != firewall.HookPostrouting {
		errs = append(errs, refuseNATHook(loc, natActionMasquerade, ch.Hook, natHookPostrouting))
	}
	if m.Port != 0 || m.PortEnd != 0 {
		errs = append(errs, opererr.New(
			loc+": masquerade port mapping not supported by backend vpp",
			natSourcePortMethodWhy,
			"remove port-range from masquerade, or "+kernelFix,
		))
	}
	if m.Flags != 0 {
		errs = append(errs, opererr.New(
			loc+": masquerade flags not supported by backend vpp",
			natSourcePortMethodWhy,
			"remove flags from masquerade, or "+kernelFix,
		))
	}
	return errs
}

func validateDNATAction(tbl *firewall.Table, ch *firewall.Chain, loc string, d firewall.DNAT) (netip.Addr, uint16, bool, []error) {
	var errs []error
	if tbl.Family != firewall.FamilyIP {
		errs = append(errs, refuseNATTableFamily(loc, natActionDNAT, tbl.Family))
	}
	if ch.Hook != firewall.HookPrerouting {
		errs = append(errs, refuseNATHook(loc, natActionDNAT, ch.Hook, natHookPrerouting))
	}
	if d.Flags != 0 {
		errs = append(errs, opererr.New(
			loc+": dnat flags are not supported by backend vpp",
			"VPP NAT44 static mappings do not accept NAT flags",
			"remove flags from dnat, or "+kernelFix,
		))
	}

	addr := d.Address.Unmap()
	addrEnd := d.AddressEnd.Unmap()
	switch {
	case !addr.IsValid():
		errs = append(errs, opererr.New(
			loc+": dnat requires an IPv4 target address with backend vpp",
			"a VPP NAT44 static mapping needs one IPv4 target host address",
			"set a single IPv4 target address in dnat to, or "+kernelFix,
		))
	case addr.Is6():
		errs = append(errs, refuseNATIPv6Addr(loc, natActionDNAT, addr))
	case addrEnd.IsValid() && addrEnd.Is6():
		errs = append(errs, refuseNATIPv6Addr(loc, natActionDNAT, addrEnd))
	case addrEnd.IsValid() && addrEnd != addr:
		var tb textbuf.Buffer
		errs = append(errs, opererr.New(
			tb.Str(loc).Str(": dnat target address range ").Str(addr.String()).Byte('-').Str(addrEnd.String()).
				Str(" is not supported by backend vpp").String(),
			"a VPP NAT44 static mapping has one target address and one port on each side",
			"use one target IPv4 address per term, or "+kernelFix,
		))
	}

	if d.Port == 0 {
		errs = append(errs, opererr.New(
			loc+": dnat target port must be 1-65535, got 0",
			natDNATOnePortWhy,
			"set a target port in dnat to, or "+kernelFix,
		))
	} else if d.PortEnd != 0 && d.PortEnd != d.Port {
		var tb textbuf.Buffer
		errs = append(errs, opererr.New(
			tb.Str(loc).Str(": dnat target port range ").Uint(uint64(d.Port)).Byte('-').Uint(uint64(d.PortEnd)).
				Str(" is not supported by backend vpp").String(),
			natDNATOnePortWhy,
			natDNATOnePortFixPrefix+kernelFix,
		))
	}

	return addr, d.Port, len(errs) == 0, errs
}

func validateNATSourceMatches(loc, action string, matches []firewall.Match) (string, string, []error) {
	var (
		errs          []error
		oif           string
		outNetInst    string
		sawOIF        bool
		sawInvalidOIF bool
		sawOutNI      bool
	)

	for _, m := range matches {
		switch v := m.(type) {
		case firewall.MatchOutputInterface:
			if v.Wildcard {
				sawInvalidOIF = true
				errs = append(errs, refuseWildcardOIF(loc, action, v.Name))
				continue
			}
			if v.Name == "" {
				sawInvalidOIF = true
				errs = append(errs, refuseWildcardOIF(loc, action, v.Name))
				continue
			}
			if sawOIF {
				sawInvalidOIF = true
				errs = append(errs, opererr.New(
					loc+": more than one output-interface match is not supported with "+action+" by backend vpp",
					natOIFWhy,
					natOIFFixPrefix+kernelFix,
				))
				continue
			}
			sawOIF = true
			oif = v.Name
		case firewall.MatchInSet:
			if v.MatchField == firewall.SetFieldOutputIface {
				sawInvalidOIF = true
				var tb textbuf.Buffer
				errs = append(errs, opererr.New(
					tb.Str(loc).Str(": interface-group ").Quoted("@"+v.SetName).
						Str(" in output-interface is not supported with ").Str(action).Str(" by backend vpp").String(),
					natOIFWhy,
					natOIFFixPrefix+kernelFix,
				))
				continue
			}
			var tb textbuf.Buffer
			errs = append(errs, opererr.New(
				tb.Str(loc).Str(": set match ").Quoted(v.SetName).
					Str(" is not supported with ").Str(action).Str(" by backend vpp").String(),
				natSourceTranslateAllWhy,
				"delete the match from this term, or "+kernelFix,
			))
		case firewall.MatchDestinationLocal:
			errs = append(errs, opererr.New(
				loc+": destination-local match is not supported with "+action+" by backend vpp",
				"VPP NAT44 has no exact form for destination-local and translates every new connection that leaves by the interface",
				"delete the destination-local match from this term, or "+kernelFix,
			))
		case firewall.MatchInputInterfaceKind:
			var tb textbuf.Buffer
			errs = append(errs, opererr.New(
				tb.Str(loc).Str(": match on input-interface kind ").Quoted(v.Kind).
					Str(" is not supported with ").Str(action).Str(" by backend vpp").String(),
				"VPP has no Linux device kinds and translates every new connection that leaves by the interface",
				"delete the input-interface kind match from this term, or "+kernelFix,
			))
		case firewall.MatchInputNetworkInstance:
			errs = append(errs, refuseNATNetworkInstanceMatch(loc, action, natLeafInputNetworkInstance, v.Name))
		case firewall.MatchOutputNetworkInstance:
			if sawOutNI {
				errs = append(errs, refuseNATNetworkInstanceMatch(loc, action, natLeafOutputNetworkInst, v.Name))
				continue
			}
			sawOutNI = true
			outNetInst = v.Name
		default:
			name := natMatchDisplayName(m)
			errs = append(errs, opererr.New(
				loc+": "+name+" match is not supported with "+action+" by backend vpp",
				natSourceTranslateAllWhy,
				"delete the "+name+" match from this term, or "+kernelFix,
			))
		}
	}

	if !sawOIF && !sawInvalidOIF {
		errs = append(errs, opererr.New(
			loc+": "+action+" requires an output-interface match with backend vpp",
			natOIFWhy,
			natOIFFixPrefix+kernelFix,
		))
	}
	if sawInvalidOIF {
		return "", outNetInst, errs
	}
	return oif, outNetInst, errs
}

func validateNATDestMatches(loc string, matches []firewall.Match) (dnatMatches, []error) {
	var (
		out                dnatMatches
		errs               []error
		sawIIF, badIIF     bool
		sawInNI            bool
		sawDst, badDst     bool
		sawProto, badProto bool
		sawPort, badPort   bool
	)

	for _, m := range matches {
		switch v := m.(type) {
		case firewall.MatchInputInterface:
			if v.Wildcard {
				badIIF = true
				errs = append(errs, refuseWildcardIIF(loc, v.Name))
				continue
			}
			if v.Name == "" {
				badIIF = true
				errs = append(errs, refuseWildcardIIF(loc, v.Name))
				continue
			}
			if sawIIF {
				badIIF = true
				errs = append(errs, opererr.New(
					loc+": more than one input-interface match is not supported with dnat by backend vpp",
					natDNATOneIfaceWhy,
					natDNATIIFFixPrefix+kernelFix,
				))
				continue
			}
			sawIIF = true
			out.iif = v.Name

		case firewall.MatchDestinationAddress:
			if sawDst {
				badDst = true
				errs = append(errs, opererr.New(
					loc+": more than one destination-address match is not supported with dnat by backend vpp",
					natDNATOneAddrWhy,
					"keep one /32 destination-address in this term, or "+kernelFix,
				))
				continue
			}
			if len(v.Prefixes) != 1 {
				badDst = true
				var tb textbuf.Buffer
				errs = append(errs, opererr.New(
					tb.Str(loc).Str(": dnat destination-address with ").Int(int64(len(v.Prefixes))).
						Str(" prefixes is not supported by backend vpp").String(),
					natDNATOneAddrWhy,
					"write one term per /32 destination-address, or "+kernelFix,
				))
				continue
			}
			p := v.Prefixes[0]
			addr := p.Addr().Unmap()
			if !addr.Is4() {
				badDst = true
				errs = append(errs, refuseNATIPv6Addr(loc, natActionDNAT, addr))
				continue
			}
			if p.Bits() != 32 {
				badDst = true
				var tb textbuf.Buffer
				errs = append(errs, opererr.New(
					tb.Str(loc).Str(": dnat destination-address ").Str(p.String()).
						Str(" is not a /32 host address").String(),
					natDNATOneAddrWhy,
					"match one /32 destination-address in this term, or "+kernelFix,
				))
				continue
			}
			sawDst = true
			out.extAddr = addr

		case firewall.MatchProtocol:
			if sawProto {
				badProto = true
				errs = append(errs, opererr.New(
					loc+": more than one protocol match is not supported with dnat by backend vpp",
					"a VPP NAT44 static mapping matches one protocol (tcp or udp)",
					"keep one protocol match (tcp or udp) in this term, or "+kernelFix,
				))
				continue
			}
			num, known := firewall.ProtocolNumber(v.Protocol)
			if !known {
				badProto = true
				errs = append(errs, refuseDNATProtocol(loc, v.Protocol))
				continue
			}
			if num != protocolTCP && num != protocolUDP {
				badProto = true
				errs = append(errs, refuseDNATProtocol(loc, v.Protocol))
				continue
			}
			sawProto = true
			out.proto = num

		case firewall.MatchDestinationPort:
			if sawPort {
				badPort = true
				errs = append(errs, opererr.New(
					loc+": more than one destination-port match is not supported with dnat by backend vpp",
					natDNATOnePortWhy,
					natDNATOnePortFixPrefix+kernelFix,
				))
				continue
			}
			if len(v.Ranges) != 1 {
				badPort = true
				var tb textbuf.Buffer
				errs = append(errs, opererr.New(
					tb.Str(loc).Str(": dnat destination-port with ").Int(int64(len(v.Ranges))).
						Str(" port ranges is not supported by backend vpp").String(),
					natDNATOnePortWhy,
					natDNATOnePortFixPrefix+kernelFix,
				))
				continue
			}
			r := v.Ranges[0]
			if r.Lo != r.Hi {
				badPort = true
				var tb textbuf.Buffer
				errs = append(errs, opererr.New(
					tb.Str(loc).Str(": dnat destination-port range ").Uint(uint64(r.Lo)).Byte('-').Uint(uint64(r.Hi)).
						Str(" is not supported by backend vpp").String(),
					natDNATOnePortWhy,
					natDNATOnePortFixPrefix+kernelFix,
				))
				continue
			}
			if r.Lo == 0 {
				badPort = true
				errs = append(errs, opererr.New(
					loc+": dnat destination-port must be 1-65535, got 0",
					"a VPP NAT44 static mapping requires an external port between 1 and 65535",
					"set a destination-port between 1 and 65535, or "+kernelFix,
				))
				continue
			}
			sawPort = true
			out.extPort = r.Lo

		case firewall.MatchSourceAddress:
			errs = append(errs, opererr.New(
				loc+": source-address match is not supported with dnat by backend vpp",
				"a VPP NAT44 static mapping has no field for source-address, so the server would be open to every source",
				kernelFix+", or delete source-address from this term (deleting it opens the server to everyone)",
			))

		case firewall.MatchDestinationLocal:
			errs = append(errs, opererr.New(
				loc+": destination-local match not supported with dnat by backend vpp",
				"a VPP NAT44 static mapping names one fixed /32 external address and has no lookup of the router's own addresses",
				"name the router's address with destination-address, or "+kernelFix,
			))

		case firewall.MatchInSet:
			if v.MatchField == firewall.SetFieldInputIface {
				badIIF = true
				var tb textbuf.Buffer
				errs = append(errs, opererr.New(
					tb.Str(loc).Str(": interface-group ").Quoted("@"+v.SetName).
						Str(" in input-interface is not supported with dnat by backend vpp").String(),
					natDNATOneIfaceWhy,
					natDNATIIFFixPrefix+kernelFix,
				))
				continue
			}
			var tb textbuf.Buffer
			errs = append(errs, opererr.New(
				tb.Str(loc).Str(": set match ").Quoted(v.SetName).
					Str(" is not supported with dnat by backend vpp").String(),
				"a VPP NAT44 static mapping has no field for a set match, so the server would be open to more than the term says",
				kernelFix+", or delete the set match from this term"+natDNATWiderSuffix,
			))

		case firewall.MatchInputInterfaceKind:
			var tb textbuf.Buffer
			errs = append(errs, opererr.New(
				tb.Str(loc).Str(": match on input-interface kind ").Quoted(v.Kind).
					Str(" is not supported with dnat by backend vpp").String(),
				"VPP has no Linux device kinds and a static mapping has no field for it, so the server would be open to more than the term says",
				kernelFix+", or delete the input-interface kind match from this term"+natDNATWiderSuffix,
			))

		case firewall.MatchFIBType:
			errs = append(errs, opererr.New(
				loc+": fib match not supported with dnat by backend vpp",
				"a VPP NAT44 static mapping has no kernel FIB route-type lookup, so the server would be open to more than the term says",
				kernelFix+", or delete the fib match from this term"+natDNATWiderSuffix,
			))

		case firewall.MatchInputNetworkInstance:
			if sawInNI {
				errs = append(errs, refuseNATNetworkInstanceMatch(loc, natActionDNAT, natLeafInputNetworkInstance, v.Name))
				continue
			}
			sawInNI = true
			out.inNetInst = v.Name

		case firewall.MatchOutputNetworkInstance:
			errs = append(errs, refuseNATNetworkInstanceMatch(loc, natActionDNAT, natLeafOutputNetworkInst, v.Name))

		default:
			name := natMatchDisplayName(m)
			errs = append(errs, opererr.New(
				loc+": "+name+" match not supported with dnat by backend vpp",
				"a VPP NAT44 static mapping has no field for "+name+", so the server would be open to more than the term says",
				kernelFix+", or delete the "+name+" match from this term"+natDNATWiderSuffix,
			))
		}
	}

	if !sawIIF && !badIIF {
		errs = append(errs, opererr.New(
			loc+": dnat requires an input-interface match with backend vpp",
			natDNATRequiredWhy,
			"add input-interface to this term, or "+kernelFix,
		))
	}
	if !sawDst && !badDst {
		errs = append(errs, opererr.New(
			loc+": dnat requires a /32 destination-address match with backend vpp",
			natDNATRequiredWhy,
			"add a /32 destination-address match to this term, or "+kernelFix,
		))
	}
	if !sawProto && !badProto {
		errs = append(errs, opererr.New(
			loc+": dnat requires a protocol match with backend vpp",
			natDNATRequiredWhy,
			"add protocol tcp or protocol udp to this term, or "+kernelFix,
		))
	}
	if !sawPort && !badPort {
		errs = append(errs, opererr.New(
			loc+": dnat requires a destination port match with backend vpp",
			natDNATRequiredWhy,
			"add a single destination-port match to this term, or "+kernelFix,
		))
	}

	if badIIF {
		out.iif = ""
	}
	out.ok = len(errs) == 0 && sawIIF && sawDst && sawProto && sawPort
	return out, errs
}

func refuseFilterChainsBesideNAT(desired []firewall.Table, natRef string) []error {
	var errs []error
	for i := range desired {
		tbl := &desired[i]
		var writerNote string
		if control, reserved := firewall.TableControlOf(tbl.Name); reserved {
			var tb textbuf.Buffer
			writerNote = tb.Str("; the ").Str(control.Plugin).Str(" writes table ").Quoted(tbl.OperatorName()).
				Str(", its rules follow ").Str(control.Decides).Str(", and this command shows them: ").
				Str(control.Command).String()
		}
		for j := range tbl.Chains {
			ch := &tbl.Chains[j]
			if !ch.IsBase {
				continue
			}
			if ch.Type == firewall.ChainNAT {
				continue
			}
			arriving := hookIsInput(ch.Hook)
			if arriving && ch.Hook == firewall.HookPrerouting && ch.Priority < natFilterPreroutingPriorityLimit {
				continue
			}
			if !arriving && ch.Hook == firewall.HookPostrouting && ch.Priority > natFilterPostroutingPriorityMin {
				continue
			}
			for k := range ch.Terms {
				term := &ch.Terms[k]
				matchName := translatedMatchInFilterTerm(term, arriving)
				if matchName == "" {
					continue
				}
				errs = append(errs, refuseFilterTermBesideNAT(tbl, ch, term, arriving, matchName, natRef, writerNote))
			}
		}
	}
	return errs
}

func translatedMatchInFilterTerm(term *firewall.Term, arriving bool) string {
	for _, m := range term.Matches {
		if arriving {
			switch m.(type) {
			case firewall.MatchDestinationAddress:
				return "destination-address"
			case firewall.MatchDestinationPort:
				return "destination-port"
			}
			continue
		}
		switch m.(type) {
		case firewall.MatchSourceAddress:
			return "source-address"
		case firewall.MatchSourcePort:
			return "source-port"
		}
	}
	return ""
}

func refuseFilterTermBesideNAT(
	tbl *firewall.Table,
	ch *firewall.Chain,
	term *firewall.Term,
	arriving bool,
	matchName, natRef, writerNote string,
) error {
	loc := termLocation(tbl, ch, term)
	var tb textbuf.Buffer
	if arriving {
		what := tb.Str(loc).Str(": ").Str(matchName).
			Str(" match in an arriving filter chain on hook ").Str(ch.Hook.String()).
			Str(" (priority ").Int(int64(ch.Priority)).
			Str(") is not supported beside NAT (").Str(natRef).Str(") by backend vpp").String()
		why := "VPP filters arriving packets before NAT translates them back, while Linux filters after" + writerNote
		fix := "move this filter chain to hook prerouting with a priority below -100, or " + kernelFix
		return opererr.New(what, why, fix)
	}
	what := tb.Str(loc).Str(": ").Str(matchName).
		Str(" match in a leaving filter chain on hook ").Str(ch.Hook.String()).
		Str(" (priority ").Int(int64(ch.Priority)).
		Str(") is not supported beside NAT (").Str(natRef).Str(") by backend vpp").String()
	why := "VPP filters leaving packets after NAT translates them, while Linux filters before" + writerNote
	fix := "move this filter chain to hook postrouting with a priority above 100, or " + kernelFix
	return opererr.New(what, why, fix)
}

func refuseNATChainPolicy(tbl *firewall.Table, ch *firewall.Chain) error {
	var tb textbuf.Buffer
	what := tb.Str("table ").Quoted(tbl.OperatorName()).Str(" chain ").Quoted(ch.Name).
		Str(": policy ").Str(ch.Policy.String()).Str(" on a NAT chain is not supported by backend vpp").String()
	return opererr.New(
		what,
		"a VPP NAT44 chain cannot drop packets",
		"set policy accept on this NAT chain and drop unwanted traffic in a filter chain, or "+kernelFix,
	)
}

func refuseNATTableFamily(loc, action string, family firewall.TableFamily) error {
	return opererr.New(
		loc+": "+action+" in a table of family "+family.String()+" is not supported by backend vpp",
		"VPP NAT44 translates IPv4 alone, and Linux would translate both IPv4 and IPv6 in family "+family.String(),
		"use a table of family ip, or "+kernelFix,
	)
}

func refuseNATHook(loc, action string, got firewall.ChainHook, want string) error {
	return opererr.New(
		loc+": "+action+" on hook "+got.String()+" is not supported by backend vpp",
		"VPP NAT44 has no other hook for "+action,
		"move this term to a NAT chain with hook "+want+", or "+kernelFix,
	)
}

func refuseNATIPv6Addr(loc, action string, addr netip.Addr) error {
	return opererr.New(
		loc+": "+action+" address "+addr.String()+" is IPv6, which is not supported by backend vpp",
		"VPP NAT44 translates IPv4 alone",
		"use an IPv4 address in a table of family ip, or "+kernelFix,
	)
}

func refuseSecondSourceNAT(first, extra srcNATCandidate) error {
	var what string
	if extra.location == first.location {
		what = first.location + ": second source NAT action (" + extra.actionName + " beside " + first.actionName + ") is not supported by backend vpp"
	} else {
		what = extra.location + " (" + extra.actionName + ") conflicts with " + first.location + " (" + first.actionName + "): more than one source NAT action in the same network instance is not supported by backend vpp"
	}
	return opererr.New(
		what,
		"VPP has one address pool per network instance, and a connection of either action could get the address of the other",
		"keep one source NAT action per network instance, or "+kernelFix,
	)
}

func refuseDNATWithoutSourceNAT(loc, iif string) error {
	fix := "add a masquerade or snat term on the same interface in a postrouting NAT chain, or " + kernelFix
	if iif != "" {
		fix = "add a masquerade or snat term with output-interface " + iif + " in a postrouting NAT chain, or " + kernelFix
	}
	return opererr.New(
		loc+": dnat without a source NAT term on the same interface is not supported by backend vpp",
		"with an empty NAT44 pool, VPP's output feature drops every packet that leaves",
		fix,
	)
}

func refuseDNATWithoutInstanceSourceNAT(loc, iif, instName string) error {
	var tb textbuf.Buffer
	what := tb.Str(loc).Str(": dnat on input-interface ").Quoted(iif).
		Str(" (network-instance ").Quoted(instName).
		Str(") without a matching source NAT term in the same network instance is not supported by backend vpp").String()
	return opererr.New(
		what,
		"each VPP NAT44 instance requires a source NAT pool in the same VRF, or VPP's output feature drops leaving packets",
		"add a masquerade or snat term with output-interface "+iif+" in network instance "+instName+", or "+kernelFix,
	)
}

func refuseDNATInterfaceMismatch(loc, iif string, src srcNATCandidate) error {
	var tb textbuf.Buffer
	what := tb.Str(loc).Str(": dnat input-interface ").Quoted(iif).
		Str(" does not match source NAT output-interface ").Quoted(src.oif).
		Str(" in ").Str(src.location).String()
	return opererr.New(
		what,
		"with an empty NAT44 pool on a second interface, VPP's output feature drops every packet that leaves",
		"use input-interface "+src.oif+" on this dnat term, or "+kernelFix,
	)
}

func refuseDuplicateDNAT(d plannedDNAT, prevLoc string) error {
	protoName := "tcp"
	if d.Protocol == protocolUDP {
		protoName = "udp"
	}
	var tb textbuf.Buffer
	what := tb.Str(d.Location).Str(": duplicate dnat mapping for ").
		Str(d.ExtAddr.String()).Byte(':').Uint(uint64(d.ExtPort)).Byte('/').Str(protoName).
		Str(" (already defined by ").Str(prevLoc).Byte(')').String()
	return opererr.New(
		what,
		"VPP holds one static mapping for each external address, protocol, and port, and on Linux the first term decides",
		"remove the second dnat action or term",
	)
}

func refuseWildcardOIF(loc, action, name string) error {
	var tb textbuf.Buffer
	return opererr.New(
		tb.Str(loc).Str(": wildcard output-interface ").Quoted(name+"*").
			Str(" is not supported with ").Str(action).Str(" by backend vpp").String(),
		natOIFWhy,
		natOIFFixPrefix+kernelFix,
	)
}

func refuseWildcardIIF(loc, name string) error {
	var tb textbuf.Buffer
	return opererr.New(
		tb.Str(loc).Str(": wildcard input-interface ").Quoted(name+"*").
			Str(" is not supported with dnat by backend vpp").String(),
		natDNATOneIfaceWhy,
		natDNATIIFFixPrefix+kernelFix,
	)
}

func refuseDNATProtocol(loc, protocol string) error {
	var tb textbuf.Buffer
	return opererr.New(
		tb.Str(loc).Str(": dnat protocol ").Quoted(protocol).
			Str(" is not supported by backend vpp").String(),
		"a VPP NAT44 static mapping has one port on each side and supports tcp or udp alone",
		"use protocol tcp or protocol udp, or "+kernelFix,
	)
}

func natMatchDisplayName(m firewall.Match) string {
	switch m.(type) {
	case firewall.MatchSourceAddress:
		return "source-address"
	case firewall.MatchDestinationAddress:
		return "destination-address"
	case firewall.MatchDestinationLocal:
		return "destination-local"
	case firewall.MatchFIBType:
		return "fib"
	case firewall.MatchSocketTransparent:
		return "socket-transparent"
	case firewall.MatchSourcePort:
		return "source-port"
	case firewall.MatchDestinationPort:
		return "destination-port"
	case firewall.MatchProtocol:
		return "protocol"
	case firewall.MatchInputInterface:
		return natLeafInputInterface
	case firewall.MatchOutputInterface:
		return natLeafOutputInterface
	case firewall.MatchInputNetworkInstance:
		return natLeafInputNetworkInstance
	case firewall.MatchOutputNetworkInstance:
		return natLeafOutputNetworkInst
	case firewall.MatchConnState:
		return "connection-state"
	case firewall.MatchConnMark:
		return "connection-mark"
	case firewall.MatchMark:
		return "mark"
	case firewall.MatchDSCP:
		return "dscp"
	case firewall.MatchInSet:
		return "set"
	case firewall.MatchICMPType:
		return "icmp-type"
	case firewall.MatchICMPv6Type:
		return "icmpv6-type"
	case firewall.MatchTCPFlags:
		return "tcp-flags"
	case firewall.MatchUnicast:
		return "link-layer unicast"
	case firewall.MatchIPsecTransform:
		return "IPsec transform"
	case firewall.MatchInputInterfaceKind:
		return "input-interface kind"
	case firewall.MatchHopLimit:
		return "hop-limit"
	case firewall.MatchIPv4TTLBelow:
		return "IPv4 TTL"
	case firewall.MatchIPv6HopLimitBelow:
		return "IPv6 hop limit floor"
	case firewall.MatchICMPErrorQuotedTCPPort:
		return "ICMP quoted TCP port"
	case firewall.MatchICMPErrorQuotedDestination:
		return "ICMP quoted destination address"
	case firewall.MatchARPOperation:
		return "ARP operation"
	case firewall.MatchARPSenderAddress:
		return "ARP sender address"
	case firewall.MatchNDTargetAddress:
		return "neighbor discovery target address"
	default:
		// Open set: a match type added to the model later is still refused by
		// name rather than silently dropped.
		return "unsupported"
	}
}

func natActionDisplayName(a firewall.Action) string {
	switch a.(type) {
	case firewall.Reject:
		return "reject"
	case firewall.Jump:
		return "jump"
	case firewall.Goto:
		return "goto"
	case firewall.TProxy:
		return "tproxy"
	case firewall.Notrack:
		return "notrack"
	case firewall.SetCtHelper:
		return "ct helper"
	case firewall.SetCtZone:
		return "ct zone"
	case firewall.SetMark:
		return "mark-set"
	case firewall.SetConnMark:
		return "connection-mark-set"
	case firewall.SetDSCP:
		return "dscp-set"
	case firewall.SetTCPMSS:
		return "tcp-mss"
	case firewall.ClampTCPMSSToPMTU:
		return "tcp-mss-clamp-to-pmtu"
	case firewall.Counter:
		return "counter"
	case firewall.Log:
		return "log"
	case firewall.Limit:
		return "limit-rate"
	case firewall.AddToGroup:
		return "add-to-group"
	default:
		// Open set: an action type added to the model later is still refused.
		return "unsupported"
	}
}

// boundDevice answers the device of an interface that a table of desired names, and "" when no
// device has it. Tables that no pass has bound, as the check of a commit has them, answer the
// name itself.
func boundDevice(desired []firewall.Table, name string) string {
	for i := range desired {
		if bound, ok := desired[i].Binding[name]; ok {
			return bound.Name
		}
	}
	return name
}

// interfaceInstanceInfo answers the instance that has ifaceName as a member, under this name or
// under another name of the same device.
func interfaceInstanceInfo(desired []firewall.Table, ifaceName string) (string, uint32) {
	if ifaceName == "" {
		return instanceDefaultName, 0
	}
	device := boundDevice(desired, ifaceName)
	for i := range desired {
		topo := desired[i].Topology
		if topo == nil {
			continue
		}
		for j := range topo.Instances {
			inst := &topo.Instances[j]
			if slices.Contains(inst.Members, ifaceName) {
				return inst.Name, inst.TableID
			}
			if device == "" {
				continue
			}
			if slices.ContainsFunc(inst.Members, func(member string) bool { return boundDevice(desired, member) == device }) {
				return inst.Name, inst.TableID
			}
		}
	}
	return instanceDefaultName, 0
}

func desiredHasInstance(desired []firewall.Table, name string) bool {
	if name == instanceDefaultName {
		return true
	}
	for i := range desired {
		if desired[i].Topology != nil && desired[i].Topology.HasInstance(name) {
			return true
		}
	}
	return false
}

func refuseNATNetworkInstanceMatch(loc, action, leaf, instName string) error {
	var tb textbuf.Buffer
	what := tb.Str(loc).Str(": ").Str(leaf).Str(" ").Quoted(instName).
		Str(" is not supported with ").Str(action).Str(" by backend vpp").String()
	why := "VPP NAT44-ED scopes each rule by interface VRF and only accepts the owning network-instance on a matching direction match"
	fix := "delete " + leaf + " from this term or match the interface's network instance, or " + kernelFix
	return opererr.New(what, why, fix)
}
