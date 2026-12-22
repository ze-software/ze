// Design: docs/architecture/fib/fib-vpp-route-ownership.md -- the route tables fib-vpp has a VPP table for
// Related: doctor_refused.go -- the fib-vpp-refused-routes check these tests ask
// Related: tables_test.go -- the refusal itself

package fibvpp

import (
	"errors"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/privilege"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// testRestartFix is the restart remedy of a ze that runs under ze.service.
const testRestartFix = "sudo systemctl restart ze"

// askRefusedRoutes asks the check the way fib-vpp's doctor callback does.
func askRefusedRoutes(t *testing.T, f *fibVPP) []rpc.DoctorCheckDiagnostic {
	t.Helper()
	findings, err := answerDoctorCheck(refusedRoutesCheckName, f, nil)
	require.NoError(t, err)
	return findings
}

// testChange announces 10.0.0.0/8 from BGP in the main table.
func testChange() incomingChange {
	return incomingChange{Action: routeaction.Add, Prefix: netip.MustParsePrefix("10.0.0.0/8"),
		NextHop: netip.MustParseAddr("192.0.2.1"), Protocol: "bgp", TableID: testMainTable}
}

// TestFibVPPReportsARefusedRoute sends the three shapes the table mapping
// refuses, then asks the doctor check.
//
// VALIDATES: a route refused for its own table, for the table of its next hop or
// for the one of an equal-cost member gives one error with its code, its exact
// message and the restart. An accepted route and an absent writer give none.
// PREVENTS: a route missing from VPP that only the log mentions.
func TestFibVPPReportsARefusedRoute(t *testing.T) {
	t.Cleanup(privilege.SetServiceMembershipForTest(privilege.MembershipZeService, nil))
	route, nextHop, member := testChange(), testChange(), testChange()
	route.TableID = 10
	nextHop.NextHopTableID = 2000
	member.ECMPPaths = []sysribevents.ECMPPath{{NextHop: member.NextHop, NextHopTableID: 999}}
	for name, tc := range map[string]struct {
		change  incomingChange
		message string
	}{
		"route": {route, "fib-vpp: route 10.0.0.0/8 in route table 10 from bgp was refused " +
			"(route table 10 is not a table a route can name), so fib-vpp did not program it"},
		"next hop": {nextHop, "fib-vpp: route 10.0.0.0/8 in route table 254 from bgp was refused " +
			"(next hop: route table 2000 is not a table a route can name), so fib-vpp did not program it"},
		"member": {member, "fib-vpp: route 10.0.0.0/8 in route table 254 from bgp was refused " +
			"(next hop: route table 999 is not a table a route can name), so fib-vpp did not program it"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newTableWriter(&testChannel{}, 7)
			f.processEvent(makeBatch(tc.change))
			assert.Equal(t, []rpc.DoctorCheckDiagnostic{{
				Code: codeRouteRefused, Severity: "error", Message: tc.message, Fix: testRestartFix,
			}}, askRefusedRoutes(t, f))
		})
	}

	f := newTableWriter(&testChannel{}, 7)
	f.processEvent(makeBatch(testChange()))
	require.Len(t, f.installed, 1)
	assert.Empty(t, askRefusedRoutes(t, f), "an accepted route is no finding")
	assert.Empty(t, askRefusedRoutes(t, nil), "no writer refused no route")
}

// TestFibVPPRefusedRouteClears follows a refused route with a second change.
//
// VALIDATES: a finding goes when its route is withdrawn or announced with tables
// that map. A route that named no table is not the main table's: a change of one
// leaves the finding of the other.
// PREVENTS: a finding that outlives its cause, or one that a route of the same
// prefix in another table, or an unknown action, clears.
func TestFibVPPRefusedRouteClears(t *testing.T) {
	refusedTable, refusedNextHop, unnamed := testChange(), testChange(), testChange()
	refusedTable.TableID = 10
	refusedNextHop.NextHopTableID = 2000
	unnamed.TableID = 0
	withdrawn, instance, unknown, unnamedWithdrawn := refusedTable, testChange(), refusedTable, unnamed
	withdrawn.Action = routeaction.Withdraw
	instance.TableID = testInstanceOne
	unknown.Action = routeaction.Unspecified
	unnamedWithdrawn.Action = routeaction.Withdraw
	for name, tc := range map[string]struct {
		first, second incomingChange
		left          int
	}{
		"withdrawn from its table":        {refusedTable, withdrawn, 0},
		"announced with a valid next hop": {refusedNextHop, testChange(), 0},
		"named no table, then 254":        {unnamed, testChange(), 1},
		"named no table, then withdrawn":  {unnamed, unnamedWithdrawn, 0},
		"254, then withdrawn from none":   {refusedNextHop, unnamedWithdrawn, 1},
		"accepted in another table":       {refusedTable, instance, 1},
		"unknown action":                  {refusedTable, unknown, 1},
	} {
		t.Run(name, func(t *testing.T) {
			f := newTableWriter(&testChannel{}, 7)
			f.processEvent(makeBatch(tc.first))
			require.Len(t, askRefusedRoutes(t, f), 1)
			f.processEvent(makeBatch(tc.second))
			assert.Len(t, askRefusedRoutes(t, f), tc.left)
		})
	}

	f := newTableWriter(&testChannel{}, 7)
	f.processEvent(makeBatch(unknown))
	assert.Empty(t, askRefusedRoutes(t, f), "an unknown action announces no route")
}

// TestFibVPPRefusedRouteNamesTheVersionVPPHolds updates an accepted route with a
// next hop in a table no route can name.
//
// VALIDATES: the finding says that VPP keeps the earlier version, which the
// writer still owns.
// PREVENTS: a finding that says the prefix is not programmed while VPP forwards
// it by the old next hop.
func TestFibVPPRefusedRouteNamesTheVersionVPPHolds(t *testing.T) {
	f := newTableWriter(&testChannel{}, 7)
	change := testChange()
	f.processEvent(makeBatch(change))
	change.Action, change.NextHopTableID = routeaction.Update, 2000
	f.processEvent(makeBatch(change))

	findings := askRefusedRoutes(t, f)
	require.Len(t, findings, 1)
	assert.Equal(t, "fib-vpp: route 10.0.0.0/8 in route table 254 from bgp was refused (next hop: route table 2000 "+
		"is not a table a route can name), so VPP keeps the earlier version of the route", findings[0].Message)
	assert.Contains(t, f.installed, srv6RouteKey{prefix: change.Prefix, table: 7})
}

// TestFibVPPRefusedRoutesAreBounded refuses three routes more than one answer
// lists, in two tables.
//
// VALIDATES: labelFindingsMax findings in order of table then prefix, and one
// more that counts the rest.
// PREVENTS: an answer as long as a routing table, or one that hides that it was
// cut.
func TestFibVPPRefusedRoutesAreBounded(t *testing.T) {
	const total = labelFindingsMax + 3
	f := newTableWriter(&testChannel{}, 7)
	inTable := map[uint32][]string{}
	for i := range total {
		change := testChange()
		change.Prefix = netip.PrefixFrom(netip.AddrFrom4([4]byte{10, 0, byte(i), 0}), 24)
		// The lowest prefix is in the higher table, so the table decides first.
		change.TableID = 11 - uint32(i%2)
		inTable[change.TableID] = append(inTable[change.TableID], change.Prefix.String())
		f.processEvent(makeBatch(change))
	}
	want := make([]string, 0, total)
	for _, table := range []uint32{10, 11} {
		for _, prefix := range inTable[table] {
			var tb textbuf.Buffer
			want = append(want, tb.Str("route ").Str(prefix).Str(" in route table ").Uint32(table).Str(" ").String())
		}
	}

	findings := askRefusedRoutes(t, f)
	require.Len(t, findings, labelFindingsMax+1)
	for i := range labelFindingsMax {
		assert.Contains(t, findings[i].Message, want[i])
	}
	assert.Equal(t, "fib-vpp: 3 more routes were refused because of the table they name",
		findings[labelFindingsMax].Message)
}

// TestFibVPPChangeErrors applies changes the writer cannot carry out, on the IP,
// labeled and SRv6 paths.
//
// VALIDATES: an unknown action, a missing backend, a missing store and a
// backend's refusal each reach the caller as their own error, and a change VPP
// took gives none.
// PREVENTS: a caller that cannot tell why VPP does not hold a route.
func TestFibVPPChangeErrors(t *testing.T) {
	refused, noStore := errors.New("VPP refused"), errors.New("no store")
	changeOf := func(action routeaction.Action, edit func(*incomingChange)) *vppChange {
		c := &vppChange{incomingChange: testChange(), routeTable: testMainTable}
		c.Action, c.TableID = action, 0
		edit(&c.incomingChange)
		return c
	}
	plain := func(*incomingChange) {}
	labeled := func(c *incomingChange) { c.Labels = []uint32{300} }
	service := func(c *incomingChange) { c.SRv6SID = netip.MustParseAddr("2001:db8::1") }
	writer := func(err error) *fibVPP {
		f := newFibVPP(&mockBackend{err: err})
		f.mplsBackend = &mockMPLSBackend{err: err}
		f.srv6Backend = &mockSRv6Backend{err: err}
		return f
	}

	for name, edit := range map[string]func(*incomingChange){"plain": plain, "labeled": labeled, "SRv6": service} {
		t.Run(name, func(t *testing.T) {
			require.ErrorIs(t, writer(nil).applyChange(changeOf(routeaction.Unspecified, edit), nil), errActionUnknown)
			require.ErrorIs(t, writer(refused).applyChange(changeOf(routeaction.Add, edit), nil), refused)
			require.NoError(t, writer(nil).applyChange(changeOf(routeaction.Add, edit), nil))
		})
	}

	bare := newFibVPP(&mockBackend{})
	require.ErrorIs(t, bare.processMPLSChange(changeOf(routeaction.Add, labeled)), errNoMPLSBackend)
	require.ErrorIs(t, bare.processSRv6Change(changeOf(routeaction.Add, service)), errNoSRv6Backend)
	require.ErrorIs(t, bare.applyChange(changeOf(routeaction.Add, service), noStore), noStore)
	require.ErrorIs(t, bare.applyChange(changeOf(routeaction.Unspecified, service), noStore), errActionUnknown)
}

// TestFibVPPUnknownCommand reads the answer to a command fib-vpp does not serve.
//
// VALIDATES: the answer is an operator error that names the command, why it
// failed and the command to run.
// PREVENTS: a refusal that leaves the operator with no next step.
func TestFibVPPUnknownCommand(t *testing.T) {
	refusal, ok := errors.AsType[*opererr.Error](unknownCommand("show fib nope"))
	require.True(t, ok)
	assert.Contains(t, refusal.Problem(), "show fib nope")
	assert.NotEmpty(t, refusal.Why())
	assert.Equal(t, "ze show fib vpp", refusal.Fix())
}
