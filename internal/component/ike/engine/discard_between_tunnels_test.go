// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- The holds: what a commit says
// Related: discard_between_tunnels.go -- the refusal and the warning judged here
// Related: tunnel_hold_test.go -- holdPeer and holdCommitEntry, the peers and the entries
// Related: forward_entry_integration_linux_test.go -- the packets that such an order stops

package engine

import (
	"bytes"
	"errors"
	"log/slog"
	"maps"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	betweenHub    = "10.0.0.0/8"
	betweenSpokeA = "10.1.0.0/16"
	betweenSpokeB = "10.2.0.0/16"
	betweenEntry  = "apart"
	betweenAny    = "0.0.0.0/0"
	// betweenStops ends the way out of each warning.
	betweenStops = " (the entry is then tried before the tunnel of each policy-based peer that it meets, " +
		"and stops what it names there, unless an entry of yours with a lower order passes it)"
)

var betweenSet = regexp.MustCompile(`set vpn ipsec (policy|site-to-site peer) (\S+) (order|policy-priority) (\d+)`)

// obey carries out each command of fix that sets an order or a policy-priority, and fails the
// test when there is none, or when the commit of what it makes is refused or speaks about a
// discard again.
func obey(t *testing.T, cfg *ipsec.IPsecConfig, fix string) {
	t.Helper()
	next := *cfg
	next.Peers, next.Policies = maps.Clone(cfg.Peers), maps.Clone(cfg.Policies)
	commands := betweenSet.FindAllStringSubmatch(fix, -1)
	if len(commands) == 0 {
		t.Fatalf("the fix %q has no command", fix)
	}
	for _, command := range commands {
		number, err := strconv.ParseUint(command[4], 10, 31)
		if err != nil || number == 0 {
			t.Fatalf("the fix %q has a number that no commit takes: %v", fix, err)
		}
		if command[3] == "order" {
			entry := next.Policies[command[2]]
			entry.Order = uint32(number)
			next.Policies[command[2]] = entry
			continue
		}
		peer := next.Peers[command[2]]
		peer.PolicyPriority = uint32(number)
		next.Peers[command[2]] = peer
	}
	if refusal := betweenRefusal(t, &next); refusal != nil {
		t.Errorf("the commit refuses what %q says: %v", fix, refusal)
	}
	for _, code := range []string{warnCodeDiscardBetween, warnCodeDiscardBehind, warnCodeDiscardDelivered} {
		if got := discardWarnings(&next, code); len(got) != 0 {
			t.Errorf("the commit warns after what %q says: %+v", fix, got)
		}
	}
}

// betweenTunnels is a hub with two spokes at the two ranks, and one discard. Its dimensions
// are those of the defect: the hub has 10.0.0.0/8 on its own side of both tunnels.
func betweenTunnels(t *testing.T, rankA, rankB uint32, dir ipsec.SPDDirection, local, remote string, order uint32) *ipsec.IPsecConfig {
	t.Helper()
	cfg := testIPsecConfig(
		holdPeer(t, "spoke-a", "127.0.0.9", betweenHub, betweenSpokeA, rankA),
		holdPeer(t, "spoke-b", "127.0.0.10", betweenHub, betweenSpokeB, rankB),
	)
	cfg.Unmatched = dataplane.SPActionDiscard
	cfg.Policies = map[string]ipsec.SPDPolicy{betweenEntry: holdCommitEntry(t, dataplane.SPActionDiscard, dir, local, remote, order)}
	return cfg
}

// betweenRefusal answers the refusal of the commit of cfg, or nil when it goes in.
func betweenRefusal(t *testing.T, cfg *ipsec.IPsecConfig) *opererr.Error {
	t.Helper()
	err := verifySPDOrder(cfg)
	if err == nil {
		return nil
	}
	refusal, ok := errors.AsType[*opererr.Error](err)
	if !ok {
		t.Fatalf("the commit answered %v, want an operator error", err)
	}
	return refusal
}

// betweenWarnings answers the warnings of the commit of cfg about a discard between tunnels.
func betweenWarnings(cfg *ipsec.IPsecConfig) []rpc.VerifyWarning {
	return discardWarnings(cfg, warnCodeDiscardBetween)
}

// discardWarnings answers the warnings of the commit of cfg with the code.
func discardWarnings(cfg *ipsec.IPsecConfig, code string) []rpc.VerifyWarning {
	var found []rpc.VerifyWarning
	for _, warning := range tunnelWarnings(cfg) {
		if warning.Code == code {
			found = append(found, warning)
		}
	}
	return found
}

// VALIDATES: a discard that has an order between two tunnels, and no other purpose than to
// stop what the later one brings for the earlier one, is refused with the order that works.
// The same entry with that order goes in and is silent. A start logs the refusal at Error
// under the code that `ze doctor` reports it with.
// Method: verifySPDOrder, the step of every commit door and of `ze config validate`, over one
// configuration for each way to write the entry, and warnSPDOrderAtStart with a captured log.
// PREVENTS: an operator whose spokes reach each other although he wrote an entry against it.
// MUTATION: `min` for `max` in judgeHalf takes every row for one behind both tunnels, and the
// commit goes in. Dropping the FWD half in forwardedHalves accepts the "in" row.
// Leaving discardBetweenTunnelsRefusals out of spdOrderRefusals accepts all of them and logs
// nothing.
func TestDiscardBetweenTwoTunnels(t *testing.T) {
	for _, tc := range []struct {
		name          string
		dir           ipsec.SPDDirection
		local, remote string
		rankB, order  uint32
		fix           string
		worksAt       uint32
	}{
		{"out", ipsec.SPDDirOut, betweenSpokeA, betweenSpokeB, 1000, 1500, "set vpn ipsec policy apart order 999", 999},
		{"in", ipsec.SPDDirIn, betweenSpokeB, betweenSpokeA, 1000, 1500, "set vpn ipsec policy apart order 999", 999},
		{"both, from spoke-a", ipsec.SPDDirBoth, betweenSpokeA, betweenSpokeB, 1000, 1500, "set vpn ipsec policy apart order 999", 999},
		{"both, from spoke-b", ipsec.SPDDirBoth, betweenSpokeB, betweenSpokeA, 1000, 1500, "set vpn ipsec policy apart order 999", 999},
		{"the order of an entry that names none", ipsec.SPDDirBoth, betweenSpokeA, betweenSpokeB, 900, 1000, "set vpn ipsec policy apart order 899", 899},
		{"a part of the two networks", ipsec.SPDDirOut, "10.1.7.0/24", "10.2.9.9/32", 1000, 1500, "set vpn ipsec policy apart order 999", 999},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := betweenTunnels(t, 2000, tc.rankB, tc.dir, tc.local, tc.remote, tc.order)
			refusal := betweenRefusal(t, cfg)
			if refusal == nil {
				t.Fatal("the commit goes in, and the entry stops nothing")
			}
			for _, want := range []string{"vpn ipsec policy apart", "the tunnel of site-to-site peer spoke-a", "for site-to-site peer spoke-b"} {
				if !strings.Contains(refusal.Problem(), want) {
					t.Errorf("the problem %q does not name %q", refusal.Problem(), want)
				}
			}
			if refusal.Fix() != tc.fix {
				t.Errorf("the fix is %q, want %q", refusal.Fix(), tc.fix)
			}
			if got := betweenWarnings(cfg); len(got) != 0 {
				t.Errorf("the refused entry is warned about too: %+v", got)
			}

			var logged bytes.Buffer
			warnSPDOrderAtStart(cfg, slog.New(slog.NewTextHandler(&logged, nil)))
			for _, want := range []string{"level=ERROR", "code=config-plugin-verify", "does not stop what the tunnel of site-to-site peer spoke-a brings", tc.fix} {
				if !strings.Contains(logged.String(), want) {
					t.Errorf("the start logs %q, which does not say %q", logged.String(), want)
				}
			}

			cfg = betweenTunnels(t, 2000, tc.rankB, tc.dir, tc.local, tc.remote, tc.worksAt)
			if refusal := betweenRefusal(t, cfg); refusal != nil {
				t.Errorf("the named order is refused: %v", refusal)
			}
			if got := betweenWarnings(cfg); len(got) != 0 {
				t.Errorf("the named order is warned about: %+v", got)
			}
		})
	}
}

// VALIDATES: the refusal makes room before a first peer with the rank 1, which no order is
// before.
// Method: as TestDiscardBetweenTwoTunnels, with spoke-b at 1.
// PREVENTS: a fix with an order that the commit refuses.
// MUTATION: dropping the steps of orderBefore in reorder leaves the policy-priority out.
func TestDiscardBetweenTwoTunnelsMakesRoom(t *testing.T) {
	cfg := betweenTunnels(t, 2000, 1, ipsec.SPDDirOut, betweenSpokeA, betweenSpokeB, 1500)
	refusal := betweenRefusal(t, cfg)
	if refusal == nil {
		t.Fatal("the commit goes in")
	}
	if want := "set vpn ipsec site-to-site peer spoke-b policy-priority 3; set vpn ipsec policy apart order 2"; refusal.Fix() != want {
		t.Errorf("the fix is %q, want %q", refusal.Fix(), want)
	}
	obey(t, cfg, refusal.Fix())
}

// VALIDATES: a discard with direction in stops what spoke-a brings for spoke-b only with an
// order before both tunnels, because the inbound entry of spoke-a is in FWD too. The refusal
// says that it is the tunnel of spoke-a that lets the packets in. With direction out the same
// order is before the tunnel that carries them on, so the entry works and goes in. With
// direction both the message says that the entry stops neither way.
// Method: verifySPDOrder and tunnelWarnings over one configuration for each row, as it is,
// with the order that the refusal names, and with direction out.
// PREVENTS: an entry that a commit takes in silence, and that stops nothing.
// MUTATION: y.rank() for x.rank() in judgeHalf accepts the "in" row, and takes "nor the other
// way round" out of the other one. Dropping the last case of why says of the "in" row that
// spoke-b at 2000 takes the packets.
func TestDiscardBehindTheTunnelThatBrings(t *testing.T) {
	const apart = "vpn ipsec policy apart (discard, order 1500) does not stop what the tunnel of site-to-site peer spoke-a brings for site-to-site peer spoke-b"
	for _, tc := range []struct {
		name          string
		rankA, rankB  uint32
		dir           ipsec.SPDDirection
		local, remote string
		problem, why  string
	}{
		{
			"in", 1000, 2000, ipsec.SPDDirIn, betweenSpokeB, betweenSpokeA, apart,
			"The policy-priority of spoke-a is 1000, so its tunnel lets these packets in before the discard is tried, " +
				"and a discard with direction in is not tried again on their way out",
		},
		{
			"both", 2000, 1000, ipsec.SPDDirBoth, betweenSpokeA, betweenSpokeB, apart + ", nor the other way round",
			"The policy-priority of spoke-b is 1000, so its tunnel takes these packets before the discard is tried",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			refusal := betweenRefusal(t, betweenTunnels(t, tc.rankA, tc.rankB, tc.dir, tc.local, tc.remote, 1500))
			if refusal == nil {
				t.Fatal("the commit goes in, and the entry stops nothing")
			}
			if refusal.Problem() != tc.problem {
				t.Errorf("the problem is %q, want %q", refusal.Problem(), tc.problem)
			}
			if refusal.Why() != tc.why {
				t.Errorf("the reason is %q, want %q", refusal.Why(), tc.why)
			}
			if want := "set vpn ipsec policy apart order 999"; refusal.Fix() != want {
				t.Errorf("the fix is %q, want %q", refusal.Fix(), want)
			}
			cfg := betweenTunnels(t, tc.rankA, tc.rankB, tc.dir, tc.local, tc.remote, 999)
			if refusal := betweenRefusal(t, cfg); refusal != nil {
				t.Errorf("the named order is refused: %v", refusal)
			}
			if got := betweenWarnings(cfg); len(got) != 0 {
				t.Errorf("the named order is warned about: %+v", got)
			}
		})
	}

	cfg := betweenTunnels(t, 1000, 2000, ipsec.SPDDirOut, betweenSpokeA, betweenSpokeB, 1500)
	if refusal := betweenRefusal(t, cfg); refusal != nil {
		t.Errorf("out: the entry is before the tunnel of spoke-b and works, and is refused: %v", refusal)
	}
	if got := betweenWarnings(cfg); len(got) != 0 {
		t.Errorf("out: the entry works, and is warned about: %+v", got)
	}

	// One bit wider than spoke-a, so it warns. The order that it names passes spoke-a alone.
	warnings := betweenWarnings(betweenTunnels(t, 1000, 2000, ipsec.SPDDirIn, betweenSpokeB, "10.0.0.0/15", 1500))
	if len(warnings) != 1 {
		t.Fatalf("the wider entry has %d warnings, want 1: %+v", len(warnings), warnings)
	}
	if want := "set vpn ipsec policy apart order 999" + betweenStops; warnings[0].Fix != want {
		t.Errorf("the fix is %q, want %q", warnings[0].Fix, want)
	}
}

// VALIDATES: which discards between, before or beside two tunnels a commit accepts in
// silence, and which it accepts with a warning: one that is a single bit wider than the two
// networks on either side, and one for a peer that names no network.
// Method: verifySPDOrder and tunnelWarnings over one configuration for each row.
// PREVENTS: a commit that takes a useful entry away, and an operator who is not told that the
// entry does not stop what the tunnels exchange.
// MUTATION: `narrow = true` after the loop over the pairs in outranked refuses or silences the
// warned rows. Dropping the unnamed test in judgeHalf refuses "a peer that names no network".
// Giving t.forward each of peer.carried in newDiscardJudge warns about "in, before spoke-a".
// Dropping the try for brings silences "in, behind spoke-b".
func TestDiscardBetweenTwoTunnelsThatIsAccepted(t *testing.T) {
	type change = func(*testing.T, *ipsec.IPsecConfig)
	none := func(*testing.T, *ipsec.IPsecConfig) {}
	vpp := func(_ *testing.T, cfg *ipsec.IPsecConfig) { cfg.Backend = backendVPP }
	unnamed := func(t *testing.T, cfg *ipsec.IPsecConfig) {
		cfg.Peers["spoke-a"] = holdPeer(t, "spoke-a", "127.0.0.9", "", "", 2000)
	}
	pairs := func(t *testing.T, cfg *ipsec.IPsecConfig) {
		cfg.Peers["spoke-a"] = holdPeer(t, "spoke-a", "127.0.0.9", betweenSpokeB, betweenSpokeA, 2000)
		cfg.Peers["spoke-b"] = holdPeer(t, "spoke-b", "127.0.0.10", betweenSpokeA, betweenSpokeB, 1000)
	}
	otherProtocol := func(_ *testing.T, cfg *ipsec.IPsecConfig) {
		peer := cfg.Peers["spoke-a"]
		peer.TrafficSelectors[0].Protocol = protoTCP
		entry := cfg.Policies[betweenEntry]
		entry.Protocol = protoUDP
		cfg.Policies[betweenEntry] = entry
	}
	for _, tc := range []struct {
		name          string
		rankA, rankB  uint32
		dir           ipsec.SPDDirection
		local, remote string
		order         uint32
		change        change
		warned        bool
	}{
		{"before both tunnels", 2000, 1000, ipsec.SPDDirBoth, betweenSpokeA, betweenSpokeB, 900, none, false},
		{"a network that spoke-a does not bring", 2000, 1000, ipsec.SPDDirOut, "10.3.0.0/16", betweenSpokeB, 1500, none, false},
		{"a network that spoke-b does not carry", 2000, 1000, ipsec.SPDDirOut, betweenSpokeA, "10.3.0.0/16", 1500, none, false},
		{"both peers at one number", 2000, 2000, ipsec.SPDDirBoth, betweenSpokeA, betweenSpokeB, 1500, none, false},
		{"another protocol than the tunnel", 2000, 1000, ipsec.SPDDirOut, betweenSpokeA, betweenSpokeB, 1500, otherProtocol, false},
		{"on VPP", 2000, 1000, ipsec.SPDDirOut, betweenSpokeA, betweenSpokeB, 1500, vpp, false},
		{"out, one bit wider than spoke-a", 2000, 1000, ipsec.SPDDirOut, "10.0.0.0/15", betweenSpokeB, 1500, none, true},
		{"out, one bit wider than spoke-b", 2000, 1000, ipsec.SPDDirOut, betweenSpokeA, "10.2.0.0/15", 1500, none, true},
		{"in, one bit wider than spoke-a", 2000, 1000, ipsec.SPDDirIn, betweenSpokeB, "10.0.0.0/15", 1500, none, true},
		{"in, one bit wider than spoke-b", 2000, 1000, ipsec.SPDDirIn, "10.2.0.0/15", betweenSpokeA, 1500, none, true},
		{"a peer that names no network", 2000, 1000, ipsec.SPDDirOut, betweenSpokeA, betweenSpokeB, 1500, unnamed, true},
		{"in, before spoke-a, where the two tunnels have one selector", 2000, 1000, ipsec.SPDDirIn, "10.2.0.0/15", "10.0.0.0/15", 1500, pairs, false},
		{"in, behind spoke-b, where the two tunnels have one selector", 2000, 1000, ipsec.SPDDirIn, "0.0.0.0/0", "0.0.0.0/0", 1500, pairs, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := betweenTunnels(t, tc.rankA, tc.rankB, tc.dir, tc.local, tc.remote, tc.order)
			tc.change(t, cfg)
			if refusal := betweenRefusal(t, cfg); refusal != nil {
				t.Fatalf("the commit is refused: %v", refusal)
			}
			warnings := betweenWarnings(cfg)
			if !tc.warned {
				if len(warnings) != 0 {
					t.Errorf("the commit warns: %+v", warnings)
				}
				return
			}
			if len(warnings) != 1 {
				t.Fatalf("the commit has %d warnings about the entry, want 1: %+v", len(warnings), warnings)
			}
			if warnings[0].Severity != rpc.VerifyWarningSeverityInfo {
				t.Errorf("the warning has severity %q, which stops a commit", warnings[0].Severity)
			}
			if want := "set vpn ipsec policy apart order 999" + betweenStops; warnings[0].Fix != want {
				t.Errorf("the fix is %q, want %q", warnings[0].Fix, want)
			}
			obey(t, cfg, warnings[0].Fix)
		})
	}
}

// VALIDATES: a discard with an order behind both tunnels, and no other purpose than to stop
// what one brings for the other, goes in with one warning. The warning names the entry, both
// peers with their policy-priority and the order that works, and says that the entry drops a
// packet at most while the tunnel that the packet has to go into is down. It does not say that
// Ze drops the packets without the entry, because a bypass of the operator behind it would
// pass them then. With that order the commit is silent.
// Method: verifySPDOrder and tunnelWarnings over one configuration for each row, as it is and
// with the order that the warning names. The message is compared whole.
// PREVENTS: an operator who wrote an entry to keep two spokes apart, and is not told that it
// does nothing while both tunnels are up; and one who deletes the entry on the word of Ze, and
// opens a leak.
// MUTATION: `return d, d.between` in outranked silences every row. One more sentence in
// outrankedDiscardWarnings, or one rank less in why, changes each message. The last
// of tunnels for the first one in reorder names 1999. Dropping the try for brings in judgeHalf
// silences "behind an earlier discard that comes too late".
func TestDiscardBehindBothTunnels(t *testing.T) {
	none := func(*testing.T, *ipsec.IPsecConfig) {}
	pairs := func(t *testing.T, cfg *ipsec.IPsecConfig) {
		cfg.Peers["spoke-a"] = holdPeer(t, "spoke-a", "127.0.0.9", betweenSpokeB, betweenSpokeA, 2000)
		cfg.Peers["spoke-b"] = holdPeer(t, "spoke-b", "127.0.0.10", betweenSpokeA, betweenSpokeB, 1000)
	}
	// FWD holds it behind the inbound entry of spoke-a at 1000, which takes the packets first.
	late := func(t *testing.T, cfg *ipsec.IPsecConfig) {
		cfg.Policies["late"] = holdCommitEntry(t, dataplane.SPActionDiscard, ipsec.SPDDirIn, betweenHub, betweenHub, 1500)
	}
	const aForB = "the tunnel of site-to-site peer spoke-a brings for site-to-site peer spoke-b"
	for _, tc := range []struct {
		name          string
		rankA, rankB  uint32
		dir           ipsec.SPDDirection
		local, remote string
		change        func(*testing.T, *ipsec.IPsecConfig)
		problem       string
		worksAt       uint32
	}{
		{"out", 2000, 1000, ipsec.SPDDirOut, betweenSpokeA, betweenSpokeB, none, aForB, 999},
		{"in", 2000, 1000, ipsec.SPDDirIn, betweenSpokeB, betweenSpokeA, none, aForB, 999},
		{"both", 2000, 1000, ipsec.SPDDirBoth, betweenSpokeA, betweenSpokeB, none, aForB + ", nor the other way round", 999},
		{"both peers at one number", 2000, 2000, ipsec.SPDDirOut, betweenSpokeA, betweenSpokeB, none, aForB, 1999},
		{"in, with the tunnel that brings first", 1000, 2000, ipsec.SPDDirIn, betweenSpokeB, betweenSpokeA, none, aForB, 999},
		{"a part of the two networks", 2000, 1000, ipsec.SPDDirOut, "10.1.7.0/24", "10.2.9.9/32", none, aForB, 999},
		{"one selector for each pair", 2000, 1000, ipsec.SPDDirIn, betweenSpokeB, "10.1.7.0/24", pairs, aForB, 999},
		{"behind an earlier discard that comes too late", 1000, 2000, ipsec.SPDDirIn, betweenSpokeB, betweenSpokeA, late, aForB, 999},
	} {
		t.Run(tc.name, func(t *testing.T) {
			commit := func(order uint32) []rpc.VerifyWarning {
				cfg := betweenTunnels(t, tc.rankA, tc.rankB, tc.dir, tc.local, tc.remote, order)
				tc.change(t, cfg)
				if refusal := betweenRefusal(t, cfg); refusal != nil {
					t.Fatalf("the commit with order %d is refused: %v", order, refusal)
				}
				return discardWarnings(cfg, warnCodeDiscardBehind)
			}
			warnings := commit(4000)
			if len(warnings) != 1 {
				t.Fatalf("the commit has %d warnings about the entry, want 1: %+v", len(warnings), warnings)
			}
			if warnings[0].Severity != rpc.VerifyWarningSeverityInfo {
				t.Errorf("the warning has severity %q, which stops a commit", warnings[0].Severity)
			}
			message := "vpn ipsec policy apart (discard, order 4000) does not stop what " + tc.problem +
				". The policy-priority of spoke-b is " + strconv.Itoa(int(tc.rankB)) + " and that of spoke-a is " + strconv.Itoa(int(tc.rankA)) +
				", so their tunnels take these packets before the discard is tried. " +
				"The discard drops a packet at most while the tunnel that it has to go into is down."
			if warnings[0].Message != message {
				t.Errorf("the message is %q, want %q", warnings[0].Message, message)
			}
			order := strconv.Itoa(int(tc.worksAt))
			if want := "set vpn ipsec policy apart order " + order + betweenStops; warnings[0].Fix != want {
				t.Errorf("the fix is %q, want %q", warnings[0].Fix, want)
			}
			if got := commit(tc.worksAt); len(got) != 0 {
				t.Errorf("the named order is warned about: %+v", got)
			}
		})
	}
}

// VALIDATES: which discards behind both tunnels a commit accepts without that warning.
// Method: verifySPDOrder and tunnelWarnings over one configuration for each row, with the
// entry at 4000 in the in direction, which no other judgment of a discard reads.
// PREVENTS: a warning about the entry that says what to do with the packets no tunnel takes,
// and one that is wrong because no hold drops the packets of an unnamed tunnel.
// MUTATION: `return d, true` at the end of outranked warns about the two wider rows. Dropping
// the unnamed test in judgeHalf warns about the two unnamed ones, and dropping its loop over
// the discards about the last row.
func TestDiscardBehindBothTunnelsThatIsSilent(t *testing.T) {
	none := func(*testing.T, *ipsec.IPsecConfig) {}
	vpp := func(_ *testing.T, cfg *ipsec.IPsecConfig) { cfg.Backend = backendVPP }
	unnamed := func(name, address string, rank uint32) func(*testing.T, *ipsec.IPsecConfig) {
		return func(t *testing.T, cfg *ipsec.IPsecConfig) {
			cfg.Peers[name] = holdPeer(t, name, address, "", "", rank)
		}
	}
	earlier := func(t *testing.T, cfg *ipsec.IPsecConfig) {
		cfg.Policies["earlier"] = holdCommitEntry(t, dataplane.SPActionDiscard, ipsec.SPDDirIn, betweenHub, betweenHub, 900)
	}
	for _, tc := range []struct {
		name          string
		local, remote string
		change        func(*testing.T, *ipsec.IPsecConfig)
	}{
		{"one bit wider than spoke-a", betweenSpokeB, "10.0.0.0/15", none},
		{"one bit wider than spoke-b", "10.2.0.0/15", betweenSpokeA, none},
		{"a network that no tunnel brings", betweenSpokeB, "10.3.0.0/16", none},
		{"the tunnel that brings names no network", betweenSpokeB, betweenSpokeA, unnamed("spoke-a", "127.0.0.9", 2000)},
		{"the tunnel that carries names no network", betweenSpokeB, betweenSpokeA, unnamed("spoke-b", "127.0.0.10", 1000)},
		{"on VPP", betweenSpokeB, betweenSpokeA, vpp},
		{"an earlier discard names the packets", betweenSpokeB, betweenSpokeA, earlier},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := betweenTunnels(t, 2000, 1000, ipsec.SPDDirIn, tc.local, tc.remote, 4000)
			tc.change(t, cfg)
			if refusal := betweenRefusal(t, cfg); refusal != nil {
				t.Fatalf("the commit is refused: %v", refusal)
			}
			if got := discardWarnings(cfg, warnCodeDiscardBehind); len(got) != 0 {
				t.Errorf("the commit warns: %+v", got)
			}
		})
	}
}

// VALIDATES: the warning makes room when both tunnels have the first ranks, and the commit of
// what it names is silent.
// Method: as TestDiscardBehindBothTunnels, with the peers at 1 and 2.
// PREVENTS: a way out that puts the entry beside one of the two tunnels, which the commit
// refuses.
// MUTATION: `t.rank() > 1` in reorder leaves spoke-b at 2.
func TestDiscardBehindBothTunnelsMakesRoom(t *testing.T) {
	cfg := betweenTunnels(t, 1, 2, ipsec.SPDDirBoth, betweenSpokeA, betweenSpokeB, 4000)
	warnings := discardWarnings(cfg, warnCodeDiscardBehind)
	if len(warnings) != 1 {
		t.Fatalf("the commit has %d warnings about the entry, want 1: %+v", len(warnings), warnings)
	}
	want := "set vpn ipsec site-to-site peer spoke-a policy-priority 3; set vpn ipsec site-to-site peer spoke-b policy-priority 3; " +
		"set vpn ipsec policy apart order 2"
	if !strings.HasPrefix(warnings[0].Fix, want) {
		t.Errorf("the fix is %q, want %q first", warnings[0].Fix, want)
	}
	obey(t, cfg, warnings[0].Fix)
}

// redirectEntry is a discard of ICMP redirects, as the guide writes `no-redirect`.
func redirectEntry(t *testing.T, local, remote string, order uint32) ipsec.SPDPolicy {
	t.Helper()
	entry := holdCommitEntry(t, dataplane.SPActionDiscard, ipsec.SPDDirIn, local, remote, order)
	entry.Protocol, entry.ICMP = 1, ipsec.ICMPSelector{HasType: true, Type: 5}
	return entry
}

// VALIDATES: a wide discard between tunnels goes in with one warning. It names the first
// tunnel before the entry with what that one does to the packets, and how many more there
// are, and an order before all of them that no other entry has. With that order the commit
// is silent. An entry of the operator for what one branch sends to another is accepted
// beside it, and leaves the warning, which is still true of the other packets.
// Method: verifySPDOrder and tunnelWarnings over three branches, as the entry is and after
// the commands of the warning. Message and fix are compared whole.
// PREVENTS: a warning that leaves tunnels out, says something else than the kernel does, or
// names an order that the next commit refuses.
// MUTATION: dropping d.more++ takes "1 more" out. `here[i].brings = true` in judgeHalf says
// "brings" in the out row, and `here[i].takes = true` says "takes" in the row of what is only
// brought. Dropping the test of the rank in front of passages counts the tunnels behind the
// entry. Dropping the orders test in reorder names 899 beside the entry that has it.
func TestWideDiscardNamesTheFirstTunnel(t *testing.T) {
	wide := func(t *testing.T, dir ipsec.SPDDirection, local, remote string, order uint32) ipsec.SPDPolicy {
		t.Helper()
		return holdCommitEntry(t, dataplane.SPActionDiscard, dir, local, remote, order)
	}
	pass := holdCommitEntry(t, dataplane.SPActionBypass, ipsec.SPDDirIn, "192.0.2.0/24", "198.51.100.0/24", 899)
	own := redirectEntry(t, betweenSpokeB, betweenSpokeA, 898)
	for _, tc := range []struct {
		name         string
		ranks        [3]uint32
		entry        ipsec.SPDPolicy
		beside       map[string]ipsec.SPDPolicy
		packets, why string
		fix          string
	}{
		{
			"the entry of the guide", [3]uint32{900, 900, 2000}, redirectEntry(t, betweenAny, betweenAny, 1000), nil,
			"branch-1 brings them or takes them", "branch-1 is 900, so its tunnel comes before the discard. The same is true of 1 more", "order 899",
		},
		{
			"out, only taken", [3]uint32{2000, 900, 3000}, wide(t, ipsec.SPDDirOut, betweenSpokeA, "10.2.0.0/15", 1500), nil,
			"branch-2 takes them", "branch-2 is 900, so its tunnel comes before the discard", "order 899",
		},
		{
			"in, only brought", [3]uint32{900, 2000, 3000}, wide(t, ipsec.SPDDirIn, "10.2.0.0/15", betweenSpokeA, 1000), nil,
			"branch-1 brings them", "branch-1 is 900, so its tunnel comes before the discard", "order 899",
		},
		{
			"the ranks 1 and 2", [3]uint32{2, 1, 2000}, redirectEntry(t, betweenAny, betweenAny, 1000), nil,
			"branch-2 brings them or takes them", "branch-2 is 1, so its tunnel comes before the discard. The same is true of 1 more",
			"set vpn ipsec site-to-site peer branch-2 policy-priority 3; set vpn ipsec site-to-site peer branch-1 policy-priority 3; order 2",
		},
		{
			"an order that another entry has", [3]uint32{900, 900, 2000}, redirectEntry(t, betweenAny, betweenAny, 1000), map[string]ipsec.SPDPolicy{"pass": pass},
			"branch-1 brings them or takes them", "branch-1 is 900, so its tunnel comes before the discard. The same is true of 1 more", "order 898",
		},
		{
			"an entry of its own for two branches", [3]uint32{900, 900, 2000}, redirectEntry(t, betweenAny, betweenAny, 1000), map[string]ipsec.SPDPolicy{"branch-1-to-2": own},
			"branch-1 brings them or takes them", "branch-1 is 900, so its tunnel comes before the discard. The same is true of 1 more", "order 899",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := testIPsecConfig(
				holdPeer(t, "branch-1", "127.0.0.9", betweenHub, betweenSpokeA, tc.ranks[0]),
				holdPeer(t, "branch-2", "127.0.0.10", betweenHub, betweenSpokeB, tc.ranks[1]),
				holdPeer(t, "branch-3", "127.0.0.11", betweenHub, "10.3.0.0/16", tc.ranks[2]),
			)
			cfg.Unmatched = dataplane.SPActionDiscard
			cfg.Policies = map[string]ipsec.SPDPolicy{betweenEntry: tc.entry}
			maps.Copy(cfg.Policies, tc.beside)
			if refusal := betweenRefusal(t, cfg); refusal != nil {
				t.Fatalf("the commit is refused: %v", refusal)
			}
			warnings := betweenWarnings(cfg)
			if len(warnings) != 1 {
				t.Fatalf("the commit has %d warnings about the entry, want 1: %+v", len(warnings), warnings)
			}
			message := "vpn ipsec policy apart (discard, order " + strconv.Itoa(int(tc.entry.Order)) +
				") does not stop the packets that it names when the tunnel of site-to-site peer " + tc.packets + ". The policy-priority of " + tc.why + "."
			if warnings[0].Message != message {
				t.Errorf("the message is %q, want %q", warnings[0].Message, message)
			}
			room, order, found := strings.Cut(tc.fix, "order ")
			if !found {
				t.Fatalf("the row names no order: %q", tc.fix)
			}
			if want := room + "set vpn ipsec policy apart order " + order + betweenStops; warnings[0].Fix != want {
				t.Errorf("the fix is %q, want %q", warnings[0].Fix, want)
			}
			obey(t, cfg, warnings[0].Fix)
		})
	}
}

// VALIDATES: an entry with direction both and one prefix on both sides stops in OUT what the
// tunnel of an early peer brings, so the warning says alone that this tunnel takes packets.
// Method: a head office whose hold covers the entry, so that no other judgement speaks.
// PREVENTS: a warning that is not true of what the tunnel brings for the hosts of this router.
// MUTATION: dropping the coversAny of outHalves in outranked adds "brings them or".
func TestWideDiscardInBothDirections(t *testing.T) {
	cfg := betweenTunnels(t, 2000, 900, ipsec.SPDDirBoth, betweenHub, betweenHub, 1000)
	cfg.Peers["head-office"] = holdPeer(t, "head-office", "127.0.0.11", betweenAny, betweenHub, 3000)
	if refusal := betweenRefusal(t, cfg); refusal != nil {
		t.Fatalf("the commit is refused: %v", refusal)
	}
	warnings := betweenWarnings(cfg)
	if len(warnings) != 1 {
		t.Fatalf("the commit has %d warnings about the entry, want 1: %+v", len(warnings), warnings)
	}
	if want := "site-to-site peer spoke-b takes them. "; !strings.Contains(warnings[0].Message, want) {
		t.Errorf("the message %q does not say %q", warnings[0].Message, want)
	}
	obey(t, cfg, warnings[0].Fix)
}

// VALIDATES: two tunnels to one branch are judged as one branch: a discard between the
// branches is refused, with an order before all three tunnels, which the commit accepts.
// Method: verifySPDOrder with a second tunnel to spoke-b at 3000, and then at 500.
// PREVENTS: an order that is before one of the two tunnels alone.
// MUTATION: the last of tunnels for the first one in reorder names 2999 and 1999.
func TestDiscardBetweenBranchesWithTwoTunnels(t *testing.T) {
	for _, tc := range []struct {
		rank uint32
		fix  string
	}{
		{3000, "set vpn ipsec policy apart order 999"},
		{500, "set vpn ipsec policy apart order 499"},
	} {
		cfg := betweenTunnels(t, 2000, 1000, ipsec.SPDDirBoth, betweenSpokeA, betweenSpokeB, 1500)
		cfg.Peers["spoke-b-backup"] = holdPeer(t, "spoke-b-backup", "127.0.0.11", betweenHub, betweenSpokeB, tc.rank)
		refusal := betweenRefusal(t, cfg)
		if refusal == nil {
			t.Fatalf("backup at %d: the commit goes in", tc.rank)
		}
		if refusal.Fix() != tc.fix {
			t.Errorf("backup at %d: the fix is %q, want %q", tc.rank, refusal.Fix(), tc.fix)
		}
		obey(t, cfg, refusal.Fix())
	}
}

// VALIDATES: a peer that names its network as two halves is judged as one that names it
// whole: a discard for the whole network is refused between the tunnels, and warned about
// behind both. With one of the halves alone the entry is wider than what the peer brings.
// Method: verifySPDOrder and tunnelWarnings, with the traffic selectors of spoke-a replaced.
// PREVENTS: a commit that is silent about an entry that stops nothing.
// MUTATION: `return selectors` in joinHalves.
func TestDiscardForANetworkNamedAsTwoHalves(t *testing.T) {
	for _, tc := range []struct {
		name    string
		halves  []string
		order   uint32
		refused bool
		behind  int
	}{
		{"between", []string{"10.1.0.0/17", "10.1.128.0/17"}, 1500, true, 0},
		{"behind both", []string{"10.1.128.0/17", "10.1.64.0/18", "10.1.0.0/18"}, 4000, false, 1},
		{"one half, between", []string{"10.1.0.0/17"}, 1500, false, 0},
		{"two parts that are no halves, behind both", []string{"10.1.64.0/18", "10.1.128.0/18"}, 4000, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := betweenTunnels(t, 2000, 1000, ipsec.SPDDirIn, betweenSpokeB, betweenSpokeA, tc.order)
			peer := cfg.Peers["spoke-a"]
			whole := peer.TrafficSelectors[0]
			peer.TrafficSelectors = nil
			for i, half := range tc.halves {
				selector := whole
				selector.Number, selector.RemotePrefix = strconv.Itoa(i+1), mustCIDR(t, half)
				peer.TrafficSelectors = append(peer.TrafficSelectors, selector)
			}
			cfg.Peers["spoke-a"] = peer
			refusal := betweenRefusal(t, cfg)
			if (refusal != nil) != tc.refused {
				t.Errorf("the commit answers %v, want a refusal: %v", refusal, tc.refused)
			}
			if got := discardWarnings(cfg, warnCodeDiscardBehind); len(got) != tc.behind {
				t.Errorf("the commit has %d warnings about an entry behind both, want %d: %+v", len(got), tc.behind, got)
			}
		})
	}
}

// VALIDATES: a commit warns about one entry once, also when it drops what two tunnels bring
// that name no network, and lets pass what goes into another one.
// Method: tunnelWarnings over an entry that both judgements of a discard speak about, then
// over the configuration after the commands of the one warning.
// PREVENTS: two warnings with two texts about one entry.
// MUTATION: dropping the warned test in outrankedDiscardWarnings, or in tunnelWarnings.
func TestOneWarningForOneDiscard(t *testing.T) {
	cfg := betweenTunnels(t, 2000, 1000, ipsec.SPDDirBoth, betweenHub, betweenHub, 1500)
	cfg.Peers["spoke-b"] = holdPeer(t, "spoke-b", "127.0.0.10", "", "", 1000)
	cfg.Peers["spoke-c"] = holdPeer(t, "spoke-c", "127.0.0.11", "", "", 900)
	if refusal := betweenRefusal(t, cfg); refusal != nil {
		t.Fatalf("the commit is refused: %v", refusal)
	}
	var found []rpc.VerifyWarning
	for _, warning := range tunnelWarnings(cfg) {
		if warning.Subject == "vpn ipsec policy apart" {
			found = append(found, warning)
		}
	}
	if len(found) != 1 {
		t.Fatalf("the commit has %d warnings about the entry, want 1: %+v", len(found), found)
	}
	if found[0].Code != warnCodeDiscardDelivered {
		t.Errorf("the warning has the code %q, want %q", found[0].Code, warnCodeDiscardDelivered)
	}
	obey(t, cfg, found[0].Fix)
}

// VALIDATES: the warnings of one commit about two entries name two orders, and the commit
// accepts both commands together.
// Method: tunnelWarnings over two wide entries that overlap, and over one that drops what an
// unnamed tunnel brings beside a wide one.
// PREVENTS: two commands of one commit that tie, so that the next commit refuses the second.
// MUTATION: dropping the line in reorder that adds to j.orders names one order twice in the
// first row. A judge of its own for deliveredDiscards in tunnelWarnings does it in the second,
// where the wide entry has the first name.
func TestTwoDiscardsAreToldTwoOrders(t *testing.T) {
	for _, tc := range []struct {
		name  string
		entry ipsec.SPDPolicy
		peers []ipsec.SiteToSitePeer
	}{
		{"two wide entries", holdCommitEntry(t, dataplane.SPActionDiscard, ipsec.SPDDirIn, betweenHub, betweenHub, 1500), nil},
		{"one that drops what a tunnel brings", holdCommitEntry(t, dataplane.SPActionDiscard, ipsec.SPDDirBoth, betweenHub, betweenHub, 1500),
			[]ipsec.SiteToSitePeer{holdPeer(t, "spoke-b", "127.0.0.10", "", "", 900)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := betweenTunnels(t, 2000, 900, ipsec.SPDDirIn, betweenHub, betweenHub, 1500)
			cfg.Policies = map[string]ipsec.SPDPolicy{betweenEntry: tc.entry, "any-redirect": redirectEntry(t, betweenAny, betweenAny, 1600)}
			for i := range tc.peers {
				cfg.Peers[tc.peers[i].Name] = tc.peers[i]
			}
			if refusal := betweenRefusal(t, cfg); refusal != nil {
				t.Fatalf("the commit is refused: %v", refusal)
			}
			var fixes []string
			orders := make(map[string]struct{})
			for _, warning := range tunnelWarnings(cfg) {
				if !strings.HasPrefix(warning.Subject, "vpn ipsec policy ") {
					continue
				}
				fixes = append(fixes, warning.Fix)
				for _, command := range betweenSet.FindAllStringSubmatch(warning.Fix, -1) {
					orders[command[4]] = struct{}{}
				}
			}
			if len(fixes) != 2 || len(orders) != 2 {
				t.Fatalf("the commit names %d orders in %d warnings, want 2 in 2: %q", len(orders), len(fixes), fixes)
			}
			obey(t, cfg, strings.Join(fixes, "; "))
		})
	}
}

// VALIDATES: selectorsMeet answers as dataplane.PolicySelectorsOverlap does, which the backend
// judges an overlap by.
// Method: both over each pair of a table of selectors in one direction: nested, equal and
// separate prefixes of both families, protocols, ports, and ICMP types and blocks of codes.
// PREVENTS: a commit that judges an overlap in another way than the dataplane.
// MUTATION: dropping the case of the protocols, either apart, or one of the two netCovers of
// meet in selectorsMeet.
func TestSelectorsMeetAsTheDataplaneSays(t *testing.T) {
	port := dataplane.ExactPortMatch
	none := dataplane.AnyPortMatch()
	var selectors []dataplane.SPParams
	for _, nets := range [][2]string{
		{betweenAny, betweenAny}, {betweenHub, betweenSpokeB}, {betweenSpokeA, betweenHub}, {betweenSpokeA, betweenSpokeB},
		{betweenSpokeB, betweenSpokeA}, {"10.1.7.9/32", "10.2.0.0/17"}, {"10.1.0.0/17", "10.2.128.0/17"},
		{"::/0", "::/0"}, {"2001:db8::/32", "2001:db8:2::/48"}, {"2001:db8:1::/48", "2001:db8::/32"}, {"2001:db8:1::9/128", "2001:db8:2::/64"},
	} {
		for _, service := range []struct {
			protocol uint8
			src, dst dataplane.PortMatch
		}{
			{0, none, none}, {protoTCP, none, none}, {protoUDP, none, none},
			{protoTCP, none, port(22)}, {protoTCP, port(22), none}, {protoTCP, port(443), port(22)}, {protoUDP, none, port(22)},
			{1, none, none}, {1, port(5), none}, {1, port(3), none}, {1, port(3), port(4)}, {1, port(3), dataplane.PortMatch{Port: 4, Mask: 0xfffc}},
			{58, none, none}, {58, port(1), none}, {58, port(1), port(4)},
		} {
			selectors = append(selectors, dataplane.SPParams{
				Src: mustCIDR(t, nets[0]), Dst: mustCIDR(t, nets[1]), Dir: dataplane.SADirOut,
				UpperProto: service.protocol, SrcPort: service.src, DstPort: service.dst,
			})
		}
	}
	met := 0
	for i := range selectors {
		for k := range selectors {
			a, b := &selectors[i], &selectors[k]
			want := dataplane.PolicySelectorsOverlap(*a, *b)
			if want {
				met++
			}
			if got := selectorsMeet(a, b); got != want {
				t.Errorf("%+v and %+v meet: %v, and the dataplane says %v", selectorOf(a), selectorOf(b), got, want)
			}
		}
	}
	if met == 0 || met == len(selectors)*len(selectors) {
		t.Fatalf("%d of %d pairs overlap, so the table tells nothing apart", met, len(selectors)*len(selectors))
	}
}

// VALIDATES: the judgements of 1000 discards beside 1000 peers end in time. It covers these
// judgements alone. A whole commit also compares the entries with each other.
// Method: half of the entries stand between two spokes and half are wide, and every answer is
// counted. The limit is far above what a busy machine needs for one comparison of each entry
// with each peer, and far below what it needs for one with each pair of peers.
// PREVENTS: judgements of discards that take minutes on a large hub.
// MUTATION: a second loop over met inside the one of judgeHalf that asks meetsAny.
func TestDiscardsOfALargeHubAreJudgedInTime(t *testing.T) {
	const count, limit = 1000, time.Minute
	network := func(i int) string { return "10." + strconv.Itoa(i/250) + "." + strconv.Itoa(i%250) + ".0/24" }
	cfg := testIPsecConfig()
	cfg.Peers = make(map[string]ipsec.SiteToSitePeer, count)
	cfg.Policies = make(map[string]ipsec.SPDPolicy, count)
	for i := range count {
		name := "spoke-" + strconv.Itoa(i)
		cfg.Peers[name] = holdPeer(t, name, "127.0.0.9", betweenHub, network(i), uint32(1000+1000*(i%2)))
		entry := redirectEntry(t, betweenAny, betweenAny, 1500)
		if i%2 == 0 {
			entry = holdCommitEntry(t, dataplane.SPActionDiscard, ipsec.SPDDirBoth, network(i), network(i+1), 1500)
		}
		cfg.Policies["entry-"+strconv.Itoa(i)] = entry
	}
	start := time.Now()
	refusals, delivered, warnings := discardBetweenTunnelsRefusals(cfg, newDiscardJudge(cfg)),
		deliveredDiscardRefusals(cfg, newDiscardJudge(cfg)), outrankedDiscardWarnings(cfg, newDiscardJudge(cfg), nil)
	if took := time.Since(start); took > limit {
		t.Errorf("the judgements took %v, want less than %v", took, limit)
	}
	if len(refusals) != count/2 || len(delivered) != 0 || len(warnings) != count/2 {
		t.Fatalf("the commit has %d refusals, %d for what a tunnel brings to this router, and %d warnings, want %d, 0 and %d",
			len(refusals), len(delivered), len(warnings), count/2, count/2)
	}
	if want := "The same is true of 499 more"; !strings.Contains(warnings[0].Message, want) {
		t.Errorf("the message %q does not say %q", warnings[0].Message, want)
	}
}

// VALIDATES: the order that Ze names for a discard behind a peer is before each tunnel that
// matters: the one that brings the packets, and those that carry them on.
// Method: deliveredDiscardRefusals for a discard of everything inside the hub's own side at
// 4000, with the two spokes at 1000 and 2000, both at 2000, and at the ranks 1 and 2. Then the
// commit of the commands that it names.
// PREVENTS: an order between the two tunnels, which stops nothing of what they exchange, and
// one that ties with a tunnel that did not make room.
// MUTATION: []*judgedTunnel with the tunnel of the peer alone for judge.meeting in
// deliveredDiscards names 1999 for spoke-a in the first configuration.
func TestLateDiscardIsSentBeforeEachTunnel(t *testing.T) {
	const order = "set vpn ipsec policy apart order "
	for _, tc := range []struct {
		rankA, rankB uint32
		want         string
	}{
		{2000, 1000, order + "999 "},
		{2000, 2000, order + "1999 "},
		{2, 1, "set vpn ipsec site-to-site peer spoke-b policy-priority 3; set vpn ipsec site-to-site peer spoke-a policy-priority 3; " + order + "2 "},
	} {
		cfg := betweenTunnels(t, tc.rankA, tc.rankB, ipsec.SPDDirBoth, betweenHub, betweenHub, 4000)
		refusals := deliveredDiscardRefusals(cfg, newDiscardJudge(cfg))
		if len(refusals) != 2 {
			t.Fatalf("spoke-b at %d: %d refusals, want one for each peer: %v", tc.rankB, len(refusals), refusals)
		}
		for _, refusal := range refusals {
			if !strings.Contains(refusal.Fix(), tc.want) {
				t.Errorf("spoke-b at %d: the fix %q does not say %q", tc.rankB, refusal.Fix(), tc.want)
			}
			obey(t, cfg, refusal.Fix())
		}
	}
}
