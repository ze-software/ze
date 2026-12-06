// Design: docs/architecture/plugin/rib-storage-design.md -- retained receive provenance.
package rr

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net"
	"slices"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	receiveOwnerSource      = "192.0.2.1"
	receiveOwnerDest        = "192.0.2.2"
	receiveOwnerWithdrawCmd = "update text nlri del prefix 203.0.113.0/24"
	metaRecoverySource      = "recovery-source"
	metaRecoverySourceOwner = "recovery-source-owner"
	metaRecoveryGeneration  = "recovery-generation"
)

// receiveOwnerHarness pairs a live route reflector (with running departure
// workers) with the two same-address source owners and the RPCs observed by
// the engine's DirectBridge.
type receiveOwnerHarness struct {
	rr       *routeReflector
	owner41  peerIdentity
	owner42  peerIdentity
	requests chan peerDownRequest
	releases chan rpc.SourceLeaseInput
}

// TestReceiveOwnerInventoryKeepsAliases proves the text RECEIVE producer retains
// both owners of one prefix. These passive DTO identities grant no send authority.
func TestReceiveOwnerInventoryKeepsAliases(t *testing.T) {
	rr := receiveOwnerInventory(t)
	entries := rr.withdrawals[receiveOwnerSource]
	if len(entries) != 2 {
		t.Fatalf("same-address aliases retained %d entries, want 2", len(entries))
	}
	want := map[uint64][2]uint64{41: {141, 5}, 42: {142, 6}}
	for _, entry := range entries {
		if got := [2]uint64{entry.SourceReceipt, entry.SourcePolicyEpoch}; got != want[entry.SourceOwner] {
			t.Fatalf("receive provenance changed: %+v", entry)
		}
		delete(want, entry.SourceOwner)
	}
	if len(want) != 0 {
		t.Fatalf("missing original owners: %v", want)
	}
}

// TestReceiveOwnerDownPreservesAlias proves the full production DOWN path
// (handleStateDown -> enqueueDeparture -> sendDeparture) departs and deletes
// only the downed original owner's entry from rr.withdrawals["192.0.2.1"],
// preserves the other same-address owner's alias intact, and later departs and
// removes that alias on its own DOWN.
//
// VALIDATES: owner 41's DOWN sends owner 41's departure, releases receipt 141,
// and deletes owner 41's row while keeping owner 42 (connection 242, receipt
// 142) open and intact; owner 42's own later DOWN departs owner 42's route,
// releases receipt 142, and leaves rr.withdrawals["192.0.2.1"] empty.
// PREVENTS: address-keyed DOWN or sendDeparture cleanup withdrawing or erasing
// another original owner that shares the same peer IP address.
func TestReceiveOwnerDownPreservesAlias(t *testing.T) {
	h := newReceiveOwnerHarness(t)

	h.rr.handleStateDown(h.owner41, 7)
	h.awaitOwner(t, 41)

	assertReceiveOwnerDeparture(t, h.drainRequests(), "41", "7", []uint64{42, 702})
	assertReceiveOwnerLeaseRelease(t, h.drainReleases(), 41, 141)
	assertOnlyOwner42Intact(t, h)

	h.rr.handleStateDown(h.owner42, 9)
	h.awaitOwner(t, 42)
	h.rr.stopDepartures()

	assertReceiveOwnerDeparture(t, h.drainRequests(), "42", "9", []uint64{702})
	assertReceiveOwnerLeaseRelease(t, h.drainReleases(), 42, 142)

	entries, exists := h.sourceEntries()
	if exists {
		t.Fatalf("after owner 42 DOWN, withdrawals[%q] still exists with %+v, want deleted", receiveOwnerSource, entries)
	}
	if len(entries) != 0 {
		t.Fatalf("after owner 42 DOWN, withdrawals[%q] retained %d entries, want 0", receiveOwnerSource, len(entries))
	}
}

// TestReceiveOwnerLateDownIsIdempotent proves a repeated DOWN for an original
// owner whose first DOWN already completed sendDeparture and removed its entry
// sends no departure and leaves the surviving same-address alias intact and
// un-closed.
//
// VALIDATES: after owner 41's first DOWN completes sendDeparture and removes
// owner 41's row from rr.withdrawals["192.0.2.1"], a second DOWN for owner 41
// (generation 8) sends zero departure RPCs, releases no leases, and leaves
// owner 42 (connection 242, receipt 142) open and intact.
// PREVENTS: a late or duplicate DOWN for a departed owner falling back to
// address matching and closing or withdrawing another owner's alias route.
func TestReceiveOwnerLateDownIsIdempotent(t *testing.T) {
	h := newReceiveOwnerHarness(t)

	h.rr.handleStateDown(h.owner41, 7)
	h.awaitOwner(t, 41)

	assertReceiveOwnerDeparture(t, h.drainRequests(), "41", "7", []uint64{42, 702})
	assertReceiveOwnerLeaseRelease(t, h.drainReleases(), 41, 141)
	assertOnlyOwner42Intact(t, h)

	h.rr.handleStateDown(h.owner41, 8)
	h.awaitOwner(t, 41)
	h.rr.stopDepartures()

	if extra := h.drainRequests(); len(extra) != 0 {
		t.Fatalf("late owner 41 DOWN sent %d departures, want 0: %+v", len(extra), extra)
	}
	if extra := h.drainReleases(); len(extra) != 0 {
		t.Fatalf("late owner 41 DOWN sent %d lease releases, want 0: %+v", len(extra), extra)
	}
	assertOnlyOwner42Intact(t, h)
}

// newReceiveOwnerHarness returns a reflector wired to a DirectBridge with
// running departure workers, two established same-address sources on 192.0.2.1
// (owner 41 / connection 241 / receipt 141 and owner 42 / connection 242 /
// receipt 142), one established destination peer on 192.0.2.2 (owner 702),
// and both owners' 203.0.113.0/24 announcements in rr.withdrawals.
func newReceiveOwnerHarness(t *testing.T) *receiveOwnerHarness {
	t.Helper()
	bridge := rpc.NewDirectBridge()
	pluginEnd, engineEnd := net.Pipe()
	t.Cleanup(func() { _ = engineEnd.Close() })
	p := sdk.NewWithConn("rr-receive-owner-test", rpc.NewBridgedConn(pluginEnd, bridge))
	t.Cleanup(func() { _ = p.Close() })
	requests := make(chan peerDownRequest, 8)
	releases := make(chan rpc.SourceLeaseInput, 8)
	bridge.SetDispatchRPC(func(_ context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
		if method == rpc.MethodSourceLease {
			var input rpc.SourceLeaseInput
			if err := json.Unmarshal(params, &input); err != nil {
				return nil, err
			}
			if input.Action == rpc.SourceLeaseRelease {
				releases <- input
			}
		}
		if result, handled, err := rrFixtureLeaseRPC(method, params); handled {
			return result, err
		}
		if method != rpc.MethodUpdateRoute {
			return nil, fmt.Errorf("unexpected departure RPC %s", method)
		}
		var input rpc.UpdateRouteInput
		if err := json.Unmarshal(params, &input); err != nil {
			return nil, err
		}
		requests <- peerDownRequest{
			selector: input.PeerSelector,
			command:  input.Command,
			meta:     input.Meta,
			owner:    input.DestinationOwner,
			session:  input.DestinationSession,
		}
		return json.Marshal(rpc.UpdateRouteOutput{Withdrawn: 1})
	})
	bridge.SetReady()
	rr := &routeReflector{
		plugin:      p,
		peers:       make(map[peerIdentity]*peerState),
		withdrawals: make(map[string]map[withdrawalKey]withdrawalInfo),
	}
	owner41 := rrOriginalFixture(t, receiveOwnerSource, 41, 241)
	owner42 := rrOriginalFixture(t, receiveOwnerSource, 42, 242)
	rrFixtureStart(t, rr, owner41, 141, 7, 341)
	rrFixtureStart(t, rr, owner42, 142, 9, 342)
	rrFixtureStart(t, rr, rrOriginalFixture(t, receiveOwnerDest, 702, 42), 0, 7, 142)
	rr.withdrawalMu.Lock()
	receiveOwnerAnnounce(rr)
	rr.withdrawalMu.Unlock()
	t.Cleanup(rr.stopDepartures)
	return &receiveOwnerHarness{
		rr:       rr,
		owner41:  owner41,
		owner42:  owner42,
		requests: requests,
		releases: releases,
	}
}

func (h *receiveOwnerHarness) awaitOwner(t *testing.T, owner uint64) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := h.rr.awaitDepartures(ctx, owner); err != nil {
		t.Fatalf("await departures for owner %d: %v", owner, err)
	}
	if err := h.rr.unsettledWork(); err != nil {
		t.Fatalf("unexpected unsettled work after owner %d DOWN: %v", owner, err)
	}
}

func (h *receiveOwnerHarness) drainRequests() []peerDownRequest {
	var got []peerDownRequest
	for {
		select {
		case req := <-h.requests:
			got = append(got, req)
		default:
			return got
		}
	}
}

func (h *receiveOwnerHarness) drainReleases() []rpc.SourceLeaseInput {
	var got []rpc.SourceLeaseInput
	for {
		select {
		case rel := <-h.releases:
			got = append(got, rel)
		default:
			return got
		}
	}
}

func (h *receiveOwnerHarness) sourceEntries() (map[withdrawalKey]withdrawalInfo, bool) {
	h.rr.withdrawalMu.Lock()
	defer h.rr.withdrawalMu.Unlock()
	entries, ok := h.rr.withdrawals[receiveOwnerSource]
	if !ok {
		return nil, false
	}
	return maps.Clone(entries), true
}

func assertReceiveOwnerDeparture(t *testing.T, got []peerDownRequest, wantOwner, wantGen string, wantDestOwners []uint64) {
	t.Helper()
	if len(got) != len(wantDestOwners) {
		t.Fatalf("departure sent %d requests, want %d: %+v", len(got), len(wantDestOwners), got)
	}
	destOwners := make([]uint64, 0, len(got))
	for _, req := range got {
		if req.command != receiveOwnerWithdrawCmd {
			t.Fatalf("departure command = %q, want %q", req.command, receiveOwnerWithdrawCmd)
		}
		if req.meta[metaRecoverySource] != receiveOwnerSource {
			t.Fatalf("departure meta = %v, want %s %s", req.meta, metaRecoverySource, receiveOwnerSource)
		}
		if req.meta[metaRecoverySourceOwner] != wantOwner {
			t.Fatalf("departure meta = %v, want %s %s", req.meta, metaRecoverySourceOwner, wantOwner)
		}
		if req.meta[metaRecoveryGeneration] != wantGen {
			t.Fatalf("departure meta = %v, want %s %s", req.meta, metaRecoveryGeneration, wantGen)
		}
		destOwners = append(destOwners, req.owner)
	}
	slices.Sort(destOwners)
	if !slices.Equal(destOwners, wantDestOwners) {
		t.Fatalf("departure destination owners = %v, want %v", destOwners, wantDestOwners)
	}
}

func assertReceiveOwnerLeaseRelease(t *testing.T, got []rpc.SourceLeaseInput, wantOwner, wantReceipt uint64) {
	t.Helper()
	if len(got) != 1 {
		t.Fatalf("DOWN sent %d lease releases, want 1: %+v", len(got), got)
	}
	if got[0].PeerOwner != wantOwner {
		t.Fatalf("lease release owner = %d, want %d: %+v", got[0].PeerOwner, wantOwner, got[0])
	}
	if got[0].SourceReceipt != wantReceipt {
		t.Fatalf("lease release receipt = %d, want %d: %+v", got[0].SourceReceipt, wantReceipt, got[0])
	}
}

func assertOnlyOwner42Intact(t *testing.T, h *receiveOwnerHarness) {
	t.Helper()
	entries, exists := h.sourceEntries()
	if !exists {
		t.Fatalf("withdrawals[%q] deleted while owner 42 alias was still active", receiveOwnerSource)
	}
	if len(entries) != 1 {
		t.Fatalf("withdrawals[%q] has %d entries after owner 41 departure, want only owner 42: %+v", receiveOwnerSource, len(entries), entries)
	}
	for key, entry := range entries {
		if key.owner != 42 {
			t.Fatalf("surviving key owner = %d, want 42: %+v", key.owner, key)
		}
		if key.connection != 242 {
			t.Fatalf("surviving key connection = %d, want 242: %+v", key.connection, key)
		}
		if entry.SourceOwner != 42 {
			t.Fatalf("surviving entry owner = %d, want 42: %+v", entry.SourceOwner, entry)
		}
		if entry.ConnectionID != 242 {
			t.Fatalf("surviving entry connection = %d, want 242: %+v", entry.ConnectionID, entry)
		}
		if entry.SourceReceipt != 142 {
			t.Fatalf("surviving entry receipt = %d, want 142: %+v", entry.SourceReceipt, entry)
		}
		if entry.SourcePolicyEpoch != 6 {
			t.Fatalf("surviving entry policy epoch = %d, want 6: %+v", entry.SourcePolicyEpoch, entry)
		}
		if entry.Closing {
			t.Fatalf("surviving owner 42 entry was marked Closing: %+v", entry)
		}
	}
}

func receiveOwnerInventory(t *testing.T) *routeReflector {
	t.Helper()
	rr := &routeReflector{withdrawals: make(map[string]map[withdrawalKey]withdrawalInfo)}
	receiveOwnerAnnounce(rr)
	return rr
}

// receiveOwnerAnnounce records 203.0.113.0/24 from 192.0.2.1 under two
// original owners. Caller MUST hold withdrawalMu when rr is shared.
func receiveOwnerAnnounce(rr *routeReflector) {
	ops := map[family.Family][]familyOperation{family.IPv4Unicast: {{action: actionAdd, nlris: []string{"prefix 203.0.113.0/24"}}}}
	rr.updateWithdrawalMapText(receiveOwnerSource, ops, 5, 141, 41, 241, 51, false)
	rr.updateWithdrawalMapText(receiveOwnerSource, ops, 6, 142, 42, 242, 52, false)
}
