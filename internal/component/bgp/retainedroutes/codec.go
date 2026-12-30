// Design: docs/architecture/storage-backends.md -- what BGP writes in the retained-routes file
// Related: record.go -- the stop, which encodes, and the start, which decodes
// RFC: standards/rfc/short/rfc4724.md -- Section 4.1, forwarding state retained across a restart

package retainedroutes

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/rib/routetype"
)

// Route is one BGP route the forwarding plane held when Ze stopped.
type Route struct {
	// Instance is the network instance whose table holds the route, empty for
	// the default one.
	Instance string
	// Table is the number of that route table.
	Table uint32
	// Family is the Loc-RIB family.
	Family family.Family
	Prefix netip.Prefix
	// Path carries the fields a BGP producer sets, without Source.
	Path locrib.Path
}

// The record, big-endian. A count or a length always precedes what it counts:
//
//	magic        4 octets, the format version
//	boot         1 octet length, then the kernel boot identity
//	instances    2 octets count, then for each: 1 octet length, name, 4 octets table
//	routes       4 octets count, then for each:
//	  instance   2 octets, index in the list above
//	  AFI, SAFI  2 octets, 1 octet
//	  prefix     1 octet length in bits, then 4 octets (AFI 1) or 16 (AFI 2)
//	  path       see appendPath
//
// The storage owner checks a digest of the whole file before BGP reads it. The
// decoder still trusts nothing: a file on disk is input from outside.
const recordMagic = "ZRR1"

const (
	bootIdentityMax = 64
	labelsMax       = 255
	labelMax        = 1<<20 - 1
	membersMax      = 1<<16 - 1
	// routeOctetsMin is the size of the smallest route: its fixed fields, an
	// IPv4 prefix, two absent addresses, an empty name and two empty lists.
	routeOctetsMin = 2 + 2 + 1 + 1 + 4 + pathOctetsMin
	pathOctetsMin  = 2 + 4 + 1 + 1 + 1 + 4 + 4 + 4 + 8 + 4 + 1 + 1 + 1 + 1 + 2
	memberOctets   = 1 + 1 + 1 + 1
)

// The bits of the flags field of a path.
const (
	flagOnLink uint16 = 1 << iota
	flagDistanceOverride
	flagEBGP
	flagBGP
	flagAIGP
	flagMetricRecursive
	flagLocalAggregate
	flagTag
	flagsKnown uint16 = 1<<iota - 1
)

var (
	errRecordShort    = errors.New("it ends in the middle of a value")
	errRecordTrailing = errors.New("it holds more bytes than its routes need")
	errRecordVersion  = errors.New("its format version is not one this Ze reads")
)

// errOtherBoot says that a well-formed record describes the tables of another
// kernel boot. A boot empties those tables, so the record proves nothing.
var errOtherBoot = errors.New("the kernel booted again after it was written")

// encodeRecord builds the record of routes for the kernel boot named boot. It
// runs once, at a planned stop. It refuses a value the format cannot carry
// rather than writing a record the next start would misread.
func encodeRecord(boot string, routes []Route) ([]byte, error) {
	if boot == "" {
		return nil, errors.New("the kernel boot identity is empty")
	}
	if len(boot) > bootIdentityMax {
		return nil, fmt.Errorf("the kernel boot identity has %d octets, and the record takes %d", len(boot), bootIdentityMax)
	}
	index := make(map[recordInstance]uint16)
	var instances []recordInstance
	for i := range routes {
		key := recordInstance{name: routes[i].Instance, table: routes[i].Table}
		if _, known := index[key]; known {
			continue
		}
		if len(instances) > membersMax {
			return nil, errors.New("the routes are in more route tables than the record takes")
		}
		index[key] = uint16(len(instances)) //nolint:gosec // bounded above
		instances = append(instances, key)
	}

	out := make([]byte, 0, bootIdentityMax+len(routes)*(routeOctetsMin+16))
	out = append(out, recordMagic...)
	out = append(out, byte(len(boot)))
	out = append(out, boot...)
	out = binary.BigEndian.AppendUint16(out, uint16(len(instances))) //nolint:gosec // bounded above
	var err error
	for _, instance := range instances {
		if out, err = appendName(out, instance.name); err != nil {
			return nil, err
		}
		out = binary.BigEndian.AppendUint32(out, instance.table)
	}
	out = binary.BigEndian.AppendUint32(out, uint32(len(routes))) //nolint:gosec // a Loc-RIB of 2^32 routes does not fit in memory
	for i := range routes {
		route := &routes[i]
		out = binary.BigEndian.AppendUint16(out, index[recordInstance{name: route.Instance, table: route.Table}])
		out = binary.BigEndian.AppendUint16(out, uint16(route.Family.AFI))
		out = append(out, byte(route.Family.SAFI), byte(route.Prefix.Bits())) //nolint:gosec // Bits is 0..128 for a valid prefix
		out = append(out, route.Prefix.Addr().AsSlice()...)
		if out, err = appendPath(out, &route.Path); err != nil {
			return nil, fmt.Errorf("route %s: %w", route.Prefix, err)
		}
	}
	return out, nil
}

// appendPath writes the fixed fields first, then the two addresses, the
// interface name, the labels and the equal-cost members.
func appendPath(out []byte, path *locrib.Path) ([]byte, error) {
	if len(path.Labels) > labelsMax {
		return nil, fmt.Errorf("%d labels do not fit the record", len(path.Labels))
	}
	if len(path.ECMP) > membersMax {
		return nil, fmt.Errorf("%d equal-cost next hops do not fit the record", len(path.ECMP))
	}
	out = binary.BigEndian.AppendUint16(out, pathFlags(path))
	out = binary.BigEndian.AppendUint32(out, path.Instance)
	out = append(out, path.Weight, path.DistanceOverride, byte(path.RouteType))
	out = binary.BigEndian.AppendUint32(out, path.Metric)
	out = binary.BigEndian.AppendUint32(out, path.PathMTU)
	out = binary.BigEndian.AppendUint32(out, path.NextHopTableID)
	out = binary.BigEndian.AppendUint64(out, path.AIGP)
	out = binary.BigEndian.AppendUint32(out, path.Tag)
	var err error
	if out, err = appendAddress(out, path.NextHop); err != nil {
		return nil, err
	}
	if out, err = appendAddress(out, path.SRv6SID); err != nil {
		return nil, err
	}
	if out, err = appendName(out, path.Interface); err != nil {
		return nil, err
	}
	out = append(out, byte(len(path.Labels)))
	for _, label := range path.Labels {
		out = binary.BigEndian.AppendUint32(out, label)
	}
	out = binary.BigEndian.AppendUint16(out, uint16(len(path.ECMP))) //nolint:gosec // bounded above
	for i := range path.ECMP {
		member := &path.ECMP[i]
		onLink := byte(0)
		if member.OnLink {
			onLink = 1
		}
		out = append(out, onLink, member.Weight)
		if out, err = appendAddress(out, member.Addr); err != nil {
			return nil, err
		}
		if out, err = appendName(out, member.Interface); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func pathFlags(path *locrib.Path) uint16 {
	var flags uint16
	set := func(on bool, flag uint16) {
		if on {
			flags |= flag
		}
	}
	set(path.OnLink, flagOnLink)
	set(path.HasDistanceOverride, flagDistanceOverride)
	set(path.IsEBGP, flagEBGP)
	set(path.IsBGP, flagBGP)
	set(path.AIGPPresent, flagAIGP)
	set(path.MetricRecursive, flagMetricRecursive)
	set(path.LocalAggregate, flagLocalAggregate)
	set(path.HasTag, flagTag)
	return flags
}

// appendAddress writes one octet with the length, 0 for no address. A zone names
// a link, and Interface carries that, so an address with one is refused.
func appendAddress(out []byte, address netip.Addr) ([]byte, error) {
	if address.Zone() != "" {
		return nil, fmt.Errorf("next hop %s carries a zone", address)
	}
	raw := address.AsSlice()
	out = append(out, byte(len(raw)))
	return append(out, raw...), nil
}

// appendName writes the name of a network instance or an interface. Linux gives
// both the same bound, because a VRF is a device.
func appendName(out []byte, name string) ([]byte, error) {
	if len(name) > networkinstance.MaxNameLen {
		return nil, fmt.Errorf("name %q is longer than %d octets", name, networkinstance.MaxNameLen)
	}
	out = append(out, byte(len(name)))
	return append(out, name...), nil
}

// decodeRecord reads a whole record, or refuses it whole. boot is the identity
// of the running kernel. It answers errOtherBoot for a record of another boot.
func decodeRecord(raw []byte, boot string) ([]Route, error) {
	r := &recordReader{rest: raw}
	magic := string(r.take(len(recordMagic)))
	if r.err != nil {
		return nil, r.err
	}
	if magic != recordMagic {
		return nil, errRecordVersion
	}
	written := string(r.take(int(r.octet())))
	instances := r.instances()
	count := r.uint32()
	if r.err != nil {
		return nil, r.err
	}
	// The count bounds an allocation, so the bytes left bound the count.
	if uint64(count)*routeOctetsMin > uint64(len(r.rest)) {
		return nil, errRecordShort
	}
	routes := make([]Route, 0, count)
	for range count {
		route := r.route(instances)
		if r.err != nil {
			return nil, r.err
		}
		routes = append(routes, route)
	}
	if len(r.rest) != 0 {
		return nil, errRecordTrailing
	}
	if written == "" {
		return nil, errors.New("it names no kernel boot")
	}
	if written != boot {
		return nil, errOtherBoot
	}
	return routes, nil
}

// recordInstance is one route table the record holds routes of.
type recordInstance struct {
	name  string
	table uint32
}

// recordReader reads a record from the front. The first failure stays in err,
// and every later read answers zero, so a caller checks err once for each route.
type recordReader struct {
	rest []byte
	err  error
}

func (r *recordReader) fail(err error) {
	if r.err == nil {
		r.err = err
	}
}

// take answers the next octets of the record, and nil once a read failed.
func (r *recordReader) take(octets int) []byte {
	if r.err != nil {
		return nil
	}
	if octets > len(r.rest) {
		r.fail(errRecordShort)
		return nil
	}
	taken := r.rest[:octets]
	r.rest = r.rest[octets:]
	return taken
}

// number reads a big-endian number of up to 8 octets.
func (r *recordReader) number(octets int) uint64 {
	var value uint64
	for _, octet := range r.take(octets) {
		value = value<<8 | uint64(octet)
	}
	return value
}

func (r *recordReader) octet() byte    { return byte(r.number(1)) }   //nolint:gosec // one octet was read
func (r *recordReader) uint16() uint16 { return uint16(r.number(2)) } //nolint:gosec // two octets were read
func (r *recordReader) uint32() uint32 { return uint32(r.number(4)) } //nolint:gosec // four octets were read

func (r *recordReader) instances() []recordInstance {
	count := int(r.uint16())
	var instances []recordInstance
	for range count {
		instance := recordInstance{name: r.name(), table: r.uint32()}
		if r.err != nil {
			return nil
		}
		// refuse-by-default: guards decodeRecord -- fail keeps the error, and decodeRecord refuses the whole record with it
		if err := networkinstance.ValidateRouteTable(instance.table); err != nil {
			r.fail(err)
			return nil
		}
		if (instance.name == "") != (instance.table == networkinstance.DefaultTableID) {
			r.fail(fmt.Errorf("it gives network instance %q route table %d", instance.name, instance.table))
			return nil
		}
		instances = append(instances, instance)
	}
	return instances
}

func (r *recordReader) name() string {
	length := int(r.octet())
	if length > networkinstance.MaxNameLen {
		r.fail(fmt.Errorf("it holds a name of %d octets", length))
		return ""
	}
	return string(r.take(length))
}

func (r *recordReader) address() netip.Addr {
	length := int(r.octet())
	if length == 0 {
		return netip.Addr{}
	}
	address, ok := netip.AddrFromSlice(r.take(length))
	// refuse-by-default: guards decodeRecord -- fail keeps the error, and decodeRecord refuses the whole record with it
	if !ok {
		r.fail(fmt.Errorf("it holds an address of %d octets", length))
		return netip.Addr{}
	}
	return address
}

func (r *recordReader) route(instances []recordInstance) Route {
	index := int(r.uint16())
	if r.err != nil {
		return Route{}
	}
	if index >= len(instances) {
		r.fail(fmt.Errorf("a route names route table entry %d of %d", index, len(instances)))
		return Route{}
	}
	route := Route{Instance: instances[index].name, Table: instances[index].table}
	route.Family.AFI = family.AFI(r.uint16())
	route.Family.SAFI = family.SAFI(r.octet())
	route.Prefix = r.prefix(route.Family)
	route.Path = r.path()
	return route
}

func (r *recordReader) prefix(fam family.Family) netip.Prefix {
	bits := int(r.octet())
	if r.err != nil {
		return netip.Prefix{}
	}
	var octets int
	switch fam {
	case family.IPv4Unicast:
		octets = 4
	case family.IPv6Unicast:
		octets = 16
	default: // the family comes from a file
		r.fail(fmt.Errorf("it holds a route of family %s", fam))
		return netip.Prefix{}
	}
	address, ok := netip.AddrFromSlice(r.take(octets))
	// refuse-by-default: guards decodeRecord -- fail keeps the error, and decodeRecord refuses the whole record with it
	if !ok {
		r.fail(errRecordShort)
		return netip.Prefix{}
	}
	prefix := netip.PrefixFrom(address, bits)
	if !prefix.IsValid() {
		r.fail(fmt.Errorf("it holds a prefix of %s with length %d", address, bits))
		return netip.Prefix{}
	}
	if prefix != prefix.Masked() {
		r.fail(fmt.Errorf("it holds prefix %s with host bits set", prefix))
		return netip.Prefix{}
	}
	return prefix
}

func (r *recordReader) path() locrib.Path {
	flags := r.uint16()
	if flags&^flagsKnown != 0 {
		r.fail(fmt.Errorf("a route carries unknown flags %#x", flags))
		return locrib.Path{}
	}
	path := locrib.Path{
		OnLink:              flags&flagOnLink != 0,
		HasDistanceOverride: flags&flagDistanceOverride != 0,
		IsEBGP:              flags&flagEBGP != 0,
		IsBGP:               flags&flagBGP != 0,
		AIGPPresent:         flags&flagAIGP != 0,
		MetricRecursive:     flags&flagMetricRecursive != 0,
		LocalAggregate:      flags&flagLocalAggregate != 0,
		HasTag:              flags&flagTag != 0,
	}
	path.Instance = r.uint32()
	path.Weight = r.octet()
	path.DistanceOverride = r.octet()
	path.RouteType = r.routeType()
	path.Metric = r.uint32()
	path.PathMTU = r.uint32()
	path.NextHopTableID = r.nextHopTable()
	path.AIGP = r.number(8)
	path.Tag = r.uint32()
	path.NextHop = r.address()
	path.SRv6SID = r.address()
	path.Interface = r.name()
	path.Labels = r.labels()
	path.ECMP = r.members()
	return path
}

func (r *recordReader) routeType() routetype.Type {
	value := routetype.Type(r.octet())
	switch value {
	case 0, routetype.Unicast, routetype.Blackhole, routetype.Unreachable, routetype.Prohibit:
		return value
	default: // the octet comes from a file
		r.fail(fmt.Errorf("a route has forwarding action %d", uint8(value)))
		return 0
	}
}

func (r *recordReader) nextHopTable() uint32 {
	table := r.uint32()
	if table == 0 {
		return 0
	}
	// refuse-by-default: guards decodeRecord -- fail keeps the error, and decodeRecord refuses the whole record with it
	if err := networkinstance.ValidateRouteTable(table); err != nil {
		r.fail(err)
		return 0
	}
	return table
}

func (r *recordReader) labels() []uint32 {
	count := int(r.octet())
	var labels []uint32
	for range count {
		label := r.uint32()
		if label > labelMax {
			r.fail(fmt.Errorf("a route carries label %d", label))
		}
		if r.err != nil {
			return nil
		}
		labels = append(labels, label)
	}
	return labels
}

func (r *recordReader) members() []locrib.NextHop {
	count := int(r.uint16())
	if count*memberOctets > len(r.rest) {
		r.fail(errRecordShort)
	}
	var members []locrib.NextHop
	for range count {
		onLink := r.octet()
		if onLink > 1 {
			r.fail(fmt.Errorf("a next hop carries on-link value %d", onLink))
		}
		member := locrib.NextHop{OnLink: onLink == 1, Weight: r.octet()}
		member.Addr = r.address()
		member.Interface = r.name()
		if r.err != nil {
			return nil
		}
		members = append(members, member)
	}
	return members
}
