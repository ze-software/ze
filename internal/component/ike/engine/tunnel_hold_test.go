// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- The holds: the traffic of a tunnel that is down
// Related: tunnel_hold.go -- the holds under test
// Related: tunnel_hold_commit.go -- the refusal and the warnings under test
// Related: tunnel_hold_session.go -- the session check under test
// Related: spd_peer_selector_test.go -- peerSelectorConfig, the configuration of the session check

package engine

import (
	"encoding/json"
	"errors"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// holdPeer is a tunnel-mode peer that an apply can start, with one traffic selector, or with
// none when local is empty.
func holdPeer(t *testing.T, name, remoteAddress, local, remote string, priority uint32) ipsec.SiteToSitePeer {
	t.Helper()
	peer := applyTestPeer("127.0.0.1")
	peer.Name, peer.RemoteAddress, peer.PolicyPriority = name, remoteAddress, priority
	peer.Mode = dataplane.ModeTunnel
	peer.TrafficSelectors = nil
	if local != "" {
		peer.TrafficSelectors = []ipsec.TrafficSelectorPolicy{{
			Number:      "1",
			LocalPrefix: mustCIDR(t, local), LocalPort: ipsec.AnyPort(),
			RemotePrefix: mustCIDR(t, remote), RemotePort: ipsec.AnyPort(),
		}}
	}
	return peer
}

// holdHub is the hub of the defect: one local side for two spokes.
func holdHub(t *testing.T) *ipsec.IPsecConfig {
	t.Helper()
	return testIPsecConfig(
		holdPeer(t, "spoke-a", "127.0.0.9", "10.0.0.0/8", "10.1.0.0/16", 2000),
		holdPeer(t, "spoke-b", "127.0.0.10", "10.0.0.0/8", "10.2.0.0/16", 2000),
	)
}

// holdTexts answers each hold as "peer: source -> target".
func holdTexts(holds []dataplane.SPParams) []string {
	out := make([]string, 0, len(holds))
	for i := range holds {
		out = append(out, holds[i].Owner+": "+holds[i].Src.String()+" -> "+holds[i].Dst.String())
	}
	return out
}

// VALIDATES: each policy-based tunnel has one hold for each outbound selector that names
// its networks, in both families: a drop in OUT at the one rank of all holds.
// Method: tunnelHolds over one configuration for each row of the table.
// PREVENTS: a tunnel whose traffic leaves in the clear while it is down, and a hold on an
// unnamed tunnel, which would cut the router off from its own network.
// MUTATION: in trafficOf, `named: true` gives the unnamed rows a hold. In tunnelHolds,
// dropping the backend test gives VPP one.
func TestHoldsOfAConfiguration(t *testing.T) {
	pool := func(t *testing.T) *ipsec.IPsecConfig {
		peer := holdPeer(t, "clients", "127.0.0.9", "", "", 2000)
		peer.VirtualIP = &ipsec.VirtualIPBinding{Pool: "remote"}
		cfg := testIPsecConfig(peer)
		cfg.RemoteAccess = &ipsec.RemoteAccessConfig{Pools: map[string]ipsec.VirtualIPPool{
			"remote": {Name: "remote", Range: "10.9.0.0/24", Range6: "2001:db8:9::/64"},
		}}
		return cfg
	}
	one := func(local, remote string) func(*testing.T) *ipsec.IPsecConfig {
		return func(t *testing.T) *ipsec.IPsecConfig {
			return testIPsecConfig(holdPeer(t, "branch", "127.0.0.9", local, remote, 2000))
		}
	}
	changed := func(change func(*ipsec.IPsecConfig, *ipsec.SiteToSitePeer)) func(*testing.T) *ipsec.IPsecConfig {
		return func(t *testing.T) *ipsec.IPsecConfig {
			cfg := testIPsecConfig(holdPeer(t, "branch", "127.0.0.9", "10.0.0.0/8", "10.1.0.0/16", 2000))
			peer := cfg.Peers["branch"]
			change(cfg, &peer)
			cfg.Peers["branch"] = peer
			return cfg
		}
	}
	for _, tc := range []struct {
		name string
		cfg  func(*testing.T) *ipsec.IPsecConfig
		want []string
	}{
		{"two spokes", holdHub, []string{"spoke-a: 10.0.0.0/8 -> 10.1.0.0/16", "spoke-b: 10.0.0.0/8 -> 10.2.0.0/16"}},
		{"IPv6", one("2001:db8::/32", "2001:db8:1::/48"), []string{"branch: 2001:db8::/32 -> 2001:db8:1::/48"}},
		{"everything through the tunnel", one("10.1.0.0/16", "0.0.0.0/0"), []string{"branch: 10.1.0.0/16 -> 0.0.0.0/0"}},
		{"a pool", pool, []string{"clients: 0.0.0.0/0 -> 10.9.0.0/24", "clients: ::/0 -> 2001:db8:9::/64"}},
		{"no selector and no pool", one("", ""), nil},
		{"the wildcard on both sides", one("0.0.0.0/0", "0.0.0.0/0"), nil},
		{"one prefix on both sides", one("10.0.0.0/8", "10.0.0.0/8"), nil},
		{"a route-based peer", changed(func(_ *ipsec.IPsecConfig, p *ipsec.SiteToSitePeer) { p.VTIBind = "vti0" }), nil},
		{"transport mode", changed(func(_ *ipsec.IPsecConfig, p *ipsec.SiteToSitePeer) { p.Mode = dataplane.ModeTransport }), nil},
		{"VPP", changed(func(cfg *ipsec.IPsecConfig, _ *ipsec.SiteToSitePeer) { cfg.Backend = backendVPP }), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			holds := tunnelHolds(tc.cfg(t))
			if got := holdTexts(holds); !slices.Equal(got, tc.want) {
				t.Fatalf("holds:\n got %q\nwant %q", got, tc.want)
			}
			for i := range holds {
				if holds[i].Action != dataplane.SPActionDiscard || holds[i].Dir != dataplane.SADirOut ||
					holds[i].Role != dataplane.PolicyRoleTunnelHold || holds[i].Priority != dataplane.PriorityTunnelHold {
					t.Errorf("hold %q is action %v in %s with role %v at %d, want a drop in out at %d",
						holdTexts(holds)[i], holds[i].Action, dirLabel(holds[i].Dir), holds[i].Role, holds[i].Priority,
						int(dataplane.PriorityTunnelHold))
				}
			}
		})
	}
}

// VALIDATES: every hold stands behind the tunnels and the operator entries, and before each
// delivery entry, whatever the policy-priority of the peers; and no entry of a tunnel
// changes when another peer comes.
// Method: childInstalledPolicies of one Child SA at three priorities, beside the holds of a
// configuration with and without the other peer.
// PREVENTS: a commit that adds a peer and has to restart or rewrite a running tunnel, and a
// delivery entry that is tried before a hold.
// MUTATION: `Priority: inbound.Priority + 1` in appendChildDeliveryPolicy.
func TestRanksDoNotFollowOtherPeers(t *testing.T) {
	const orderMax = 1<<31 - 1
	ranks := []int{orderMax, dataplane.PriorityUnmatchedXFRMInterface, dataplane.PriorityTunnelHold, dataplane.PriorityTunnelDelivery,
		dataplane.PriorityTransitGate, dataplane.PriorityUnmatched}
	for i := 1; i < len(ranks); i++ {
		if ranks[i-1] >= ranks[i] {
			t.Errorf("rank %d (%d) does not stand before rank %d (%d)", i-1, ranks[i-1], i, ranks[i])
		}
	}
	for _, priority := range []uint32{1, 2000, orderMax} {
		child := &ChildSA{
			Owner: "spoke-b", Mode: modeTunnel, PolicyPriority: priority, forwardPolicy: true,
			TSLocal: mustCIDR(t, "10.0.0.0/8"), TSRemote: mustCIDR(t, "10.2.0.0/16"),
		}
		policies := childInstalledPolicies(child)
		delivery := policies[len(policies)-1]
		if delivery.Dir != dataplane.SADirOut || delivery.Action != dataplane.SPActionBypass {
			t.Fatalf("the last entry of the Child SA is not its delivery entry: %+v", delivery)
		}
		if delivery.Priority != dataplane.PriorityTunnelDelivery {
			t.Errorf("at policy-priority %d the delivery entry ranks at %d, want %d", priority, delivery.Priority, int(dataplane.PriorityTunnelDelivery))
		}
	}
	both := holdHub(t)
	alone := testIPsecConfig(both.Peers["spoke-b"])
	if got, want := holdTexts(tunnelHolds(both))[1:], holdTexts(tunnelHolds(alone)); !slices.Equal(got, want) {
		t.Errorf("the holds of spoke-b are %q beside spoke-a and %q alone", got, want)
	}
}

// holdCommitEntry is an operator entry for every protocol.
func holdCommitEntry(t *testing.T, action dataplane.SPAction, dir ipsec.SPDDirection, local, remote string, order uint32) ipsec.SPDPolicy {
	t.Helper()
	entry := orderTotalEntry(t, "entry", local, remote, order)
	entry.Protocol, entry.Action, entry.Direction = 0, action, dir
	return entry
}

// VALIDATES: rows 1 to 3 of what a commit says: the discard that drops what a tunnel
// brings is refused, or warned about for an unnamed tunnel; the spoke that no longer reaches
// a network of the hub; and the unnamed tunnel. The named way out of each is accepted and
// silent.
// Method: verifySPDOrder, the step of every commit door and of `ze config validate`, and
// tunnelWarnings, the answer of an accepted commit, over one configuration for each row.
// PREVENTS: an operator who loses traffic, or sends it in the clear, and is told nothing.
// MUTATION: `policy.Order < ...` in deliveredDiscards swaps the two orders; dropping the
// holds filter there refuses the covered discard; dropping the first netCovers of
// coveredLocal warns for each pair of spokes; dropping passedBefore keeps the warning beside
// the bypass.
func TestWhatACommitSaysAboutHolds(t *testing.T) {
	discard := func(local, remote string, order uint32) func(*testing.T, *ipsec.IPsecConfig) {
		return func(t *testing.T, cfg *ipsec.IPsecConfig) {
			cfg.Policies = map[string]ipsec.SPDPolicy{"drop": holdCommitEntry(t, dataplane.SPActionDiscard, ipsec.SPDDirBoth, local, remote, order)}
		}
	}
	// Out alone: the forwarding half of a both entry would have the selector of spoke-b's
	// forward entry, which another refusal names.
	discardDelivered := func(order uint32) func(*testing.T, *ipsec.IPsecConfig) {
		return func(t *testing.T, cfg *ipsec.IPsecConfig) {
			cfg.Policies = map[string]ipsec.SPDPolicy{"drop": holdCommitEntry(t, dataplane.SPActionDiscard, ipsec.SPDDirOut, "10.2.0.0/16", "10.0.0.0/8", order)}
		}
	}
	peers := func(list ...[4]string) func(*testing.T, *ipsec.IPsecConfig) {
		return func(t *testing.T, cfg *ipsec.IPsecConfig) {
			clear(cfg.Peers)
			for _, p := range list {
				priority, err := strconv.ParseUint(p[3], 10, 32)
				if err != nil {
					t.Fatalf("the fixture's priority: %v", err)
				}
				cfg.Peers[p[0]] = holdPeer(t, p[0], "127.0.0.9", p[1], p[2], uint32(priority))
			}
		}
	}
	headOffice := peers([4]string{"head-office", "0.0.0.0/0", "10.0.0.0/8", "2000"}, [4]string{"spoke-b", "10.0.0.0/24", "10.2.0.0/16", "1000"})
	toLAN := func(order uint32) func(*testing.T, *ipsec.IPsecConfig) {
		return func(t *testing.T, cfg *ipsec.IPsecConfig) {
			cfg.Policies = map[string]ipsec.SPDPolicy{"spoke-b-to-lan": holdCommitEntry(t, dataplane.SPActionBypass, ipsec.SPDDirOut, "10.2.0.0/16", "10.0.0.0/24", order)}
		}
	}
	unnamed := peers([4]string{"spoke-a", "", "", "2000"}, [4]string{"spoke-b", "10.0.0.0/8", "10.2.0.0/16", "1000"})
	type change = func(*testing.T, *ipsec.IPsecConfig)
	bypass := func(_ *testing.T, cfg *ipsec.IPsecConfig) { cfg.Unmatched = dataplane.SPActionBypass }
	vpp := func(_ *testing.T, cfg *ipsec.IPsecConfig) { cfg.Backend = backendVPP }
	pool := func(t *testing.T, cfg *ipsec.IPsecConfig) {
		peer := holdPeer(t, "clients", "127.0.0.9", "", "", 2000)
		peer.VirtualIP = &ipsec.VirtualIPBinding{Pool: "remote"}
		cfg.Peers = map[string]ipsec.SiteToSitePeer{"clients": peer}
		cfg.RemoteAccess = &ipsec.RemoteAccessConfig{Pools: map[string]ipsec.VirtualIPPool{"remote": {Name: "remote", Range: "10.9.0.0/24"}}}
	}
	for _, tc := range []struct {
		name    string
		changes []change
		// refused is a part of the refusal, and empty for a commit that goes in.
		refused string
		codes   []string
		// fix is a part of the first warning's fix.
		fix string
	}{
		{name: "two spokes"},
		{name: "a later discard", changes: []change{discard("10.0.0.0/8", "10.0.0.0/8", 4000)}, refused: "set vpn ipsec policy drop order 1999"},
		{name: "a later discard on the selector of a delivery entry", changes: []change{discardDelivered(4000)}, refused: "spoke-b brings"},
		{name: "the same one before the peers", changes: []change{discardDelivered(900)}},
		{name: "the first way out", changes: []change{discard("10.3.0.0/16", "10.0.0.0/8", 4000)}},
		{name: "the second way out", changes: []change{discard("10.0.0.0/8", "10.0.0.0/8", 1999)}},
		{name: "a discard that a hold covers", changes: []change{discard("10.2.0.0/16", "10.1.0.0/16", 4000)},
			codes: []string{warnCodeDiscardBehind}, fix: "set vpn ipsec policy drop order 1999"},
		{name: "a later discard for a pool", changes: []change{pool, discard("10.0.0.0/8", "10.0.0.0/8", 4000)}, refused: "clients brings"},
		{name: "a later discard for an unnamed tunnel", changes: []change{peers([4]string{"spoke-a", "", "", "2000"}), discard("10.0.0.0/8", "10.0.0.0/8", 4000)},
			codes: []string{warnCodeDiscardDelivered}, fix: "set vpn ipsec policy drop order 1999"},
		{name: "a later discard on VPP", changes: []change{discard("10.0.0.0/8", "10.0.0.0/8", 4000), vpp}},
		{name: "a head office", changes: []change{headOffice}, codes: []string{warnCodePeerCoversLocal}, fix: "set vpn ipsec site-to-site peer head-office icmp-error-check false"},
		{name: "a head office and the named bypass", changes: []change{headOffice, toLAN(900)}},
		// Another selector than that of spoke-b's own inbound entry, which the commit refuses.
		{name: "a head office and a bypass the other way", changes: []change{headOffice, func(t *testing.T, cfg *ipsec.IPsecConfig) {
			cfg.Policies = map[string]ipsec.SPDPolicy{"in": holdCommitEntry(t, dataplane.SPActionBypass, ipsec.SPDDirIn, "10.0.0.0/25", "10.2.0.0/16", 900)}
		}}, codes: []string{warnCodePeerCoversLocal}},
		{name: "a head office and a bypass behind it", changes: []change{headOffice, toLAN(2500)}, codes: []string{warnCodePeerCoversLocal}},
		{name: "a spoke behind the head office", changes: []change{
			peers([4]string{"head-office", "0.0.0.0/0", "10.0.0.0/8", "2000"}, [4]string{"spoke-b", "10.0.0.0/24", "10.2.0.0/16", "3000"}), toLAN(900),
		}, codes: []string{warnCodePeerCoversLocal}, fix: "set vpn ipsec site-to-site peer spoke-b policy-priority 1999"},
		{name: "a head office as wide as the local side", changes: []change{
			peers([4]string{"head-office", "0.0.0.0/0", "10.0.0.0/8", "2000"}, [4]string{"spoke-b", "10.0.0.0/8", "10.2.0.0/16", "1000"}),
		}, codes: []string{warnCodePeerCoversLocal}},
		{name: "one selector for each pair", changes: []change{
			peers([4]string{"spoke-a", "10.2.0.0/16", "10.1.0.0/16", "2000"}, [4]string{"spoke-b", "10.1.0.0/16", "10.2.0.0/16", "2000"}),
		}},
		{name: "an unnamed tunnel beside another", changes: []change{unnamed}, codes: []string{warnCodePeerCoversLocal, codeDoctorIPsecTunnelUnnamed}},
		{name: "an unnamed tunnel alone", changes: []change{peers([4]string{"spoke-a", "", "", "2000"})}},
		{name: "an unnamed tunnel alone under unmatched bypass", changes: []change{peers([4]string{"spoke-a", "", "", "2000"}), bypass}, codes: []string{codeDoctorIPsecTunnelUnnamed}},
		{name: "a pool under unmatched bypass", changes: []change{pool, bypass}},
		{name: "an unnamed tunnel on VPP", changes: []change{unnamed, vpp}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := holdHub(t)
			cfg.Unmatched = dataplane.SPActionDiscard
			for _, apply := range tc.changes {
				apply(t, cfg)
			}
			err := verifySPDOrder(cfg)
			if tc.refused != "" {
				refusal, ok := errors.AsType[*opererr.Error](err)
				if !ok {
					t.Fatalf("the commit answered %v, want an operator error", err)
				}
				if text := refusal.Problem() + " " + refusal.Why() + " " + refusal.Fix(); !strings.Contains(text, tc.refused) {
					t.Errorf("the refusal %q does not say %q", text, tc.refused)
				}
				return
			}
			if err != nil {
				t.Fatalf("the commit is refused: %v", err)
			}
			warnings := tunnelWarnings(cfg)
			codes := make([]string, 0, len(warnings))
			for i := range warnings {
				codes = append(codes, warnings[i].Code)
				if warnings[i].Severity != "info" {
					t.Errorf("warning %s has severity %q, which stops a commit", warnings[i].Code, warnings[i].Severity)
				}
			}
			if !slices.Equal(codes, tc.codes) {
				t.Fatalf("the commit warns with %q, want %q: %+v", codes, tc.codes, warnings)
			}
			if tc.fix != "" && !strings.Contains(warnings[0].Fix, tc.fix) {
				t.Errorf("the fix %q does not say %q", warnings[0].Fix, tc.fix)
			}
		})
	}
}

// holdSessionRoots answers the configuration of peerSelectorConfig as a whole-config map,
// with the remote side of its peer and with the one operator entry set to what passes a
// session, or to another network when local is empty.
func holdSessionRoots(t *testing.T, peerRemote, direction, local, remote, order string) map[string]any {
	t.Helper()
	if local == "" {
		local, remote = "198.51.100.0/24", "203.0.113.0/24"
	}
	text := strings.NewReplacer(
		`"remote": {"prefix": "10.1.0.0/24"}`, `"remote": {"prefix": "`+peerRemote+`"}`,
		`"local": {"prefix": "10.1.0.0/24"}`, `"local": {"prefix": "`+local+`"}`,
		`"remote": {"prefix": "10.2.0.0/24"}`, `"remote": {"prefix": "`+remote+`"}`,
		`"direction": "in",PROTOCOL`, `"direction": "`+direction+`",`,
		`"order": "500"`, `"order": "`+order+`"`,
	).Replace(peerSelectorConfig)
	var roots map[string]any
	if err := json.Unmarshal([]byte(text), &roots); err != nil {
		t.Fatalf("decode the fixture: %v", err)
	}
	return roots
}

// VALIDATES: row 4: a plain commit that gives the packets of the session that makes it to a
// tunnel is refused, and names `commit confirmed` and the bypass. One that changes nothing
// for the session is not.
// Method: refuseTunnelOverSession, the registered check, over a running and a new
// configuration. The session goes from 10.1.0.9 to 10.2.0.1, an address of this router.
// PREVENTS: an operator who ends his own session with the commit.
// MUTATION: answering nil for a taker that the running configuration does not have accepts
// the first two rows; `return out || in` in sessionPassedBefore accepts the one-way bypass;
// dropping its order test accepts the late one.
func TestCommitThatNamesItsSession(t *testing.T) {
	const other, names, wider = "10.9.0.0/24", "10.1.0.0/24", "10.1.0.0/16"
	plain := func(peerRemote string) map[string]any { return holdSessionRoots(t, peerRemote, "both", "", "", "500") }
	pass := func(direction, order string) map[string]any {
		return holdSessionRoots(t, names, direction, "10.2.0.1/32", "10.1.0.9/32", order)
	}
	session := sourceaccess.CommitOrigin{
		Surface: sourceaccess.SurfaceSSH, SupportsConfirm: true,
		RemoteAddr: netip.MustParseAddr("10.1.0.9"), LocalAddr: netip.MustParseAddr("10.2.0.1"),
	}
	elsewhere, unknown := session, session
	elsewhere.RemoteAddr = netip.MustParseAddr("192.0.2.77")
	unknown.RemoteAddr = netip.Addr{}
	for _, tc := range []struct {
		name      string
		origin    sourceaccess.CommitOrigin
		previous  map[string]any
		candidate map[string]any
		refused   bool
	}{
		{"the first tunnel", session, map[string]any{}, plain(names), true},
		{"a tunnel that widens", session, plain("10.1.0.128/25"), plain(wider), true},
		{"a tunnel that had it already", session, plain(names), plain(wider), false},
		{"nothing changes", session, plain(names), plain(names), false},
		{"another network", session, map[string]any{}, plain(other), false},
		{"another client", elsewhere, map[string]any{}, plain(names), false},
		{"a bypass before the peer", session, map[string]any{}, pass("both", "500"), false},
		{"a bypass behind the peer", session, map[string]any{}, pass("both", "3000"), true},
		{"a bypass one way", session, map[string]any{}, pass("out", "500"), true},
		{"the bypass goes", session, pass("both", "500"), plain(names), true},
		{"an unknown client and a new tunnel", unknown, plain(other), plain(names), true},
		{"an unknown client and the same tunnel", unknown, plain(names), pass("both", "500"), false},
		{"a running configuration that nobody read", session, nil, plain(names), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := refuseTunnelOverSession(tc.origin, tc.previous, tc.candidate)
			if !tc.refused {
				if err != nil {
					t.Fatalf("the commit is refused: %v", err)
				}
				return
			}
			refusal, ok := errors.AsType[*opererr.Error](err)
			if !ok {
				t.Fatalf("the commit answered %v, want an operator error", err)
			}
			if !strings.Contains(refusal.Fix(), "commit confirmed") {
				t.Errorf("the fix %q does not name commit confirmed", refusal.Fix())
			}
			if tc.origin.RemoteAddr.IsValid() && !strings.Contains(refusal.Fix(), "remote prefix 10.1.0.9/32") {
				t.Errorf("the fix %q does not name the bypass of the session", refusal.Fix())
			}
		})
	}
}

// holdDP is a dataplane with a forward lookup, which refuses the holds while refuse is set
// and keeps each hold while keep is set.
type holdDP struct {
	catchAllDP
	refuse, keep error
}

func (*holdDP) RequiresForwardPolicy() bool { return true }

func (d *holdDP) InstallPolicy(p dataplane.SPParams) error {
	if d.refuse != nil && p.Role == dataplane.PolicyRoleTunnelHold {
		return d.refuse
	}
	return d.catchAllDP.InstallPolicy(p)
}

func (d *holdDP) RemovePolicyParams(p dataplane.SPParams) error {
	if d.keep != nil && p.Role == dataplane.PolicyRoleTunnelHold {
		return d.keep
	}
	return d.catchAllDP.RemovePolicyParams(p)
}

// wantHolds fails the test unless the dataplane holds the holds want and no other.
func (d *holdDP) wantHolds(t *testing.T, step string, want ...string) {
	t.Helper()
	var held []dataplane.SPParams
	for key := range d.live {
		if p := d.live[key]; p.Role == dataplane.PolicyRoleTunnelHold {
			held = append(held, p)
		}
	}
	got := holdTexts(held)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Fatalf("%s: the dataplane holds\n got %q\nwant %q", step, got, want)
	}
}

// holdSessionOf answers the running session of a peer.
func holdSessionOf(state *ikeEngineState, name string) *PeerSession {
	peersMu.RLock()
	defer peersMu.RUnlock()
	return state.peers[name]
}

// VALIDATES: the holds follow each commit, a peer that the commit does not name keeps its
// session, a refused hold refuses a commit and puts the operator entries back, a start
// records it and the timed pass installs it, a hold the dataplane keeps is tried again, and
// the exit leaves none.
// Method: applyConfig, retryRefusedFinalEntries and releaseSPD over a dataplane that
// records what it holds.
// PREVENTS: a peer with no hold after a reload, a hold of a peer that left, and a start that
// forgets a refused one.
// MUTATION: dropping pruneHolds from the apply keeps the hold of the peer that left;
// dropping the removeHolds of a refused apply keeps that of a refused commit; dropping
// retryHolds from the timed pass leaves the refused one out.
func TestHoldsFollowAReload(t *testing.T) {
	const holdA, holdB = "spoke-a: 10.0.0.0/8 -> 10.1.0.0/16", "spoke-b: 10.0.0.0/8 -> 10.2.0.0/16"
	refusal := errors.New("the kernel has no memory for a policy")

	t.Run("commits", func(t *testing.T) {
		dp := &holdDP{}
		loadFailClosedBackend(t, dp)
		state := applyTestState(t)
		t.Cleanup(state.stopAllPeers)
		both := holdHub(t)
		onlyB := testIPsecConfig(both.Peers["spoke-b"])
		if err := state.applyConfig(onlyB, applyReload); err != nil {
			t.Fatalf("the first apply: %v", err)
		}
		dp.wantHolds(t, "one spoke", holdB)
		running := holdSessionOf(state, "spoke-b")
		if running == nil {
			t.Fatal("spoke-b has no session, so the test cannot tell a restart")
		}

		dp.refuse = refusal
		withEntry := holdHub(t)
		withEntry.Policies = map[string]ipsec.SPDPolicy{"drop": holdCommitEntry(t, dataplane.SPActionDiscard, ipsec.SPDDirOut, "10.0.0.0/8", "192.0.2.0/24", 900)}
		if err := state.applyConfig(withEntry, applyReload); !errors.Is(err, refusal) {
			t.Fatalf("a commit whose hold is refused answered %v, want the kernel's answer", err)
		}
		dp.wantHolds(t, "the refused commit", holdB)
		if len(state.installedSPD) != 0 {
			t.Errorf("the refused commit left its operator entries: %v", state.installedSPD)
		}
		dp.refuse = nil

		if err := state.applyConfig(both, applyReload); err != nil {
			t.Fatalf("adding spoke-a: %v", err)
		}
		dp.wantHolds(t, "two spokes", holdA, holdB)
		moved := holdHub(t)
		moved.Peers["spoke-a"] = holdPeer(t, "spoke-a", "127.0.0.9", "10.0.0.0/8", "10.4.0.0/16", 2000)
		if err := state.applyConfig(moved, applyReload); err != nil {
			t.Fatalf("changing spoke-a: %v", err)
		}
		dp.wantHolds(t, "spoke-a changed", "spoke-a: 10.0.0.0/8 -> 10.4.0.0/16", holdB)

		dp.keep = refusal
		if err := state.applyConfig(onlyB, applyReload); err != nil {
			t.Fatalf("removing spoke-a: %v", err)
		}
		dp.wantHolds(t, "the kernel keeps the hold", "spoke-a: 10.0.0.0/8 -> 10.4.0.0/16", holdB)
		dp.keep = nil
		state.retryRefusedFinalEntries()
		dp.wantHolds(t, "the next timed pass", holdB)

		unnamed := testIPsecConfig(both.Peers["spoke-b"], holdPeer(t, "spoke-c", "127.0.0.11", "", "", 3000))
		if err := state.applyConfig(unnamed, applyReload); err != nil {
			t.Fatalf("adding an unnamed peer: %v", err)
		}
		dp.wantHolds(t, "an unnamed peer", holdB)
		if holdSessionOf(state, "spoke-b") != running {
			t.Error("spoke-b was restarted by commits that do not name it")
		}
		state.stopAllPeers()
		state.releaseSPD(dp, state.log)
		dp.wantHolds(t, "the exit")
	})

	t.Run("a start", func(t *testing.T) {
		dp := &holdDP{refuse: refusal}
		loadFailClosedBackend(t, dp)
		state := applyTestState(t)
		t.Cleanup(state.stopAllPeers)
		if err := state.applyConfig(holdHub(t), applyStartup); err != nil {
			t.Fatalf("the start: %v", err)
		}
		dp.wantHolds(t, "the refused start")
		findings := answerSPDInstall(state)
		if len(findings) != 2 || findings[0].Code != codeDoctorIPsecSPDInstallRefused || !strings.Contains(findings[0].Message, "spoke-a") {
			t.Fatalf("the doctor answers %+v, want one %s for each spoke", findings, codeDoctorIPsecSPDInstallRefused)
		}
		dp.refuse = nil
		state.retryRefusedFinalEntries()
		dp.wantHolds(t, "the timed pass", holdA, holdB)
		if findings := answerSPDInstall(state); len(findings) != 0 {
			t.Errorf("the doctor still answers %+v", findings)
		}
	})
}

// VALIDATES: `ze doctor` reports an unnamed tunnel from the configuration alone, is silent for
// one that names its networks, and says so when it has no configuration to read.
// Method: checkIPsecTunnelUnnamed over peerSelectorConfig under `unmatched bypass`, whose peer
// then has one prefix on both sides, and two.
// PREVENTS: a start, which warns about nothing, with a tunnel that leaks while it is down.
// MUTATION: answering nil from unnamedTunnelWarnings leaves the first case without a finding.
func TestDoctorNamesAnUnnamedTunnel(t *testing.T) {
	bypass := strings.NewReplacer("PROTOCOL", "", `"interface": "eth0",`, `"interface": "eth0", "unmatched": "bypass",`).Replace(peerSelectorConfig)
	unnamed := strings.Replace(bypass, `{"local": {"prefix": "10.2.0.0/24"}, "remote": {"prefix": "10.1.0.0/24"}}`,
		`{"local": {"prefix": "10.1.0.0/24"}, "remote": {"prefix": "10.1.0.0/24"}}`, 1)
	if unnamed == bypass {
		t.Fatal("the fixture's traffic-selector is not where the test looks for it")
	}
	findings := func(text string) []rpc.DoctorCheckDiagnostic {
		var raw map[string]any
		if err := json.Unmarshal([]byte(text), &raw); err != nil {
			t.Fatalf("decode the fixture: %v", err)
		}
		tree, err := config.TreeFromPluginMap(raw)
		if err != nil {
			t.Fatalf("build the tree: %v", err)
		}
		return checkIPsecTunnelUnnamed(registry.DoctorCheckContext{Tree: tree})
	}
	got := findings(unnamed)
	if len(got) != 1 || got[0].Code != codeDoctorIPsecTunnelUnnamed || got[0].Severity != severityWarning || !strings.Contains(got[0].Message, "peer cpe") {
		t.Fatalf("the doctor answers %+v for an unnamed tunnel, want one %s that names cpe", got, codeDoctorIPsecTunnelUnnamed)
	}
	if got := findings(bypass); len(got) != 0 {
		t.Errorf("the doctor answers %+v for a tunnel that names its networks", got)
	}
	if got := checkIPsecTunnelUnnamed(registry.DoctorCheckContext{}); len(got) != 1 {
		t.Errorf("the doctor answers %+v with no configuration to read, want one finding that says so", got)
	}
}
