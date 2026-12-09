// Design: docs/architecture/plugin/rib-storage-design.md -- Validation eligibility
// Related: rib_validation.go -- applyDecision, storeEarlyDecision, applyEarlyDecision
// Related: rib_commands.go -- batchValidateCommand, acceptRoutesCommand, rejectRoutesCommand
package adj_rib_in

import (
	"math"
	"net/netip"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestUnversionedDecisionWithNoRouteIsDropped verifies that a typed
// BatchValidate decision with MsgID 0 and no stored route is dropped without
// buffering, preserving Accepted/Rejected counts and raising Dropped.
//
// VALIDATES: AC-3 typed entry: buffer stays empty, Dropped is 1, Early is 0.
// PREVENTS: An unversioned decision without a route entering earlyDecisions.
func TestUnversionedDecisionWithNoRouteIsDropped(t *testing.T) {
	r := newTestManager(t)
	r.validationEnabled = true

	result, err := r.handleBatchValidateTyped([]rpc.ValidationDecision{
		{
			Accept:   true,
			PeerAddr: "10.0.0.1",
			Family:   "ipv4/unicast",
			Prefix:   "10.0.0.0/24",
			PathID:   0,
			ValState: ValidationValid,
			MsgID:    0,
		},
		{
			Accept:   false,
			PeerAddr: "10.0.0.1",
			Family:   "ipv4/unicast",
			Prefix:   "10.0.1.0/24",
			PathID:   0,
			MsgID:    0,
		},
	})
	require.NoError(t, err)
	assert.Equal(t, 1, result.Accepted)
	assert.Equal(t, 1, result.Rejected)
	assert.Equal(t, 0, result.Early)
	assert.Equal(t, 2, result.Dropped)

	r.mu.RLock()
	defer r.mu.RUnlock()
	assert.Empty(t, r.earlyDecisions, "unversioned decisions must never buffer")
	assert.Empty(t, r.ribIn)
}

// TestUnversionedDecisionAfterWithdrawLeavesReannouncementPending reproduces
// the journal sequence (late-write-lands-on-the-successor, 2026-10-23): a route
// arrives pending, is withdrawn, an unversioned accept arrives and is dropped,
// and the same key is announced again. The re-announcement must stay pending
// with no validation state inherited from the old verdict.
//
// VALIDATES: AC-4 (both structured and full-JSON ingest rails) plus AC-1/AC-2
// on present routes.
// PREVENTS: A late unversioned accept after withdrawal installing a successor
// announcement without validating it.
func TestUnversionedDecisionAfterWithdrawLeavesReannouncementPending(t *testing.T) {
	for _, jsonRail := range []bool{false, true} {
		name := "structured"
		if jsonRail {
			name = "full-json"
		}
		t.Run(name, func(t *testing.T) {
			p := newAdjOwnerProducer(t, jsonRail)
			p.r.validationEnabled = true
			p.state(1701, 41, true)

			// Step 1: Route arrives pending.
			first := p.receive(1701, 41, 71, 0)
			require.True(t, p.r.routePresent(first))
			require.False(t, p.r.routeEligible(first, 71), "initial route must wait in pending")

			// Step 2: Peer withdraws the route while still pending.
			p.withdraw(41, 72)
			require.False(t, p.r.routePresent(first))

			// Step 3: Late unversioned accept arrives for the withdrawn prefix.
			status, data, err := p.r.handleCommand(
				"request bgp adj-rib-in accept-routes",
				[]string{p.address.String(), "ipv4/unicast", "10.77.0.0/24", "0", "1"},
				"",
			)
			require.NoError(t, err)
			assert.Equal(t, statusDone, status)
			resp, ok := data.(map[string]any)
			require.True(t, ok)
			assert.Equal(t, true, resp[jsonKeyDropped])
			assert.NotContains(t, resp, jsonKeyEarly)

			// Step 4: Peer re-announces the same prefix in a new UPDATE.
			reannounced := p.receive(1701, 41, 73, 0)
			require.True(t, p.r.routePresent(reannounced))
			assert.False(t, p.r.routeEligible(reannounced, 73),
				"re-announcement must stay pending, not inherit the dropped verdict")

			p.r.mu.RLock()
			key := pendingKey(
				receivedPeer{address: p.address, owner: 1701},
				routeKeyFromStrings(family.IPv4Unicast, "10.77.0.0/24", 0),
			)
			pr, stillPending := p.r.pending[key]
			assert.Empty(t, p.r.earlyDecisions)
			p.r.mu.RUnlock()

			require.True(t, stillPending, "re-announced route must remain pending")
			assert.Equal(t, ValidationNotValidated, pr.route.ValidationState,
				"re-announcement must carry no validation state from the old verdict")

			// AC-1: an unversioned accept while the route IS pending installs it.
			status, data, err = p.r.handleCommand(
				"request bgp adj-rib-in accept-routes",
				[]string{p.address.String(), "ipv4/unicast", "10.77.0.0/24", "0", "1"},
				"",
			)
			require.NoError(t, err)
			assert.Equal(t, statusDone, status)
			resp, ok = data.(map[string]any)
			require.True(t, ok)
			assert.NotContains(t, resp, jsonKeyDropped)
			assert.True(t, p.r.routeEligible(reannounced, 73))

			// AC-2: an unversioned reject while the route IS installed removes it.
			status, data, err = p.r.handleCommand(
				"request bgp adj-rib-in reject-routes",
				[]string{p.address.String(), "ipv4/unicast", "10.77.0.0/24", "0"},
				"",
			)
			require.NoError(t, err)
			assert.Equal(t, statusDone, status)
			resp, ok = data.(map[string]any)
			require.True(t, ok)
			assert.NotContains(t, resp, jsonKeyDropped)
			assert.False(t, p.r.routePresent(reannounced))
		})
	}
}

// TestUnversionedTextBatchReportsDropped verifies the nine-field text
// batch-validate command reports dropped for unversioned decisions with no
// route stored, without buffering anything.
//
// VALIDATES: AC-3 text batch answer key (`dropped`).
// PREVENTS: Nine-field batch-validate buffering msgID-0 decisions or omitting dropped.
func TestUnversionedTextBatchReportsDropped(t *testing.T) {
	r := newTestManager(t)
	r.validationEnabled = true

	args := []string{
		"a", "10.0.0.1", "ipv4/unicast", "10.0.0.0/24", "0", "1", "0", "0", "0",
		"r", "10.0.0.1", "ipv4/unicast", "10.0.1.0/24", "0", "0", "0", "0", "0",
	}
	status, data, err := r.handleCommand(rpc.BatchValidateCommand, args, "")
	require.NoError(t, err)
	assert.Equal(t, statusDone, status)

	result, ok := data.(map[string]any)
	require.True(t, ok)
	assert.Equal(t, 1, result["accepted"])
	assert.Equal(t, 1, result["rejected"])
	assert.Equal(t, 0, result[jsonKeyEarly])
	assert.Equal(t, 2, result[jsonKeyDropped])

	r.mu.RLock()
	defer r.mu.RUnlock()
	assert.Empty(t, r.earlyDecisions)
}

// TestUnversionedIndividualCommandReportsDropped verifies accept-routes and
// reject-routes report dropped: true when no route is stored and msgID is
// omitted (or 0), and buffer nothing.
//
// VALIDATES: AC-3 individual commands (accept and reject subtests).
// PREVENTS: Individual commands silently buffering unversioned decisions.
func TestUnversionedIndividualCommandReportsDropped(t *testing.T) {
	t.Run("accept-routes", func(t *testing.T) {
		r := newTestManager(t)
		r.validationEnabled = true

		status, data, err := r.handleCommand(
			"request bgp adj-rib-in accept-routes",
			commandArgs("10.0.0.1 ipv4/unicast 10.0.0.0/24 0 1"),
			"",
		)
		require.NoError(t, err)
		assert.Equal(t, statusDone, status)

		resp, ok := data.(map[string]any)
		require.True(t, ok)
		assert.Equal(t, "ok", resp[jsonKeyStatus])
		assert.Equal(t, true, resp[jsonKeyDropped])
		assert.NotContains(t, resp, jsonKeyEarly)

		r.mu.RLock()
		defer r.mu.RUnlock()
		assert.Empty(t, r.earlyDecisions)
	})

	t.Run("reject-routes", func(t *testing.T) {
		r := newTestManager(t)
		r.validationEnabled = true

		status, data, err := r.handleCommand(
			"request bgp adj-rib-in reject-routes",
			commandArgs("10.0.0.1 ipv4/unicast 10.0.0.0/24 0"),
			"",
		)
		require.NoError(t, err)
		assert.Equal(t, statusDone, status)

		resp, ok := data.(map[string]any)
		require.True(t, ok)
		assert.Equal(t, "ok", resp[jsonKeyStatus])
		assert.Equal(t, true, resp[jsonKeyDropped])
		assert.NotContains(t, resp, jsonKeyEarly)

		r.mu.RLock()
		defer r.mu.RUnlock()
		assert.Empty(t, r.earlyDecisions)
	})
}

// TestVersionedDecisionAheadOfRouteStillBuffers verifies that a decision
// carrying a non-zero MsgID ahead of its UPDATE still buffers, makes an older
// installed path ineligible immediately, and resolves immediately on arrival.
// It also checks that an unversioned decision for a newer connection drops
// without marking the older connection's route ineligible.
//
// VALIDATES: AC-5 versioned buffering preserved alongside AC-3 unversioned drop.
// PREVENTS: Removing msgID-0 buffering from breaking versioned early decisions.
func TestVersionedDecisionAheadOfRouteStillBuffers(t *testing.T) {
	p := newAdjOwnerProducer(t, false)
	p.r.validationEnabled = true
	p.state(1701, 41, true)

	// Install generation 71.
	gen71 := p.receive(1701, 41, 71, 0)
	res, err := p.r.handleBatchValidateTyped([]rpc.ValidationDecision{{
		Accept: true, PeerAddr: p.address.String(), Family: "ipv4/unicast",
		Prefix: "10.77.0.0/24", ValState: ValidationValid,
		MsgID: 71, PeerOwner: 1701, ConnectionID: 41,
	}})
	require.NoError(t, err)
	assert.Equal(t, 0, res.Early)
	assert.Equal(t, 0, res.Dropped)
	require.True(t, p.r.routeEligible(gen71, 71))

	// Unversioned decision on a newer connection (42) must drop without
	// marking connection 41's installed route ineligible.
	p.state(1701, 42, true)
	res, err = p.r.handleBatchValidateTyped([]rpc.ValidationDecision{{
		Accept: true, PeerAddr: p.address.String(), Family: "ipv4/unicast",
		Prefix: "10.77.0.0/24", ValState: ValidationValid,
		MsgID: 0, PeerOwner: 1701, ConnectionID: 42,
	}})
	require.NoError(t, err)
	assert.Equal(t, 0, res.Early)
	assert.Equal(t, 1, res.Dropped)
	assert.True(t, p.r.routeEligible(gen71, 71), "dropped unversioned decision must not make prior route ineligible")

	// Versioned decision for generation 72 on connection 42 arrives ahead of UPDATE.
	res, err = p.r.handleBatchValidateTyped([]rpc.ValidationDecision{{
		Accept: true, PeerAddr: p.address.String(), Family: "ipv4/unicast",
		Prefix: "10.77.0.0/24", ValState: ValidationNotFound,
		MsgID: 72, PeerOwner: 1701, ConnectionID: 42,
	}})
	require.NoError(t, err)
	assert.Equal(t, 1, res.Early)
	assert.Equal(t, 0, res.Dropped)
	assert.False(t, p.r.routeEligible(gen71, 71), "versioned replacement decision must make predecessor ineligible immediately")

	// Generation 72 arrives and resolves at once from the early-decision buffer.
	gen72 := p.receive(1701, 42, 72, 0)
	assert.True(t, p.r.routeEligible(gen72, 72))

	p.r.mu.RLock()
	defer p.r.mu.RUnlock()
	assert.Empty(t, p.r.earlyDecisions)
	assert.Empty(t, p.r.pending)
	route, ok := p.r.ribIn[receivedPeer{address: p.address, owner: 1701}].Get(routeKeyFromStrings(family.IPv4Unicast, "10.77.0.0/24", 0))
	require.True(t, ok)
	assert.Equal(t, ValidationNotFound, route.ValidationState)
	assert.Equal(t, uint64(72), route.MsgID)
}

// TestEarlyDecisionBufferHoldsNoUnversionedEntry verifies storeEarlyDecision
// refuses MsgID 0 directly and applyEarlyDecision matches strictly by MsgID
// equality.
//
// VALIDATES: AC-6 single-writer invariant on earlyDecisions.
// PREVENTS: Any msgID-0 entry entering earlyDecisions or matching a route.
func TestEarlyDecisionBufferHoldsNoUnversionedEntry(t *testing.T) {
	r := newTestManager(t)
	r.validationEnabled = true

	peer := receivedPeer{address: netip.MustParseAddr("10.0.0.1")}
	rKey := routeKeyFromStrings(family.IPv4Unicast, "10.0.0.0/24", 0)

	r.mu.Lock()
	storedZero := r.storeEarlyDecision(peer, rKey, &rpc.ValidationDecision{
		Accept: true, ValState: ValidationValid, MsgID: 0,
	})
	storedVersioned := r.storeEarlyDecision(peer, rKey, &rpc.ValidationDecision{
		Accept: true, ValState: ValidationValid, MsgID: 55,
	})
	ed, present := r.earlyDecisions[pendingKey(peer, rKey)]
	r.mu.Unlock()

	assert.False(t, storedZero, "storeEarlyDecision must refuse MsgID 0")
	assert.True(t, storedVersioned, "storeEarlyDecision must accept non-zero MsgID")
	require.True(t, present)
	assert.Equal(t, uint64(55), ed.msgID)

	// A route with MsgID 0 (or any MsgID != 55) must not match buffered MsgID 55.
	prZero := &pendingRoute{
		peerAddr: peer, family: family.IPv4Unicast, prefix: "10.0.0.0/24",
		routeKey: rKey, route: &RawRoute{Family: family.IPv4Unicast, MsgID: 0},
		receivedAt: time.Now(), state: ValidationPending,
	}
	r.mu.Lock()
	appliedZero := r.applyEarlyDecision(peer, rKey, prZero)
	r.mu.Unlock()
	assert.False(t, appliedZero, "MsgID 0 route must not match buffered MsgID 55")

	// Matching MsgID 55 applies and consumes the buffered entry.
	prMatch := &pendingRoute{
		peerAddr: peer, family: family.IPv4Unicast, prefix: "10.0.0.0/24",
		routeKey: rKey, route: &RawRoute{Family: family.IPv4Unicast, MsgID: 55},
		receivedAt: time.Now(), state: ValidationPending,
	}
	r.mu.Lock()
	appliedMatch := r.applyEarlyDecision(peer, rKey, prMatch)
	r.mu.Unlock()
	assert.True(t, appliedMatch)
	assert.Empty(t, r.earlyDecisions)
}

// TestAdjRIBInStatusCountsDroppedDecisions verifies `request bgp adj-rib-in
// query-status` (backing `show bgp rib | adj-rib-in | status`) exposes the
// running dropped validation decision count alongside the `peers[]` row array
// across all entry points and does not count applied or versioned-early
// decisions.
//
// VALIDATES: AC-3 status counter (`validation-decisions-dropped`).
// PREVENTS: Dropped unversioned decisions going unobserved in status output.
func TestAdjRIBInStatusCountsDroppedDecisions(t *testing.T) {
	r := newTestManager(t)
	r.validationEnabled = true

	readDropped := func() uint64 {
		status, data, err := r.handleCommand(cmdAdjRIBInQueryStatus, nil, "")
		require.NoError(t, err)
		require.Equal(t, statusDone, status)
		m, ok := data.(map[string]any)
		require.True(t, ok)
		_, peersOK := m["peers"].([]map[string]any)
		require.True(t, peersOK, "status peers must be []map[string]any row array, got %T", m["peers"])
		v, ok := m[statusKeyValidationDecisionsDropped].(uint64)
		require.True(t, ok, "status key %q must be uint64, got %T", statusKeyValidationDecisionsDropped, m[statusKeyValidationDecisionsDropped])
		return v
	}

	assert.Equal(t, uint64(0), readDropped())

	// 1. Typed batch: 1 unversioned drop + 1 versioned early (must not count as dropped).
	res, err := r.handleBatchValidateTyped([]rpc.ValidationDecision{
		{Accept: true, PeerAddr: "10.0.0.1", Family: "ipv4/unicast", Prefix: "10.0.0.0/24", ValState: ValidationValid, MsgID: 0},
		{Accept: true, PeerAddr: "10.0.0.1", Family: "ipv4/unicast", Prefix: "10.0.1.0/24", ValState: ValidationValid, MsgID: 99},
	})
	require.NoError(t, err)
	assert.Equal(t, 1, res.Dropped)
	assert.Equal(t, 1, res.Early)
	assert.Equal(t, uint64(1), readDropped())

	// 2. Text batch: 1 unversioned drop.
	_, _, err = r.handleCommand(rpc.BatchValidateCommand,
		[]string{"r", "10.0.0.1", "ipv4/unicast", "10.0.2.0/24", "0", "0", "0", "0", "0"}, "")
	require.NoError(t, err)
	assert.Equal(t, uint64(2), readDropped())

	// 3. Individual accept-routes: 1 unversioned drop.
	_, _, err = r.handleCommand("request bgp adj-rib-in accept-routes",
		commandArgs("10.0.0.1 ipv4/unicast 10.0.3.0/24 0 1"), "")
	require.NoError(t, err)
	assert.Equal(t, uint64(3), readDropped())

	// 4. Individual reject-routes: 1 unversioned drop.
	_, _, err = r.handleCommand("request bgp adj-rib-in reject-routes",
		commandArgs("10.0.0.1 ipv4/unicast 10.0.4.0/24 0"), "")
	require.NoError(t, err)
	assert.Equal(t, uint64(4), readDropped())
}

// TestIndividualCommandWithMsgIDBuffersAheadOfRoute verifies AC-17:
//   - Paired nonzero <msgID> <peerOwner> <connectionID> on accept-routes and
//     reject-routes buffers ahead of an owned UPDATE (subject to
//     sourceDecisionAdmittedLocked) and resolves on arrival.
//   - Nonzero <msgID> alone stays strictly observational (owner 0, conn 0) and
//     never matches an owned peer UPDATE, even when an older owned route exists.
//   - An unadmitted owned (peerOwner, connectionID) buffers nothing.
//
// VALIDATES: AC-17 positive and negative provenance rules.
// PREVENTS: Individual commands losing ahead-of-route buffering for validators
// or leaking observational authority into owned peer sessions.
func TestIndividualCommandWithMsgIDBuffersAheadOfRoute(t *testing.T) {
	t.Run("owned accept buffers ahead of UPDATE", func(t *testing.T) {
		p := newAdjOwnerProducer(t, false)
		p.r.validationEnabled = true
		p.state(1701, 41, true)

		status, data, err := p.r.handleCommand(
			"request bgp adj-rib-in accept-routes",
			[]string{p.address.String(), "ipv4/unicast", "10.77.0.0/24", "0", "1", "81", "1701", "41"},
			"",
		)
		require.NoError(t, err)
		assert.Equal(t, statusDone, status)
		resp, ok := data.(map[string]any)
		require.True(t, ok)
		assert.Equal(t, true, resp[jsonKeyEarly])
		assert.NotContains(t, resp, jsonKeyDropped)

		route := p.receive(1701, 41, 81, 0)
		assert.True(t, p.r.routeEligible(route, 81), "owned UPDATE must resolve immediately from buffered accept")
	})

	t.Run("owned reject buffers ahead of UPDATE", func(t *testing.T) {
		p := newAdjOwnerProducer(t, false)
		p.r.validationEnabled = true
		p.state(1701, 41, true)

		status, data, err := p.r.handleCommand(
			"request bgp adj-rib-in reject-routes",
			[]string{p.address.String(), "ipv4/unicast", "10.77.0.0/24", "0", "82", "1701", "41"},
			"",
		)
		require.NoError(t, err)
		assert.Equal(t, statusDone, status)
		resp, ok := data.(map[string]any)
		require.True(t, ok)
		assert.Equal(t, true, resp[jsonKeyEarly])

		route := p.receive(1701, 41, 82, 0)
		assert.False(t, p.r.routePresent(route), "owned UPDATE must be discarded immediately by buffered reject")
	})

	t.Run("observational msgID alone never matches owned UPDATE", func(t *testing.T) {
		p := newAdjOwnerProducer(t, false)
		p.r.validationEnabled = true
		p.state(1701, 41, true)

		// Even with an older owned pending route already present at the same
		// address, an address-only <msgID> must stay observational.
		_ = p.receive(1701, 41, 70, 0)

		status, data, err := p.r.handleCommand(
			"request bgp adj-rib-in accept-routes",
			[]string{p.address.String(), "ipv4/unicast", "10.77.0.0/24", "0", "1", "83"},
			"",
		)
		require.NoError(t, err)
		assert.Equal(t, statusDone, status)
		resp, ok := data.(map[string]any)
		require.True(t, ok)
		assert.Equal(t, true, resp[jsonKeyEarly])

		p.r.mu.RLock()
		for key := range p.r.earlyDecisions {
			assert.Equal(t, uint64(0), key.Peer.owner, "observational msgID must not create an owned early entry")
		}
		p.r.mu.RUnlock()

		// Owned UPDATE with the same msgID 83 must NOT match the observational entry.
		owned := p.receive(1701, 41, 83, 0)
		assert.False(t, p.r.routeEligible(owned, 83),
			"observational early decision must never match an owned peer UPDATE")
	})

	t.Run("unadmitted owned provenance buffers nothing", func(t *testing.T) {
		p := newAdjOwnerProducer(t, false)
		p.r.validationEnabled = true
		// Owner 1701 is NOT live in sourceLive and has no stored route.
		status, data, err := p.r.handleCommand(
			"request bgp adj-rib-in accept-routes",
			[]string{p.address.String(), "ipv4/unicast", "10.77.0.0/24", "0", "1", "84", "1701", "41"},
			"",
		)
		require.NoError(t, err)
		assert.Equal(t, statusDone, status)
		resp, ok := data.(map[string]any)
		require.True(t, ok)
		assert.NotContains(t, resp, jsonKeyEarly)
		assert.NotContains(t, resp, jsonKeyDropped)

		p.r.mu.RLock()
		defer p.r.mu.RUnlock()
		assert.Empty(t, p.r.earlyDecisions)
	})
}

// TestIndividualCommandRefusesMalformedMsgID verifies AC-17's negative inputs:
// malformed uint64, 2^64 boundary overflow, unpaired peerOwner/connectionID,
// and extra trailing arguments are refused without mutating state.
//
// VALIDATES: AC-17 survivor and numeric boundary table (2^64).
// PREVENTS: Malformed or partial provenance arguments silently defaulting to 0.
func TestIndividualCommandRefusesMalformedMsgID(t *testing.T) {
	const overflowUint64 = "18446744073709551616" // 2^64

	cases := []struct {
		name  string
		extra []string
	}{
		{"non-numeric msgID", []string{"abc"}},
		{"negative msgID", []string{"-1"}},
		{"msgID 2^64 overflow", []string{overflowUint64}},
		{"owner without connection", []string{"42", "1701"}},
		{"owner zero with nonzero connection", []string{"42", "0", "41"}},
		{"nonzero owner with zero connection", []string{"42", "1701", "0"}},
		{"malformed owner", []string{"42", "bad", "41"}},
		{"owner 2^64 overflow", []string{"42", overflowUint64, "41"}},
		{"malformed connection", []string{"42", "1701", "bad"}},
		{"connection 2^64 overflow", []string{"42", "1701", overflowUint64}},
		{"extra trailing argument", []string{"42", "1701", "41", "extra"}},
	}

	for _, tc := range cases {
		t.Run("accept/"+tc.name, func(t *testing.T) {
			r := newTestManager(t)
			r.validationEnabled = true
			args := append([]string{"10.0.0.1", "ipv4/unicast", "10.0.0.0/24", "0", "1"}, tc.extra...)
			status, _, err := r.handleCommand("request bgp adj-rib-in accept-routes", args, "")
			require.Error(t, err)
			assert.Equal(t, statusError, status)
			assert.Empty(t, r.earlyDecisions)
			assert.Equal(t, uint64(0), r.droppedValidationDecisions)
		})

		t.Run("reject/"+tc.name, func(t *testing.T) {
			r := newTestManager(t)
			r.validationEnabled = true
			args := append([]string{"10.0.0.1", "ipv4/unicast", "10.0.0.0/24", "0"}, tc.extra...)
			status, _, err := r.handleCommand("request bgp adj-rib-in reject-routes", args, "")
			require.Error(t, err)
			assert.Equal(t, statusError, status)
			assert.Empty(t, r.earlyDecisions)
			assert.Equal(t, uint64(0), r.droppedValidationDecisions)
		})
	}
}

// TestIndividualAndBatchParseMsgIDAlike verifies that accept-routes,
// reject-routes, and nine-field batch-validate share the same uint64 msgID and
// provenance parser across boundary values (0, 2^64-1, 2^64, unpaired pairs).
//
// VALIDATES: One parser across all three text forms, including 2^64-1 and 2^64.
// PREVENTS: Parser divergence between batch-validate and individual commands.
func TestIndividualAndBatchParseMsgIDAlike(t *testing.T) {
	maxU64 := strconv.FormatUint(math.MaxUint64, 10)
	const overflowUint64 = "18446744073709551616" // 2^64

	validTokens := []struct {
		name      string
		msgID     string
		owner     string
		conn      string
		wantMsgID uint64
		wantEarly bool
	}{
		{"zero unversioned observational", "0", "0", "0", 0, false},
		{"nonzero observational", "42", "0", "0", 42, true},
		{"max uint64 observational", maxU64, "0", "0", math.MaxUint64, true},
		{"max uint64 owned", maxU64, maxU64, maxU64, math.MaxUint64, true},
	}

	for _, tc := range validTokens {
		t.Run("valid/"+tc.name, func(t *testing.T) {
			runOne := func(cmd string, args []string) (*AdjRIBInManager, map[string]any) {
				p := newAdjOwnerProducer(t, false)
				p.r.validationEnabled = true
				if tc.owner != "0" {
					ownerVal, err := strconv.ParseUint(tc.owner, 10, 64)
					require.NoError(t, err)
					connVal, err := strconv.ParseUint(tc.conn, 10, 64)
					require.NoError(t, err)
					p.state(ownerVal, connVal, true)
				}
				status, data, err := p.r.handleCommand(cmd, args, "")
				require.NoError(t, err)
				require.Equal(t, statusDone, status)
				resp, ok := data.(map[string]any)
				require.True(t, ok)
				return p.r, resp
			}

			peerStr := "192.0.2.188"
			rAccept, respAccept := runOne("request bgp adj-rib-in accept-routes",
				[]string{peerStr, "ipv4/unicast", "10.77.0.0/24", "0", "1", tc.msgID, tc.owner, tc.conn})
			rReject, respReject := runOne("request bgp adj-rib-in reject-routes",
				[]string{peerStr, "ipv4/unicast", "10.77.0.0/24", "0", tc.msgID, tc.owner, tc.conn})
			rBatch, respBatch := runOne(rpc.BatchValidateCommand,
				[]string{"a", peerStr, "ipv4/unicast", "10.77.0.0/24", "0", "1", tc.msgID, tc.owner, tc.conn})

			if tc.wantEarly {
				assert.Equal(t, true, respAccept[jsonKeyEarly])
				assert.Equal(t, true, respReject[jsonKeyEarly])
				assert.Equal(t, 1, respBatch[jsonKeyEarly])
				assert.Equal(t, 0, respBatch[jsonKeyDropped])
				for _, mgr := range []*AdjRIBInManager{rAccept, rReject, rBatch} {
					require.Len(t, mgr.earlyDecisions, 1)
					for _, ed := range mgr.earlyDecisions {
						assert.Equal(t, tc.wantMsgID, ed.msgID)
					}
				}
			} else {
				assert.Equal(t, true, respAccept[jsonKeyDropped])
				assert.Equal(t, true, respReject[jsonKeyDropped])
				assert.Equal(t, 0, respBatch[jsonKeyEarly])
				assert.Equal(t, 1, respBatch[jsonKeyDropped])
				for _, mgr := range []*AdjRIBInManager{rAccept, rReject, rBatch} {
					assert.Empty(t, mgr.earlyDecisions)
				}
			}
		})
	}

	invalidTokens := []struct {
		name  string
		msgID string
		owner string
		conn  string
	}{
		{"msgID 2^64", overflowUint64, "0", "0"},
		{"msgID negative", "-1", "0", "0"},
		{"msgID alpha", "notanumber", "0", "0"},
		{"owner 2^64", "42", overflowUint64, "1"},
		{"conn 2^64", "42", "1", overflowUint64},
		{"owner without conn", "42", "1", "0"},
		{"conn without owner", "42", "0", "1"},
	}

	for _, tc := range invalidTokens {
		t.Run("invalid/"+tc.name, func(t *testing.T) {
			r := newTestManager(t)
			r.validationEnabled = true

			_, _, errAccept := r.handleCommand("request bgp adj-rib-in accept-routes",
				[]string{"10.0.0.1", "ipv4/unicast", "10.0.0.0/24", "0", "1", tc.msgID, tc.owner, tc.conn}, "")
			_, _, errReject := r.handleCommand("request bgp adj-rib-in reject-routes",
				[]string{"10.0.0.1", "ipv4/unicast", "10.0.0.0/24", "0", tc.msgID, tc.owner, tc.conn}, "")
			_, _, errBatch := r.handleCommand(rpc.BatchValidateCommand,
				[]string{"a", "10.0.0.1", "ipv4/unicast", "10.0.0.0/24", "0", "1", tc.msgID, tc.owner, tc.conn}, "")

			assert.Error(t, errAccept, "accept-routes must refuse %s", tc.name)
			assert.Error(t, errReject, "reject-routes must refuse %s", tc.name)
			assert.Error(t, errBatch, "batch-validate must refuse %s", tc.name)
		})
	}
}
