package iface

import (
	"errors"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

// lockoutBackend answers the two reads of the lockout check and counts them.
type lockoutBackend struct {
	*fakeBackend
	routes   map[string]map[string]any // address to the answer of RouteLookup
	listings int
	lookups  int
}

func (b *lockoutBackend) ListInterfaces() ([]InterfaceInfo, error) {
	b.listings++
	return b.fakeBackend.ListInterfaces()
}

func (b *lockoutBackend) RouteLookup(_ networkinstance.Ref, dest netip.Addr) (map[string]any, error) {
	b.lookups++
	route, known := b.routes[dest.String()]
	if !known {
		return nil, errors.New("route lookup: network is unreachable")
	}
	return route, nil
}

// loadLockoutBackend loads a router with the cards eth0 and eth1. The session of
// 198.51.100.7 leaves by eth0.
func loadLockoutBackend(t *testing.T) *lockoutBackend {
	t.Helper()
	b := &lockoutBackend{
		fakeBackend: &fakeBackend{ifaces: map[string]fakeIface{
			"eth0": {name: "eth0", linkType: "device", index: 2, mac: "02:00:00:00:00:01", permMAC: "02:00:00:00:00:01"},
			"eth1": {name: "eth1", linkType: "device", index: 3, mac: "02:00:00:00:00:02", permMAC: "02:00:00:00:00:02"},
		}},
		routes: map[string]map[string]any{"198.51.100.7": {"interface": "eth0"}},
	}
	name := "test-" + t.Name()
	require.NoError(t, RegisterBackend(name, func() (Backend, error) { return b, nil }))
	require.NoError(t, LoadBackend(name))
	t.Cleanup(func() { require.NoError(t, CloseBackend()) })
	return b
}

// lockoutConfig is a config with the given ethernet entries, and with members in instance
// red when there are any.
func lockoutConfig(ethernet map[string]any, members ...string) map[string]any {
	root := map[string]any{"interface": map[string]any{"ethernet": ethernet}}
	if len(members) > 0 {
		root["network"] = map[string]any{"instance": map[string]any{
			"red": map[string]any{"table": "1001", "interface": members},
		}}
	}
	return root
}

func plainCards() map[string]any {
	return map[string]any{"eth0": map[string]any{}, "eth1": map[string]any{}}
}

// VALIDATES: spec-vrf-3-linux-instances AC-21 -- through CheckCommitLockout, a plain commit
// that newly puts the interface of its session in a network instance is refused: by the
// name, by the os-name or MAC that the same commit gives it, for a VLAN unit, and for a
// link-local session by its zone. A commit that moves another interface, or changes none,
// passes, and so do a confirmed commit and one from the console.
// PREVENTS: an operator who cuts the own session, and a guard that refuses every instance.
// MUTATION: compare moved[i].Name with device in refuseSessionInterfaceMove (os-name, MAC);
// drop the held check in newMembers (unchanged member); drop the zone branch of
// sessionDevice (link-local); drop the RegisterCommitCheck call (every refusal).
func TestLockoutChecksInterfaceOfSession(t *testing.T) {
	const session = "198.51.100.7:50000"
	alias := map[string]any{"wan": map[string]any{"os-name": "eth0"}, "eth1": map[string]any{}}
	byMAC := map[string]any{"wan": map[string]any{"mac": map[string]any{"match": "02:00:00:00:00:01"}}}
	vlan := map[string]any{"wan": map[string]any{
		"os-name": "eth0", "unit": map[string]any{"customer": map[string]any{"vlan-id": "100"}},
	}}
	otherAlias := map[string]any{"wan": map[string]any{"os-name": "eth1"}}

	for _, tc := range []struct {
		name      string
		remote    string
		route     string // the device of the route to 198.51.100.7, eth0 when empty
		previous  map[string]any
		candidate map[string]any
		moved     string // the interface the refusal names, empty when the commit passes
	}{
		{name: "new member", previous: lockoutConfig(plainCards()), candidate: lockoutConfig(plainCards(), "eth0"),
			moved: `interface "eth0", which`},
		{name: "one of two new members", previous: lockoutConfig(plainCards()),
			candidate: lockoutConfig(plainCards(), "eth1", "eth0"), moved: `interface "eth0", which`},
		{name: "no running config to read", candidate: lockoutConfig(plainCards(), "eth0"),
			moved: `interface "eth0", which`},
		{name: "os-name that the commit adds", previous: lockoutConfig(plainCards()), candidate: lockoutConfig(alias, "wan"),
			moved: `interface "wan" (device eth0), which`},
		{name: "MAC that the commit adds", previous: lockoutConfig(plainCards()), candidate: lockoutConfig(byMAC, "wan"),
			moved: `interface "wan" (device eth0), which`},
		{name: "member that the commit binds to the card", previous: lockoutConfig(otherAlias, "wan"),
			candidate: lockoutConfig(alias, "wan"), moved: `interface "wan" (device eth0), which`},
		{name: "VLAN unit", route: "eth0.100", previous: lockoutConfig(vlan), candidate: lockoutConfig(vlan, "wan.100"),
			moved: `interface "wan.100" (device eth0.100), which`},
		{name: "link-local session", remote: "[fe80::7%eth1]:50000", previous: lockoutConfig(plainCards()),
			candidate: lockoutConfig(plainCards(), "eth1"), moved: `interface "eth1", which`},

		{name: "another interface", previous: lockoutConfig(plainCards()), candidate: lockoutConfig(plainCards(), "eth1")},
		{name: "parent of the VLAN that carries the session", route: "eth0.100", previous: lockoutConfig(vlan),
			candidate: lockoutConfig(vlan, "wan")},
		{name: "unchanged member", previous: lockoutConfig(plainCards(), "eth0"),
			candidate: lockoutConfig(map[string]any{"eth0": map[string]any{"mtu": "1400"}, "eth1": map[string]any{}}, "eth0")},
		{name: "link-local session on another interface", remote: "[fe80::7%eth0]:50000",
			previous: lockoutConfig(plainCards()), candidate: lockoutConfig(plainCards(), "eth1")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := loadLockoutBackend(t)
			if tc.route != "" {
				b.routes["198.51.100.7"] = map[string]any{"interface": tc.route}
			}
			remote := tc.remote
			if remote == "" {
				remote = session
			}
			ssh := sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceSSH, "alice", remote, false, true)
			err := sourceaccess.CheckCommitLockout(ssh, tc.previous, tc.candidate)
			if tc.moved == "" {
				require.NoError(t, err)
				return
			}
			refusal, isRefusal := errors.AsType[*opererr.Error](err)
			require.True(t, isRefusal, "got %v", err)
			assert.Contains(t, refusal.Problem(), tc.moved)
			assert.Contains(t, refusal.Problem(), "network instance red")
			assert.Equal(t, "run commit confirmed <seconds> to apply with automatic rollback", refusal.Fix())

			rest := sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceREST, "alice", remote, false, false)
			refusal, isRefusal = errors.AsType[*opererr.Error](sourceaccess.CheckCommitLockout(rest, tc.previous, tc.candidate))
			require.True(t, isRefusal)
			assert.Equal(t, "apply this change with commit confirmed <seconds> from an SSH or web session", refusal.Fix())

			require.NoError(t, sourceaccess.CheckCommitLockout(ssh.WithConfirmed(true), tc.previous, tc.candidate))
			require.NoError(t, sourceaccess.CheckCommitLockout(sourceaccess.LocalCommitOrigin(), tc.previous, tc.candidate))
		})
	}
}

// VALIDATES: AC-21 -- when Ze cannot find the interface of the session, a commit that adds
// a member is refused, says what is missing, and says to use commit confirmed.
// PREVENTS: a failed read that counts as "another interface" and cuts the session.
// MUTATION: return nil in place of any one unjudgedMove in refuseSessionInterfaceMove, or
// an empty device with no error in sessionDevice.
func TestLockoutRefusesWhenTheInterfaceIsUnknown(t *testing.T) {
	for _, tc := range []struct {
		name   string
		remote string
		setup  func(*lockoutBackend)
		cause  string
	}{
		{name: "no address", remote: "", cause: "the address of this session is unknown"},
		{name: "no route", remote: "203.0.113.9:50000", cause: "network is unreachable"},
		{name: "route with no interface", remote: "198.51.100.7:50000", cause: "names no interface",
			setup: func(b *lockoutBackend) { b.routes["198.51.100.7"] = map[string]any{"table": 254} }},
		{name: "link-local with no zone", remote: "[fe80::7]:50000", cause: "names no interface",
			setup: func(b *lockoutBackend) { b.routes["fe80::7"] = map[string]any{"interface": "eth1"} }},
		{name: "zone of no interface", remote: "[fe80::7%7]:50000", cause: "which this router does not have"},
		{name: "no list of interfaces", remote: "198.51.100.7:50000", cause: "netlink is gone",
			setup: func(b *lockoutBackend) { b.listErr = errors.New("netlink is gone") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := loadLockoutBackend(t)
			if tc.setup != nil {
				tc.setup(b)
			}
			origin := sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceSSH, "alice", tc.remote, false, true)
			// eth1 does not carry the session, so only the missing answer refuses.
			err := sourceaccess.CheckCommitLockout(origin, lockoutConfig(plainCards()), lockoutConfig(plainCards(), "eth1"))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.cause)
			assert.Contains(t, err.Error(), "fix: run commit confirmed <seconds> to apply with automatic rollback")
		})
	}
}

// VALIDATES: AC-21 -- a config that cannot be read is refused with the fix of its reader.
// PREVENTS: a check that permits a config it did not understand.
// MUTATION: return nil in place of the first unreadCandidate in refuseSessionInterfaceMove.
func TestLockoutRefusesAnUnreadableInstance(t *testing.T) {
	loadLockoutBackend(t)
	candidate := lockoutConfig(plainCards(), "eth1")
	candidate["network"] = map[string]any{"instance": map[string]any{"red": map[string]any{"interface": "eth1"}}}
	origin := sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceSSH, "alice", "198.51.100.7:50000", false, true)

	err := sourceaccess.CheckCommitLockout(origin, lockoutConfig(plainCards()), candidate)
	refusal, isRefusal := errors.AsType[*opererr.Error](err)
	require.True(t, isRefusal, "got %v", err)
	assert.Contains(t, refusal.Problem(), "no usable table ID is set")
	assert.Contains(t, refusal.Fix(), "table")
}

// VALIDATES: AC-21 -- a config with no named instance, one whose instance has no interface,
// and one that changes neither instances nor interfaces pass with no read of the router,
// even for a session with no address.
// PREVENTS: a router without instances whose commits depend on a route lookup, and one with
// instances that refuses every other change of a session it cannot place.
// MUTATION: remove the ContainsFunc return (first two cases), or the sameInstanceConfig
// return (last case), of refuseSessionInterfaceMove.
func TestLockoutAsksNothingWithoutAChange(t *testing.T) {
	noMember := lockoutConfig(plainCards())
	noMember["network"] = map[string]any{"instance": map[string]any{"red": map[string]any{"table": "1001"}}}
	unchanged := lockoutConfig(plainCards(), "eth0")
	unchanged["bgp"] = map[string]any{"router-id": "192.0.2.1"}

	for name, commit := range map[string]struct{ previous, candidate map[string]any }{
		"no instance":           {nil, lockoutConfig(plainCards())},
		"instance with nothing": {nil, noMember},
		"no change":             {lockoutConfig(plainCards(), "eth0"), unchanged},
	} {
		t.Run(name, func(t *testing.T) {
			b := loadLockoutBackend(t)
			origin := sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceSSH, "alice", "", false, true)
			require.NoError(t, sourceaccess.CheckCommitLockout(origin, commit.previous, commit.candidate))
			assert.Zero(t, b.listings)
			assert.Zero(t, b.lookups)
		})
	}
}
