// Design: docs/architecture/l2tp/subscriber-session-model.md -- dynamic CoA rate-owner dispatch
// Related: coa_transaction.go -- confirmCoA and rateOwnerCommand
// Related: register.go -- authRadiusSends declares request pppoe rate

package l2tpauthradius

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	"github.com/ze-software/ze/internal/component/radius"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

type coaTestRateTx struct {
	owner      *coaTestLocalRateOwner
	rates      subscriber.Rates
	applied    bool
	committed  bool
	rolledBack bool
}

func (tx *coaTestRateTx) Apply(context.Context) error {
	tx.owner.mu.Lock()
	defer tx.owner.mu.Unlock()
	tx.applied = true
	return nil
}

func (tx *coaTestRateTx) Commit() error {
	tx.owner.mu.Lock()
	defer tx.owner.mu.Unlock()
	tx.committed = true
	return nil
}

func (tx *coaTestRateTx) Rollback(context.Context) error {
	tx.owner.mu.Lock()
	defer tx.owner.mu.Unlock()
	tx.rolledBack = true
	return nil
}

type coaTestLocalRateOwner struct {
	mu           sync.Mutex
	subscriberID string
	policy       subscriber.LocalRatePolicy
	priorUpload  uint64
	lastTx       *coaTestRateTx
	ops          []string
	tokens       map[string]*coaTestRateTx
}

func newCoATestLocalRateOwner(t *testing.T, subscriberID string, priorUpload uint64) *coaTestLocalRateOwner {
	t.Helper()
	owner := &coaTestLocalRateOwner{
		subscriberID: subscriberID,
		priorUpload:  priorUpload,
		tokens:       make(map[string]*coaTestRateTx),
	}
	cmd, err := subscriber.NewRateOwnerCommand("request pppoe rate")
	if err != nil {
		t.Fatal(err)
	}
	policy, err := subscriber.NewLocalRatePolicy(cmd, owner)
	if err != nil {
		t.Fatal(err)
	}
	owner.policy = policy
	return owner
}

func (o *coaTestLocalRateOwner) Prepare(_ context.Context, rates subscriber.Rates) (subscriber.RateTransaction, error) {
	tx := &coaTestRateTx{owner: o, rates: rates}
	o.lastTx = tx
	return tx, nil
}

func (o *coaTestLocalRateOwner) handle(ctx context.Context, args []string) (string, json.RawMessage, error) {
	if len(args) != 2 || args[0] != "transaction" {
		return rpc.StatusError, nil, errors.New("expected transaction <json>")
	}
	var req coaOwnerRequest
	if err := json.Unmarshal([]byte(args[1]), &req); err != nil {
		return rpc.StatusError, nil, err
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	o.ops = append(o.ops, req.Operation)

	switch req.Operation {
	case "prepare":
		if req.SubscriberID != o.subscriberID {
			return rpc.StatusError, nil, errors.New("unknown subscriber")
		}
		upload := req.UploadRate
		if upload == 0 {
			upload = o.priorUpload
		}
		rates, err := subscriber.NewRates(req.DownloadRate, upload)
		if err != nil {
			return rpc.StatusError, nil, err
		}
		rawTx, err := o.policy.Prepare(ctx, rates)
		if err != nil {
			return rpc.StatusError, nil, err
		}
		tx, ok := rawTx.(*coaTestRateTx)
		if !ok {
			return rpc.StatusError, nil, errors.New("unexpected transaction type")
		}
		tok := rand.Text()
		o.tokens[tok] = tx
		data, err := json.Marshal(map[string]string{"token": tok})
		return rpc.StatusDone, data, err
	case "apply":
		tx, ok := o.tokens[req.Token]
		if !ok {
			return rpc.StatusError, nil, errors.New("unknown token")
		}
		o.mu.Unlock()
		err := tx.Apply(ctx)
		o.mu.Lock()
		if err != nil {
			return rpc.StatusError, nil, err
		}
		data, err := json.Marshal(map[string]string{"token": req.Token})
		return rpc.StatusDone, data, err
	case "commit":
		tx, ok := o.tokens[req.Token]
		if !ok {
			return rpc.StatusError, nil, errors.New("unknown token")
		}
		o.mu.Unlock()
		err := tx.Commit()
		o.mu.Lock()
		if err != nil {
			return rpc.StatusError, nil, err
		}
		if regSess, found := subscriber.DefaultRegistry.Get(o.subscriberID); found {
			regSess.DownloadRate = tx.rates.Download()
			regSess.UploadRate = tx.rates.Upload()
			subscriber.DefaultRegistry.Add(&regSess)
		}
		data, err := json.Marshal(map[string]string{"token": req.Token})
		return rpc.StatusDone, data, err
	case "rollback":
		tx, ok := o.tokens[req.Token]
		if !ok {
			return rpc.StatusError, nil, errors.New("unknown token")
		}
		o.mu.Unlock()
		err := tx.Rollback(ctx)
		o.mu.Lock()
		if err != nil {
			return rpc.StatusError, nil, err
		}
		data, err := json.Marshal(map[string]string{"token": req.Token})
		return rpc.StatusDone, data, err
	default:
		return rpc.StatusError, nil, errors.New("unknown operation")
	}
}

func TestCoARoutesByDeclaredRateOwner(t *testing.T) {
	t.Run("routes VPP PPPoE session through declared request pppoe rate", func(t *testing.T) {
		session := &subscriber.Session{
			ID:              subscriber.SessionID(subscriber.AccessPPPoE, 4, 10),
			AccessType:      subscriber.AccessPPPoE,
			State:           subscriber.StateActive,
			Username:        "carol",
			PPPoESID:        10,
			AccessIfIndex:   4,
			AccessInterface: "eth4",
			DownloadRate:    10_000_000,
			UploadRate:      5_000_000,
			RateOwner:       "request pppoe rate",
		}
		subscriber.DefaultRegistry.Add(session)
		t.Cleanup(func() { subscriber.DefaultRegistry.Remove(session.ID) })
		if !subscriber.DefaultRegistry.SetAcctSessionID(session.ID, "4-10-1") {
			t.Fatal("fixture subscriber left the registry")
		}

		localOwner := newCoATestLocalRateOwner(t, session.ID, session.UploadRate)
		var shaperCalls int
		bus := &recordingBus{}
		secret := []byte("test-coa-rate-owner-pppoe")
		cl, err := newCoAListener(coaListenerConfig{
			AllowedSources: coaLoopbackSources(),
			DefaultSecret:  secret,
			Bus:            bus,
			Dispatch: func(ctx context.Context, command string, args []string, _ string) (string, json.RawMessage, error) {
				switch command {
				case "request l2tp shaper rate":
					shaperCalls++
					return rpc.StatusError, nil, errors.New("shaper must not handle request pppoe rate sessions")
				case "request pppoe rate":
					return localOwner.handle(ctx, args)
				default:
					return rpc.StatusError, nil, errors.New("unexpected command: " + command)
				}
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = cl.Close() })

		resp := sendAppliedCoA(t, cl.conn.LocalAddr().String(), radius.CodeCoARequest, secret, []radius.Attr{
			{Type: radius.AttrAcctSessionID, Value: radius.AttrString("4-10-1")},
			{Type: radius.AttrFilterID, Value: radius.AttrString("25mbit")},
		})
		if resp.Code != radius.CodeCoAACK {
			t.Fatalf("CoA response code = %d, want CoA-ACK", resp.Code)
		}
		if shaperCalls != 0 {
			t.Fatalf("l2tp shaper received %d calls, want 0", shaperCalls)
		}
		localOwner.mu.Lock()
		ops := slices.Clone(localOwner.ops)
		tx := localOwner.lastTx
		localOwner.mu.Unlock()
		if !slices.Equal(ops, []string{"prepare", "apply", "commit"}) {
			t.Fatalf("pppoe rate ops = %v, want [prepare apply commit]", ops)
		}
		if tx == nil || !tx.applied || !tx.committed || tx.rolledBack {
			t.Fatalf("unexpected tx state: %+v", tx)
		}
		if tx.rates.Download() != 25_000_000 || tx.rates.Upload() != 25_000_000 {
			t.Fatalf("committed rates = %d/%d, want 25000000/25000000", tx.rates.Download(), tx.rates.Upload())
		}
		regSess, ok := subscriber.DefaultRegistry.Get(session.ID)
		if !ok || regSess.DownloadRate != 25_000_000 || regSess.UploadRate != 25_000_000 {
			t.Fatalf("registry rates = %+v, want 25000000/25000000", regSess)
		}
		if evs := bus.recorded(); len(evs) != 1 {
			t.Fatalf("recorded events = %d, want 1", len(evs))
		}
	})

	t.Run("mixed PPPoE rate and failing CoS rolls back PPPoE policer before NAK", func(t *testing.T) {
		baseDispatch := coaFixtureDispatch(t)
		value, loaded := coaFixtureOwnersByTest.Load(t)
		if !loaded {
			t.Fatal("registered authorization owners did not start")
		}
		owners, ok := value.(*coaFixtureOwners)
		if !ok {
			t.Fatalf("registered authorization owners are %T, want *coaFixtureOwners", value)
		}
		session := &subscriber.Session{
			ID:              subscriber.SessionID(subscriber.AccessPPPoE, 4, 11),
			AccessType:      subscriber.AccessPPPoE,
			State:           subscriber.StateActive,
			Username:        "carol",
			PPPoESID:        11,
			AccessIfIndex:   4,
			AccessInterface: "eth-coa.20",
			DownloadRate:    10_000_000,
			UploadRate:      5_000_000,
			RateOwner:       "request pppoe rate",
		}
		subscriber.DefaultRegistry.Add(session)
		t.Cleanup(func() { subscriber.DefaultRegistry.Remove(session.ID) })
		if !subscriber.DefaultRegistry.SetAcctSessionID(session.ID, "4-11-1") {
			t.Fatal("fixture subscriber left the registry")
		}

		localOwner := newCoATestLocalRateOwner(t, session.ID, session.UploadRate)
		var shaperCalls int
		owners.mapsBackend.mu.Lock()
		owners.mapsBackend.failWrites = 1
		owners.mapsBackend.mu.Unlock()

		bus := &recordingBus{}
		secret := []byte("test-coa-rate-owner-mixed-rollback")
		cl, err := newCoAListener(coaListenerConfig{
			AllowedSources: coaLoopbackSources(),
			DefaultSecret:  secret,
			Bus:            bus,
			Dispatch: func(ctx context.Context, command string, args []string, peer string) (string, json.RawMessage, error) {
				switch command {
				case "request l2tp shaper rate":
					shaperCalls++
					return rpc.StatusError, nil, errors.New("shaper must not handle request pppoe rate sessions")
				case "request pppoe rate":
					return localOwner.handle(ctx, args)
				default:
					return baseDispatch(ctx, command, args, peer)
				}
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = cl.Close() })

		resp := sendAppliedCoA(t, cl.conn.LocalAddr().String(), radius.CodeCoARequest, secret, []radius.Attr{
			{Type: radius.AttrAcctSessionID, Value: radius.AttrString("4-11-1")},
			{Type: radius.AttrFilterID, Value: radius.AttrString("rate:20mbit/8mbit")},
			{Type: radius.AttrFilterID, Value: radius.AttrString("cos:gold")},
		})
		wantNAK(t, resp, radius.CodeCoANAK, radius.ErrorCauseResourcesUnavailable)
		if shaperCalls != 0 {
			t.Fatalf("l2tp shaper received %d calls, want 0", shaperCalls)
		}
		localOwner.mu.Lock()
		ops := slices.Clone(localOwner.ops)
		tx := localOwner.lastTx
		localOwner.mu.Unlock()
		if !slices.Equal(ops, []string{"prepare", "apply", "rollback"}) {
			t.Fatalf("pppoe rate ops = %v, want [prepare apply rollback]", ops)
		}
		if tx == nil || !tx.applied || tx.committed || !tx.rolledBack {
			t.Fatalf("unexpected rollback tx state: %+v", tx)
		}
		link, err := owners.mapsBackend.GetLink("eth-coa.20")
		if err != nil {
			t.Fatal(err)
		}
		if !maps.Equal(link.IngressQoSMap, map[uint32]uint32{}) || !maps.Equal(link.EgressQoSMap, map[uint32]uint32{}) {
			t.Fatalf("NAK left changed VLAN maps: %+v", link)
		}
		regSess, _ := subscriber.DefaultRegistry.Get(session.ID)
		if regSess.DownloadRate != 10_000_000 || regSess.UploadRate != 5_000_000 {
			t.Fatalf("registry rates changed on NAK: %+v", regSess)
		}
		if evs := bus.recorded(); len(evs) != 0 {
			t.Fatalf("NAK emitted %d events, want 0", len(evs))
		}
	})

	t.Run("invalid declared RateOwner refuses before dispatch", func(t *testing.T) {
		for _, tc := range []struct {
			name      string
			rateOwner string
		}{
			{name: "non-request verb", rateOwner: "show pppoe"},
			{name: "config mutation verb", rateOwner: "delete l2tp shaper"},
			{name: "exceeds max length", rateOwner: "request " + strings.Repeat("a", 256)},
		} {
			t.Run(tc.name, func(t *testing.T) {
				session := &subscriber.Session{
					ID:              subscriber.SessionID(subscriber.AccessPPPoE, 4, 12),
					AccessType:      subscriber.AccessPPPoE,
					State:           subscriber.StateActive,
					Username:        "carol",
					PPPoESID:        12,
					AccessIfIndex:   4,
					AccessInterface: "eth4",
					RateOwner:       tc.rateOwner,
				}
				subscriber.DefaultRegistry.Add(session)
				t.Cleanup(func() { subscriber.DefaultRegistry.Remove(session.ID) })
				if !subscriber.DefaultRegistry.SetAcctSessionID(session.ID, "4-12-1") {
					t.Fatal("fixture subscriber left the registry")
				}

				var dispatchCalls int
				secret := []byte("test-coa-invalid-rate-owner")
				cl, err := newCoAListener(coaListenerConfig{
					AllowedSources: coaLoopbackSources(),
					DefaultSecret:  secret,
					Bus:            &recordingBus{},
					Dispatch: func(context.Context, string, []string, string) (string, json.RawMessage, error) {
						dispatchCalls++
						return rpc.StatusDone, json.RawMessage(`{"token":"unexpected"}`), nil
					},
				})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = cl.Close() })

				resp := sendAppliedCoA(t, cl.conn.LocalAddr().String(), radius.CodeCoARequest, secret, []radius.Attr{
					{Type: radius.AttrAcctSessionID, Value: radius.AttrString("4-12-1")},
					{Type: radius.AttrFilterID, Value: radius.AttrString("20mbit")},
				})
				wantNAK(t, resp, radius.CodeCoANAK, radius.ErrorCauseResourcesUnavailable)
				if dispatchCalls != 0 {
					t.Fatalf("invalid RateOwner %q dispatched %d times, want 0", tc.rateOwner, dispatchCalls)
				}
			})
		}
	})

	t.Run("default empty and explicit l2tp shaper owners route to l2tp shaper and registration authorizes request pppoe rate", func(t *testing.T) {
		for _, tc := range []struct {
			name      string
			rateOwner string
			sid       uint16
			acctID    string
		}{
			{name: "empty legacy rate owner", rateOwner: "", sid: 13, acctID: "4-13-1"},
			{name: "explicit l2tp shaper rate owner", rateOwner: defaultCoARateCommand, sid: 14, acctID: "4-14-1"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				session := &subscriber.Session{
					ID:            subscriber.SessionID(subscriber.AccessPPPoE, 4, tc.sid),
					AccessType:    subscriber.AccessPPPoE,
					State:         subscriber.StateActive,
					Username:      "carol",
					PPPoESID:      tc.sid,
					AccessIfIndex: 4,
					RateOwner:     tc.rateOwner,
				}
				subscriber.DefaultRegistry.Add(session)
				t.Cleanup(func() { subscriber.DefaultRegistry.Remove(session.ID) })
				if !subscriber.DefaultRegistry.SetAcctSessionID(session.ID, tc.acctID) {
					t.Fatal("fixture subscriber left the registry")
				}

				var (
					seenMu sync.Mutex
					seen   []string
				)
				secret := []byte("test-coa-default-rate-owner")
				cl, err := newCoAListener(coaListenerConfig{
					AllowedSources: coaLoopbackSources(),
					DefaultSecret:  secret,
					Bus:            &recordingBus{},
					Dispatch: func(_ context.Context, command string, _ []string, _ string) (string, json.RawMessage, error) {
						seenMu.Lock()
						seen = append(seen, command)
						seenMu.Unlock()
						return rpc.StatusDone, json.RawMessage(`{"token":"tok-1"}`), nil
					},
				})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = cl.Close() })

				resp := sendAppliedCoA(t, cl.conn.LocalAddr().String(), radius.CodeCoARequest, secret, []radius.Attr{
					{Type: radius.AttrAcctSessionID, Value: radius.AttrString(tc.acctID)},
					{Type: radius.AttrFilterID, Value: radius.AttrString("20mbit")},
				})
				if resp.Code != radius.CodeCoAACK {
					t.Fatalf("CoA response code = %d, want CoA-ACK", resp.Code)
				}
				seenMu.Lock()
				gotSeen := slices.Clone(seen)
				seenMu.Unlock()
				if !slices.Equal(gotSeen, []string{defaultCoARateCommand, defaultCoARateCommand, defaultCoARateCommand}) {
					t.Fatalf("dispatched commands = %v, want 3x %q", gotSeen, defaultCoARateCommand)
				}
			})
		}

		wantMsg := events.NamespaceCLI + ":request pppoe rate"
		var declared bool
		for _, send := range authRadiusSends() {
			if send.Message == wantMsg {
				declared = true
				break
			}
		}
		if !declared {
			t.Fatalf("authRadiusSends() missing %q: %+v", wantMsg, authRadiusSends())
		}
	})
}
