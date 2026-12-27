// Design: docs/architecture/api/process-protocol.md -- optional network-instance wire contract and DirectBridge zero-alloc
// Related: network_instance.go -- checkWireNetworkInstance and ValidateNetworkInstance

package rpc

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/selector"
)

type wireInstanceCarrier struct {
	name     string
	key      string
	baseJSON string
	decode   func(data []byte) (instance string, reencoded []byte, err error)
}

func makeCarrier[T any](name, key, baseJSON string, get func(*T) string) wireInstanceCarrier {
	return wireInstanceCarrier{
		name:     name,
		key:      key,
		baseJSON: baseJSON,
		decode: func(data []byte) (string, []byte, error) {
			var v T
			if err := json.Unmarshal(data, &v); err != nil {
				return "", nil, err
			}
			encoded, err := json.Marshal(&v)
			if err != nil {
				return "", nil, err
			}
			return get(&v), encoded, nil
		},
	}
}

func withJSONField(t *testing.T, baseJSON, key, rawValue string) []byte {
	t.Helper()
	trimmed := strings.TrimSpace(baseJSON)
	require.True(t, strings.HasPrefix(trimmed, "{") && strings.HasSuffix(trimmed, "}"), "base JSON must be object: %s", baseJSON)
	inner := strings.TrimSpace(trimmed[1 : len(trimmed)-1])
	if inner == "" {
		return []byte(`{"` + key + `":` + rawValue + `}`)
	}
	return []byte(`{"` + key + `":` + rawValue + `,` + inner + `}`)
}

// VALIDATES: AC-3 — all 22 BGP plugin RPC/callback carriers (plus StoredRoute
// and echoed outputs) decode absent network-instance as default (""), normalize
// "default" to "", preserve valid 1..15 byte labels, omit the field for default
// on encode, and refuse explicit "", null, non-string, >15-byte, or invalid
// labels with an operator error.
// PREVENTS: silent acceptance of explicit empty/null network-instance or
// unbounded/invalid VRF labels on any wire carrier.
func TestRPCNetworkInstanceWireCodecAndRejectEmpty(t *testing.T) {
	t.Parallel()

	const (
		baseSourcePolicyIdentity = `{"peer":"192.0.2.2","peer-owner":1,"session-generation":2,"policy-epoch":3,"receive-frontier":0,"template-generation":0}`
		baseAdmissionSnapshot    = `{"protocol":"static","bgp-class":0,"source-instance":0,"table":254,"source-metric":0,"distance-override":0,"has-distance-override":false,"next-hop":"","origin-asn":0,"tag":0,"metric":0,"has-metric":false,"rule-generation":0,"peer-scope":1,"peer":""}`
	)

	carriers := []wireInstanceCarrier{
		// Engine RPCs (1..14)
		makeCarrier("CapabilityDecl", networkInstanceJSONKey, `{"code":1}`, func(v *CapabilityDecl) string { return v.NetworkInstance }),
		makeCarrier("UpdateRouteInput", networkInstanceJSONKey, `{"peer-selector":"192.0.2.2","command":"announce route 203.0.113.0/24","source-policy-epoch":0}`, func(v *UpdateRouteInput) string { return v.NetworkInstance }),
		makeCarrier("ForwardCachedInput", networkInstanceJSONKey, `{"ids":[1],"destinations":["192.0.2.2"]}`, func(v *ForwardCachedInput) string { return v.NetworkInstance }),
		makeCarrier("ReleaseCachedInput", networkInstanceJSONKey, `{"ids":[1]}`, func(v *ReleaseCachedInput) string { return v.NetworkInstance }),
		makeCarrier("RelayStoredRouteInput", networkInstanceJSONKey, `{"destination":"192.0.2.2","routes":[]}`, func(v *RelayStoredRouteInput) string { return v.NetworkInstance }),
		makeCarrier("StoredRoute", sourceNetworkInstanceJSONKey, `{"source-peer":"192.0.2.2","source-owner":"0","source-receipt":"0","source-connection-id":"0","family":"ipv4/unicast","attr-hex":"","next-hop-hex":"","nlri-hex":"","source-policy-epoch":0}`, func(v *StoredRoute) string { return v.SourceNetworkInstance }),
		makeCarrier("SelectRoutesInput", networkInstanceJSONKey, `{"destination":"192.0.2.2","destination-session":1,"routes":[]}`, func(v *SelectRoutesInput) string { return v.NetworkInstance }),
		makeCarrier("SelectRefreshInput", networkInstanceJSONKey, `{"destination":"192.0.2.2","peer-owner":1,"destination-session":2,"family":"ipv4/unicast","action":1,"deadline-ms":1000}`, func(v *SelectRefreshInput) string { return v.NetworkInstance }),
		makeCarrier("SelectRefreshOutput", networkInstanceJSONKey, `{"destination":"192.0.2.2","peer-owner":1,"destination-session":2,"family":"ipv4/unicast","action":1,"outcome":1}`, func(v *SelectRefreshOutput) string { return v.NetworkInstance }),
		makeCarrier("RouteMetricsInput", networkInstanceJSONKey, `{"table-id":254,"addresses":["192.0.2.2"]}`, func(v *RouteMetricsInput) string { return v.NetworkInstance }),
		makeCarrier("InjectWireRouteInput", networkInstanceJSONKey, `{"table-id":254,"protocol":"bmp","peer-key":"p1","update-body":"AAAAAA=="}`, func(v *InjectWireRouteInput) string { return v.NetworkInstance }),
		makeCarrier("ValidationDecision", networkInstanceJSONKey, `{"Accept":true,"PeerAddr":"192.0.2.2","peer-owner":"1","connection-id":"2","Family":"ipv4/unicast","Prefix":"203.0.113.0/24"}`, func(v *ValidationDecision) string { return v.NetworkInstance }),
		makeCarrier("EmitEventInput", networkInstanceJSONKey, `{"namespace":"bgp","event-type":"rpki","direction":"received","peer-address":"192.0.2.2","event":"{}"}`, func(v *EmitEventInput) string { return v.NetworkInstance }),
		makeCarrier("DispatchCommandInput", networkInstanceJSONKey, `{"command":"show bgp"}`, func(v *DispatchCommandInput) string { return v.NetworkInstance }),
		makeCarrier("DispatchCommandArgsInput", networkInstanceJSONKey, `{"command":"show bgp","args":["summary"]}`, func(v *DispatchCommandArgsInput) string { return v.NetworkInstance }),
		makeCarrier("ReportIssueInput", networkInstanceJSONKey, `{"action":"raise","severity":"warning","code":"doctor-test","subject":"peer 192.0.2.2","message":"msg"}`, func(v *ReportIssueInput) string { return v.NetworkInstance }),
		// Callbacks (15..22)
		makeCarrier("FilterUpdateInput", networkInstanceJSONKey, `{"filter":"f1","direction":"import","peer":"192.0.2.2","peer-as":65001}`, func(v *FilterUpdateInput) string { return v.NetworkInstance }),
		makeCarrier("ValidateOpenInput", networkInstanceJSONKey, `{"provisional":false,"peer":"p1","local":{"asn":65001,"router-id":"192.0.2.1","hold-time":90},"remote":{"asn":65002,"router-id":"192.0.2.2","hold-time":90}}`, func(v *ValidateOpenInput) string { return v.NetworkInstance }),
		makeCarrier("PeerReadyInput", networkInstanceJSONKey, `{"peer":"p1","address":"192.0.2.2","filters":["f1"]}`, func(v *PeerReadyInput) string { return v.NetworkInstance }),
		makeCarrier("SourcePolicyIdentity", networkInstanceJSONKey, baseSourcePolicyIdentity, func(v *SourcePolicyIdentity) string { return v.NetworkInstance }),
		makeCarrier("OriginIntakeInput", networkInstanceJSONKey, `{"operation":1,"destination":"192.0.2.2","peer-owner":1,"origin-receipt":2,"deadline-ms":1000,"producer":{"kind":2},"source":{"kind":1,"instance":0,"metric":0,"distance":0,"has-distance":false},"route":{"family":"ipv4/unicast","key-nlri":"GMAcAA==","source-path-id":0,"source-add-path":false,"attributes":null,"attributes-explicit":false,"source-context":0,"as-path-known":false,"as-path-asn4":false,"next-hop-policy":0,"origin-as":0}}`, func(v *OriginIntakeInput) string { return v.NetworkInstance }),
		makeCarrier("CurrentSelectionInput", networkInstanceJSONKey, `{"destination":"192.0.2.2","destination-session":1,"deadline-ms":1000,"keys":[{"family":"ipv4/unicast","key-nlri":"GMAcAA==","revision":1}]}`, func(v *CurrentSelectionInput) string { return v.NetworkInstance }),
		makeCarrier("CurrentSelectionOutput", networkInstanceJSONKey, `{"destination":"192.0.2.2","destination-session":1,"cut":1,"results":[]}`, func(v *CurrentSelectionOutput) string { return v.NetworkInstance }),
		makeCarrier("CurrentExportOfferInput", networkInstanceJSONKey, `{"destination":"192.0.2.2","destination-owner":1,"destination-session":2,"tx-id":3,"cut":4,"family":"ipv4/unicast","key-nlri":"GMAcAA==","stale-level":0,"deadline-ms":1000}`, func(v *CurrentExportOfferInput) string { return v.NetworkInstance }),
		makeCarrier("CurrentExportOfferOutput", networkInstanceJSONKey, `{"destination":"192.0.2.2","destination-owner":1,"destination-session":2,"tx-id":3,"cut":4,"family":"ipv4/unicast","key-nlri":"GMAcAA==","status":"absent","revision":0}`, func(v *CurrentExportOfferOutput) string { return v.NetworkInstance }),
		makeCarrier("OriginAdmissionLookupInput", networkInstanceJSONKey, `{"admission-id":1,"family":"ipv4/unicast","prefix":"203.0.113.0/24","destination":"192.0.2.2","peer-owner":1,"operation":1,"deadline-ms":1000}`, func(v *OriginAdmissionLookupInput) string { return v.NetworkInstance }),
		makeCarrier("OriginAdmissionLookupOutput", networkInstanceJSONKey, `{"admission-id":1,"family":"ipv4/unicast","prefix":"203.0.113.0/24","destination":"192.0.2.2","peer-owner":1,"operation":1,"state":1,"snapshot":`+baseAdmissionSnapshot+`}`, func(v *OriginAdmissionLookupOutput) string { return v.NetworkInstance }),
	}

	valid15 := strings.Repeat("a", NetworkInstanceLabelMax)
	invalid16 := strings.Repeat("a", NetworkInstanceLabelMax+1)

	for _, carrier := range carriers {
		t.Run(carrier.name, func(t *testing.T) {
			t.Parallel()

			// Absent key decodes to "" and re-encodes without the key.
			got, encoded, err := carrier.decode([]byte(carrier.baseJSON))
			require.NoError(t, err)
			assert.Empty(t, got)
			assert.NotContains(t, string(encoded), `"`+carrier.key+`"`)

			// Named VRF "red" round-trips cleanly.
			got, encoded, err = carrier.decode(withJSONField(t, carrier.baseJSON, carrier.key, `"red"`))
			require.NoError(t, err)
			assert.Equal(t, "red", got)
			assert.Contains(t, string(encoded), `"`+carrier.key+`":"red"`)

			// Explicit "default" is accepted on wire and normalized to "".
			got, encoded, err = carrier.decode(withJSONField(t, carrier.baseJSON, carrier.key, `"default"`))
			require.NoError(t, err)
			assert.Empty(t, got)
			assert.NotContains(t, string(encoded), `"`+carrier.key+`"`)

			// Boundary: 15-byte valid label accepted, plus valid punctuation/case.
			for _, okLabel := range []string{valid15, "_vrf-1.A"} {
				got, _, err = carrier.decode(withJSONField(t, carrier.baseJSON, carrier.key, `"`+okLabel+`"`))
				require.NoError(t, err, "label %q", okLabel)
				assert.Equal(t, okLabel, got)
			}

			// Explicit empty, null, and non-string refused with operator error.
			for _, badRaw := range []string{`""`, `null`, `123`, `true`, `{}`, `[]`} {
				_, _, err = carrier.decode(withJSONField(t, carrier.baseJSON, carrier.key, badRaw))
				require.Error(t, err, "raw %s must be refused", badRaw)
				var opErr *opererr.Error
				require.ErrorAs(t, err, &opErr, "raw %s must return *opererr.Error", badRaw)
				assert.Contains(t, err.Error(), "must not be empty; omit the field for the default network instance")
			}

			// Boundary: 16-byte label and invalid syntax refused with operator error.
			for _, badLabel := range []string{invalid16, "-red", ".red", "red/1", "red blue", "a..b"} {
				_, _, err = carrier.decode(withJSONField(t, carrier.baseJSON, carrier.key, `"`+badLabel+`"`))
				require.Error(t, err, "label %q must be refused", badLabel)
				var opErr *opererr.Error
				require.ErrorAs(t, err, &opErr, "label %q must return *opererr.Error", badLabel)
			}
		})
	}

	t.Run("UnicodeEscapedEmptyKeyRefused", func(t *testing.T) {
		t.Parallel()
		var input UpdateRouteInput
		err := json.Unmarshal([]byte(`{"\u006eetwork-instance":"","peer-selector":"192.0.2.2","command":"announce route 203.0.113.0/24"}`), &input)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "network-instance must not be empty; omit the field for the default network instance")
	})

	t.Run("FilterUpdateBatchFastAndSlowPaths", func(t *testing.T) {
		t.Parallel()
		var defBatch FilterUpdateBatchInput
		require.NoError(t, json.Unmarshal([]byte(`{"routes":[{"filter":"f","direction":"import","peer":"192.0.2.2","peer-as":65001}]}`), &defBatch))
		require.Len(t, defBatch.Routes, 1)
		assert.Empty(t, defBatch.Routes[0].NetworkInstance)

		var vrfBatch FilterUpdateBatchInput
		require.NoError(t, json.Unmarshal([]byte(`{"routes":[{"network-instance":"red","filter":"f","direction":"import","peer":"192.0.2.2","peer-as":65001}]}`), &vrfBatch))
		require.Len(t, vrfBatch.Routes, 1)
		assert.Equal(t, "red", vrfBatch.Routes[0].NetworkInstance)

		var badCaseBatch FilterUpdateBatchInput
		err := json.Unmarshal([]byte(`{"routes":[{"Network-Instance":"","filter":"f","direction":"import","peer":"192.0.2.2","peer-as":65001}]}`), &badCaseBatch)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "network-instance must not be empty")
	})

	t.Run("BatchValidateInputRefusesEmptyDecisionInstance", func(t *testing.T) {
		t.Parallel()
		var batch BatchValidateInput
		err := json.Unmarshal([]byte(`{"decisions":[{"network-instance":"","Accept":true,"PeerAddr":"192.0.2.2","peer-owner":"1","connection-id":"2"}]}`), &batch)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "network-instance must not be empty")
	})

	t.Run("FilterRouteAccessorsAndInputPreserveNetworkInstance", func(t *testing.T) {
		t.Parallel()
		header := FilterUpdateInput{NetworkInstance: "red", Filter: "f1", Direction: "import", Peer: "192.0.2.2", PeerAS: 65001}
		inRoute := InputFilterRoute(&header)
		assert.Equal(t, "red", inRoute.NetworkInstance())

		viewRoute := ViewFilterRoute(&header, &slotView{fields: []byte(`{"med":5}`)})
		assert.Equal(t, "red", viewRoute.NetworkInstance())
		converted, err := viewRoute.Input()
		require.NoError(t, err)
		assert.Equal(t, "red", converted.NetworkInstance)
	})
}

// VALIDATES: AC-1 & AC-2 — PutStructuredEvent resets NetworkInstance to ""
// before returning the struct to sync.Pool, and default-instance events keep
// reflect.Value.IsZero() == true on NetworkInstance.
// PREVENTS: cross-VRF NetworkInstance leakage across pooled StructuredEvent reuse.
func TestStructuredEventPoolResetsNetworkInstance(t *testing.T) {
	ev := GetStructuredEvent()
	ev.NetworkInstance = "red"
	ev.PeerAddress = "192.0.2.2"
	PutStructuredEvent(ev)

	assert.Empty(t, ev.NetworkInstance, "PutStructuredEvent must reset NetworkInstance before pool return")
	field := reflect.ValueOf(ev).Elem().FieldByName("NetworkInstance")
	require.True(t, field.IsValid())
	assert.True(t, field.IsZero(), "default StructuredEvent.NetworkInstance must satisfy IsZero()")
}

// VALIDATES: AC-3 — all 6 flat-argument DirectBridge slots carry
// networkInstance cleanly, reject invalid labels, and fail closed when a legacy
// non-VRF handler receives a non-empty networkInstance.
// PREVENTS: silent dropping of networkInstance on legacy bridge test doubles.
func TestDirectBridgeFlatSlotsNetworkInstance(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	sel := selector.All()

	t.Run("VRFHandlersReceiveInstance", func(t *testing.T) {
		t.Parallel()
		b := NewDirectBridge()
		var gotCmd, gotCmdArgs, gotUpdate, gotEmit, gotRelease, gotInject string
		b.SetDispatchCommandInstance(func(_ context.Context, inst, _ string) (*DispatchCommandOutput, error) {
			gotCmd = inst
			return &DispatchCommandOutput{Status: StatusDone}, nil
		})
		b.SetDispatchCommandArgsInstance(func(_ context.Context, inst, _ string, _ []string, _ string) (*DispatchCommandOutput, error) {
			gotCmdArgs = inst
			return &DispatchCommandOutput{Status: StatusDone}, nil
		})
		b.SetUpdateRouteSelInstance(func(_ context.Context, inst string, _ *selector.Selector, _ string, _ map[string]any, _ uint64) (*UpdateRouteOutput, error) {
			gotUpdate = inst
			return &UpdateRouteOutput{Announced: 1}, nil
		})
		b.SetEmitEventInstance(func(inst, _, _, _, _, _ string) (int, error) {
			gotEmit = inst
			return 1, nil
		})
		b.SetReleaseCachedInstance(func(_ context.Context, inst string, _ []uint64) error {
			gotRelease = inst
			return nil
		})
		b.SetInjectWireRouteInstance(func(inst string, _ uint32, _, _ string, _ []byte) error {
			gotInject = inst
			return nil
		})
		b.SetReady()

		_, err := b.DispatchCommandInInstance(ctx, "red", "show bgp")
		require.NoError(t, err)
		_, err = b.DispatchCommandArgsInInstance(ctx, "red", "show bgp", nil, "")
		require.NoError(t, err)
		_, err = b.UpdateRouteSelResultInInstance(ctx, "red", sel, "announce route 203.0.113.0/24", nil, 0)
		require.NoError(t, err)
		_, err = b.EmitEventInInstance("red", "bgp", "rpki", "received", "192.0.2.2", "{}")
		require.NoError(t, err)
		err = b.ReleaseCachedInInstance(ctx, "red", []uint64{1})
		require.NoError(t, err)
		err = b.InjectWireRouteInInstance("red", 1001, "bmp", "p1", []byte{0, 0, 0, 0})
		require.NoError(t, err)

		assert.Equal(t, "red", gotCmd)
		assert.Equal(t, "red", gotCmdArgs)
		assert.Equal(t, "red", gotUpdate)
		assert.Equal(t, "red", gotEmit)
		assert.Equal(t, "red", gotRelease)
		assert.Equal(t, "red", gotInject)

		// Invalid label refused before reaching handler.
		bad := strings.Repeat("z", NetworkInstanceLabelMax+1)
		_, err = b.DispatchCommandInInstance(ctx, bad, "show bgp")
		require.Error(t, err)
		_, err = b.UpdateRouteSelResultInInstance(ctx, bad, sel, "cmd", nil, 0)
		require.Error(t, err)
		_, err = b.EmitEventInInstance(bad, "bgp", "rpki", "received", "192.0.2.2", "{}")
		require.Error(t, err)
		err = b.ReleaseCachedInInstance(ctx, bad, []uint64{1})
		require.Error(t, err)
		err = b.InjectWireRouteInInstance(bad, 1001, "bmp", "p1", []byte{0, 0, 0, 0})
		require.Error(t, err)
	})

	t.Run("LegacyHandlersRefuseNamedVRF", func(t *testing.T) {
		t.Parallel()
		b := NewDirectBridge()
		b.SetDispatchCommand(func(_ context.Context, _ string) (*DispatchCommandOutput, error) {
			return &DispatchCommandOutput{Status: StatusDone}, nil
		})
		b.SetDispatchCommandArgs(func(_ context.Context, _ string, _ []string, _ string) (*DispatchCommandOutput, error) {
			return &DispatchCommandOutput{Status: StatusDone}, nil
		})
		b.SetUpdateRouteSelResult(func(_ context.Context, _ *selector.Selector, _ string, _ map[string]any, _ uint64) (*UpdateRouteOutput, error) {
			return &UpdateRouteOutput{Announced: 1}, nil
		})
		b.SetEmitEvent(func(_, _, _, _, _ string) (int, error) { return 1, nil })
		b.SetReleaseCached(func(_ context.Context, _ []uint64) error { return nil })
		b.SetInjectWireRoute(func(_ uint32, _, _ string, _ []byte) error { return nil })
		b.SetReady()

		_, err := b.DispatchCommandInInstance(ctx, "red", "show bgp")
		require.Error(t, err)
		_, err = b.DispatchCommandArgsInInstance(ctx, "red", "show bgp", nil, "")
		require.Error(t, err)
		_, err = b.UpdateRouteSelResultInInstance(ctx, "red", sel, "cmd", nil, 0)
		require.Error(t, err)
		_, err = b.EmitEventInInstance("red", "bgp", "rpki", "received", "192.0.2.2", "{}")
		require.Error(t, err)
		err = b.ReleaseCachedInInstance(ctx, "red", []uint64{1})
		require.Error(t, err)
		err = b.InjectWireRouteInInstance("red", 1001, "bmp", "p1", []byte{0, 0, 0, 0})
		require.Error(t, err)
	})
}

// VALIDATES: AC-2 — DirectBridge hot paths (StructuredEvent pool, FilterSlot,
// ForwardCached, SelectRoutes, UpdateRouteSel) add zero heap allocations for
// both default ("") and named VRF ("red").
// PREVENTS: per-call or per-event heap allocation regression from VRF fields.
func BenchmarkDirectBridgeVRFZeroAlloc(b *testing.B) {
	instances := []struct {
		label string
		name  string
	}{
		{label: "default", name: ""},
		{label: "red", name: "red"},
	}

	for _, inst := range instances {
		b.Run("StructuredEventPool/"+inst.label, func(b *testing.B) {
			bridge := NewDirectBridge()
			var last string
			bridge.SetDeliverStructured(func(events []any) error {
				if se, ok := events[0].(*StructuredEvent); ok {
					last = se.NetworkInstance
				}
				return nil
			})
			bridge.SetReady()
			batch := make([]any, 1)

			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				se := GetStructuredEvent()
				se.NetworkInstance = inst.name
				se.PeerAddress = "192.0.2.2"
				batch[0] = se
				if err := bridge.DeliverStructured(batch); err != nil {
					b.Fatal(err)
				}
				PutStructuredEvent(se)
			}
			_ = last
		})

		b.Run("FilterSlot/"+inst.label, func(b *testing.B) {
			bridge := NewDirectBridge()
			accept := &FilterUpdateOutput{Action: FilterAccept}
			var last string
			bridge.SetFilterSlot(func(route *FilterRoute) (*FilterUpdateOutput, error) {
				last = route.NetworkInstance()
				return accept, nil
			})
			bridge.SetReady()
			header := FilterUpdateInput{NetworkInstance: inst.name, Filter: "f1", Direction: "import", Peer: "192.0.2.2", PeerAS: 65001}
			view := &slotView{}

			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				route := ViewFilterRoute(&header, view)
				if _, err := bridge.CallFilterSlot(&route); err != nil {
					b.Fatal(err)
				}
			}
			_ = last
		})

		b.Run("ForwardCached/"+inst.label, func(b *testing.B) {
			bridge := NewDirectBridge()
			var last string
			bridge.SetForwardCached(func(_ context.Context, input ForwardCachedInput) (*CachedWriteOutput, error) {
				last = input.NetworkInstance
				return nil, nil //nolint:nilnil // unbound forward-cached returns nil receipt
			})
			bridge.SetReady()
			ctx := context.Background()
			input := ForwardCachedInput{
				NetworkInstance: inst.name,
				IDs:             []uint64{1},
				Destinations:    []string{"192.0.2.2"},
			}

			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				if err := bridge.ForwardCached(ctx, input); err != nil {
					b.Fatal(err)
				}
			}
			_ = last
		})

		b.Run("SelectRoutes/"+inst.label, func(b *testing.B) {
			bridge := NewDirectBridge()
			keyNLRI := []byte{24, 203, 0, 113}
			out := &SelectRoutesOutput{
				Results: []SelectedRouteResult{
					{Family: "ipv4/unicast", KeyNLRI: keyNLRI, Revision: 1, CurrentRevision: 1, Outcome: SelectedWritten},
				},
			}
			var last string
			bridge.SetSelectRoutes(func(_ context.Context, input SelectRoutesInput) (*SelectRoutesOutput, error) {
				last = input.NetworkInstance
				return out, nil
			})
			bridge.SetReady()
			ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(10*time.Second))
			defer cancel()
			input := SelectRoutesInput{
				NetworkInstance:    inst.name,
				Destination:        "192.0.2.2",
				DestinationSession: 1,
				DeadlineMS:         time.Now().Add(5 * time.Second).UnixMilli(),
				Routes: []SelectedRoute{
					{Kind: SelectedRouteReceived, Family: "ipv4/unicast", KeyNLRI: keyNLRI, Revision: 1},
				},
			}

			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				if _, err := bridge.SelectRoutes(ctx, input); err != nil {
					b.Fatal(err)
				}
			}
			_ = last
		})

		b.Run("UpdateRouteSel/"+inst.label, func(b *testing.B) {
			bridge := NewDirectBridge()
			out := &UpdateRouteOutput{Announced: 1}
			var last string
			bridge.SetUpdateRouteSelInstance(func(_ context.Context, networkInstance string, _ *selector.Selector, _ string, _ map[string]any, _ uint64) (*UpdateRouteOutput, error) {
				last = networkInstance
				return out, nil
			})
			bridge.SetReady()
			ctx := context.Background()
			sel := selector.All()

			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				if _, err := bridge.UpdateRouteSelResultInInstance(ctx, inst.name, sel, "announce route 203.0.113.0/24", nil, 0); err != nil {
					b.Fatal(err)
				}
			}
			_ = last
		})
	}
}
