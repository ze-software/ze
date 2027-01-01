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

// The first byte of a form says whether the paths after it can be compared with
// an answer of VPP.
const (
	formPresence byte = 1 // only the presence of the route can be judged
	formCompared byte = 2 // every path is of a shape VPP is known to give back
)

// The first byte of each path of a form.
const (
	// pathAttached is a gateway reached through a named interface.
	pathAttached byte = 1
	// pathLookup is a label popped into a numbered IP table.
	pathLookup byte = 2
	// pathOther is every other path. It carries all its fields for the text of a
	// finding, and is not compared.
	pathOther byte = 3
)

// pathFixedSize is the size of the fields every path of a form starts with:
// kind, type, preference, interface, table, number of labels.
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

// added records paths as what VPP holds for key. lookup says that the route is a
// label at the bottom of its stack.
func (r *sentRecord[K]) added(key K, paths []fib_types.FibPath, lookup bool) {
	if r == nil {
		return
	}
	var scratch [128]byte
	form, _ := routeForm(scratch[:0], paths, lookup)
	handle := unique.Make(string(form))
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
// form of its paths, or nil when they cannot be compared. want is the recorded
// form of a route that differs.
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
	if len(got) == 0 {
		return listedFine, ""
	}
	want = route.form.Value()
	if want[0] != formCompared {
		return listedFine, ""
	}
	if want[1:] == string(got[1:]) {
		return listedFine, ""
	}
	return listedDiffers, want
}

// finish calls missing with each recorded route that VPP did not list, and
// returns how many routes were judged. settled is false when too much changed
// during the check to tell. It lets other callers in between chunks.
func (r *sentRecord[K]) finish(missing func(key K, want string)) (judged int, settled bool) {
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
	return judged, !r.disturbed
}

// routeForm appends the form of paths to dst, which MUST be empty. Two routes
// have one form when they have the same paths in any order. readable is false
// when VPP answered with no path, or with one whose next hop is not an IP
// address, so nothing can be said of the paths.
//
// A field is in the form of a compared path only when a live VPP is known to
// give it back as Ze sent it. The weight is never there, and neither is the
// table of a gateway: an attached path does not use it.
func routeForm(dst []byte, paths []fib_types.FibPath, lookup bool) (form []byte, readable bool) {
	dst = append(dst, formPresence)
	if len(paths) == 0 {
		return dst, false
	}
	compared, readable := true, true
	if len(paths) == 1 {
		dst, compared, readable = appendPath(dst, &paths[0], lookup)
	} else {
		parts := make([][]byte, 0, len(paths))
		for i := range paths {
			part, established, legible := appendPath(nil, &paths[i], lookup)
			compared = compared && established
			readable = readable && legible
			parts = append(parts, part)
		}
		slices.SortFunc(parts, bytes.Compare)
		for _, part := range slices.CompactFunc(parts, bytes.Equal) {
			dst = append(dst, part...)
		}
	}
	if compared {
		dst[0] = formCompared
	}
	return dst, readable
}

// appendPath appends one path to dst. established is true when VPP is known to
// give this shape of path back as it was sent. legible is false when its next
// hop is not an IP address.
func appendPath(dst []byte, path *fib_types.FibPath, lookup bool) (out []byte, established, legible bool) {
	gateway, legible := pathGateway(path)
	labels := path.LabelStack[:min(int(path.NLabels), len(path.LabelStack))]
	// VPP reads the single label Implicit NULL as a pop, which is no label.
	if len(labels) == 1 && labels[0].Label == implicitNullLabel {
		labels = nil
	}
	named := hasExplicitInterface(path.SwIfIndex)
	switch {
	case legible && gateway.IsValid() && named:
		dst = append(dst, pathAttached, 0, path.Preference)
		dst = binary.BigEndian.AppendUint32(dst, path.SwIfIndex)
		dst = binary.BigEndian.AppendUint32(dst, 0)
		established = true
	case legible && !gateway.IsValid() && lookup && path.TableID != 0 && len(labels) == 0:
		dst = append(dst, pathLookup, 0, 0)
		dst = binary.BigEndian.AppendUint32(dst, 0)
		dst = binary.BigEndian.AppendUint32(dst, path.TableID)
		established = true
	default:
		dst = append(dst, pathOther, byte(path.Type), path.Preference) //nolint:gosec // VPP's path types are below 256
		dst = binary.BigEndian.AppendUint32(dst, path.SwIfIndex)
		dst = binary.BigEndian.AppendUint32(dst, path.TableID)
	}
	dst = append(dst, byte(len(labels))) //nolint:gosec // at most 16, the size of LabelStack
	for i := range labels {
		dst = binary.BigEndian.AppendUint32(dst, labels[i].Label)
	}
	address := gateway.AsSlice()
	dst = append(dst, byte(len(address))) //nolint:gosec // 0, 4 or 16
	return append(dst, address...), established, legible
}

// pathGateway reads the next hop of a path, invalid when it names none. legible
// is false for a path whose protocol is not IPv4 or IPv6.
func pathGateway(path *fib_types.FibPath) (gateway netip.Addr, legible bool) {
	switch path.Proto {
	case fib_types.FIB_API_PATH_NH_PROTO_IP4:
		gateway = netip.AddrFrom4(path.Nh.Address.GetIP4())
	case fib_types.FIB_API_PATH_NH_PROTO_IP6:
		gateway = netip.AddrFrom16(path.Nh.Address.GetIP6())
	case fib_types.FIB_API_PATH_NH_PROTO_MPLS, fib_types.FIB_API_PATH_NH_PROTO_ETHERNET,
		fib_types.FIB_API_PATH_NH_PROTO_BIER:
		return netip.Addr{}, false
	default:
		// VPP's protocol set is open.
		return netip.Addr{}, false
	}
	if gateway.IsUnspecified() {
		return netip.Addr{}, true
	}
	return gateway, true
}

// formPath is one path read back from a form.
type formPath struct {
	kind       byte
	pathType   fib_types.FibPathType
	preference uint8
	swIfIndex  uint32
	table      uint32
	labels     []uint32
	gateway    netip.Addr
}

// formPaths reads the paths of a form that routeForm built.
func formPaths(form string) []formPath {
	var paths []formPath
	rest := []byte(form[1:])
	for len(rest) > 0 {
		path := formPath{
			kind:       rest[0],
			pathType:   fib_types.FibPathType(rest[1]),
			preference: rest[2],
			swIfIndex:  binary.BigEndian.Uint32(rest[3:7]),
			table:      binary.BigEndian.Uint32(rest[7:11]),
		}
		count := int(rest[11])
		rest = rest[pathFixedSize:]
		for range count {
			path.labels = append(path.labels, binary.BigEndian.Uint32(rest[:4]))
			rest = rest[4:]
		}
		size := int(rest[0])
		if address, ok := netip.AddrFromSlice(rest[1 : 1+size]); ok {
			path.gateway = address
		}
		rest = rest[1+size:]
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
	named := hasExplicitInterface(p.swIfIndex)
	if p.gateway.IsValid() {
		tb.Str("next hop ").Str(p.gateway.String())
		if !named {
			tb.Str(" looked up in table ").Uint32(p.table)
		}
	} else if !named {
		tb.Str("lookup in table ").Uint32(p.table)
	}
	if named {
		if p.gateway.IsValid() {
			tb.Str(", ")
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
