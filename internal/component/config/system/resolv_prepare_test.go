// Design: docs/features/dns-resolver.md -- startup preparation publishes configured servers without touching resolv.conf
// Related: resolv.go -- Resolvers.Prepare and Resolvers.Configure

package system

import (
	"errors"
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/core/dnssource"
)

// TestPreparePublishesConfiguredServersWithoutTouchingResolvConf verifies that
// Prepare publishes configured name-servers to in-memory watchers, refuses a
// zero dns-source list without changing the current selection, and never reads
// any host resolv.conf on any platform.
//
// VALIDATES: plan/records/ruling-appliance-no-resolv-conf.md -- startup
// preparation publishes configured servers in memory without touching
// resolv.conf, and zero list is refused.
// PREVENTS: startup Prepare reading resolv.conf or corrupting selection on a
// zero list.
func TestPreparePublishesConfiguredServersWithoutTouchingResolvConf(t *testing.T) {
	var r Resolvers
	var seen []string
	stop := r.Watch(func(s *dnssource.Snapshot) { seen = serverTexts(s.Router.Servers) })
	defer stop()

	want := []string{"198.51.100.53"}
	wantEntries := []NameServer{{Address: "198.51.100.53", SourceAddress: "auto"}}
	if err := r.Prepare(wantEntries, routerDefault); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(seen, want) {
		t.Fatalf("startup watcher saw %v, want %v", seen, want)
	}
	if len(r.Snapshot().Records) != 0 {
		t.Fatalf("records after Prepare with no leases = %+v, want none", r.Snapshot().Records)
	}
	if err := r.Prepare([]NameServer{{Address: "192.0.2.1", SourceAddress: "auto"}}, dnssource.List{}); !errors.Is(err, errNoRouterList) {
		t.Fatalf("invalid startup source returned %v, want %v", err, errNoRouterList)
	}
	if !slices.Equal(seen, want) || !slices.Equal(r.Servers(), want) {
		t.Fatalf("refused startup changed selection: watcher %v, servers %v", seen, r.Servers())
	}
	if err := r.Configure("", nil, routerDefault); err != nil {
		t.Fatal(err)
	}
	if len(r.Servers()) != 0 {
		t.Fatalf("servers after Configure with no static servers or leases = %v, want none", r.Servers())
	}
	if len(r.Snapshot().Records) != 0 {
		t.Fatalf("records after Configure with no leases = %+v, want none", r.Snapshot().Records)
	}
}
