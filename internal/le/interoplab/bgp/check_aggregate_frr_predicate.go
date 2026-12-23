// Design: docs/architecture/testing/interop.md -- what the BGP aggregation scenario concludes from one answer.
// Related: check_aggregate_frr.go -- asks FRR and the Linux kernel, and hands the answers here.
package bgp

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
)

// requireAggregateReceived reports whether FRR holds the aggregate Ze owes a
// peer outside the contributing ASes: one valid path, an AS_PATH that is Ze's
// AS alone, Ze's address as next hop, ATOMIC_AGGREGATE, and an AGGREGATOR that
// names Ze. ze is Ze's session address and its router ID.
//
// The next hop is also what makes the scenario's absence check meaningful. The
// contributor's next hop is FRR A's own address, and RFC 4271 Section 5.1.3
// alone keeps such a route from A.
//
// RFC 9774 Section 5.2, Section 6.1; RFC 4271 Section 5.1.7.
func requireAggregateReceived(output string, ze netip.Addr) error {
	if err := requireBestRouteTransitFRRRoute(output, aggregatePrefix, aggregatePathZe, ze); err != nil {
		return err
	}
	var document struct {
		Paths []struct {
			AtomicAggregate bool    `json:"atomicAggregate"`
			AggregatorAS    *uint32 `json:"aggregatorAs"`
			AggregatorID    string  `json:"aggregatorId"`
		} `json:"paths"`
	}
	if err := json.Unmarshal([]byte(output), &document); err != nil {
		return fmt.Errorf("decode the aggregate FRR holds: %w", err)
	}
	if len(document.Paths) != 1 {
		return fmt.Errorf("FRR holds %d paths for the aggregate, want 1", len(document.Paths))
	}
	path := document.Paths[0]
	if !path.AtomicAggregate {
		return errors.New("FRR prints no atomicAggregate on the aggregate")
	}
	if path.AggregatorAS == nil {
		return errors.New("FRR prints no aggregatorAs on the aggregate")
	}
	if *path.AggregatorAS != aggregateZeAS {
		return fmt.Errorf("the aggregate names aggregator AS %d, want %d", *path.AggregatorAS, aggregateZeAS)
	}
	aggregator, err := netip.ParseAddr(path.AggregatorID)
	if err != nil {
		return fmt.Errorf("the aggregate names aggregator %q: %w", path.AggregatorID, err)
	}
	if aggregator != ze {
		return fmt.Errorf("the aggregate names aggregator %s, want Ze's router ID %s", aggregator, ze)
	}
	return nil
}

// requireFRRTablePrefixes judges one whole FRR unicast table: it holds every
// prefix of present and none of absent. present MUST name a route that shows
// the peer still held Ze's routes when the table was read, so a call that names
// none is refused.
func requireFRRTablePrefixes(output string, present, absent []string) error {
	if len(present) == 0 {
		return errors.New("no control route is named, so the FRR table proves no absence")
	}
	for _, prefix := range present {
		held, measured := jsonHasRoute(output, prefix)
		if !measured {
			return errors.New("FRR answered no complete unicast table")
		}
		if !held {
			return fmt.Errorf("FRR's table does not hold %s", prefix)
		}
	}
	for _, prefix := range absent {
		held, measured := jsonHasRoute(output, prefix)
		if !measured {
			return errors.New("FRR answered no complete unicast table")
		}
		if held {
			return fmt.Errorf("FRR's table holds %s, want it absent", prefix)
		}
	}
	return nil
}

// kernelPrefixRoute returns what the Linux FIB does with exactly prefix, and
// the gateway of a forwarded route. kernelRouteFor answers the same question
// for a host route only. A line starts with its destination, or with the route
// type and then the destination. Two lines for one prefix are an error, because
// choosing one of them would be a guess.
func kernelPrefixRoute(table string, prefix netip.Prefix) (kernelRoute, netip.Addr, error) {
	found := kernelRouteUnspecified
	var gateway netip.Addr
	for line := range strings.SplitSeq(table, "\n") {
		fields := strings.Fields(line)
		destination := slices.IndexFunc(fields[:min(len(fields), 2)], func(field string) bool {
			named, err := netip.ParsePrefix(field)
			return err == nil && named == prefix
		})
		if destination < 0 {
			continue
		}
		if found != kernelRouteUnspecified {
			return kernelRouteUnspecified, netip.Addr{}, fmt.Errorf("the kernel holds more than one route for %s", prefix)
		}
		found = kernelRouteOther
		via := slices.Index(fields, kernelViaKeyword)
		if destination == 1 {
			if fields[0] == kernelDiscardVerb && via < 0 {
				found = kernelRouteDiscard
			}
			continue
		}
		if via < 0 {
			continue
		}
		if via+1 == len(fields) {
			return kernelRouteUnspecified, netip.Addr{}, fmt.Errorf("the kernel route for %s names no gateway after via", prefix)
		}
		address, err := netip.ParseAddr(fields[via+1])
		if err != nil {
			return kernelRouteUnspecified, netip.Addr{}, fmt.Errorf("the kernel route for %s names gateway %q: %w", prefix, fields[via+1], err)
		}
		found = kernelRouteForwarded
		gateway = address
	}
	return found, gateway, nil
}

// aggregateKernelRoute is what Ze's kernel owes one prefix. gateway is read
// for a forwarded route only.
type aggregateKernelRoute struct {
	prefix  string
	want    kernelRoute
	gateway netip.Addr
}

// requireKernelPrefixRoutes judges one `ip route show` answer against every
// route in wants. wants MUST name a forwarded route, the control that shows the
// table was measured, so a list of absences alone is refused.
func requireKernelPrefixRoutes(table string, wants []aggregateKernelRoute) error {
	control := false
	for _, want := range wants {
		prefix, err := netip.ParsePrefix(want.prefix)
		if err != nil {
			return fmt.Errorf("invalid expected kernel prefix %q: %w", want.prefix, err)
		}
		route, gateway, err := kernelPrefixRoute(table, prefix)
		if err != nil {
			return err
		}
		if route != want.want {
			return fmt.Errorf("the kernel answer for %s is %s, want %s", prefix, route, want.want)
		}
		if route != kernelRouteForwarded {
			continue
		}
		if gateway != want.gateway {
			return fmt.Errorf("the kernel forwards %s through %s, want %s", prefix, gateway, want.gateway)
		}
		control = true
	}
	if !control {
		return errors.New("no forwarded control route is expected, so the kernel table proves no absence")
	}
	return nil
}

// dumpAnnouncedPrefixes lists the IPv4 prefixes in the NLRI field of every BGP
// UPDATE an FRR MRT dump holds. dump is the file as hex digits. Each message is
// found by its Marker, so the MRT record headers are not read, and the prefix
// octets cannot match by chance in a timestamp or an attribute. A message cut
// short is an error, because the missing part could name the prefix.
//
//	RFC 4271 Section 4.1, and Section 4.3 from octet 19:
//	0        16       18     19
//	| Marker | Length | Type | Withdrawn Len, Withdrawn, Attr Len, Attrs, NLRI |
func dumpAnnouncedPrefixes(dump string) ([]string, error) {
	data, err := hex.DecodeString(strings.TrimSpace(dump))
	if err != nil {
		return nil, fmt.Errorf("decode the UPDATE dump: %w", err)
	}
	marker := bytes.Repeat([]byte{0xff}, 16)
	updates := 0
	var announced []string
	for at := bytes.Index(data, marker); at >= 0; at = bytes.Index(data, marker) {
		data = data[at:]
		if len(data) < bgpHeaderLength {
			return nil, errors.New("the UPDATE dump ends inside a BGP header")
		}
		length, err := validateSpeakerMessageHeader(data[:bgpHeaderLength])
		if err != nil {
			return nil, fmt.Errorf("the UPDATE dump: %w", err)
		}
		if length > len(data) {
			return nil, errors.New("the UPDATE dump ends inside a BGP message")
		}
		message := data[:length]
		data = data[length:]
		if message[18] != bgpUpdate {
			continue
		}
		updates++
		nlri, err := updateNLRI(message[bgpHeaderLength:])
		if err != nil {
			return nil, fmt.Errorf("the UPDATE dump: %w", err)
		}
		prefixes, err := decodeIPv4UnicastNLRI(nlri)
		if err != nil {
			return nil, fmt.Errorf("the UPDATE dump: %w", err)
		}
		announced = append(announced, prefixes...)
	}
	if updates == 0 {
		return nil, errors.New("the UPDATE dump holds no BGP UPDATE")
	}
	return announced, nil
}

// requireDumpAnnounced judges the UPDATEs one FRR received: they announce
// present and none of absent. present is the proof that the dump records what
// Ze sends.
func requireDumpAnnounced(dump, present string, absent ...string) error {
	announced, err := dumpAnnouncedPrefixes(dump)
	if err != nil {
		return err
	}
	if !slices.Contains(announced, present) {
		return fmt.Errorf("the UPDATEs FRR received announce %v, want %s among them", announced, present)
	}
	for _, prefix := range absent {
		if slices.Contains(announced, prefix) {
			return fmt.Errorf("the UPDATEs FRR received announce %v, want no %s", announced, prefix)
		}
	}
	return nil
}
