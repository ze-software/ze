// Design: docs/architecture/doctor-and-health-checks.md -- fib-p4's runtime doctor check
// Related: doctor_refused.go -- the fib-p4-refused-routes check these tests ask
// Related: table_test.go -- the refusal itself

package fibp4

import (
	"bytes"
	"errors"
	"log/slog"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	testInstanceOne = 1001
	testInstanceTwo = 1002
)

// askRefusedRoutes asks the check the way fib-p4's doctor callback does.
func askRefusedRoutes(t *testing.T, f *fibP4) []rpc.DoctorCheckDiagnostic {
	t.Helper()
	findings, err := answerDoctorCheck(refusedRoutesCheckName, f)
	require.NoError(t, err)
	return findings
}

// testChange is a change of 10.0.0.0/8 in table.
func testChange(action routeaction.Action, table uint32) incomingChange {
	return incomingChange{Action: action, Prefix: netip.MustParsePrefix("10.0.0.0/8"),
		NextHop: netip.MustParseAddr("192.0.2.1"), TableID: table}
}

// TestP4ReportsARefusedRoute announces a route of a network instance, then asks
// the doctor check.
//
// VALIDATES: the refused route gives one error with its code, exact message and
// fix, and the log line carries the same code. A main-table route gives none.
// PREVENTS: a route missing from the switch that only the log mentions.
func TestP4ReportsARefusedRoute(t *testing.T) {
	var logged bytes.Buffer
	previous := logger()
	setLogger(slog.New(slog.NewTextHandler(&logged, nil)))
	t.Cleanup(func() { setLogger(previous) })

	f := newFIBP4(newMockBackend())
	f.processEvent(makeSysribPayload([]incomingChange{testChange(routeaction.Add, testMainTable)}))
	assert.Empty(t, askRefusedRoutes(t, f))
	assert.NotContains(t, logged.String(), "code=")

	f.processEvent(makeSysribPayload([]incomingChange{testChange(routeaction.Add, testInstanceOne)}))
	assert.Equal(t, []rpc.DoctorCheckDiagnostic{{
		Code:     "doctor-fib-p4-route-refused",
		Severity: "error",
		Message: "fib-p4: route 10.0.0.0/8 in route table 1001 was refused, so it is not programmed: " +
			"the P4 switch has one forwarding table and it holds the main table",
		Fix: "set fib kernel, delete fib p4, then commit",
	}}, askRefusedRoutes(t, f))
	assert.Contains(t, logged.String(), "code=doctor-fib-p4-route-refused")
}

// TestP4RefusedRouteClears follows a refused route with a second change.
//
// VALIDATES: the finding goes when the route is withdrawn from its own table.
// PREVENTS: a finding that outlives its route, or one that a route of the same
// prefix in another table clears.
func TestP4RefusedRouteClears(t *testing.T) {
	for name, tc := range map[string]struct {
		second incomingChange
		left   int
	}{
		"withdrawn from its table":     {testChange(routeaction.Withdraw, testInstanceOne), 0},
		"withdrawn from another table": {testChange(routeaction.Withdraw, testInstanceTwo), 1},
		"announced in the main table":  {testChange(routeaction.Add, testMainTable), 1},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFIBP4(newMockBackend())
			f.processEvent(makeSysribPayload([]incomingChange{testChange(routeaction.Add, testInstanceOne)}))
			require.Len(t, askRefusedRoutes(t, f), 1)
			f.processEvent(makeSysribPayload([]incomingChange{tc.second}))
			assert.Len(t, askRefusedRoutes(t, f), tc.left)
		})
	}
}

// TestP4RefusedRoutesAreBounded refuses three routes more than one answer lists,
// in two tables.
//
// VALIDATES: refusedFindingsMax findings in order of table then prefix, and one
// more that counts the rest.
// PREVENTS: an answer as long as a routing table, or one that hides that it was
// cut.
func TestP4RefusedRoutesAreBounded(t *testing.T) {
	const total = refusedFindingsMax + 3
	f := newFIBP4(newMockBackend())
	inTable := map[uint32][]string{}
	for i := range total {
		// The lowest prefix is in the higher table, so the table decides first.
		change := testChange(routeaction.Add, testInstanceTwo-uint32(i%2))
		change.Prefix = netip.PrefixFrom(netip.AddrFrom4([4]byte{10, 0, byte(i), 0}), 24)
		inTable[change.TableID] = append(inTable[change.TableID], change.Prefix.String())
		f.processEvent(makeSysribPayload([]incomingChange{change}))
	}
	want := make([]string, 0, total)
	for _, table := range []uint32{testInstanceOne, testInstanceTwo} {
		for _, prefix := range inTable[table] {
			var tb textbuf.Buffer
			want = append(want, tb.Str("route ").Str(prefix).Str(" in route table ").Uint32(table).Str(" ").String())
		}
	}

	findings := askRefusedRoutes(t, f)
	require.Len(t, findings, refusedFindingsMax+1)
	for i := range refusedFindingsMax {
		assert.Contains(t, findings[i].Message, want[i])
	}
	assert.Equal(t, "fib-p4: 3 more routes outside the main table were refused", findings[refusedFindingsMax].Message)
}

// TestP4RegistrationDeclaresRefusedRoutes reads the Stage 1 registration
// fib-p4's runner sends.
//
// VALIDATES: it declares the check, its runtime phase and its code beside the
// command fib-p4 serves, and a check name it does not declare is refused with a
// command to run.
// PREVENTS: a check that is written and never asked for.
func TestP4RegistrationDeclaresRefusedRoutes(t *testing.T) {
	reg := engineRegistration()
	require.Len(t, reg.DoctorChecks, 1)
	check := reg.DoctorChecks[0]
	assert.Equal(t, "fib-p4-refused-routes", check.Name)
	assert.Equal(t, rpc.DoctorPhaseRuntime, check.Phase)
	assert.Equal(t, []string{"doctor-fib-p4-route-refused"}, check.Codes)
	assert.Equal(t, commandDecls(), reg.Commands)

	_, err := answerDoctorCheck("fib-p4-nope", newFIBP4(newMockBackend()))
	refusal, ok := errors.AsType[*opererr.Error](err)
	require.True(t, ok)
	assert.Contains(t, refusal.Problem(), "fib-p4-nope")
	assert.Equal(t, "ze show doctor", refusal.Fix())
}
