// Design: docs/architecture/update-building.md -- the current local selection and its output slots.
// Related: selected_origin_duplicate_test.go -- final wire evidence and refresh.
package reactor

import (
	"bytes"
	"context"
	"encoding/binary"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// VALIDATES: one native selection can keep a slot, add another, then retire
// only the displaced sibling. The receipt describes actual announcements even
// when the same transaction also retains or withdraws a path.
// PREVENTS: deleting the whole native-key index on an equal partial reoffer.
func TestSelectedOriginDuplicateFinalPolicySlots(t *testing.T) {
	f := newSelectedOriginFixture(t, false)
	session := f.peer.session
	input := selectedOriginBuildInput()
	sibling := []byte{24, 198, 18, 8}
	gate := session.egressRouteFilter
	session.egressRouteFilter = func(body []byte) (bool, []byte, [][]byte) {
		deny, override, follow := gate(body)
		require.False(t, deny)
		if override != nil {
			body = override
		}
		return false, append(bytes.Clone(body), sibling...), follow
	}
	first, _ := f.issue(t, input, 1)
	answer, err := f.send(t, t.Context(), first)
	require.NoError(t, err)
	require.Equal(t, rpc.SelectedWritten, answer.Results[0].Outcome)
	firstWire := updateBodies(t, f.conn.written())
	require.Len(t, firstWire, 1)
	path := netip.MustParsePrefix("198.18.7.0/24")
	oldSibling := netip.MustParsePrefix("198.18.8.0/24")
	newSibling := netip.MustParsePrefix("198.18.9.0/24")
	require.Equal(t, []netip.Prefix{path, oldSibling}, updatePrefixes(t, firstWire[0], false))

	sibling[3] = 9
	replacement, _ := f.issue(t, input, 2)
	answer, err = f.send(t, t.Context(), replacement)
	require.NoError(t, err)
	require.Equal(t, rpc.SelectedWritten, answer.Results[0].Outcome)
	wire := updateBodies(t, f.conn.written())
	require.Len(t, wire, 3)
	require.Equal(t, []netip.Prefix{newSibling}, updatePrefixes(t, wire[1], false))
	require.Equal(t, []netip.Prefix{oldSibling}, updatePrefixes(t, wire[2], true))
	_, key, err := selectedNativeKey(replacement)
	require.NoError(t, err)
	slots := f.peer.adjOut.selectedPaths[key]
	require.Len(t, slots.rest, 1)
	for _, slot := range []adjOutKey{slots.first, slots.rest[0]} {
		entry := f.peer.adjOut.routes[slot]
		sel := entry.selectionValue()
		require.Equal(t, replacement.Revision, sel.revision)
		require.Equal(t, session.selectedAttempt, sel.attempt)
	}

	sibling = nil
	before := session.updateSendTotals
	last, _ := f.issue(t, input, 3)
	answer, err = f.send(t, t.Context(), last)
	require.NoError(t, err)
	require.Equal(t, rpc.SelectedUnchanged, answer.Results[0].Outcome)
	require.Equal(t, before.announcedRoutes, session.updateSendTotals.announcedRoutes)
	require.Equal(t, before.withdrawnRoutes+1, session.updateSendTotals.withdrawnRoutes)
	wire = updateBodies(t, f.conn.written())
	require.Len(t, wire, 4)
	require.Equal(t, []netip.Prefix{newSibling}, updatePrefixes(t, wire[3], true))
	selectedOriginInstalledAttempt(t, f, last, 3)
}

// VALIDATES: identical bytes need a new advertisement when the selecting
// process changes or when the same peer establishes another connection.
// PREVENTS: a retained acknowledgement borrowed from a different lifetime.
func TestSelectedOriginDuplicateRequiresSameOwnerAndSession(t *testing.T) {
	f := newSelectedOriginFixture(t, false)
	input := selectedOriginBuildInput()
	first, _ := f.issue(t, input, 10)
	answer, err := f.send(t, t.Context(), first)
	require.NoError(t, err)
	require.Equal(t, rpc.SelectedWritten, answer.Results[0].Outcome)
	oldWire := f.conn.written()

	prior := f.owner
	lifetime, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	f.owner, err = plugin.NewSelectedOwner(prior.Sender(), lifetime.Done(), nil)
	require.NoError(t, err)
	f.owner, err = f.owner.WithConnection(prior.CurrentSelection, lifetime)
	require.NoError(t, err)
	next, _ := f.issue(t, input, 2)
	answer, err = f.send(t, t.Context(), next)
	require.NoError(t, err)
	require.Equal(t, rpc.SelectedWritten, answer.Results[0].Outcome)
	require.Equal(t, oldWire, f.conn.written()[len(oldWire):])
	oldToken := f.peer.session.initialReplay.Load()
	replacement, wire := newGroupUpdatesPeer(t, f.peer.addrString, "absent")
	session := replacement.session
	session.initialReplay.Store(oldToken + 1)
	session.sendCtxID = f.peer.session.sendCtxID
	session.egressFinalAccepts = f.peer.session.egressFinalAccepts
	session.egressRouteFilter = f.peer.egressGate(session)
	f.peer.session = session
	f.peer.refreshForwardFacts()
	current, _ := f.issue(t, input, 3)
	answer, err = f.send(t, t.Context(), current)
	require.NoError(t, err)
	require.Equal(t, rpc.SelectedWritten, answer.Results[0].Outcome)
	require.Equal(t, oldWire, wire.written())
	batch, err := plugin.NewSelectedBatch(rpc.SelectRoutesInput{Destination: f.peer.addrString, DestinationSession: oldToken,
		Routes: []rpc.SelectedRoute{current}})
	require.NoError(t, err)
	_, err = f.api.SelectRoutes(t.Context(), batch, f.owner)
	require.Error(t, err)
	require.Equal(t, oldWire, wire.written())
	selectedOriginInstalledAttempt(t, f, current, 3)
}

// VALIDATES: an IPv4 path announced with an IPv6 next hop keeps its per-route
// MP signature across both widths of the MP_REACH attribute length.
// PREVENTS: sending every surviving prefix again when policy changes its batch,
// or retaining a path whose IPv6 next hop actually changed.
func TestSelectedOriginDuplicateMPBatchKeepsIPv6NextHop(t *testing.T) {
	build := func(hop netip.Addr, count int) []byte {
		const envelope = 5 + 16
		n := envelope + count*4
		attrs := make([]byte, 4+n)
		off := attribute.WriteHeaderTo(attrs, 0, attribute.FlagOptional, attribute.AttrMPReachNLRI, uint16(n))
		value := attrs[off:]
		binary.BigEndian.PutUint16(value, uint16(family.AFIIPv4))
		value[2], value[3] = byte(family.SAFIUnicast), 16
		copy(value[4:20], hop.AsSlice())
		for i := range count {
			copy(value[envelope+i*4:], []byte{24, 198, 18, byte(i)})
		}
		return attrs[:off+n]
	}
	hop := netip.MustParseAddr("2001:db8::1")
	one := build(hop, 1)
	initial, ok := announceSignature(one, family.IPv4Unicast, 4, true)
	require.True(t, ok)
	wire := initial.store()
	many := build(hop, 64)
	require.Zero(t, one[0]&byte(attribute.FlagExtLength))
	require.NotZero(t, many[0]&byte(attribute.FlagExtLength))
	group, ok := announceSignature(many, family.IPv4Unicast, 64*4, true)
	require.True(t, ok)
	require.True(t, group.equal(wire))
	changed, ok := announceSignature(build(netip.MustParseAddr("2001:db8::2"), 64), family.IPv4Unicast, 64*4, true)
	require.True(t, ok)
	require.False(t, changed.equal(wire))
	_, ok = announceSignature(one, family.IPv6Unicast, 4, true)
	require.False(t, ok, "another family cannot lend a signature")
	_, ok = announceSignature(append(bytes.Clone(one), one...), family.IPv4Unicast, 4, true)
	require.False(t, ok, "two MP_REACH attributes are ambiguous")
}

// VALIDATES: if the original accepted-route lookup cancels the request or
// the deciding RIB publishes a new revision during that lookup, no retained
// receipt or slot mutation can follow its late reply.
// PREVENTS: an equal final advertisement acknowledging expired work.
func TestSelectedOriginDuplicateRefusesLateOriginLookup(t *testing.T) {
	for _, failure := range []string{"request canceled", "selection superseded"} {
		t.Run(failure, func(t *testing.T) {
			t.Cleanup(redistevents.PreserveForTest())
			f := newSelectedOriginFixture(t, false)
			input := selectedOriginBuildInput()
			ctx, cancel := context.WithCancel(t.Context())
			t.Cleanup(cancel)
			reached := false
			snapshot := rpc.OriginAdmissionSnapshot{Protocol: "static", SourceInstance: 7, SourceMetric: 9, PeerScope: rpc.OriginAdmissionAllPeers}
			f.source = originAcceptedFixture(t, f.producer.owner, func(lookup context.Context, query rpc.OriginAdmissionLookupInput) (*rpc.OriginAdmissionLookupOutput, error) {
				active := f.peer.session.sentForward
				if active != nil && active.selected != nil && len(active.selected.retained) != 0 {
					// The final equality walk has succeeded. Apply the change
					// while this independent accepted-source reply is outstanding.
					reached = true
					switch failure {
					case "request canceled":
						cancel()
						require.ErrorIs(t, lookup.Err(), context.Canceled)
					case "selection superseded":
						f.mu.Lock()
						f.cut = 3
						f.current[string(input.native)] = f.cut
						f.mu.Unlock()
					}
				}
				return originAcceptedAnswer(query, rpc.OriginAdmissionCurrent, snapshot), nil
			})
			f.source.accepted.query.Prefix = "198.18.7.0/24"
			first, _ := f.issue(t, input, 1)
			answer, err := f.send(t, ctx, first)
			require.NoError(t, err)
			require.Equal(t, rpc.SelectedWritten, answer.Results[0].Outcome)
			oldAttempt := selectedOriginInstalledAttempt(t, f, first, 1)
			before := f.conn.written()
			beforeCounts := f.peer.session.updateSendTotals
			repeat, _ := f.issue(t, input, 2)
			answer, err = f.send(t, ctx, repeat)
			require.True(t, reached)
			require.Nil(t, answer)
			if failure == "request canceled" {
				require.ErrorIs(t, err, context.Canceled)
			} else {
				require.ErrorIs(t, err, errSelectedRevision)
			}
			require.Equal(t, before, f.conn.written())
			require.Equal(t, beforeCounts, f.peer.session.updateSendTotals)
			require.Equal(t, oldAttempt, selectedOriginInstalledAttempt(t, f, first, 1))
		})
	}
}

// VALIDATES: even if the deciding process reports an older request as its
// current selection, that same owner cannot replace its newer installed
// revision by changing policy output or explicitly refreshing it.
// PREVENTS: overwriting or retiring the newer path before detecting regression.
func TestSelectedOriginDuplicateRefusesRegressedWriterRevision(t *testing.T) {
	for _, mode := range []string{"changed attribute", "changed outgoing slot", "refresh"} {
		t.Run(mode, func(t *testing.T) {
			f := newSelectedOriginFixture(t, false)
			input := selectedOriginBuildInput()
			installed, _ := f.issue(t, input, 10)
			answer, err := f.send(t, t.Context(), installed)
			require.NoError(t, err)
			require.Equal(t, rpc.SelectedWritten, answer.Results[0].Outcome)
			attempt := selectedOriginInstalledAttempt(t, f, installed, installed.Revision)
			before := f.conn.written()
			beforeCounts := f.peer.session.updateSendTotals
			gate := f.peer.session.egressRouteFilter
			f.peer.session.egressRouteFilter = func(body []byte) (bool, []byte, [][]byte) {
				deny, override, follow := gate(body)
				if override != nil {
					body = override
				}
				body = bytes.Clone(body)
				switch mode {
				case "changed attribute":
					attrsLen := int(binary.BigEndian.Uint16(body[2:4]))
					_, _, value, present := attribute.AttrFind(body[4:4+attrsLen], attribute.AttrOrigin)
					require.True(t, present)
					value[0] = 2
				case "changed outgoing slot":
					body[len(body)-1] = 9
				}
				return deny, body, follow
			}
			earlier := installed // The exact same issued origin lease remains live.
			earlier.Revision--
			f.mu.Lock()
			f.cut = earlier.Revision
			f.current[string(earlier.KeyNLRI)] = earlier.Revision
			f.mu.Unlock()
			batch, err := plugin.NewSelectedBatch(rpc.SelectRoutesInput{Destination: f.peer.addrString, DestinationSession: f.peer.session.initialReplay.Load(),
				Refresh: mode == "refresh", Routes: []rpc.SelectedRoute{earlier}})
			require.NoError(t, err)
			answer, err = f.api.SelectRoutes(t.Context(), batch, f.owner)
			require.Nil(t, answer)
			require.ErrorIs(t, err, errSelectedRevision)
			require.Equal(t, before, f.conn.written())
			require.Equal(t, beforeCounts, f.peer.session.updateSendTotals)
			require.Equal(t, attempt, selectedOriginInstalledAttempt(t, f, installed, installed.Revision))
		})
	}
}
