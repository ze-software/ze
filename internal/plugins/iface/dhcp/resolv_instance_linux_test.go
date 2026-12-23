// Design: docs/features/dns-resolver.md -- a server learned in a named network instance

//go:build linux

package ifacedhcp

import (
	"testing"

	"github.com/ze-software/ze/internal/component/config/system"
	"github.com/ze-software/ze/internal/component/iface"
)

// joinInstance puts an interface in the instance red, as a commit does, until the test ends.
func joinInstance(t *testing.T, name string) {
	t.Helper()
	leave, err := iface.SetInstanceForConsumerTest("red", 1001, name)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(leave)
}

// TestServersOfMemberNotLeased learns DHCPv4 and DHCPv6 servers on an interface of a named
// instance, and on one of the default instance beside it.
//
// VALIDATES: spec-vrf-3-linux-instances step 5 -- the router uses no DNS server that was
// learned in an instance.
// PREVENTS: a name lookup of the router sent to a server that only the instance can reach.
// MUTATION: remove the serversOfInstance test of setV4Resolvers, or that of setV6Resolvers,
// and it is red.
func TestServersOfMemberNotLeased(t *testing.T) {
	joinInstance(t, "eth0")
	resolvers := &system.Resolvers{}
	member := &DHCPClient{ifaceName: "eth0", unit: "0", config: dHCPConfig{Resolvers: resolvers}}
	member.setV4Resolvers([]string{resolvV4Server}, system.UntilWithdrawn)
	if records := resolvers.Snapshot().Records; len(records) != 0 {
		t.Errorf("the router uses the DHCPv4 server of an instance: %+v", records)
	}
	member.setV6Resolvers([]string{resolvV6Server}, system.UntilWithdrawn)
	if records := resolvers.Snapshot().Records; len(records) != 0 {
		t.Errorf("the router uses the DHCPv6 server of an instance: %+v", records)
	}

	other := &DHCPClient{ifaceName: "eth1", unit: "0", config: dHCPConfig{Resolvers: resolvers}}
	other.setV4Resolvers([]string{resolvV4Server}, system.UntilWithdrawn)
	other.setV6Resolvers([]string{resolvV6Server}, system.UntilWithdrawn)
	if records := resolvers.Snapshot().Records; len(records) != 2 {
		t.Errorf("records %+v, want both servers of the default instance", records)
	}
}

// TestServersOfMemberWithdrawn learns the servers first and joins the instance after it. The
// client then ends its lease.
//
// VALIDATES: spec-vrf-3-linux-instances step 5 -- a withdrawal passes for a member too.
// PREVENTS: a server of the old lease that the router uses until the next start.
// MUTATION: remove len(servers) > 0 from serversOfInstance, and it is red.
func TestServersOfMemberWithdrawn(t *testing.T) {
	resolvers := &system.Resolvers{}
	c := &DHCPClient{ifaceName: "eth0", unit: "0", config: dHCPConfig{Resolvers: resolvers}}
	c.setV4Resolvers([]string{resolvV4Server}, system.UntilWithdrawn)
	c.setV6Resolvers([]string{resolvV6Server}, system.UntilWithdrawn)
	if records := resolvers.Snapshot().Records; len(records) != 2 {
		t.Fatalf("records %+v before the join, want 2", records)
	}

	joinInstance(t, "eth0")
	c.setV4Resolvers(nil, system.UntilWithdrawn)
	c.setV6Resolvers(nil, system.UntilWithdrawn)
	if records := resolvers.Snapshot().Records; len(records) != 0 {
		t.Errorf("records %+v after the withdrawal, want none", records)
	}
}
