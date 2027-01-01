// Design: docs/architecture/fib/fib-vpp-route-ownership.md -- one label stack for each next hop of a route
// Related: routesource.go -- oneStackPerNextHop, which sendRoute applies to every IP route

package fibvpp

import (
	"bytes"
	"fmt"
	"log/slog"
	"net/netip"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/iface"
	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
)

const (
	stackFirstHop  = "192.0.2.1"
	stackSecondHop = "192.0.2.2"
)

func stackMember(nextHop string, labels ...uint32) sysribevents.ECMPPath {
	return sysribevents.ECMPPath{NextHop: netip.MustParseAddr(nextHop), Labels: labels}
}

// TestFibVPPOneLabelStackPerNextHop reads the paths of the request VPP gets.
//
// VALIDATES: of several paths of a labeled route to one next hop, only the first
// primary one is sent. Other next hops and routes without labels are sent as they
// were given.
// PREVENTS: flows that leave without a label. VPP keeps one stack for each next hop
// and forwards every other path to it as plain IP.
// Red when: sendRoute stops calling oneStackPerNextHop, or that one ignores the
// gateway, interface, table or labels of a path, or lets a backup decide.
func TestFibVPPOneLabelStackPerNextHop(t *testing.T) {
	require.NoError(t, registerTableIface())
	require.NoError(t, iface.LoadBackend("vpp"))
	t.Cleanup(func() { assert.NoError(t, iface.CloseBackend()) })

	onDevice := stackMember(stackFirstHop, 410)
	onDevice.Interface = testDevice
	inInstance := stackMember(stackFirstHop, 410)
	inInstance.NextHopTableID = testInstanceOne

	for _, tc := range []struct {
		name    string
		labels  []uint32 // of the first path, which goes to stackFirstHop
		members []sysribevents.ECMPPath
		backup  []sysribevents.ECMPPath
		want    []string
	}{
		{"two stacks for one gateway", []uint32{420, 520}, []sysribevents.ECMPPath{stackMember(stackFirstHop, 410, 510)}, nil,
			[]string{"192.0.2.1 [420 520] pref 0"}},
		{"the same beside another gateway", []uint32{420}, []sysribevents.ECMPPath{
			stackMember(stackFirstHop, 410), stackMember(stackSecondHop, 430), stackMember(stackSecondHop, 440)}, nil,
			[]string{"192.0.2.1 [420] pref 0", "192.0.2.2 [430] pref 0"}},
		{"labels in another order", []uint32{420, 520}, []sysribevents.ECMPPath{stackMember(stackFirstHop, 520, 420)}, nil,
			[]string{"192.0.2.1 [420 520] pref 0"}},
		{"labeled before unlabeled", []uint32{420}, []sysribevents.ECMPPath{stackMember(stackFirstHop)}, nil,
			[]string{"192.0.2.1 [420] pref 0"}},
		{"unlabeled before labeled", nil, []sysribevents.ECMPPath{stackMember(stackFirstHop, 410)}, nil,
			[]string{"192.0.2.1 [] pref 0"}},
		{"backup through the gateway of its primary", []uint32{420}, nil,
			[]sysribevents.ECMPPath{stackMember(stackFirstHop, 410, 420)}, []string{"192.0.2.1 [420] pref 0"}},
		{"two backup stacks for one gateway", []uint32{420}, nil,
			[]sysribevents.ECMPPath{stackMember(stackSecondHop, 410), stackMember(stackSecondHop, 430)},
			[]string{"192.0.2.1 [420] pref 0", "192.0.2.2 [410] pref 1"}},
		{"distinct gateways", []uint32{420}, []sysribevents.ECMPPath{stackMember(stackSecondHop, 410)},
			[]sysribevents.ECMPPath{stackMember("192.0.2.3", 430)},
			[]string{"192.0.2.1 [420] pref 0", "192.0.2.2 [410] pref 0", "192.0.2.3 [430] pref 1"}},
		{"one gateway through an interface and without", []uint32{420}, []sysribevents.ECMPPath{onDevice}, nil,
			[]string{"192.0.2.1 [420] pref 0", "192.0.2.1 [410] pref 0"}},
		{"one gateway in two tables", []uint32{420}, []sysribevents.ECMPPath{inInstance}, nil,
			[]string{"192.0.2.1 [420] pref 0", "192.0.2.1 [410] pref 0"}},
		{"equal stacks", []uint32{420}, []sysribevents.ECMPPath{stackMember(stackFirstHop, 420)}, nil,
			[]string{"192.0.2.1 [420] pref 0"}},
		{"no labels", nil, []sysribevents.ECMPPath{stackMember(stackFirstHop)}, nil,
			[]string{"192.0.2.1 [] pref 0", "192.0.2.1 [] pref 0"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ch := &testChannel{}
			f := newTableWriter(ch, 0)
			f.processEvent(makeBatch(incomingChange{TableID: testMainTable, Action: routeaction.Add,
				Prefix: netip.MustParsePrefix("10.0.0.0/24"), NextHop: netip.MustParseAddr(stackFirstHop),
				Labels: tc.labels, ECMPPaths: tc.members, Backup: tc.backup}))
			requests := ipRouteRequests(ch, 0)
			require.Len(t, requests, 1)
			route := requests[0].Route
			assert.Equal(t, int(route.NPaths), len(route.Paths))
			sent := make([]string, 0, len(route.Paths))
			for i := range route.Paths {
				path := &route.Paths[i]
				sent = append(sent, fmt.Sprintf("%s %v pref %d", pathGateway(path), pathLabels(*path), path.Preference))
			}
			assert.Equal(t, tc.want, sent)
		})
	}
}

// TestFibVPPLeftOutStackLoggedOnce sends two routes that each lose a path.
//
// VALIDATES: the log says once that a path is left out, and which route was first.
// PREVENTS: one line for each route of a full VPN table.
// Red when: sendRoute logs each time, or never.
func TestFibVPPLeftOutStackLoggedOnce(t *testing.T) {
	var out bytes.Buffer
	previous := logger()
	setFibVPPLogger(slog.New(slog.NewTextHandler(&out, nil)))
	t.Cleanup(func() { setFibVPPLogger(previous) })

	f := newTableWriter(&testChannel{}, 0)
	for _, prefix := range []string{"10.0.0.0/24", "10.0.1.0/24"} {
		f.processEvent(makeBatch(incomingChange{TableID: testMainTable, Action: routeaction.Add,
			Prefix: netip.MustParsePrefix(prefix), NextHop: netip.MustParseAddr(stackFirstHop),
			Labels: []uint32{420}, ECMPPaths: []sysribevents.ECMPPath{stackMember(stackFirstHop, 410)}}))
	}
	assert.Equal(t, 1, strings.Count(out.String(), "one label stack for each next hop"), out.String())
	assert.Contains(t, out.String(), "prefix=10.0.0.0/24")
}
