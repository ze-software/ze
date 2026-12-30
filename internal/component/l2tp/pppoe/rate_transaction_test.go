// Design: docs/architecture/l2tp/bng-5-pppoe.md -- synchronous local PPPoE policer rate transactions
package pppoe

import (
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/l2tp"
	"github.com/ze-software/ze/internal/component/l2tp/pppoe/dataplane"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	subevents "github.com/ze-software/ze/internal/component/l2tp/subscriber/events"
	coreshaper "github.com/ze-software/ze/internal/core/shaper"
)

func seedLocalRateSession(t *testing.T, bus *recordBus, ifIndex int, sid uint16, ctrl subscriber.RateController) (*Subsystem, string) {
	t.Helper()
	sub := newTestSubsystem(t, bus, ifIndex)
	srv := sub.servers[ifIndex]
	cmd, err := subscriber.NewRateOwnerCommand("request pppoe rate")
	if err != nil {
		t.Fatal(err)
	}
	policy, err := subscriber.NewLocalRatePolicy(cmd, ctrl)
	if err != nil {
		t.Fatal(err)
	}
	wire := newTestRateWire("pppoe_session1", uint32(ifIndex*10+int(sid)), nil)
	opened, err := dataplane.NewOpenedSessionWithRatePolicy(wire, wire, wire, policy)
	if err != nil {
		t.Fatal(err)
	}
	id := pppoeSessionID(ifIndex, sid)
	sess := &Session{
		SID:           sid,
		SubscriberID:  id,
		AccessIfIndex: ifIndex,
		MAC:           net.HardwareAddr{0xaa, 0xbb, 0xcc, 0xdd, 0xee, byte(sid)},
		IfName:        "eth0",
		State:         StateSession,
		Opened:        opened,
	}
	if err := srv.sessions.Add(sess); err != nil {
		t.Fatal(err)
	}
	subscriber.DefaultRegistry.Add(&subscriber.Session{
		ID:            id,
		AccessType:    subscriber.AccessPPPoE,
		PPPoESID:      sid,
		AccessIfIndex: ifIndex,
		RateOwner:     "request pppoe rate",
		DownloadRate:  10_000_000,
		UploadRate:    5_000_000,
	})
	t.Cleanup(func() { subscriber.DefaultRegistry.Remove(id) })
	return sub, id
}

func tokenFromTxResult(t *testing.T, res any) string {
	t.Helper()
	m, ok := res.(map[string]string)
	if !ok {
		t.Fatalf("unexpected result type %T", res)
	}
	tok := m[pppoeRateTokenKey]
	if tok == "" {
		t.Fatal("missing transaction token")
	}
	return tok
}

func TestExecuteRateTransactionLifecycle(t *testing.T) {
	t.Run("prepare apply commit updates registry without premature event", func(t *testing.T) {
		bus := newRecordBus()
		ctrl := &rateMockController{t: t}
		sub, id := seedLocalRateSession(t, bus, 51, 10, ctrl)
		var rateEv *subevents.SessionRateChangePayload
		subevents.SessionRateChange.Subscribe(bus, func(p *subevents.SessionRateChangePayload) {
			rateEv = p
		})

		prepPayload, _ := json.Marshal(pppoeRateRequest{
			SubscriberID: id,
			Operation:    "prepare",
			DownloadRate: 20_000_000,
		})
		res, err := sub.ExecuteRateTransaction([]string{"transaction", string(prepPayload)}, "127.0.0.1")
		if err != nil {
			t.Fatal(err)
		}
		tok := tokenFromTxResult(t, res)

		// Omitted upload rate must inherit existing registry UploadRate (5_000_000).
		if ctrl.lastTx.rates.Download() != 20_000_000 || ctrl.lastTx.rates.Upload() != 5_000_000 {
			t.Fatalf("resolved rates = %d/%d, want 20000000/5000000", ctrl.lastTx.rates.Download(), ctrl.lastTx.rates.Upload())
		}

		// Wrong peer is rejected.
		applyPayload, _ := json.Marshal(pppoeRateRequest{Operation: "apply", Token: tok})
		if _, err := sub.ExecuteRateTransaction([]string{"transaction", string(applyPayload)}, "192.0.2.99"); err == nil {
			t.Fatal("wrong peer was allowed to apply")
		}

		if _, err := sub.ExecuteRateTransaction([]string{"transaction", string(applyPayload)}, "127.0.0.1"); err != nil {
			t.Fatal(err)
		}
		commitPayload, _ := json.Marshal(pppoeRateRequest{Operation: "commit", Token: tok})
		if _, err := sub.ExecuteRateTransaction([]string{"transaction", string(commitPayload)}, "127.0.0.1"); err != nil {
			t.Fatal(err)
		}
		if !ctrl.lastTx.committed {
			t.Fatal("localTx was not committed")
		}
		regSess, _ := subscriber.DefaultRegistry.Get(id)
		if regSess.DownloadRate != 20_000_000 || regSess.UploadRate != 5_000_000 {
			t.Fatalf("registry rates = %d/%d, want 20000000/5000000", regSess.DownloadRate, regSess.UploadRate)
		}
		if rateEv != nil {
			t.Fatalf("unexpected SessionRateChange event before CoA coordinator commit: %+v", rateEv)
		}
	})

	t.Run("rollback and expiry restore previous rate", func(t *testing.T) {
		bus := newRecordBus()
		ctrl := &rateMockController{t: t}
		sub, id := seedLocalRateSession(t, bus, 52, 11, ctrl)
		now := time.Now()
		sub.rateNow = func() time.Time { return now }

		prepPayload, _ := json.Marshal(pppoeRateRequest{
			SubscriberID: id,
			Operation:    "prepare",
			DownloadRate: 30_000_000,
			UploadRate:   15_000_000,
		})
		res, err := sub.ExecuteRateTransaction([]string{"transaction", string(prepPayload)}, "127.0.0.1")
		if err != nil {
			t.Fatal(err)
		}
		tok := tokenFromTxResult(t, res)
		applyPayload, _ := json.Marshal(pppoeRateRequest{Operation: "apply", Token: tok})
		if _, err := sub.ExecuteRateTransaction([]string{"transaction", string(applyPayload)}, "127.0.0.1"); err != nil {
			t.Fatal(err)
		}
		rbPayload, _ := json.Marshal(pppoeRateRequest{Operation: "rollback", Token: tok})
		if _, err := sub.ExecuteRateTransaction([]string{"transaction", string(rbPayload)}, "127.0.0.1"); err != nil {
			t.Fatal(err)
		}
		if !ctrl.lastTx.rolledBack {
			t.Fatal("rollback did not invoke localTx.Rollback")
		}

		// Expiry test: prepare, advance clock past 1 minute, next prepare succeeds after rolling back stale tx.
		res2, err := sub.ExecuteRateTransaction([]string{"transaction", string(prepPayload)}, "127.0.0.1")
		if err != nil {
			t.Fatal(err)
		}
		firstTx := ctrl.lastTx
		tok2 := tokenFromTxResult(t, res2)
		if tok2 == "" {
			t.Fatal("empty token")
		}
		now = now.Add(2 * time.Minute)
		prepPayload2, _ := json.Marshal(pppoeRateRequest{
			SubscriberID: id,
			Operation:    "prepare",
			DownloadRate: 40_000_000,
			UploadRate:   20_000_000,
		})
		if _, err := sub.ExecuteRateTransaction([]string{"transaction", string(prepPayload2)}, "127.0.0.1"); err != nil {
			t.Fatalf("expired transaction blocked subsequent prepare: %v", err)
		}
		if !firstTx.rolledBack {
			t.Fatal("expired transaction was not rolled back")
		}
	})

	t.Run("remote policy and unknown subscriber refused", func(t *testing.T) {
		bus := newRecordBus()
		sub := newTestSubsystem(t, bus, 53)
		srv := sub.servers[53]
		cmd, err := subscriber.NewRateOwnerCommand("request l2tp shaper rate")
		if err != nil {
			t.Fatal(err)
		}
		remote, err := subscriber.NewRemoteRatePolicy(cmd)
		if err != nil {
			t.Fatal(err)
		}
		wire := newTestRateWire("ppp53", 53, nil)
		opened, err := dataplane.NewOpenedSessionWithRatePolicy(wire, wire, wire, remote)
		if err != nil {
			t.Fatal(err)
		}
		id := pppoeSessionID(53, 12)
		if err := srv.sessions.Add(&Session{SID: 12, SubscriberID: id, AccessIfIndex: 53, MAC: net.HardwareAddr{0xaa, 0xbb, 0xcc, 0xdd, 0xee, 12}, IfName: "eth0", State: StateSession, Opened: opened}); err != nil {
			t.Fatal(err)
		}

		badPayload, _ := json.Marshal(pppoeRateRequest{SubscriberID: id, Operation: "prepare", DownloadRate: 8_000_000})
		_, err = sub.ExecuteRateTransaction([]string{"transaction", string(badPayload)}, netip.MustParseAddr("127.0.0.1").String())
		if err == nil || !strings.Contains(err.Error(), "does not use local PPPoE rate enforcement") {
			t.Fatalf("expected remote policy refusal, got %v", err)
		}
		unknownID := pppoeSessionID(53, 99)
		unknownPayload, _ := json.Marshal(pppoeRateRequest{SubscriberID: unknownID, Operation: "prepare", DownloadRate: 8_000_000})
		if _, err := sub.ExecuteRateTransaction([]string{"transaction", string(unknownPayload)}, "127.0.0.1"); err == nil {
			t.Fatal("unknown subscriber was accepted")
		}
		// Cleanup opened handles.
		_ = opened.Dataplane().Close()
		_ = opened.CloseTransport()
	})

	t.Run("departed session does not wedge future rate transactions", func(t *testing.T) {
		bus := newRecordBus()
		ctrl1 := &rateMockController{t: t, rollbackErr: errors.New("pppoe-vpp: session policer lifetime ended")}
		sub, id1 := seedLocalRateSession(t, bus, 54, 14, ctrl1)
		srv := sub.servers[54]
		cmd, err := subscriber.NewRateOwnerCommand("request pppoe rate")
		if err != nil {
			t.Fatal(err)
		}
		ctrl2 := &rateMockController{t: t}
		policy2, err := subscriber.NewLocalRatePolicy(cmd, ctrl2)
		if err != nil {
			t.Fatal(err)
		}
		wire2 := newTestRateWire("pppoe_session2", 5415, nil)
		opened2, err := dataplane.NewOpenedSessionWithRatePolicy(wire2, wire2, wire2, policy2)
		if err != nil {
			t.Fatal(err)
		}
		id2 := pppoeSessionID(54, 15)
		sess2 := &Session{
			SID:           15,
			SubscriberID:  id2,
			AccessIfIndex: 54,
			MAC:           net.HardwareAddr{0xaa, 0xbb, 0xcc, 0xdd, 0xee, 15},
			IfName:        "eth0",
			State:         StateSession,
			Opened:        opened2,
		}
		if err := srv.sessions.Add(sess2); err != nil {
			t.Fatal(err)
		}
		subscriber.DefaultRegistry.Add(&subscriber.Session{
			ID:            id2,
			AccessType:    subscriber.AccessPPPoE,
			PPPoESID:      15,
			AccessIfIndex: 54,
			RateOwner:     "request pppoe rate",
		})
		t.Cleanup(func() { subscriber.DefaultRegistry.Remove(id2) })

		now := time.Unix(1_700_001_000, 0)
		sub.rateNow = func() time.Time { return now }

		prep1, _ := json.Marshal(pppoeRateRequest{
			SubscriberID: id1,
			Operation:    "prepare",
			DownloadRate: 8_000_000,
			UploadRate:   4_000_000,
		})
		raw1, err := sub.ExecuteRateTransaction([]string{"transaction", string(prep1)}, "127.0.0.1")
		if err != nil {
			t.Fatal(err)
		}
		res1, ok := raw1.(map[string]string)
		if !ok || res1[pppoeRateTokenKey] == "" {
			t.Fatalf("unexpected prepare response: %#v", raw1)
		}

		// Session 1 departs via onSessionDown / invalidateRateSession before Commit/Rollback.
		sess1 := srv.sessions.Lookup(14)
		srv.sessions.markTeardown(sess1)
		sub.invalidateRateSession(id1)

		prep2, _ := json.Marshal(pppoeRateRequest{
			SubscriberID: id2,
			Operation:    "prepare",
			DownloadRate: 12_000_000,
			UploadRate:   6_000_000,
		})
		if _, err := sub.ExecuteRateTransaction([]string{"transaction", string(prep2)}, "127.0.0.1"); err != nil {
			t.Fatalf("departed session wedged next subscriber prepare: %v", err)
		}

		// Also cover an expired pending transaction whose Rollback fails on a departed session:
		// restoreRateLocked sees the session is departed, clears s.ratePending, and unblocks prepares.
		ctrl2.mu.Lock()
		ctrl2.rollbackErr = errors.New("pppoe-vpp: session policer lifetime ended")
		ctrl2.mu.Unlock()
		srv.sessions.markTeardown(sess2)
		now = now.Add(2 * pppoeRateTransactionLifetime)
		prep1After, _ := json.Marshal(pppoeRateRequest{
			SubscriberID: id2,
			Operation:    "prepare",
			DownloadRate: 14_000_000,
			UploadRate:   7_000_000,
		})
		// Preparing for gone sess2 fails cleanly with "no active PPPoE session" rather than "recover expired rate transaction".
		if _, err := sub.ExecuteRateTransaction([]string{"transaction", string(prep1After)}, "127.0.0.1"); err == nil || strings.Contains(err.Error(), "recover expired") || strings.Contains(err.Error(), "another subscriber rate transaction") {
			t.Fatalf("expected active-session refusal after clearing dead expired tx, got %v", err)
		}
	})
}

func TestPPPoERateTransactionModeAndSingleDirection(t *testing.T) {
	bus := newRecordBus()
	ctrl := &rateMockController{t: t}
	sub, id := seedLocalRateSession(t, bus, 55, 16, ctrl)

	// Reject non-policer mode on local PPPoE dataplane.
	badMode, _ := json.Marshal(pppoeRateRequest{
		SubscriberID: id, Operation: "prepare", Mode: "tbf", DownloadRate: 20_000_000,
	})
	if _, err := sub.ExecuteRateTransaction([]string{"transaction", string(badMode)}, "127.0.0.1"); err == nil {
		t.Fatal("accepted mode tbf on local PPPoE rate transaction")
	}

	// Accept mode policer with upload-only WISPr change (preserves existing download 10M).
	upOnly, _ := json.Marshal(pppoeRateRequest{
		SubscriberID: id, Operation: "prepare", Mode: "policer", UploadRate: 7_000_000,
	})
	if _, err := sub.ExecuteRateTransaction([]string{"transaction", string(upOnly)}, "127.0.0.1"); err != nil {
		t.Fatalf("upload-only policer prepare failed: %v", err)
	}
	if ctrl.lastTx.rates.Download() != 10_000_000 || ctrl.lastTx.rates.Upload() != 7_000_000 {
		t.Fatalf("resolved rates = %d/%d, want 10000000/7000000", ctrl.lastTx.rates.Download(), ctrl.lastTx.rates.Upload())
	}
}

func TestPPPoEInstallLocalRatePrecedence(t *testing.T) {
	coreshaper.Replace(map[string]coreshaper.Policy{
		"def-pol": {Mode: coreshaper.ModePolicer, DownloadRate: 20_000_000, UploadRate: 4_000_000},
		"rad-pol": {Mode: coreshaper.ModePolicer, DownloadRate: 50_000_000, UploadRate: 10_000_000},
		"bad-tbf": {Mode: coreshaper.ModeTBF, DownloadRate: 30_000_000},
	})
	t.Cleanup(func() { coreshaper.Replace(nil) })

	for _, tc := range []struct {
		name         string
		shaperPolicy string
		meta         *l2tp.AuthMetadata
		wantDown     uint64
		wantUp       uint64
		wantErr      bool
	}{
		{
			name:         "configured policy with nil metadata",
			shaperPolicy: "def-pol",
			wantDown:     20_000_000,
			wantUp:       4_000_000,
		},
		{
			name:         "RADIUS shaper policy overrides default",
			shaperPolicy: "def-pol",
			meta:         &l2tp.AuthMetadata{ShaperPolicy: "rad-pol"},
			wantDown:     50_000_000,
			wantUp:       10_000_000,
		},
		{
			name:         "one-sided WISPr borrows from configured policy",
			shaperPolicy: "def-pol",
			meta:         &l2tp.AuthMetadata{DownloadRate: 35_000_000},
			wantDown:     35_000_000,
			wantUp:       4_000_000,
		},
		{
			name:     "one-sided WISPr unconfigured leaves omitted unlimited",
			meta:     &l2tp.AuthMetadata{DownloadRate: 15_000_000},
			wantDown: 15_000_000,
			wantUp:   0,
		},
		{
			name:    "RateRefusal rejects forwarding",
			meta:    &l2tp.AuthMetadata{RateRefusal: "conflicting shaper attributes"},
			wantErr: true,
		},
		{
			name:    "non-policer RADIUS shaper policy rejects forwarding",
			meta:    &l2tp.AuthMetadata{ShaperPolicy: "bad-tbf"},
			wantErr: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bus := newRecordBus()
			ctrl := &rateMockController{t: t}
			sub, id := seedLocalRateSession(t, bus, 56, 20, ctrl)
			srv := sub.servers[56]
			srv.shaperPolicy = tc.shaperPolicy
			sess := subscriber.Session{ID: id}
			if tc.meta != nil {
				l2tp.StoreSessionMetadata(id, tc.meta)
				t.Cleanup(func() { l2tp.ClearSessionMetadata(id) })
			}
			ctrl.lastTx = nil
			err := sub.installLocalRateForSession(srv, srv.sessions.Lookup(20), &sess)
			if tc.wantErr {
				if err == nil {
					t.Fatal("expected installLocalRate error")
				}
				return
			}
			if err != nil {
				t.Fatalf("installLocalRate: %v", err)
			}
			if sess.DownloadRate != tc.wantDown || sess.UploadRate != tc.wantUp {
				t.Fatalf("session rates = %d/%d, want %d/%d", sess.DownloadRate, sess.UploadRate, tc.wantDown, tc.wantUp)
			}
		})
	}
}
