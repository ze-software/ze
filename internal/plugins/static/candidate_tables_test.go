// Design: docs/architecture/static-routes.md -- a route's table resolves against the commit's own routing-table section
//
// The goal is that one commit can add a routing table and a static route inside
// it, even without a top-level `static {}` block. Every participant verifies
// before any applies, so the routing-table plugin has not installed the new
// table when static verifies the route; the route resolves against the
// candidate routing-table section of the same commit.
package static

import (
	"errors"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/routingtable"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const routingTableLNSWithRoute = `{"routing":{"table":{"lns":{"id":"100","static":{"route":{"0.0.0.0/0":{"next":{"hop":{"10.0.0.1":{}}}}}}}}}}` //nolint:lll // JSON test fixture

// TestStaticVerifyResolvesCandidateTable proves R-9: a route inside a
// `routing { table <name> { static { ... } } }` entry the same commit defines
// is accepted and carries that table's ID (even when no top-level `static {}`
// section is delivered), while the installed registry, which knows no table, is
// ignored.
// VALIDATES: spec-plugin-reload-applies-or-refuses R-9 and `routing { table }`
// nested static parsing.
// PREVENTS: a commit adding a table and a route inside it being refused or
// ignored because static read the installed registry or skipped deliveries
// without a top-level `static` section.
// Not parallel: the registry is package state.
func TestStaticVerifyResolvesCandidateTable(t *testing.T) {
	routingtable.SetRegistry(nil)
	t.Cleanup(func() { routingtable.SetRegistry(nil) })
	sections := []sdk.ConfigSection{
		{Root: routingtable.ConfigRoot, Data: routingTableLNSWithRoute},
	}
	routes, found, err := verifyCandidateStatic(sections)
	if err != nil {
		t.Fatalf("verify refused a route in a table the commit defines: %v", err)
	}
	if !found {
		t.Fatal("verify reported no static routes section")
	}
	if len(routes) != 1 {
		t.Fatalf("routes = %+v, want one route in table 100", routes)
	}
	if routes[0].Table != 100 {
		t.Fatalf("routes[0].Table = %d, want 100", routes[0].Table)
	}
	if routes[0].TableName != "lns" {
		t.Fatalf("routes[0].TableName = %q, want %q", routes[0].TableName, "lns")
	}
}

// TestStaticVerifyRefusesNamedTableUnderTopLevelStatic proves that a named
// table placed under top-level `static { table <name> }` is refused with a
// clear operator error pointing to `routing { table <name> { static { ... } } }`,
// even when the installed registry defines that table.
// VALIDATES: retiring `static { table <name> }` for non-default tables.
// PREVENTS: the retired top-level named-table syntax being silently accepted.
func TestStaticVerifyRefusesNamedTableUnderTopLevelStatic(t *testing.T) {
	routingtable.SetRegistry(routingtable.New(map[string]uint32{"lns": 100}))
	t.Cleanup(func() { routingtable.SetRegistry(nil) })
	sections := []sdk.ConfigSection{
		{Root: pluginName, Data: `{"static":{"table":{"lns":{"route":{"0.0.0.0/0":{"next":{"hop":{"10.0.0.1":{}}}}}}}}}`},
		{Root: routingtable.ConfigRoot, Data: `{"routing":{"table":{"lns":{"id":"100"}}}}`},
	}
	_, _, err := verifyCandidateStatic(sections)
	if err == nil {
		t.Fatal("verify accepted non-default table under top-level static, want refusal")
	}
	if _, ok := errors.AsType[*opererr.Error](err); !ok {
		t.Fatalf("error type = %T, want *opererr.Error", err)
	}
	for _, want := range []string{`static table "lns" is not allowed`, `routing { table lns { static {`} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("verify error %q does not carry %q", err, want)
		}
	}
}
