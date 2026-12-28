// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- what a rate limit becomes in VPP
// Related: classify_linux.go -- programs what this file plans
// Related: limit_layout_linux.go -- the sessions a mask and a match become
// Related: verify.go -- the commit-time refusals
// Upstream: https://github.com/FDio/vpp/tree/v26.06, src/plugins/policer/xlate.c,
// src/plugins/policer/policer_node.c and src/vnet/classify/vnet_classify.c.
//
// Pure functions: no VPP call and no build tag, so the verifier can ask the same
// question the apply answers.

package firewallvpp

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"net/netip"
	"strings"

	"go.fd.io/govpp/binapi/policer"
	"go.fd.io/govpp/binapi/policer_types"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// limitPolicerPrefix starts the name of every policer of this backend. It
	// MUST NOT start with "ze/": the traffic backend deletes each policer named
	// ze/<interface>/<class> when Ze starts.
	limitPolicerPrefix = "ze-fw/"

	// ipv4WindowOctets is how much of a packet a match can read, from the start
	// of its IPv4 header: 20 octets of header, and the TCP header to its flags.
	ipv4WindowOctets = 48

	ipv4ProtocolOctet    = 9
	ipv4SourceOctet      = 12
	ipv4DestinationOctet = 16
	sourcePortOctet      = 20
	destinationPortOctet = 22
	icmpTypeOctet        = 20
	tcpFlagsOctet        = 33

	protocolICMP = 1
	protocolTCP  = 6

	// octetsPerKilobit turns the kbit/s of a VPP policer into octets.
	octetsPerKilobit = 125

	// ipv4PacketOctetsMax is the largest length an IPv4 header can hold. An
	// interface with segmentation offload hands VPP packets above its MTU, so no
	// MTU is a bound.
	ipv4PacketOctetsMax = 65535

	// policerTicksShift is the period of a policer: 2^17 clock ticks.
	policerTicksShift = 17

	// kernelFix names both backends, because Ze refuses the kernel firewall while
	// VPP carries the interfaces.
	kernelFix = "set firewall backend kernel and set interface backend kernel"
)

// termLimit is one rate limit as VPP takes it. mask and match start at the
// IPv4 header.
type termLimit struct {
	policer policer.PolicerAddDel
	mask    []byte
	match   []byte
}

// planLimits answers the rate limits of every filter chain, in the order VPP
// evaluates their terms.
func planLimits(desired []firewall.Table) ([]termLimit, error) {
	if err := refuseLimitsBesideNAT(desired); err != nil {
		return nil, err
	}
	if err := refuseLimitsSharedByChains(desired); err != nil {
		return nil, err
	}
	var limits []termLimit
	for at := range filterTerms(desired) {
		limit, limited, err := planTerm(at.tbl, at.ch, at.index)
		if err != nil {
			return nil, err
		}
		if limited {
			limits = append(limits, limit)
		}
	}
	return limits, nil
}

// planTerm answers the rate limit of the term of ch at index, and false when it
// has none. It refuses a mark-set, and a limit for which VPP would do anything
// else than the config says: to other packets, at another rate, or to a packet
// over the rate. The error holds every fault of the term.
func planTerm(tbl *firewall.Table, ch *firewall.Chain, index int) (termLimit, bool, error) {
	term := &ch.Terms[index]
	location := termLocation(tbl, ch, term)
	limit, limited, err := soleLimit(location, term)
	if err != nil {
		return termLimit{}, false, err
	}
	if !limited {
		return termLimit{}, false, nil
	}

	var planned termLimit
	var faults []error
	if err := refusePlace(location, tbl, ch); err != nil {
		faults = append(faults, err)
	}
	if ipv4Family(tbl.Family) {
		planned.mask, planned.match, err = classifyMaskMatch(term.Matches)
		if err != nil {
			faults = append(faults, opererr.Wrap(err,
				location+": limit-rate is not supported by backend vpp beside this match",
				"a VPP classify table compares fixed octets of an IPv4 packet",
				"delete the match or the limit-rate from this term, or "+kernelFix))
		}
	}
	if err := refusePorts(location, term); err != nil {
		faults = append(faults, err)
	}
	planned.policer, err = planPolicer(location, limitPolicerName(tbl.Name, ch.Name, term.Name), limit)
	if err != nil {
		faults = append(faults, err)
	}
	faults = append(faults, neighborsOf(ch, index).refusals(location)...)
	if len(faults) != 0 {
		return termLimit{}, false, errors.Join(faults...)
	}
	return planned, true, nil
}

// soleLimit answers the limit of a term that accepts the packets under one
// rate, and false for a term with no limit. It refuses the action lists that
// VPP has no form for.
func soleLimit(location string, term *firewall.Term) (firewall.Limit, bool, error) {
	var limits []firewall.Limit
	for _, action := range term.Actions {
		switch v := action.(type) {
		case firewall.SetMark:
			return firewall.Limit{}, false, opererr.New(
				location+": mark-set is not supported by backend vpp",
				"VPP has no packet mark, and its IP classify table drops the packets sent to the router's own address",
				"delete the mark-set from this term, or "+kernelFix)
		case firewall.Limit:
			limits = append(limits, v)
		}
	}
	if len(limits) == 0 {
		return firewall.Limit{}, false, nil
	}
	if len(limits) > 1 {
		return firewall.Limit{}, false, opererr.New(
			location+": more than one limit-rate is not supported by backend vpp",
			"VPP sends a packet to one policer",
			"write one limit-rate in this term, or "+kernelFix)
	}
	if limits[0].Over {
		return firewall.Limit{}, false, opererr.New(
			location+": a limit that matches the packets over its rate is not supported by backend vpp",
			"a VPP policer drops the packets over its rate and passes no verdict to the term",
			"limit the packets under the rate instead, or "+kernelFix)
	}
	accepts, drops := termVerdicts(term)
	if drops {
		return firewall.Limit{}, false, opererr.New(
			location+": limit-rate beside drop is not supported by backend vpp",
			"the VPP ACL drops every packet of the term, so the rate has no effect",
			"delete the limit-rate from this term, or "+kernelFix)
	}
	if !accepts {
		return firewall.Limit{}, false, opererr.New(
			location+": limit-rate without accept is not supported by backend vpp",
			"the term decides nothing for the packets under the rate, and a VPP ACL rule must accept or drop",
			"add accept to this term, or "+kernelFix)
	}
	return limits[0], true, nil
}

// refusePlace refuses a limit in a table or a chain where VPP polices no packet
// of the term, or drops a packet over the rate that the chain would accept.
func refusePlace(location string, tbl *firewall.Table, ch *firewall.Chain) error {
	var faults []error
	if !ipv4Family(tbl.Family) {
		faults = append(faults, opererr.New(
			location+": limit-rate in a table of family "+tbl.Family.String()+" is not supported by backend vpp",
			"Ze writes the VPP classify table of a limit for IPv4 headers",
			"use family inet or ip, or "+kernelFix))
	}
	if !hookIsInput(ch.Hook) {
		faults = append(faults, opererr.New(
			location+": limit-rate on hook "+ch.Hook.String()+" is not supported by backend vpp",
			"VPP polices classified packets only when they arrive",
			"move the term to a chain with hook input or forward, or "+kernelFix))
	}
	if ch.Policy != firewall.PolicyDrop {
		faults = append(faults, opererr.New(
			location+": limit-rate in a chain without policy drop is not supported by backend vpp",
			"a packet over the rate goes on to the chain policy, which accepts it, and VPP drops it instead",
			"set policy drop on the chain, or "+kernelFix))
	}
	return errors.Join(faults...)
}

func ipv4Family(family firewall.TableFamily) bool {
	return family == firewall.FamilyInet || family == firewall.FamilyIP
}

// policerBurstMax answers the largest burst for which VPP holds the rate of a
// policer to within one percent.
//
// VPP adds a whole number of tokens to the bucket each period, and drops the
// fraction (compute_policer_params). One octet is 2^shift tokens, and the shift
// is what leaves the larger of the burst and 1024 periods of the rate inside 32
// bits. A larger burst gives a smaller shift, so fewer tokens a period and a
// larger part of them lost: a rate of 1000 octets a second with a burst of 8 MiB
// gets 4 tokens for 4.19, and below one token VPP rounds up. From
// policerTokensMin tokens a period the loss is under one percent.
//
// A period is 2^policerTicksShift clock ticks. The fastest clock has the most
// periods a second and the fewest tokens in each, so the bound is computed for
// policerClockMaxHz.
func policerBurstMax(kilobits uint32) uint64 {
	const (
		policerClockMaxHz = 8_000_000_000
		policerTokensMin  = 100
	)
	// octets a period, times policerClockMaxHz
	scaled := (uint64(kilobits) * octetsPerKilobit) << policerTicksShift
	shift := 0
	for scaled < policerTokensMin*policerClockMaxHz && shift < 32 {
		scaled <<= 1
		shift++
	}
	return uint64(math.MaxUint32) >> shift
}

// policerBurstMin answers the smallest burst for which VPP gives a limit its
// whole rate and drops every packet that is too large. It is the octets of one
// period on the slowest clock, and one packet.
//
// VPP adds the tokens of a period all at once and keeps no more than the burst
// (vnet_police_packet), so a burst below one period of the rate loses the rest
// of it at every period. And it turns the length of a packet into tokens in 32
// bits, scaled so that the burst fits: the tokens of a packet larger than the
// burst can wrap to a small number, and the packet then passes at any rate.
//
// The period is longest on the slowest clock. VPP counts the time stamp counter
// on x86, at 1 GHz or more, and the generic timer on 64-bit ARM
// (clib_cpu_time_now), which is far slower.
//
// policerClockMinHz is Ze's assumption about boards, the slowest generic timer of
// the common ARM ones, and no figure of VPP. A slower clock has a longer period,
// so a limit can then get less than its rate. No packet passes that should not:
// the 65535 octets of a packet do not depend on the clock.
func policerBurstMin(kilobits uint32) uint64 {
	const policerClockMinHz = 19_200_000
	return (uint64(kilobits)*octetsPerKilobit)<<policerTicksShift/policerClockMinHz + ipv4PacketOctetsMax
}

// planPolicer answers the policer of a limit, and refuses a limit whose rate or
// burst VPP would change.
func planPolicer(location, name string, limit firewall.Limit) (policer.PolicerAddDel, error) {
	if limit.Dimension != firewall.RateDimensionBytes {
		return policer.PolicerAddDel{}, opererr.New(
			location+": a limit-rate in packets is not supported by backend vpp",
			"VPP counts every packet as 256 octets, so 1000 packets a second of 1500 octets would be held to about 170",
			"write the rate in bytes, such as rate 125kbytes/second, or "+kernelFix)
	}
	var faults []error
	config, err := limitPolicer(name, &limit)
	if err != nil {
		faults = append(faults, opererr.Wrap(err,
			location+": this limit-rate has no exact VPP policer",
			"a VPP policer holds a whole number of kilobits per second, which is a multiple of 125 bytes per second",
			"write a rate VPP holds, such as rate 125kbytes/second, or "+kernelFix))
	}
	if err == nil {
		if smallest := policerBurstMin(config.Cir); config.Cb < smallest {
			var tb textbuf.Buffer
			what := tb.Str(location).Str(": burst ").Uint(config.Cb).
				Str(" at this limit-rate is not supported by backend vpp").String()
			fix := tb.Reset().Str("write burst ").Uint(smallest).
				Str(" or more, or delete the burst and Ze chooses one, or ").Str(kernelFix).String()
			faults = append(faults, opererr.New(what,
				"VPP adds to the burst in steps that can be as large as 7 milliseconds of the rate and drops what does not fit, so a small burst gives less than the rate, and a packet larger than the burst can pass at any rate",
				fix))
		}
		if largest := policerBurstMax(config.Cir); config.Cb > largest {
			var tb textbuf.Buffer
			what := tb.Str(location).Str(": burst ").Uint(config.Cb).
				Str(" at this limit-rate is not supported by backend vpp").String()
			fix := tb.Reset().Str("write burst ").Uint(largest).
				Str(" or less, or delete the burst for one second of the rate, or ").Str(kernelFix).String()
			faults = append(faults, opererr.New(what,
				"VPP counts a rate in whole tokens, and a burst this large leaves so few of them that VPP would hold another rate",
				fix))
		}
	}
	if len(faults) != 0 {
		return policer.PolicerAddDel{}, errors.Join(faults...)
	}
	return config, nil
}

// limitPolicerName builds the VPP policer name of a limit. The verifier refuses
// one longer than aclTagMaxLen.
func limitPolicerName(tableName, chainName, termName string) string {
	var tb textbuf.Buffer
	return tb.Str(limitPolicerPrefix).Str(tableName).Byte('/').Str(chainName).Byte('/').Str(termName).String()
}

// hookIsInput returns true for hooks where VPP filters a packet as it arrives,
// false for those where it filters one as it leaves.
func hookIsInput(h firewall.ChainHook) bool {
	// Only input-direction hooks belong to this predicate.
	//exhaustive:ignore
	switch h {
	case firewall.HookInput, firewall.HookForward, firewall.HookPrerouting, firewall.HookIngress:
		return true
	default:
		return false
	}
}

// classifyMaskMatch builds the mask and the match of a VPP classify session
// from the matches of a term, both from the start of the IPv4 header:
//
//	octet  9:     protocol
//	octets 12-15: source address
//	octets 16-19: destination address
//	octets 20-21: source port, or the ICMP type in octet 20
//	octets 22-23: destination port
//	octet  33:    TCP flags
//
// The octets after the header are those of a header with no options. A match it
// cannot express is an error: a session without it would limit packets the term
// does not name.
func classifyMaskMatch(matches []firewall.Match) (mask, match []byte, err error) {
	mask = make([]byte, ipv4WindowOctets)
	match = make([]byte, ipv4WindowOctets)
	setOctet := func(offset int, want byte) {
		mask[offset] = 0xff
		match[offset] = want
	}

	for _, m := range matches {
		switch v := m.(type) {
		case firewall.MatchProtocol:
			proto, ok := firewall.ProtocolNumber(v.Protocol)
			if !ok {
				return nil, nil, fmt.Errorf("unknown protocol %q", v.Protocol)
			}
			setOctet(ipv4ProtocolOctet, proto)
		case firewall.MatchSourceAddress:
			if err := applyPrefixMaskMatch(mask, match, v.Prefixes, ipv4SourceOctet, "source address"); err != nil {
				return nil, nil, err
			}
		case firewall.MatchDestinationAddress:
			if err := applyPrefixMaskMatch(mask, match, v.Prefixes, ipv4DestinationOctet, "destination address"); err != nil {
				return nil, nil, err
			}
		case firewall.MatchSourcePort:
			if err := applyPortMaskMatch(mask, match, v.Ranges, sourcePortOctet); err != nil {
				return nil, nil, fmt.Errorf("source %w", err)
			}
		case firewall.MatchDestinationPort:
			if err := applyPortMaskMatch(mask, match, v.Ranges, destinationPortOctet); err != nil {
				return nil, nil, fmt.Errorf("destination %w", err)
			}
		case firewall.MatchConnState:
			return nil, nil, errors.New("connection-state is not a field of the packet")
		case firewall.MatchICMPv6Type:
			return nil, nil, errors.New("icmpv6-type is a field of an IPv6 packet")
		case firewall.MatchICMPType:
			setOctet(ipv4ProtocolOctet, protocolICMP)
			setOctet(icmpTypeOctet, v.Type)
		case firewall.MatchTCPFlags:
			setOctet(ipv4ProtocolOctet, protocolTCP)
			// applyMatch (translate.go) reads an absent mask the same way.
			flagsMask := byte(v.Mask)
			if flagsMask == 0 {
				flagsMask = byte(v.Flags)
			}
			mask[tcpFlagsOctet] = flagsMask
			match[tcpFlagsOctet] = byte(v.Flags) & flagsMask
		case firewall.MatchInputNetworkInstance, firewall.MatchOutputNetworkInstance:
			return nil, nil, errors.New("network-instance match is not supported with limit-rate")
		default:
			// Matches are an open set, and a session that left one out would
			// limit more than the term names.
			return nil, nil, fmt.Errorf("%T has no fixed octets to compare", m)
		}
	}
	return mask, match, nil
}

// applyPrefixMaskMatch takes one IPv4 prefix. A session holds one, so a list is
// never narrowed to its first entry.
func applyPrefixMaskMatch(mask, match []byte, prefixes []netip.Prefix, offset int, field string) error {
	if len(prefixes) != 1 {
		return fmt.Errorf("%s with %d prefixes, and one session compares one", field, len(prefixes))
	}
	addr := prefixes[0].Masked().Addr()
	if !addr.Is4() {
		return fmt.Errorf("IPv6 %s %s, and one session compares IPv4 addresses", field, prefixes[0])
	}
	a4 := addr.As4()
	prefixMask := prefixToMask(prefixes[0].Bits())
	for i := range prefixMask {
		mask[offset+i] = prefixMask[i]
		match[offset+i] = a4[i] & prefixMask[i]
	}
	return nil
}

func applyPortMaskMatch(mask, match []byte, ranges []firewall.PortRange, offset int) error {
	if len(ranges) != 1 {
		return fmt.Errorf("%d port ranges, and one session compares one port", len(ranges))
	}
	if ranges[0].Lo != ranges[0].Hi {
		return fmt.Errorf("port range %d-%d, and one session compares one port", ranges[0].Lo, ranges[0].Hi)
	}
	binary.BigEndian.PutUint16(mask[offset:], math.MaxUint16)
	binary.BigEndian.PutUint16(match[offset:], ranges[0].Lo)
	return nil
}

func prefixToMask(bits int) [4]byte {
	if bits <= 0 {
		return [4]byte{}
	}
	if bits > 32 {
		bits = 32
	}
	m := ^uint32(0) << (32 - bits)
	return [4]byte{byte(m >> 24), byte(m >> 16), byte(m >> 8), byte(m)}
}

// limitPolicer builds the policer of a limit in bytes: one rate, two colors, the
// packets over the rate dropped. VPP refuses such a policer with an excess rate
// or an excess burst (x86_pol_compute_hw_params). An absent burst is one second
// of the rate, within policerBurstMin and what VPP can hold.
func limitPolicer(name string, limit *firewall.Limit) (policer.PolicerAddDel, error) {
	kilobits, err := limitToKbps(limit)
	if err != nil {
		return policer.PolicerAddDel{}, err
	}
	burst := uint64(limit.Burst)
	if burst == 0 {
		burst = min(max(uint64(kilobits)*octetsPerKilobit, policerBurstMin(kilobits)), math.MaxUint32)
	}
	return policer.PolicerAddDel{
		IsAdd:         true,
		Name:          name,
		Cir:           kilobits,
		Cb:            burst,
		RateType:      policer_types.SSE2_QOS_RATE_API_KBPS,
		Type:          policer_types.SSE2_QOS_POLICER_TYPE_API_1R2C,
		ConformAction: policer_types.Sse2QosAction{Type: policer_types.SSE2_QOS_ACTION_API_TRANSMIT},
		ExceedAction:  policer_types.Sse2QosAction{Type: policer_types.SSE2_QOS_ACTION_API_DROP},
		ViolateAction: policer_types.Sse2QosAction{Type: policer_types.SSE2_QOS_ACTION_API_DROP},
	}, nil
}

// limitToKbps answers the rate of a limit in bytes as a VPP policer holds it. A
// rate that is not a whole number of kilobits per second is an error, because
// rounding it would program another rate: 126 bytes a second would become 250.
//
// The seconds each unit stands for come from firewall.RateUnitSeconds, which is
// the one declaration of that set, and a unit it does not know is an error.
func limitToKbps(limit *firewall.Limit) (uint32, error) {
	seconds, known := firewall.RateUnitSeconds(limit.Unit)
	if !known {
		return 0, fmt.Errorf("unknown limit unit %q (want %s)", limit.Unit, strings.Join(firewall.RateUnitNames(), "|"))
	}
	if limit.Dimension != firewall.RateDimensionBytes {
		return 0, errors.New("the rate does not count bytes")
	}
	step := seconds * octetsPerKilobit
	kilobits := limit.Rate / step
	if kilobits > math.MaxUint32 {
		return 0, fmt.Errorf("%d bytes per %s is above the largest rate VPP holds", limit.Rate, limit.Unit)
	}
	below := kilobits * step
	if below == limit.Rate && kilobits != 0 {
		return uint32(kilobits), nil
	}
	if kilobits == 0 {
		return 0, fmt.Errorf("%d bytes per %s is below the smallest rate VPP holds, %dbytes/%s", limit.Rate, limit.Unit, step, limit.Unit)
	}
	return 0, fmt.Errorf("%d bytes per %s falls between two rates VPP holds, %dbytes/%s and %dbytes/%s",
		limit.Rate, limit.Unit, below, limit.Unit, below+step, limit.Unit)
}
