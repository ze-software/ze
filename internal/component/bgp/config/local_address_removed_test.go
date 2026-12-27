// Design: docs/architecture/bgp/interface-event-reactions.md -- a commit and the local addresses that BGP uses
// Related: local_address_removed.go -- verifyLocalAddressKept, which this file judges
// Related: register_local_address.go -- the registration this file judges

package bgpconfig

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/reactor"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/core/diagnostic"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

// TestLocalAddressVerifierIsRegistered asks for the name of the check a second
// time.
//
// VALIDATES: spec-bgp-local-address-lifecycle Phase 1: a binary with BGP has the
// check among the candidate verifiers, which each commit and each reload runs.
// PREVENTS: a check that is built and that no commit reaches.
//
// MUTATION: remove the call of RegisterCandidateVerifier from init in
// register_local_address.go, and the name is free.
func TestLocalAddressVerifierIsRegistered(t *testing.T) {
	err := config.RegisterCandidateVerifier(localAddressVerifierName, verifyLocalAddressKept)
	require.ErrorContains(t, err, "already registered")
}

// treeOf parses set commands to the form a candidate verifier gets.
func treeOf(t *testing.T, lines ...string) map[string]any {
	t.Helper()
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	tree, err := config.NewSetParser(schema).Parse(strings.Join(lines, "\n"))
	require.NoError(t, err)
	return tree.ToPluginMap()
}

// blockOf answers the block of root at path, which MUST exist.
func blockOf(t *testing.T, root map[string]any, path ...string) map[string]any {
	t.Helper()
	for _, name := range path {
		block, isBlock := root[name].(map[string]any)
		require.True(t, isBlock, "no block %q of %q", name, path)
		root = block
	}
	return root
}

// The lines that most tests here share.
const (
	keptOnEth0    = "set interface ethernet eth0 unit 0 ipv4 address 198.51.100.1/24"
	removedOnEth0 = "set interface ethernet eth0 unit 0 ipv4 address 192.0.2.1/24"
	// A second set line of a bracket leaf-list replaces the first, so both
	// addresses are on one line.
	bothOnEth0 = "set interface ethernet eth0 unit 0 ipv4 address [ 198.51.100.1/24 192.0.2.1/24 ]"
	peerUsesIt = "set bgp peer customer-a connection local ip 192.0.2.1"
)

// requireRemoved asserts that err is a refusal of the check with exactly want
// as its text.
func requireRemoved(t *testing.T, err error, want string) {
	t.Helper()
	require.EqualError(t, err, want)
	coded, isCoded := errors.AsType[*config.CodedError](err)
	require.True(t, isCoded, "the refusal has no diagnostic code")
	assert.Equal(t, "config-bgp-local-address-removed", coded.Code)
	assert.NotNil(t, diagnostic.Lookup(coded.Code), "the code has no explanation")
}

// VALIDATES: spec-bgp-local-address-lifecycle AC-1 and AC-2: a commit that
// removes an address is refused for each BGP value that names it: a peer, a
// group, a dynamic group, a peer of a group, a link-local and the next hop of an
// aggregate. The text has the user of the address, the address, the interface,
// the reason and the commands. Several problems of one commit are all in it.
// PREVENTS: an operator who cuts a session that cannot come back.
//
// MUTATION: return nil from verifyLocalAddressKept, and every row is accepted. In
// localAddressUses leave out one leaf or one level, and its row is accepted. In
// verifyLocalAddressKept return the first refusal, and the last part misses the
// second.
func TestLocalAddressRemovedRefused(t *testing.T) {
	const (
		six        = "set interface ethernet eth0 unit 0 ipv6 address fe80::1/64"
		from       = ": this commit removes 192.0.2.1 from interface eth0, and no other interface has it\n"
		groupWhy   = "the BGP sessions of group transit use this address and could not come back without it\n"
		keepOr     = "fix: keep the address on an interface, or change the "
		groupLocal = "bgp group transit connection local ip"
	)
	peerText := from + "the BGP session of customer-a uses this address and could not come back without it\n" +
		keepOr + `peer in the same commit: "set `
	groupText := groupLocal + from + groupWhy + keepOr +
		`group in the same commit: "set ` + groupLocal + ` <address>" or "set ` + groupLocal + ` auto"`

	for _, tc := range []struct {
		name  string
		lines []string
		want  string
	}{
		{"peer", []string{peerUsesIt}, "bgp peer customer-a connection local ip" + peerText +
			`bgp peer customer-a connection local ip <address>" or "delete bgp peer customer-a"`},
		{"group", []string{"set " + groupLocal + " 192.0.2.1"}, groupText},
		{"dynamic group", []string{
			"set " + groupLocal + " 192.0.2.1",
			"set bgp group transit connection remote range 203.0.113.0/24",
		}, groupText},
		{"peer of a group", []string{"set bgp group transit peer customer-a connection local ip 192.0.2.1"},
			"bgp group transit peer customer-a connection local ip" + peerText +
				`bgp group transit peer customer-a connection local ip <address>" or "delete bgp group transit peer customer-a"`},
		{"link-local", []string{"set bgp peer customer-a session link-local fe80::1"},
			"bgp peer customer-a session link-local: this commit removes fe80::1 from interface eth0, and no other interface has it\n" +
				"BGP announces this address with the IPv6 routes of customer-a as their link-local next hop, and traffic to it would be lost\n" +
				keepOr + `next hop in the same commit: "set bgp peer customer-a session link-local <address>" or ` +
				`"delete bgp peer customer-a session link-local"`},
		{"aggregate", []string{"set bgp aggregate 10.0.0.0/8 next-hop 192.0.2.1"},
			"bgp aggregate 10.0.0.0/8 next-hop" + from +
				"BGP can need this address as the next hop of 10.0.0.0/8, and does not announce the prefix when the router does not have it\n" +
				keepOr + `next hop in the same commit: "set bgp aggregate 10.0.0.0/8 next-hop <address>" or ` +
				`"delete bgp aggregate 10.0.0.0/8 next-hop"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := treeOf(t, append([]string{bothOnEth0, six}, tc.lines...)...)
			after := treeOf(t, append([]string{keptOnEth0}, tc.lines...)...)
			requireRemoved(t, verifyLocalAddressKept(before, after), tc.want)
			assert.NoError(t, verifyLocalAddressKept(before, before), "the control: nothing is removed")
		})
	}

	t.Run("several", func(t *testing.T) {
		second := "set bgp peer customer-b connection local ip 192.0.2.1"
		err := verifyLocalAddressKept(treeOf(t, bothOnEth0, peerUsesIt, second), treeOf(t, keptOnEth0, peerUsesIt, second))
		require.ErrorContains(t, err, "bgp peer customer-a connection local ip: this commit removes 192.0.2.1")
		require.ErrorContains(t, err, "bgp peer customer-b connection local ip: this commit removes 192.0.2.1")
	})
	t.Run("two interfaces lose it", func(t *testing.T) {
		err := verifyLocalAddressKept(treeOf(t, bothOnEth0, peerUsesIt,
			"set interface ethernet eth1 unit 100 vlan-id 100",
			"set interface ethernet eth1 unit 100 ipv4 address 192.0.2.1/24"),
			treeOf(t, keptOnEth0, peerUsesIt, "set interface ethernet eth1 unit 100 vlan-id 100"))
		require.ErrorContains(t, err, "removes 192.0.2.1 from interface eth0 and interface eth1.100, and no other interface has it")
	})
	t.Run("a wrong list of instances", func(t *testing.T) {
		after := treeOf(t, keptOnEth0, peerUsesIt)
		after[ni.ConfigRoot] = "wrong"
		require.ErrorContains(t, verifyLocalAddressKept(treeOf(t, removedOnEth0, peerUsesIt), after), "could not be checked")
	})
}

// VALIDATES: spec-bgp-local-address-lifecycle AC-3: a commit that deletes or
// disables the interface or the unit, or moves the interface to a named instance,
// is refused, and the text says which of them it is.
// PREVENTS: a check that reads the written address and not whether Ze installs it.
//
// MUTATION: in writePlace drop the text of one fate, and its row differs. In
// AddressesOf count a disabled unit, and the two rows of `disable` are accepted.
func TestLocalAddressRemovedByDisableRefused(t *testing.T) {
	const (
		tagged  = "set interface ethernet eth1 unit 100 vlan-id 100"
		address = "set interface ethernet eth1 unit 100 ipv4 address 192.0.2.1/24"
	)
	before := treeOf(t, keptOnEth0, tagged, address, peerUsesIt)
	for _, tc := range []struct {
		name  string
		after func() map[string]any
		want  string
	}{
		{"interface deleted", func() map[string]any { return treeOf(t, keptOnEth0, peerUsesIt) },
			"interface eth1.100 (it deletes eth1), and no other interface has it"},
		{"interface disabled", func() map[string]any {
			root := treeOf(t, keptOnEth0, tagged, address, peerUsesIt)
			blockOf(t, root, "interface", "ethernet", "eth1")["disable"] = ""
			return root
		}, "interface eth1.100 (it disables eth1), and no other interface has it"},
		{"unit deleted", func() map[string]any {
			return treeOf(t, keptOnEth0, "set interface ethernet eth1 unit 0 ipv4 address 203.0.113.1/24", peerUsesIt)
		}, "interface eth1.100 (it deletes unit 100 of eth1), and no other interface has it"},
		{"unit disabled", func() map[string]any {
			root := treeOf(t, keptOnEth0, tagged, address, peerUsesIt)
			blockOf(t, root, "interface", "ethernet", "eth1", "unit", "100")["disable"] = ""
			return root
		}, "interface eth1.100 (it disables unit 100 of eth1), and no other interface has it"},
		{"moved to an instance", func() map[string]any {
			return treeOf(t, keptOnEth0, tagged, address, peerUsesIt,
				"set network instance red table 1001", "set network instance red interface eth1.100")
		}, "interface eth1.100 (it moves eth1.100 to network instance red), and no other interface of the default network instance has it"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.ErrorContains(t, verifyLocalAddressKept(before, tc.after()), "this commit removes 192.0.2.1 from "+tc.want+"\n")
		})
	}
}

// VALIDATES: spec-bgp-local-address-lifecycle AC-4 and AC-5: a commit that also
// deletes the peer, gives it an address that stays or sets `auto` is accepted.
// So is one that moves the address to another interface or changes its prefix
// length, and one that removes an address no BGP value names.
// PREVENTS: an operator who cannot renumber a router in one commit.
//
// MUTATION: in verifyLocalAddressKept read the uses of before, and the rows that
// change the peer are refused. In refusal drop the look at after, and the rows
// that keep the address are.
func TestLocalAddressRemovedAccepted(t *testing.T) {
	before := treeOf(t, bothOnEth0, "set interface loopback unit 0 ipv4 address 203.0.113.9/32", peerUsesIt)
	for name, lines := range map[string][]string{
		"peer deleted":         {keptOnEth0},
		"peer changed":         {keptOnEth0, "set bgp peer customer-a connection local ip 198.51.100.1"},
		"peer set to auto":     {keptOnEth0, "set bgp peer customer-a connection local ip auto"},
		"moved":                {keptOnEth0, "set interface ethernet eth1 unit 0 ipv4 address 192.0.2.1/24", peerUsesIt},
		"moved to loopback":    {keptOnEth0, "set interface loopback unit 0 ipv4 address 192.0.2.1/32", peerUsesIt},
		"prefix length":        {"set interface ethernet eth0 unit 0 ipv4 address [ 198.51.100.1/24 192.0.2.1/25 ]", peerUsesIt},
		"another address gone": {removedOnEth0, peerUsesIt},
	} {
		t.Run(name, func(t *testing.T) {
			assert.NoError(t, verifyLocalAddressKept(before, treeOf(t, lines...)))
		})
	}
}

// VALIDATES: spec-bgp-local-address-lifecycle AC-2: `auto`, no value, 0.0.0.0
// and :: tie a peer to no address, so a commit that removes one is accepted.
// PREVENTS: a refusal for a peer that takes any address of the router.
//
// MUTATION: in refusal drop the look at IsUnspecified, and the last two rows are
// refused: the previous configuration has these texts on an interface.
func TestLocalAddressUnspecifiedIsNoHolder(t *testing.T) {
	before := treeOf(t, keptOnEth0)
	unit := blockOf(t, before, "interface", "ethernet", "eth0", "unit", "0")
	unit["ipv4"] = map[string]any{"address": []any{"0.0.0.0/0", "192.0.2.1/24"}}
	unit["ipv6"] = map[string]any{"address": []any{"::/0"}}
	for _, value := range []string{"", "auto", "0.0.0.0", "::"} {
		after := treeOf(t, keptOnEth0)
		after["bgp"] = map[string]any{"peer": map[string]any{"customer-a": map[string]any{
			"connection": map[string]any{"local": map[string]any{"ip": value}},
		}}}
		assert.NoError(t, verifyLocalAddressKept(before, after), "local ip %q", value)
	}
}

// VALIDATES: spec-bgp-local-address-lifecycle AC-6 and AC-7: with no previous
// configuration the check accepts, which is one file, the start of the daemon
// and a return to an earlier configuration. An address that no interface had
// before is accepted too.
// PREVENTS: a file that `ze config validate` refuses for an address that comes
// from a DHCP lease, and a confirm timeout that cannot go back.
//
// MUTATION: in refusal drop the look at lost, and the last call is refused. Drop
// also the look at the interface section, and the first two are.
func TestLocalAddressNoPreviousConfig(t *testing.T) {
	after := treeOf(t, keptOnEth0, peerUsesIt)
	assert.NoError(t, verifyLocalAddressKept(nil, after))
	assert.NoError(t, verifyLocalAddressKept(map[string]any{}, after), "an empty previous configuration")
	assert.NoError(t, verifyLocalAddressKept(treeOf(t, keptOnEth0, peerUsesIt), after), "no interface had the address")
}

// VALIDATES: spec-bgp-local-address-lifecycle AC-3 for VRRP: a commit that
// deletes a virtual address, its group or its interface is refused, and the text
// names the group. It is accepted while another group, or an interface, has the
// address. The VRRP plugin of this build states its addresses, not this test.
// PREVENTS: a peer on a virtual address that a commit cuts, because no interface
// section holds the address.
//
// MUTATION: remove the call of RegisterAddressSource from init in
// internal/plugins/vrrp/register_interface_use.go, and the refused rows are
// accepted. In writePlace write the interface and not holder.Path, and the text
// does not name the group.
func TestLocalAddressRemovedWithVRRPGroupRefused(t *testing.T) {
	const (
		group  = "interface ethernet eth1 unit 0 ipv4 vrrp group uplink"
		onEth1 = "set interface ethernet eth1 unit 0 ipv4 address 203.0.113.1/24"
		vrid   = "set " + group + " vrid 7"
		both   = "set " + group + " virtual-address [ 192.0.2.1 192.0.2.2 ]"
		second = "set " + group + " virtual-address 192.0.2.2"
	)
	before := treeOf(t, keptOnEth0, onEth1, vrid, both, peerUsesIt)
	for name, tc := range map[string]struct {
		lines []string
		want  string
	}{
		"address":   {[]string{keptOnEth0, onEth1, vrid, second, peerUsesIt}, group + ", and no other interface has it\n"},
		"group":     {[]string{keptOnEth0, onEth1, peerUsesIt}, group + ", and no other interface has it\n"},
		"interface": {[]string{keptOnEth0, peerUsesIt}, group + " (it deletes eth1), and no other interface has it\n"},
	} {
		t.Run(name, func(t *testing.T) {
			require.ErrorContains(t, verifyLocalAddressKept(before, treeOf(t, tc.lines...)),
				"bgp peer customer-a connection local ip: this commit removes 192.0.2.1 from "+tc.want)
		})
	}
	assert.NoError(t, verifyLocalAddressKept(before, treeOf(t, keptOnEth0, onEth1, peerUsesIt,
		"set interface ethernet eth0 unit 0 ipv4 vrrp group other virtual-address 192.0.2.1")), "another group has it")
	assert.NoError(t, verifyLocalAddressKept(before, treeOf(t, bothOnEth0, onEth1, peerUsesIt)), "an interface has it")
}

// absentAddressListenerFactory refuses every bind with EADDRNOTAVAIL, as the
// kernel does when no interface holds the configured address.
type absentAddressListenerFactory struct{}

func (absentAddressListenerFactory) Listen(_ context.Context, protocol, _ string) (net.Listener, error) {
	return nil, &net.OpError{Op: "listen", Net: protocol, Err: os.NewSyscallError("bind", syscall.EADDRNOTAVAIL)}
}

// TestReturnThatAddsPeerOnAbsentAddress reverts a trial configuration that held
// 192.0.2.1 on eth0 back to an earlier configuration where no interface has
// 192.0.2.1 and peer customer-a names it as its local address.
//
// VALIDATES: spec-bgp-local-address-lifecycle AC-7: a return to an earlier
// configuration is not refused by verifyLocalAddressKept, even when it removes
// an address a peer names. When that peer listens and nothing brings its
// address, the listener rule refuses the return with the address, port and
// owner. The same return with `accept false` succeeds.
// PREVENTS: a return refused by the commit check instead of the listener rule,
// or an outbound-only peer whose return fails because its address is absent.
//
// MUTATION: pass running as previous on ReloadReverts in reloadConfig
// (internal/component/plugin/server/reload.go), and both subtests fail with
// config-bgp-local-address-removed instead of the listener error and success.
func TestReturnThatAddsPeerOnAbsentAddress(t *testing.T) {
	const listenPort = "17901"
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	parse := func(lines ...string) *config.Tree {
		t.Helper()
		tree, parseErr := config.NewSetParser(schema).Parse(strings.Join(lines, "\n"))
		require.NoError(t, parseErr)
		return tree
	}

	trial := parse(
		bothOnEth0,
		"set bgp router-id 198.51.100.1",
		"set bgp session asn local 65000",
	)
	earlierLines := func(accept bool) []string {
		lines := []string{
			keptOnEth0,
			"set bgp router-id 198.51.100.1",
			"set bgp session asn local 65000",
			"set bgp peer customer-a connection local ip 192.0.2.1",
			"set bgp peer customer-a connection local port " + listenPort,
			"set bgp peer customer-a connection remote ip 192.0.2.2",
			"set bgp peer customer-a session asn remote 65001",
			"set bgp peer customer-a filter import final deny",
			"set bgp peer customer-a filter export final deny",
		}
		if !accept {
			lines = append(lines, "set bgp peer customer-a connection local accept false")
		}
		return lines
	}

	startTrial := func(t *testing.T) *reactor.Reactor {
		t.Helper()
		r, createErr := CreateReactorFromTree(trial, "", "", nil, nil, true)
		require.NoError(t, createErr)
		r.SetListenerFactory(absentAddressListenerFactory{})
		require.NoError(t, r.StartWithContext(context.Background()))
		t.Cleanup(func() {
			r.Stop()
			waitCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = r.Wait(waitCtx)
		})
		return r
	}

	revertCtx := transaction.WithReloadOrigin(context.Background(), transaction.ReloadOrigin{Cause: transaction.ReloadReverts})

	t.Run("listening peer", func(t *testing.T) {
		r := startTrial(t)
		earlier := parse(earlierLines(true)...).ToRunningMap()

		// Control: an ordinary commit of the same transition is refused by the
		// local-address check, proving the verifier is active on this server.
		commitErr := r.APIServer().ReloadConfig(context.Background(), earlier)
		coded, isCoded := errors.AsType[*config.CodedError](commitErr)
		require.True(t, isCoded, "ordinary commit should fail with a coded verifier error: %v", commitErr)
		require.Equal(t, codeLocalAddressRemoved, coded.Code)

		// The return skips the local-address check and hits the listener rule,
		// naming the address, port and owner.
		returnErr := r.APIServer().ReloadConfig(revertCtx, earlier)
		require.Error(t, returnErr)
		require.ErrorIs(t, returnErr, syscall.EADDRNOTAVAIL)
		assert.Contains(t, returnErr.Error(), "cannot listen on 192.0.2.1:"+listenPort+" for bgp peer customer-a")
		assert.NotContains(t, returnErr.Error(), "this commit removes")
		returnCoded, hasCode := errors.AsType[*config.CodedError](returnErr)
		assert.False(t, hasCode && returnCoded.Code == codeLocalAddressRemoved)
	})

	t.Run("accept false", func(t *testing.T) {
		r := startTrial(t)
		earlier := parse(earlierLines(false)...).ToRunningMap()

		// Control: an ordinary commit is still refused by the local-address check.
		commitErr := r.APIServer().ReloadConfig(context.Background(), earlier)
		coded, isCoded := errors.AsType[*config.CodedError](commitErr)
		require.True(t, isCoded, "ordinary commit should fail with a coded verifier error: %v", commitErr)
		require.Equal(t, codeLocalAddressRemoved, coded.Code)

		// The return succeeds because accept false opens no listener.
		require.NoError(t, r.APIServer().ReloadConfig(revertCtx, earlier))
		peers := r.Peers()
		require.Len(t, peers, 1)
		settings := peers[0].Settings()
		assert.Equal(t, "customer-a", settings.Name)
		assert.Equal(t, netip.MustParseAddr("192.0.2.1"), settings.LocalAddress)
		assert.False(t, settings.Connection.Accept)
	})
}

// TestCommitThatTakesPeerAddressIsRefusedInItsInstance verifies AC-32:
// verifyLocalAddressKept checks every BGP block against its own network
// instance's addresses, refusing deletion or movement of a bound local IP out
// of that instance (even when another VRF holds the same IP) while accepting
// commits that remove or re-bind the peer in the same commit.
//
// VALIDATES: spec-vrf-4e-2-bgp-vrf-engine AC-32 -- per-instance local-address
// removal and movement refusal in verifyLocalAddressKept.
// PREVENTS: a commit taking 192.0.2.1 from eth1 in red while peer customer-a
// in red binds it, or letting blue's identical 192.0.2.1 mask red's loss.
func TestCommitThatTakesPeerAddressIsRefusedInItsInstance(t *testing.T) {
	baseLines := []string{
		"set interface ethernet eth1 unit 0 ipv4 address 192.0.2.1/24",
		"set interface ethernet eth2 unit 0 ipv4 address 192.0.2.1/24",
		"set network instance red table 1001",
		"set network instance red interface [ eth1 ]",
		"set network instance red bgp router-id 192.0.2.1",
		"set network instance red bgp peer customer-a connection local ip 192.0.2.1",
		"set network instance red bgp peer customer-a connection remote ip 192.0.2.2",
		"set network instance blue table 1002",
		"set network instance blue interface [ eth2 ]",
		"set network instance blue bgp router-id 192.0.2.1",
		"set network instance blue bgp peer customer-b connection local ip 192.0.2.1",
		"set network instance blue bgp peer customer-b connection remote ip 192.0.2.2",
	}
	previous := treeOf(t, baseLines...)

	// 1. Deleting 192.0.2.1 from eth1 (in red) while blue's eth2 still holds
	// 192.0.2.1 is refused naming red, customer-a, and 192.0.2.1.
	deleteAddrInRed := treeOf(t,
		"set interface ethernet eth1 unit 0 ipv4 address 198.51.100.1/24",
		"set interface ethernet eth2 unit 0 ipv4 address 192.0.2.1/24",
		"set network instance red table 1001",
		"set network instance red interface [ eth1 ]",
		"set network instance red bgp router-id 192.0.2.1",
		"set network instance red bgp peer customer-a connection local ip 192.0.2.1",
		"set network instance red bgp peer customer-a connection remote ip 192.0.2.2",
		"set network instance blue table 1002",
		"set network instance blue interface [ eth2 ]",
		"set network instance blue bgp router-id 192.0.2.1",
		"set network instance blue bgp peer customer-b connection local ip 192.0.2.1",
		"set network instance blue bgp peer customer-b connection remote ip 192.0.2.2",
	)
	err := verifyLocalAddressKept(previous, deleteAddrInRed)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "network instance red bgp peer customer-a connection local ip: this commit removes 192.0.2.1 from interface eth1, and no other interface of network instance red has it")
	assert.Contains(t, err.Error(), "customer-a")
	assert.Contains(t, err.Error(), "delete network instance red bgp peer customer-a")

	// 2. Moving eth1 from red to blue while customer-a in red binds 192.0.2.1
	// is refused naming red, customer-a, 192.0.2.1, and the move to blue.
	moveEth1ToBlue := treeOf(t,
		"set interface ethernet eth1 unit 0 ipv4 address 192.0.2.1/24",
		"set interface ethernet eth2 unit 0 ipv4 address 192.0.2.1/24",
		"set network instance red table 1001",
		"set network instance red bgp router-id 192.0.2.1",
		"set network instance red bgp peer customer-a connection local ip 192.0.2.1",
		"set network instance red bgp peer customer-a connection remote ip 192.0.2.2",
		"set network instance blue table 1002",
		"set network instance blue interface [ eth1 eth2 ]",
		"set network instance blue bgp router-id 192.0.2.1",
		"set network instance blue bgp peer customer-b connection local ip 192.0.2.1",
		"set network instance blue bgp peer customer-b connection remote ip 192.0.2.2",
	)
	err = verifyLocalAddressKept(previous, moveEth1ToBlue)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "network instance red bgp peer customer-a connection local ip")
	assert.Contains(t, err.Error(), "moves eth1 to network instance blue")

	// 3. Removing 192.0.2.1 from eth1 AND removing customer-a in the same
	// commit succeeds while blue remains intact.
	removeBothInRed := treeOf(t,
		"set interface ethernet eth1 unit 0 ipv4 address 198.51.100.1/24",
		"set interface ethernet eth2 unit 0 ipv4 address 192.0.2.1/24",
		"set network instance red table 1001",
		"set network instance red interface [ eth1 ]",
		"set network instance red bgp router-id 192.0.2.1",
		"set network instance blue table 1002",
		"set network instance blue interface [ eth2 ]",
		"set network instance blue bgp router-id 192.0.2.1",
		"set network instance blue bgp peer customer-b connection local ip 192.0.2.1",
		"set network instance blue bgp peer customer-b connection remote ip 192.0.2.2",
	)
	assert.NoError(t, verifyLocalAddressKept(previous, removeBothInRed))
}
