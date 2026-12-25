// Design: docs/architecture/testing/interop.md -- predicate branch coverage for the dormant BGP peer scenario.
// Related: check_local_address_dormant_frr_predicate.go -- the predicates tested here.
package bgp

import (
	"strings"
	"testing"
)

// localAddressDormantFRRCheckerBranches drives every predicate of the dormant
// local-address scenario with valid answers and one failing answer per branch.
//
// VALIDATES: Ze peer state/reason/hold-expiry checks, FRR neighbor up/down
// checks, and Ze RIB presence/empty checks each reject omitted or wrong values.
// PREVENTS: a connect-failed peer, a Cease teardown, a missing counter, or an
// unmeasured empty RIB answer from passing bgp-local-address-dormant-frr.
func localAddressDormantFRRCheckerBranches(t *testing.T) {
	t.Run("ze up", localAddressDormantZeUpBranches)
	t.Run("ze waiting", localAddressDormantZeWaitingBranches)
	t.Run("frr neighbor", localAddressDormantFRRBranches)
	t.Run("ze route and rib", localAddressDormantRIBBranches)
}

func localAddressDormantZeUpBranches(t *testing.T) {
	const (
		frr = "172.30.0.3"
		up  = `{"data":[{"address":"172.30.0.3","state":"established","peer-state":"established",` +
			`"state-reason":"none","administrative-down":false,"connections-established":1,` +
			`"connections-dropped":0,"eor-received":1,"negotiated-hold-time":4}],` +
			`"pipe":[{"op":"limit","args":["ip","172.30.0.3"]}]}`
		recovered = `[{"address":"172.30.0.3","state":"established","peer-state":"established",` +
			`"state-reason":"none","administrative-down":false,"connections-established":2,` +
			`"connections-dropped":1,"eor-received":2,"negotiated-hold-time":4}]`
	)
	changed := func(from, to string) error {
		if !strings.Contains(up, from) {
			t.Fatalf("fixture holds no %q to replace", from)
		}
		return requireLocalAddressDormantZeUp(strings.Replace(up, from, to, 1), frr, 1, 0, 1)
	}
	judgeAggregateCases(t, []aggregateVerdictCase{
		{"initial established peer in piped envelope", requireLocalAddressDormantZeUp(up, frr, 1, 0, 1), true},
		{"recovered established peer in bare list", requireLocalAddressDormantZeUp(recovered, frr, 2, 1, 2), true},
		{"still idle", changed(`"state":"established"`, `"state":"idle"`), false},
		{"wrong peer-state", changed(`"peer-state":"established"`, `"peer-state":"connecting"`), false},
		{"non-none reason", changed(`"state-reason":"none"`, `"state-reason":"address-wait"`), false},
		{"administratively down", changed(`"administrative-down":false`, `"administrative-down":true`), false},
		{"unexpected drop before removal", changed(`"connections-dropped":0`, `"connections-dropped":1`), false},
		{"wrong hold time", changed(`"negotiated-hold-time":4`, `"negotiated-hold-time":90`), false},
		{"missing hold time", changed(`,"negotiated-hold-time":4`, ""), false},
		{"no EOR yet", changed(`"eor-received":1`, `"eor-received":0`), false},
		{"recovered check rejects session 1", requireLocalAddressDormantZeUp(up, frr, 2, 1, 2), false},
		{"wrong peer address", requireLocalAddressDormantZeUp(up, "172.30.0.9", 1, 0, 1), false},
		{"empty answer", requireLocalAddressDormantZeUp("", frr, 1, 0, 1), false},
	})
}

func localAddressDormantZeWaitingBranches(t *testing.T) {
	const (
		ze  = "172.30.0.2"
		frr = "172.30.0.3"
		// waiting matches the exact JSON emitted by show bgp peer when a peer
		// enters idle-hold / address-wait after Hold Timer Expired (4/0).
		waiting = `{"data":[{"address":"172.30.0.3","state":"idle","peer-state":"idle-hold",` +
			`"state-reason":"address-wait",` +
			`"reason-detail":"no interface has the local address 172.30.0.2; the peer starts when it is there",` +
			`"administrative-down":false,"connections-established":1,"connections-dropped":1,` +
			`"eor-received":1,"last-notification":{"code":4,"subcode":0,"direction":"sent","time":"2026-12-25T00:00:00Z"}}],` +
			`"pipe":[{"op":"limit","args":["ip","172.30.0.3"]}]}`
	)
	changed := func(from, to string) error {
		if !strings.Contains(waiting, from) {
			t.Fatalf("fixture holds no %q to replace", from)
		}
		return requireLocalAddressDormantZeWaiting(strings.Replace(waiting, from, to, 1), frr, ze)
	}
	judgeAggregateCases(t, []aggregateVerdictCase{
		{"hold expiry sent then address-wait", requireLocalAddressDormantZeWaiting(waiting, frr, ze), true},
		{"hold expiry send-failed then address-wait", changed(`"direction":"sent"`, `"direction":"send-failed"`), true},
		{"reverted gate shows connecting and connect-failed",
			requireLocalAddressDormantZeWaiting(
				strings.ReplaceAll(
					strings.Replace(waiting, `"peer-state":"idle-hold"`, `"peer-state":"connecting"`, 1),
					`"state-reason":"address-wait"`, `"state-reason":"connect-failed"`),
				frr, ze),
			false},
		{"wrong state-reason", changed(`"state-reason":"address-wait"`, `"state-reason":"connect-failed"`), false},
		{"wrong peer-state", changed(`"peer-state":"idle-hold"`, `"peer-state":"connecting"`), false},
		{"wrong fsm state", changed(`"state":"idle"`, `"state":"active"`), false},
		{"wrong reason-detail address", changed("172.30.0.2", "172.30.0.9"), false},
		{"administratively down", changed(`"administrative-down":false`, `"administrative-down":true`), false},
		{"cease notification instead of hold expiry", changed(`"code":4`, `"code":6`), false},
		{"nonzero subcode on hold expiry", changed(`"subcode":0`, `"subcode":2`), false},
		{"received notification instead of local hold expiry", changed(`"direction":"sent"`, `"direction":"received"`), false},
		{"missing last-notification", changed(`,"last-notification":{"code":4,"subcode":0,"direction":"sent","time":"2026-12-25T00:00:00Z"}`, ""), false},
		{"no drop recorded", changed(`"connections-dropped":1`, `"connections-dropped":0`), false},
		{"never established", changed(`"connections-established":1`, `"connections-established":0`), false},
		{"omitted state-reason", changed(`"state-reason":"address-wait",`, ""), false},
	})
}

func localAddressDormantFRRBranches(t *testing.T) {
	const (
		ze   = "172.30.0.2"
		up1  = `{"172.30.0.2":{"bgpState":"Established","connectionsEstablished":1,"connectionsDropped":0}}`
		down = `{"172.30.0.2":{"bgpState":"Active","connectionsEstablished":1,"connectionsDropped":1}}`
		up2  = `{"172.30.0.2":{"bgpState":"Established","connectionsEstablished":2,"connectionsDropped":1}}`
	)
	judgeAggregateCases(t, []aggregateVerdictCase{
		{"initial FRR up", requireLocalAddressDormantFRRUp(up1, ze, 1, 0), true},
		{"FRR down after hold expiry", requireLocalAddressDormantFRRDown(down, ze), true},
		{"FRR recovered", requireLocalAddressDormantFRRUp(up2, ze, 2, 1), true},
		{"FRR up rejects Active", requireLocalAddressDormantFRRUp(down, ze, 1, 0), false},
		{"FRR initial up rejects drop", requireLocalAddressDormantFRRUp(up2, ze, 1, 0), false},
		{"FRR recovered rejects session 1", requireLocalAddressDormantFRRUp(up1, ze, 2, 1), false},
		{"FRR down rejects Established", requireLocalAddressDormantFRRDown(up1, ze), false},
		{"FRR down rejects zero drops", requireLocalAddressDormantFRRDown(`{"172.30.0.2":{"bgpState":"Idle","connectionsEstablished":1,"connectionsDropped":0}}`, ze), false},
		{"FRR down rejects second session", requireLocalAddressDormantFRRDown(`{"172.30.0.2":{"bgpState":"Active","connectionsEstablished":2,"connectionsDropped":1}}`, ze), false},
		{"missing neighbor", requireLocalAddressDormantFRRUp(`{}`, ze, 1, 0), false},
		{"omitted bgpState", requireLocalAddressDormantFRRDown(`{"172.30.0.2":{"connectionsEstablished":1,"connectionsDropped":1}}`, ze), false},
		{"omitted counters", requireLocalAddressDormantFRRUp(`{"172.30.0.2":{"bgpState":"Established"}}`, ze, 1, 0), false},
	})
}

func localAddressDormantRIBBranches(t *testing.T) {
	const frr = "172.30.0.3"
	got := zePipedRowsDocument(zeRIBRowsKey, zePipeReceived,
		`[{"prefix":"10.249.1.0/24","family":"ipv4/unicast",`+
			`"attributes":{"peer":"172.30.0.3","direction":"received"}}]`)
	wrongPeer := zePipedRowsDocument(zeRIBRowsKey, zePipeReceived,
		`[{"prefix":"10.249.1.0/24","family":"ipv4/unicast",`+
			`"attributes":{"peer":"172.30.0.9","direction":"received"}}]`)
	otherPrefix := zePipedRowsDocument(zeRIBRowsKey, zePipeReceived,
		`[{"prefix":"10.249.2.0/24","family":"ipv4/unicast",`+
			`"attributes":{"peer":"172.30.0.3","direction":"received"}}]`)
	judgeAggregateCases(t, []aggregateVerdictCase{
		{"received prefix from FRR", requireLocalAddressDormantZeRoute(got, frr), true},
		{"prefix from another peer", requireLocalAddressDormantZeRoute(wrongPeer, frr), false},
		{"another prefix from FRR", requireLocalAddressDormantZeRoute(otherPrefix, frr), false},
		{"empty received answer", requireLocalAddressDormantZeRoute("", frr), false},
		{"running empty RIB", requireLocalAddressDormantZeRIBEmpty(`{"running":true,"routes-in":0}`), true},
		{"RIB still holds route", requireLocalAddressDormantZeRIBEmpty(`{"running":true,"routes-in":1}`), false},
		{"RIB not running", requireLocalAddressDormantZeRIBEmpty(`{"running":false,"routes-in":0}`), false},
		{"RIB omits routes-in", requireLocalAddressDormantZeRIBEmpty(`{"running":true}`), false},
		{"RIB omits running", requireLocalAddressDormantZeRIBEmpty(`{"routes-in":0}`), false},
		{"RIB empty JSON", requireLocalAddressDormantZeRIBEmpty(`{}`), false},
	})
}
