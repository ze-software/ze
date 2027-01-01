package ifacevpp

import (
	"net/netip"
	"testing"

	"go.fd.io/govpp/binapi/fib"
	"go.fd.io/govpp/binapi/ip"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/rtproto"
)

// VALIDATES: a route under the source of fib-vpp, whose number VPP chose when it was
// registered, is answered with the mark that the kernel backend gives the routes of
// fib-kernel. A route of another source keeps its own name.
// PREVENTS: a bare number as the owner of every route Ze selected, which no risk check
// of a commit knows.
func TestVPPRouteLookupMarksSelectedRoute(t *testing.T) {
	const zeSource, otherSource = 27, 31
	mark, named := rtproto.Name(rtproto.FIBKernel)
	if !named {
		t.Fatal("the protocol of fib-kernel has no name")
	}
	for source, want := range map[uint8]string{zeSource: mark, otherSource: "31", 10: "dhcp"} {
		ch := newVRFMockChannel()
		ch.fibSources = []fib.FibSource{{ID: otherSource, Name: "lcp-rt"}, {ID: zeSource, Name: vppFIBSourceName}}
		ch.lookupReply = ip.IPRouteLookupV2Reply{Route: makeIP4Route(t, "203.0.113.0/24", "192.0.2.2", source, 0).Route}
		b := &vppBackendImpl{ch: ch, backendState: &backendState{names: newNameMap()}}
		b.populate.Do(func() {})

		route, err := b.RouteLookup(networkinstance.Ref{}, netip.MustParseAddr("203.0.113.9"))
		if err != nil {
			t.Fatal(err)
		}
		if route["protocol"] != want {
			t.Errorf("source %d: protocol = %v, want %q", source, route["protocol"], want)
		}
	}
}
