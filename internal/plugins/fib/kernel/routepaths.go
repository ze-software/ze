// Design: docs/architecture/mpls/mpls-kernel.md -- the label stack of a push in the drift check
// Related: drift.go -- compareRoute, which compares the two forms
// Related: backend_linux.go -- listedForwarding, the form of a route the kernel lists
// Related: nexthop_object_linux.go -- nexthopForwarding, the form of a route that uses a nexthop object
// Related: nexthop_linux.go -- buildRichRoute and buildRouteEncap, which wantedForwarding follows
//
// The drift check compares where a route sends its packets as one text: the
// gateway of each path and the labels pushed on it, such as
// "192.0.2.1 push 16001/24001". The side that asked and the side that lists build
// the text with the same functions, so it is both the comparison and what a
// finding shows. The weight and the device of a path are not in it.
package fibkernel

import (
	"net/netip"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	pathSeparator = "; "
	// pathWithoutGateway names a path that leaves by a device, in a route of
	// several paths. Alone, such a path has the empty text.
	pathWithoutGateway = "no gateway"
)

// pathForwarding is the text of one path. It is empty for a path with neither a
// gateway nor a label.
func pathForwarding(gateway netip.Addr, labels []uint32) string {
	var tb textbuf.Buffer
	if gateway.IsValid() {
		tb.Str(gateway.Unmap().WithZone("").String())
	}
	for i, label := range labels {
		switch {
		case i > 0:
			tb.Byte('/')
		case gateway.IsValid():
			tb.Str(" push ")
		default:
			tb.Str("push ")
		}
		tb.Uint32(label)
	}
	return tb.String()
}

// joinPathForwarding is the text of a route with these paths, in any order. It
// reuses the slice. Equal paths count once, because Ze merges the equal members of
// a group and adds their weights.
func joinPathForwarding(paths []string) string {
	slices.Sort(paths)
	paths = slices.Compact(paths)
	if len(paths) > 1 && paths[0] == "" {
		paths[0] = pathWithoutGateway
	}
	return strings.Join(paths, pathSeparator)
}

// forwarding is the text of a route the kernel lists.
func (r *installedRoute) forwarding() string {
	if r.paths != "" {
		return r.paths
	}
	return r.nextHop
}

// wantedForwarding is the text of the route Ze asked the kernel for. A discard
// route names no path, a Service SID takes the place of the labels (RFC 9252
// Section 5), and a fast-reroute backup is never sent, so none of them is in it.
func wantedForwarding(change *incomingChange) string {
	if change.RouteType.Discards() {
		return ""
	}
	srv6 := change.SRv6SID.Is6()
	pushed := func(labels []uint32) []uint32 {
		if srv6 {
			return nil
		}
		return labels
	}
	if len(change.ECMPPaths) == 0 {
		return pathForwarding(change.NextHop, pushed(change.Labels))
	}
	paths := make([]string, 0, len(change.ECMPPaths)+1)
	if namesATarget(change.NextHop, change.Interface, change.NextHopTableID) {
		paths = append(paths, pathForwarding(change.NextHop, pushed(change.Labels)))
	}
	for i := range change.ECMPPaths {
		path := &change.ECMPPaths[i]
		paths = append(paths, pathForwarding(path.NextHop, pushed(path.Labels)))
	}
	return joinPathForwarding(paths)
}
