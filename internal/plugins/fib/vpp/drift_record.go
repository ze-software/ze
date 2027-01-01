// Design: docs/architecture/fib/fib-vpp-route-ownership.md -- what Ze records of each route it sent
// Related: drift.go -- the drift check that compares this record with VPP
// Related: routesource.go -- sendRoute records every IP route and labeled push
// Related: mpls.go -- sendLabelRoute records every label route

package fibvpp

import (
	"bytes"
	"encoding/binary"
	"errors"
	"net/netip"
	"slices"
	"sync"
	"unique"

	"go.fd.io/govpp/binapi/fib_types"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// sentMovedMax bounds how many keys may move while one check runs. A check
	// that meets more answers that it cannot tell.
	sentMovedMax = 65536
	// sentWalkChunk is how many entries a check reads before it lets a waiting
	// route go to VPP.
	sentWalkChunk = 4096
	// describedPathsMax bounds the paths one finding names.
	describedPathsMax = 8
)

// pathFixedSize is the size of the fields every path of a form starts with:
// type, protocol, preference, interface, table, size of the gateway.
const pathFixedSize = 12

// sentRoute is what VPP holds of one route, as far as Ze knows: the paths of
// the last add VPP acknowledged.
type sentRoute struct {
	// form is the paths, as routeForm encodes them. Routes with the same paths
	// share one copy of it.
	form unique.Handle[string]
	// seen is the number of the last check that VPP listed the route to.
	seen uint32
	// unsure is true when a later request for the route got no answer, so the
	// paths VPP holds, if any, are unknown. form can be unset then.
	unsure bool
}

// sentRecord holds what VPP acknowledged of this writer's routes, by key. The
// functions that send a request are the only writers, so it follows every add,
// move and delete without the callers' help. mu is a leaf lock, never held
// across a request to VPP. Its zero value is ready, and a nil one records
// nothing. Safe for concurrent use.
type sentRecord[K comparable] struct {
	mu     sync.Mutex
	routes map[K]sentRoute

	// A check is between begin and end while watching is true. moved holds the
	// keys it does not judge: the ones excluded at its start, and every one
	// whose route was sent or claimed since. disturbed is true when more changed
	// than moved can name.
	check     uint32
	watching  bool
	moved     map[K]struct{}
	movedMax  int
	disturbed bool
}

// moving notes that the route of key is about to change. It MUST be called
// before the request is sent, so that a check never judges the new route by the
// old record or the old route by the new one.
func (r *sentRecord[K]) moving(key K) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.watching {
		return
	}
	if len(r.moved) >= r.movedMax {
		r.disturbed = true
		return
	}
	r.moved[key] = struct{}{}
}

// added records paths as what VPP holds for key.
func (r *sentRecord[K]) added(key K, paths []fib_types.FibPath) {
	if r == nil {
		return
	}
	var scratch [128]byte
	handle := unique.Make(string(routeForm(scratch[:0], paths)))
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.routes == nil {
		r.routes = make(map[K]sentRoute)
	}
	r.routes[key] = sentRoute{form: handle}
}

// removed records that VPP holds no route of Ze for key.
func (r *sentRecord[K]) removed(key K) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.routes, key)
}

// failed records err, the error of an add or a removal of key. A refused or an
// unsent request leaves VPP as it was. An unanswered one leaves it unknown. A
// removal from a table VPP does not hold leaves nothing.
func (r *sentRecord[K]) failed(key K, isAdd bool, err error) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if !isAdd {
		if isNoSuchFIB(err) {
			delete(r.routes, key)
			return
		}
	}
	if !errors.Is(err, errVPPMutationUncertain) {
		return
	}
	if r.routes == nil {
		r.routes = make(map[K]sentRoute)
	}
	route := r.routes[key]
	route.unsure = true
	r.routes[key] = route
}

// forget drops every route that gone accepts, because its table leaves VPP.
func (r *sentRecord[K]) forget(gone func(K) bool) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.watching {
		// VPP can have listed routes of the table that the check did not read yet.
		r.disturbed = true
	}
	for key := range r.routes {
		if gone(key) {
			delete(r.routes, key)
		}
	}
}

// begin starts a check that does not judge the keys of excluded. The caller MUST
// hold the writer's lock, so that no request is half done, MUST run one check at
// a time, and MUST call end after it.
func (r *sentRecord[K]) begin(excluded []K) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.check++
	r.watching = true
	r.disturbed = false
	r.moved = make(map[K]struct{}, len(excluded))
	for _, key := range excluded {
		r.moved[key] = struct{}{}
	}
	r.movedMax = len(r.moved) + sentMovedMax
}

// end stops the check that begin started. It MUST be called after begin.
func (r *sentRecord[K]) end() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.watching = false
	r.moved = nil
}

// listedVerdict is what the record says of a route VPP listed.
type listedVerdict uint8

const (
	listedUnspecified listedVerdict = iota
	// listedFine is a route with nothing to report: it is as recorded, or this
	// check does not judge it.
	listedFine
	// listedUnknown is a route Ze did not send.
	listedUnknown
	// listedDiffers is a route with other paths than Ze sent.
	listedDiffers
)

// listed judges one route VPP listed, and notes that VPP holds it. got is the
// form of its paths. want is the recorded form of a route that differs.
func (r *sentRecord[K]) listed(key K, got []byte) (verdict listedVerdict, want string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, moved := r.moved[key]; moved {
		return listedFine, ""
	}
	route, sent := r.routes[key]
	if !sent {
		return listedUnknown, ""
	}
	route.seen = r.check
	r.routes[key] = route
	if route.unsure {
		return listedFine, ""
	}
	want = route.form.Value()
	if want == string(got) {
		return listedFine, ""
	}
	return listedDiffers, want
}

// finish calls missing with each recorded route that VPP did not list, and
// returns how many routes were judged, the missing ones among them. It lets
// other callers in between chunks.
func (r *sentRecord[K]) finish(missing func(key K, want string)) (judged int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	read := 0
	for key, route := range r.routes {
		read++
		if read%sentWalkChunk == 0 {
			r.mu.Unlock()
			r.mu.Lock()
		}
		if _, moved := r.moved[key]; moved {
			continue
		}
		if route.unsure {
			continue
		}
		judged++
		if route.seen != r.check {
			missing(key, route.form.Value())
		}
	}
	return judged
}

// movedSince reports whether the route of key changed since begin.
func (r *sentRecord[K]) movedSince(key K) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, moved := r.moved[key]
	return moved
}

// settled is false when more changed since begin than the record can name, so
// that the check cannot tell. It MUST be asked after everything else of a check.
func (r *sentRecord[K]) settled() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return !r.disturbed
}

// routeForm appends the form of paths to dst, which MUST be empty. Two routes
// have one form when they have the same paths in any order.
//
// A field is in the form only when a live VPP gives it back as Ze sent it
// (TestVPPDriftDeployment). Left out are the weight, whether a label is uniform,
// which VPP never gives back, and the table of a path with an interface, which
// VPP does not use. The form of a route without paths is empty.
func routeForm(dst []byte, paths []fib_types.FibPath) []byte {
	if len(paths) == 1 {
		return appendPath(dst, &paths[0])
	}
	parts := make([][]byte, 0, len(paths))
	for i := range paths {
		parts = append(parts, appendPath(nil, &paths[i]))
	}
	slices.SortFunc(parts, bytes.Compare)
	for _, part := range slices.CompactFunc(parts, bytes.Equal) {
		dst = append(dst, part...)
	}
	return dst
}

// appendPath appends one path to dst.
func appendPath(dst []byte, path *fib_types.FibPath) []byte {
	if isDiscard(path.Type) {
		// VPP gives the interface of a discard back as none, where Ze sends 0. Its
		// protocol does not follow the prefix, and no other field means anything.
		dst = append(dst, byte(path.Type), 0, 0) //nolint:gosec // VPP's path types are below 256
		dst = binary.BigEndian.AppendUint32(dst, noInterface)
		dst = binary.BigEndian.AppendUint32(dst, 0)
		return append(dst, 0, 0) // no gateway and no label
	}
	table := path.TableID
	if path.SwIfIndex != noInterface {
		table = 0
	}
	dst = append(dst, byte(path.Type), byte(path.Proto), path.Preference) //nolint:gosec // both are below 256
	dst = binary.BigEndian.AppendUint32(dst, path.SwIfIndex)
	dst = binary.BigEndian.AppendUint32(dst, table)
	gateway := pathGateway(path).AsSlice()
	dst = append(dst, byte(len(gateway))) //nolint:gosec // 0, 4 or 16
	dst = append(dst, gateway...)
	labels := path.LabelStack[:min(int(path.NLabels), len(path.LabelStack))]
	// The single label Implicit NULL is a pop, which is no label. VPP gives it
	// back for a pop toward a gateway, and no label for one without.
	if len(labels) == 1 && labels[0].Label == implicitNullLabel {
		labels = nil
	}
	dst = append(dst, byte(len(labels))) //nolint:gosec // at most 16, the size of LabelStack
	for i := range labels {
		dst = binary.BigEndian.AppendUint32(dst, labels[i].Label)
	}
	return dst
}

// isDiscard reports whether a path of pathType drops what it gets.
func isDiscard(pathType fib_types.FibPathType) bool {
	return dropsTraffic([]fib_types.FibPath{{Type: pathType}})
}

// pathGateway reads the next hop of a path, invalid when it names none. A path
// whose protocol is not IPv4 or IPv6 names none: it is a lookup of another kind.
func pathGateway(path *fib_types.FibPath) netip.Addr {
	var gateway netip.Addr
	switch path.Proto {
	case fib_types.FIB_API_PATH_NH_PROTO_IP4:
		gateway = netip.AddrFrom4(path.Nh.Address.GetIP4())
	case fib_types.FIB_API_PATH_NH_PROTO_IP6:
		gateway = netip.AddrFrom16(path.Nh.Address.GetIP6())
	case fib_types.FIB_API_PATH_NH_PROTO_MPLS, fib_types.FIB_API_PATH_NH_PROTO_ETHERNET,
		fib_types.FIB_API_PATH_NH_PROTO_BIER:
		return netip.Addr{}
	default:
		// VPP's protocol set is open. The protocol itself is in the form.
		return netip.Addr{}
	}
	if gateway.IsUnspecified() {
		return netip.Addr{}
	}
	return gateway
}

// formPath is one path read back from a form.
type formPath struct {
	pathType   fib_types.FibPathType
	proto      fib_types.FibPathNhProto
	preference uint8
	swIfIndex  uint32
	table      uint32
	gateway    netip.Addr
	labels     []uint32
}

// formPaths reads the paths of a form that routeForm built.
func formPaths(form string) []formPath {
	var paths []formPath
	rest := []byte(form)
	for len(rest) > 0 {
		path := formPath{
			pathType:   fib_types.FibPathType(rest[0]),
			proto:      fib_types.FibPathNhProto(rest[1]),
			preference: rest[2],
			swIfIndex:  binary.BigEndian.Uint32(rest[3:7]),
			table:      binary.BigEndian.Uint32(rest[7:11]),
		}
		size := int(rest[11])
		rest = rest[pathFixedSize:]
		if address, ok := netip.AddrFromSlice(rest[:size]); ok {
			path.gateway = address
		}
		count := int(rest[size])
		rest = rest[size+1:]
		for range count {
			path.labels = append(path.labels, binary.BigEndian.Uint32(rest[:4]))
			rest = rest[4:]
		}
		paths = append(paths, path)
	}
	return paths
}

// describeForm writes a form in words: next hop, interface and labels of each
// path. names holds the name of each interface VPP listed.
func describeForm(form string, names map[uint32]string) string {
	paths := formPaths(form)
	if len(paths) == 0 {
		return "no path"
	}
	shown := min(len(paths), describedPathsMax)
	var tb textbuf.Buffer
	for i := range paths[:shown] {
		if i > 0 {
			tb.Str("; ")
		}
		paths[i].describe(&tb, names)
	}
	if more := len(paths) - shown; more > 0 {
		tb.Str("; and ").Int(int64(more)).Str(" more paths")
	}
	return tb.String()
}

func (p *formPath) describe(tb *textbuf.Buffer, names map[uint32]string) {
	if p.preference != fibPathPreferencePrimary {
		tb.Str("backup ")
	}
	switch p.pathType {
	case fib_types.FIB_API_PATH_TYPE_DROP:
		tb.Str("blackhole")
		return
	case fib_types.FIB_API_PATH_TYPE_ICMP_UNREACH:
		tb.Str("unreachable")
		return
	case fib_types.FIB_API_PATH_TYPE_ICMP_PROHIBIT:
		tb.Str("prohibit")
		return
	case fib_types.FIB_API_PATH_TYPE_NORMAL, fib_types.FIB_API_PATH_TYPE_LOCAL,
		fib_types.FIB_API_PATH_TYPE_UDP_ENCAP, fib_types.FIB_API_PATH_TYPE_BIER_IMP,
		fib_types.FIB_API_PATH_TYPE_SOURCE_LOOKUP, fib_types.FIB_API_PATH_TYPE_DVR,
		fib_types.FIB_API_PATH_TYPE_INTERFACE_RX, fib_types.FIB_API_PATH_TYPE_CLASSIFY:
	default:
		// VPP's path types are open. The fields below say what is known of one.
	}
	if p.pathType != fib_types.FIB_API_PATH_TYPE_NORMAL {
		// Ze sends none of these, so the type is part of the difference.
		tb.Str("VPP path type ").Uint32(uint32(p.pathType)).Str(", ")
	}
	named := p.swIfIndex != noInterface
	if p.gateway.IsValid() {
		tb.Str("next hop ").Str(p.gateway.String())
		if !named {
			tb.Str(" looked up in table ").Uint32(p.table)
		}
	} else if !named {
		tb.Str("lookup in ")
		p.describeProto(tb)
		tb.Str("table ").Uint32(p.table)
	}
	if named {
		if p.gateway.IsValid() {
			tb.Str(", ")
		} else {
			p.describeProto(tb)
		}
		tb.Str("interface ")
		if name := names[p.swIfIndex]; name == "" {
			tb.Str("index ").Uint32(p.swIfIndex)
		} else {
			tb.Str(name)
		}
	}
	if len(p.labels) == 0 {
		return
	}
	tb.Str(", labels")
	for _, label := range p.labels {
		tb.Byte(' ').Uint32(label)
	}
}

// describeProto names the protocol of a path without a gateway, apart from IPv4,
// so that two paths that differ in it alone do not read the same.
func (p *formPath) describeProto(tb *textbuf.Buffer) {
	switch p.proto {
	case fib_types.FIB_API_PATH_NH_PROTO_IP4:
	case fib_types.FIB_API_PATH_NH_PROTO_IP6:
		tb.Str("IPv6 ")
	case fib_types.FIB_API_PATH_NH_PROTO_MPLS:
		tb.Str("MPLS ")
	case fib_types.FIB_API_PATH_NH_PROTO_ETHERNET:
		tb.Str("Ethernet ")
	case fib_types.FIB_API_PATH_NH_PROTO_BIER:
		tb.Str("BIER ")
	default:
		// VPP's protocol set is open.
		tb.Str("protocol ").Uint32(uint32(p.proto)).Byte(' ')
	}
}
