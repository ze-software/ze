// Design: docs/architecture/anomaly/anomaly-2-shape.md -- address-group allowlist resolution, JSON delivery, rollback, and scoped start
// Related: config.go -- parseShapeSections, resolveAllowlist, validateShapeTree
// Related: register.go -- runEngine, service block and scoped tree validator registration

package shape

import (
	"context"
	"encoding/json"
	"net"
	"net/netip"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	_ "github.com/ze-software/ze/internal/component/policy/yang"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/ze"
)

const (
	shapeTestTimeout       = 5 * time.Second
	shapeCallbackConfigure = "ze-plugin-callback:configure"
	shapeCallbackVerify    = "ze-plugin-callback:config-verify"
	shapeCallbackApply     = "ze-plugin-callback:config-apply"
	shapeCallbackRollback  = "ze-plugin-callback:config-rollback"
	shapeCallbackCommitted = "ze-plugin-callback:config-committed"
	shapeCallbackShareReg  = "ze-plugin-callback:share-registry"
	shapeEngineDeclareCap  = "ze-plugin-engine:declare-capabilities"
	shapeEngineReady       = "ze-plugin-engine:ready"
)

type nopShapeBus struct{}

var _ ze.EventBus = (*nopShapeBus)(nil)

func (*nopShapeBus) Emit(_, _ string, _ any) (int, error)      { return 0, nil }
func (*nopShapeBus) Subscribe(_, _ string, _ func(any)) func() { return func() {} }

type shapeHarness struct {
	t      *testing.T
	ctx    context.Context
	cancel context.CancelFunc
	mux    *rpc.MuxConn
	bridge *rpc.DirectBridge
	exitCh chan int
	wg     sync.WaitGroup
}

func startShapeEngine(t *testing.T, bootSections []rpc.ConfigSection) *shapeHarness {
	t.Helper()

	var bus ze.EventBus = &nopShapeBus{}
	prevBus := eventBusPtr.Swap(&bus)
	prevResp := loadGlobalResponder()
	setGlobalResponder(nil)
	origReg, origApply := registerTables, applyAll
	registerTables = func(string, []firewall.Table) error { return nil }
	applyAll = func() error { return nil }

	t.Cleanup(func() {
		eventBusPtr.Swap(prevBus)
		setGlobalResponder(prevResp)
		registerTables = origReg
		applyAll = origApply
	})

	ctx, cancel := context.WithTimeout(t.Context(), shapeTestTimeout)
	clientConn, hostConn := net.Pipe()
	mux := rpc.NewMuxConn(rpc.NewConn(hostConn, hostConn))
	bridge := rpc.NewDirectBridge()
	bridge.SetDispatchRPC(func(_ context.Context, _ string, _ json.RawMessage) (json.RawMessage, error) {
		return nil, nil //nolint:nilnil // successful RPC acknowledgement without payload
	})

	h := &shapeHarness{
		t:      t,
		ctx:    ctx,
		cancel: cancel,
		mux:    mux,
		bridge: bridge,
		exitCh: make(chan int, 1),
	}
	h.wg.Go(func() {
		h.exitCh <- runEngine(rpc.NewBridgedConn(clientConn, bridge))
	})
	t.Cleanup(func() {
		bridge.CloseCallbacks()
		_ = mux.Close()        //nolint:errcheck // test cleanup
		_ = clientConn.Close() //nolint:errcheck // test cleanup
		h.wg.Wait()
		cancel()
	})

	nextReq := func(want string) *rpc.Request {
		t.Helper()
		select {
		case req := <-mux.Requests():
			require.NotNil(t, req, "connection closed waiting for %s", want)
			require.Equal(t, want, req.Method)
			return req
		case <-ctx.Done():
			t.Fatalf("timed out waiting for %s: %v", want, ctx.Err())
			return nil
		}
	}

	regReq := nextReq(rpc.MethodDeclareRegistration)
	require.NoError(t, mux.SendResult(ctx, regReq.ID, &rpc.DeclareRegistrationOutput{
		ProtocolVersion: rpc.ProtocolVersion,
		PluginName:      Name,
	}))
	_, err := mux.CallRPC(ctx, shapeCallbackConfigure, rpc.ConfigureInput{Sections: bootSections})
	require.NoError(t, err)

	capReq := nextReq(shapeEngineDeclareCap)
	require.NoError(t, mux.SendOK(ctx, capReq.ID))
	_, err = mux.CallRPC(ctx, shapeCallbackShareReg, &rpc.ShareRegistryInput{})
	require.NoError(t, err)

	readyReq := nextReq(shapeEngineReady)
	require.NoError(t, mux.SendOK(ctx, readyReq.ID))
	_, err = bridge.SendCallback(ctx, rpc.MethodRuntimeReady, nil)
	require.NoError(t, err)
	return h
}

func (h *shapeHarness) verify(sections []rpc.ConfigSection) rpc.ConfigVerifyOutput {
	h.t.Helper()
	raw, err := json.Marshal(rpc.ConfigVerifyInput{Sections: sections})
	require.NoError(h.t, err)
	resp, err := h.bridge.SendCallback(h.ctx, shapeCallbackVerify, raw)
	require.NoError(h.t, err)
	var out rpc.ConfigVerifyOutput
	require.NoError(h.t, json.Unmarshal(resp, &out))
	return out
}

func (h *shapeHarness) apply() rpc.ConfigApplyOutput {
	h.t.Helper()
	raw, err := json.Marshal(rpc.ConfigApplyInput{})
	require.NoError(h.t, err)
	resp, err := h.bridge.SendCallback(h.ctx, shapeCallbackApply, raw)
	require.NoError(h.t, err)
	var out rpc.ConfigApplyOutput
	require.NoError(h.t, json.Unmarshal(resp, &out))
	return out
}

func (h *shapeHarness) rollback(txID string) {
	h.t.Helper()
	raw, err := json.Marshal(struct {
		TransactionID string `json:"transaction-id"`
	}{TransactionID: txID})
	require.NoError(h.t, err)
	_, err = h.bridge.SendCallback(h.ctx, shapeCallbackRollback, raw)
	require.NoError(h.t, err)
}

func (h *shapeHarness) committed(txID string) {
	h.t.Helper()
	raw, err := json.Marshal(struct {
		TransactionID string `json:"transaction-id"`
	}{TransactionID: txID})
	require.NoError(h.t, err)
	_, err = h.bridge.SendCallback(h.ctx, shapeCallbackCommitted, raw)
	require.NoError(h.t, err)
}

// VALIDATES: AC-1 -- allowlist [ @protected ] expands IPv4, IPv6, and bare host
// members, collapses exact duplicates, skips allowlisted sources in the
// responder, arms outside sources, and handles explicit none / @quarantine.
// PREVENTS: an allowlisted @group member being shaped, or explicit none acting
// as a wildcard.
func TestAllowlistGroup(t *testing.T) {
	sections := []sdk.ConfigSection{
		{
			Root: configRoot,
			Data: `{"anomaly":{"shape":{"mode":"armed","allowlist":["@protected","198.51.100.0/24","192.0.2.7"]}}}`,
		},
		{
			Root: policy.RootName,
			Data: `{"policy":{"address-group":{"protected":{"cidr":["198.51.100.0/24","2001:db8:5::/48"]}}}}`,
		},
	}
	cfg, present, err := parseShapeSections(sections)
	require.NoError(t, err)
	require.True(t, present)
	require.NotNil(t, cfg)
	assert.Equal(t, []netip.Prefix{
		netip.MustParsePrefix("198.51.100.0/24"),
		netip.MustParsePrefix("2001:db8:5::/48"),
		netip.MustParsePrefix("192.0.2.7/32"),
	}, cfg.Allowlist)

	tr := newTestResponder(t, cfg)
	tr.r.onDetected(det("198.51.100.9/32"))
	tr.r.onDetected(det("2001:db8:5::1/128"))
	tr.r.onDetected(det("192.0.2.7/32"))
	assert.Zero(t, tr.termCount(), "allowlisted group and host sources must install no firewall term")
	assert.Zero(t, tr.r.armedCount)

	tr.r.onDetected(det("203.0.113.5/32"))
	assert.Positive(t, tr.termCount(), "source outside the allowlist must still be armed")
	assert.Equal(t, 1, tr.r.armedCount)

	// Explicit none and a group holding cidr [ none ] protect nobody.
	for _, tc := range []struct {
		name     string
		sections []sdk.ConfigSection
	}{
		{
			name: "literal none",
			sections: []sdk.ConfigSection{{
				Root: configRoot,
				Data: `{"anomaly":{"shape":{"mode":"armed","allowlist":"none"}}}`,
			}},
		},
		{
			name: "group holding none",
			sections: []sdk.ConfigSection{
				{
					Root: configRoot,
					Data: `{"anomaly":{"shape":{"mode":"armed","allowlist":"@quarantine"}}}`,
				},
				{
					Root: policy.RootName,
					Data: `{"policy":{"address-group":{"quarantine":{"cidr":"none"}}}}`,
				},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfgNone, ok, parseErr := parseShapeSections(tc.sections)
			require.NoError(t, parseErr)
			require.True(t, ok)
			require.NotNil(t, cfgNone)
			assert.Nil(t, cfgNone.Allowlist)
			resp := newTestResponder(t, cfgNone)
			resp.r.onDetected(det("198.51.100.9/32"))
			assert.Equal(t, 1, resp.r.armedCount)
		})
	}
}

// VALIDATES: AC-2 -- malformed allowlist entries (literal, empty, non-string,
// or none beside another member) are refused with an operator error naming the
// leaf and value instead of being silently dropped.
// PREVENTS: a typo silently narrowing the responder's self-lockout allowlist.
func TestAllowlistRefusesNonPrefix(t *testing.T) {
	for _, tc := range []struct {
		name        string
		data        string
		wantContain []string
	}{
		{
			name:        "single malformed token",
			data:        `{"anomaly":{"shape":{"mode":"armed","allowlist":"not-a-prefix"}}}`,
			wantContain: []string{allowlistLeaf, "not-a-prefix"},
		},
		{
			name:        "malformed beside valid prefix",
			data:        `{"anomaly":{"shape":{"mode":"armed","allowlist":["not-a-prefix","10.0.0.0/8"]}}}`,
			wantContain: []string{allowlistLeaf, "not-a-prefix"},
		},
		{
			name:        "empty string member",
			data:        `{"anomaly":{"shape":{"mode":"armed","allowlist":""}}}`,
			wantContain: []string{allowlistLeaf},
		},
		{
			name:        "empty list",
			data:        `{"anomaly":{"shape":{"mode":"armed","allowlist":[]}}}`,
			wantContain: []string{allowlistLeaf, "empty list"},
		},
		{
			name:        "non-string element",
			data:        `{"anomaly":{"shape":{"mode":"armed","allowlist":[123]}}}`,
			wantContain: []string{allowlistLeaf},
		},
		{
			name:        "none beside another member",
			data:        `{"anomaly":{"shape":{"mode":"armed","allowlist":["none","10.0.0.0/8"]}}}`,
			wantContain: []string{allowlistLeaf, "none"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseConfig(tc.data)
			require.Error(t, err)
			var opErr *opererr.Error
			require.ErrorAs(t, err, &opErr)
			for _, want := range tc.wantContain {
				assert.Contains(t, err.Error(), want)
			}
		})
	}
}

// VALIDATES: AC-13 -- host bits set on an anomaly shape allowlist prefix are
// refused naming the leaf, reason, and network correction, while bare IPv4 and
// IPv6 host addresses normalize to /32 and /128.
// PREVENTS: silent host-bit masking hiding operator typos.
func TestHostBitsRefusedInServiceLeaves(t *testing.T) {
	for _, tc := range []struct {
		name    string
		member  string
		network string
	}{
		{"ipv4 host bits", "198.51.100.5/24", "198.51.100.0/24"},
		{"ipv6 host bits", "2001:db8::1/64", "2001:db8::/64"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseConfig(`{"anomaly":{"shape":{"allowlist":"` + tc.member + `"}}}`)
			require.Error(t, err)
			var opErr *opererr.Error
			require.ErrorAs(t, err, &opErr)
			assert.Contains(t, opErr.Problem(), allowlistLeaf)
			assert.Contains(t, opErr.Problem(), tc.member)
			assert.Contains(t, opErr.Why(), tc.network)
			assert.Contains(t, opErr.Fix(), tc.network)
		})
	}

	cfg, err := ParseConfig(`{"anomaly":{"shape":{"allowlist":["192.0.2.7","2001:db8::7"]}}}`)
	require.NoError(t, err)
	assert.Equal(t, []netip.Prefix{
		netip.MustParsePrefix("192.0.2.7/32"),
		netip.MustParsePrefix("2001:db8::7/128"),
	}, cfg.Allowlist)

	_, err = ParseConfig(`{"anomaly":{"shape":{"allowlist":"fe80::1%eth0"}}}`)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "zone")
}

// VALIDATES: AC-14 -- an empty standby group beside a real member is accepted
// and protects the real member; filling standby protects its members too;
// emptying standby again restores protection to only the real member; a sole
// empty group or unknown name is refused.
// PREVENTS: standby placeholder groups failing validation beside real members
// or an all-empty allowlist being accepted silently.
func TestStandbyGroupBesideMember(t *testing.T) {
	shapeSec := sdk.ConfigSection{
		Root: configRoot,
		Data: `{"anomaly":{"shape":{"mode":"armed","allowlist":["@standby","192.0.2.7"]}}}`,
	}
	emptyStandby := sdk.ConfigSection{
		Root: policy.RootName,
		Data: `{"policy":{"address-group":{"standby":{}}}}`,
	}
	filledStandby := sdk.ConfigSection{
		Root: policy.RootName,
		Data: `{"policy":{"address-group":{"standby":{"cidr":"203.0.113.0/24"}}}}`,
	}

	cfg, present, err := parseShapeSections([]sdk.ConfigSection{shapeSec, emptyStandby})
	require.NoError(t, err)
	require.True(t, present)
	require.NotNil(t, cfg)
	assert.Equal(t, []netip.Prefix{netip.MustParsePrefix("192.0.2.7/32")}, cfg.Allowlist)

	cfgFilled, present, err := parseShapeSections([]sdk.ConfigSection{shapeSec, filledStandby})
	require.NoError(t, err)
	require.True(t, present)
	require.NotNil(t, cfgFilled)
	assert.Equal(t, []netip.Prefix{
		netip.MustParsePrefix("203.0.113.0/24"),
		netip.MustParsePrefix("192.0.2.7/32"),
	}, cfgFilled.Allowlist)

	// Sole empty group is refused.
	_, _, err = parseShapeSections([]sdk.ConfigSection{
		{Root: configRoot, Data: `{"anomaly":{"shape":{"allowlist":"@standby"}}}`},
		emptyStandby,
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "only empty address groups")
	assert.Contains(t, err.Error(), "@standby")

	// Unknown group is refused even beside a real member.
	_, _, err = parseShapeSections([]sdk.ConfigSection{
		{Root: configRoot, Data: `{"anomaly":{"shape":{"allowlist":["@missing","192.0.2.7"]}}}`},
		emptyStandby,
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no address group missing")
}

// VALIDATES: AC-19 -- inverted full-space groups (empty-v4 and empty-v6) resolve
// to zero allowlist prefixes (protect nobody) without error, including reload
// from a nonempty group to an empty complement.
// PREVENTS: an empty complement failing resolution or retaining stale prefixes.
func TestEmptyComplementConsumers(t *testing.T) {
	policySec := sdk.ConfigSection{
		Root: policy.RootName,
		Data: `{"policy":{"address-group":{` +
			`"empty-v4":{"cidr":"0.0.0.0/0","invert":"yes"},` +
			`"empty-v6":{"cidr":"::/0","invert":"yes"},` +
			`"outside":{"cidr":"192.0.2.0/24","invert":"yes"}}}}`,
	}
	for _, groupName := range []string{"@empty-v4", "@empty-v6"} {
		t.Run(groupName, func(t *testing.T) {
			cfg, present, err := parseShapeSections([]sdk.ConfigSection{
				{Root: configRoot, Data: `{"anomaly":{"shape":{"mode":"armed","allowlist":"` + groupName + `"}}}`},
				policySec,
			})
			require.NoError(t, err)
			require.True(t, present)
			require.NotNil(t, cfg)
			assert.Nil(t, cfg.Allowlist)
			tr := newTestResponder(t, cfg)
			tr.r.onDetected(det("192.0.2.5/32"))
			assert.Equal(t, 1, tr.r.armedCount)
		})
	}

	// Non-empty complement protects addresses outside 192.0.2.0/24 and arms inside it.
	cfg, _, err := parseShapeSections([]sdk.ConfigSection{
		{Root: configRoot, Data: `{"anomaly":{"shape":{"mode":"armed","allowlist":"@outside"}}}`},
		policySec,
	})
	require.NoError(t, err)
	require.NotNil(t, cfg)
	require.NotEmpty(t, cfg.Allowlist)
	tr := newTestResponder(t, cfg)
	tr.r.onDetected(det("198.51.100.5/32"))
	assert.Zero(t, tr.r.armedCount, "address outside inverted prefix must be allowlisted")
	tr.r.onDetected(det("192.0.2.5/32"))
	assert.Equal(t, 1, tr.r.armedCount, "address inside inverted prefix must be armed")
}

// VALIDATES: AC-14, AC-15 -- a group-only policy edit re-resolves allowlist and
// updates the responder; an unrelated policy edit does NOT restart the
// responder; rollback after apply restores the previous generation cleanly.
// PREVENTS: no-op OnConfigRollback leaving a failed transaction's group edit
// active, or unrelated policy edits reverting live armed actions.
func TestGroupOnlyEditAndRollback(t *testing.T) {
	shapeSec := rpc.ConfigSection{
		Root: configRoot,
		Data: `{"anomaly":{"shape":{"mode":"armed","allowlist":"@protected"}}}`,
	}
	policyV1 := rpc.ConfigSection{
		Root: policy.RootName,
		Data: `{"policy":{"address-group":{"protected":{"cidr":"198.51.100.0/24"},"other":{"cidr":"10.0.0.0/8"}}}}`,
	}
	policyUnrelated := rpc.ConfigSection{
		Root: policy.RootName,
		Data: `{"policy":{"address-group":{"protected":{"cidr":"198.51.100.0/24"},"other":{"cidr":"10.1.0.0/16"}}}}`,
	}
	policyV2 := rpc.ConfigSection{
		Root: policy.RootName,
		Data: `{"policy":{"address-group":{"protected":{"cidr":["198.51.100.0/24","203.0.113.0/24"]},"other":{"cidr":"10.1.0.0/16"}}}}`,
	}

	h := startShapeEngine(t, []rpc.ConfigSection{shapeSec, policyV1})
	resp1 := loadGlobalResponder()
	require.NotNil(t, resp1)
	assert.Equal(t, []netip.Prefix{netip.MustParsePrefix("198.51.100.0/24")}, resp1.cfg.Allowlist)

	// Unrelated policy edit must NOT restart the responder.
	vOut := h.verify([]rpc.ConfigSection{policyUnrelated, shapeSec})
	require.Equal(t, "ok", vOut.Status, vOut.Error)
	aOut := h.apply()
	require.Equal(t, "ok", aOut.Status, aOut.Error)
	assert.Same(t, resp1, loadGlobalResponder(), "unrelated policy edit must not restart responder")
	h.committed("tx-unrelated")

	// Group-only edit adding 203.0.113.0/24 activates generation 2.
	vOut = h.verify([]rpc.ConfigSection{shapeSec, policyV2})
	require.Equal(t, "ok", vOut.Status, vOut.Error)
	aOut = h.apply()
	require.Equal(t, "ok", aOut.Status, aOut.Error)
	resp2 := loadGlobalResponder()
	require.NotNil(t, resp2)
	assert.NotSame(t, resp1, resp2)
	assert.Equal(t, []netip.Prefix{
		netip.MustParsePrefix("198.51.100.0/24"),
		netip.MustParsePrefix("203.0.113.0/24"),
	}, resp2.cfg.Allowlist)

	// Another participant fails -> rollback restores generation 1.
	h.rollback("tx-group-edit")
	respRestored := loadGlobalResponder()
	require.NotNil(t, respRestored)
	assert.Equal(t, []netip.Prefix{netip.MustParsePrefix("198.51.100.0/24")}, respRestored.cfg.Allowlist)
}

// VALIDATES: AC-15 -- JSON []sdk.ConfigSection delivery for anomaly-shape
// handles both section orders, fails closed when policy is missing for @group,
// clears state on root removal ("{}"), activates no service on policy-only
// delivery, and declares policy in ConfigReads.
// PREVENTS: order-dependent section parsing, silent @group fallback when policy
// is absent, or stale state after anomaly/shape deletion.
func TestAnomalyAndDDoSJSONSectionDelivery(t *testing.T) {
	assert.Contains(t, registry.ConfigReadsOf(Name), policy.RootName, "anomaly-shape must declare policy in ConfigReads")

	shapeSec := sdk.ConfigSection{
		Root: configRoot,
		Data: `{"anomaly":{"shape":{"mode":"armed","allowlist":"@protected"}}}`,
	}
	policySec := sdk.ConfigSection{
		Root: policy.RootName,
		Data: `{"policy":{"address-group":{"protected":{"cidr":"198.51.100.0/24"}}}}`,
	}

	// Both section orders yield identical Config.
	stA, presentA, errA := parseShapeSections([]sdk.ConfigSection{shapeSec, policySec})
	require.NoError(t, errA)
	require.True(t, presentA)
	stB, presentB, errB := parseShapeSections([]sdk.ConfigSection{policySec, shapeSec})
	require.NoError(t, errB)
	require.True(t, presentB)
	assert.Equal(t, stA, stB)

	// Missing policy section fails closed on @group.
	_, _, err := parseShapeSections([]sdk.ConfigSection{shapeSec})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "policy section was not delivered")

	// Empty delivered policy ("{}") fails as unknown group.
	_, _, err = parseShapeSections([]sdk.ConfigSection{shapeSec, {Root: policy.RootName, Data: "{}"}})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no address group protected")

	// Policy-only delivery activates no service.
	cfgOnlyPolicy, present, err := parseShapeSections([]sdk.ConfigSection{policySec})
	require.NoError(t, err)
	assert.False(t, present)
	assert.Nil(t, cfgOnlyPolicy)

	// Root deletion ("{}") stops and clears active responder, and rollback restores it.
	t.Run("root deletion clears state and rollback restores", func(t *testing.T) {
		h := startShapeEngine(t, []rpc.ConfigSection{
			{Root: configRoot, Data: shapeSec.Data},
			{Root: policy.RootName, Data: policySec.Data},
		})
		require.NotNil(t, loadGlobalResponder())

		vOut := h.verify([]rpc.ConfigSection{{Root: configRoot, Data: "{}"}, {Root: policy.RootName, Data: policySec.Data}})
		require.Equal(t, "ok", vOut.Status, vOut.Error)
		aOut := h.apply()
		require.Equal(t, "ok", aOut.Status, aOut.Error)
		assert.Nil(t, loadGlobalResponder(), "deleted anomaly/shape root must clear responder state")

		h.rollback("tx-delete-shape")
		restored := loadGlobalResponder()
		require.NotNil(t, restored, "rollback of root deletion must restore responder")
		assert.Equal(t, []netip.Prefix{netip.MustParsePrefix("198.51.100.0/24")}, restored.cfg.Allowlist)
	})

	// Boot with no anomaly/shape section or empty "{}" (e.g. excluded block) activates no default responder.
	t.Run("excluded or absent anomaly/shape activates no default responder", func(t *testing.T) {
		_ = startShapeEngine(t, []rpc.ConfigSection{{Root: policy.RootName, Data: policySec.Data}})
		assert.Nil(t, loadGlobalResponder(), "absent anomaly/shape must activate no default responder")
	})

	t.Run("empty anomaly/shape object activates no default responder", func(t *testing.T) {
		_ = startShapeEngine(t, []rpc.ConfigSection{{Root: configRoot, Data: "{}"}, {Root: policy.RootName, Data: policySec.Data}})
		assert.Nil(t, loadGlobalResponder(), "empty anomaly/shape object must activate no default responder")
	})
}

// VALIDATES: AC-15 -- startup excludes only anomaly/shape on an unknown group,
// malformed literal, or live-source refusal while preserving sibling blocks;
// strict ReadConfig refuses the same inputs.
// PREVENTS: a broken anomaly/shape allowlist halting daemon start or leaving
// the responder running unrestricted without its allowlist.
func TestScopedStartGroupFailure(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "ze.conf")

	missingCfg := `policy {
	address-group good { cidr [ 192.0.2.0/24 ]; }
}
anomaly {
	detect { enabled true; }
	shape {
		mode armed;
		allowlist [ @missing ];
	}
}`
	_, err := config.ReadConfig(missingCfg, cfgPath, nil)
	require.ErrorIs(t, err, config.ErrCustomValidation)
	assert.Contains(t, err.Error(), "@missing")

	res, err := config.ReadConfigForStart(missingCfg, cfgPath, nil)
	require.NoError(t, err)
	require.Len(t, res.ExcludedBlocks, 1)
	assert.Equal(t, configRoot, res.ExcludedBlocks[0].Path)
	assert.Equal(t, "anomaly shaping", res.ExcludedBlocks[0].Service)
	assert.Nil(t, res.Tree.GetContainerPath(configRoot), "excluded anomaly/shape must be removed whole")
	assert.NotNil(t, res.Tree.GetContainerPath("anomaly/detect"), "sibling anomaly/detect must survive")

	// Malformed literal allowlist entry is also refused strictly and excluded at start.
	badLiteralCfg := `anomaly {
	detect { enabled true; }
	shape {
		mode armed;
		allowlist [ not-a-prefix ];
	}
}`
	_, err = config.ReadConfig(badLiteralCfg, cfgPath, nil)
	require.ErrorIs(t, err, config.ErrCustomValidation)
	assert.Contains(t, err.Error(), "not-a-prefix")

	res, err = config.ReadConfigForStart(badLiteralCfg, cfgPath, nil)
	require.NoError(t, err)
	require.Len(t, res.ExcludedBlocks, 1)
	assert.Equal(t, configRoot, res.ExcludedBlocks[0].Path)
	assert.Nil(t, res.Tree.GetContainerPath(configRoot))
	assert.NotNil(t, res.Tree.GetContainerPath("anomaly/detect"))
}

// VALIDATES: AC-15 -- validateShapeTree defers shared member, reference, and
// definition failures to referenceFailures so excludeInvalidServiceBlocks
// excludes an invalid policy/address-group[*] definition on pass 1 and attaches
// ExcludedBlock.LeftOut on pass 2.
// PREVENTS: preemptive scoped tree failure masking the broken definition's
// root cause and fix.
func TestScopedValidatorDefersReferenceErrors(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "ze.conf")
	badGroupCfg := `policy {
	address-group bad { cidr [ 10.0.0.1/24 ]; }
	address-group good { cidr [ 192.0.2.0/24 ]; }
}
anomaly {
	detect { enabled true; }
	shape {
		mode armed;
		allowlist [ @bad ];
	}
}`
	// Strict load refuses with the definition's host-bits error.
	_, err := config.ReadConfig(badGroupCfg, cfgPath, nil)
	require.ErrorIs(t, err, config.ErrCustomValidation)
	assert.Contains(t, err.Error(), "has host bits set")

	// Startup excludes policy/address-group[bad] first, then anomaly/shape with LeftOut pointing to bad.
	res, err := config.ReadConfigForStart(badGroupCfg, cfgPath, nil)
	require.NoError(t, err)
	require.Len(t, res.ExcludedBlocks, 2)
	defBlock, svcBlock := res.ExcludedBlocks[0], res.ExcludedBlocks[1]
	assert.True(t, defBlock.Definition)
	assert.Equal(t, "policy/address-group[bad]", defBlock.Path)
	assert.Equal(t, configRoot, svcBlock.Path)
	require.NotNil(t, svcBlock.LeftOut, "anomaly/shape exclusion must carry LeftOut cause from bad group")
	assert.Equal(t, defBlock.Path, svcBlock.LeftOut.Path)
	assert.Contains(t, svcBlock.Cause.Error(), "has host bits set")
	assert.NotContains(t, svcBlock.Cause.Error(), "no address group")
	assert.Nil(t, res.Tree.GetContainerPath(configRoot))
	assert.NotNil(t, res.Tree.GetContainerPath("anomaly/detect"))
	assert.Equal(t, []string{"good"}, res.Tree.GetContainer(policy.RootName).ListKeys("address-group"))

	// Direct check: validateShapeTree returns nil on shared reference/member errors so referenceFailures owns them.
	tree, err := config.ParseTreeForValidation(`anomaly { shape { allowlist [ @missing ]; } }`)
	require.NoError(t, err)
	assert.NoError(t, validateShapeTree(tree))

	// Direct check: validateShapeTree returns nil on malformed literal so referenceFailures owns it.
	treeBadLit, err := config.ParseTreeForValidation(`anomaly { shape { allowlist [ 198.51.100.5/24 ]; } }`)
	require.NoError(t, err)
	assert.NoError(t, validateShapeTree(treeBadLit))

	// Direct check: a live-source group is deferred too, because the reference walk refuses it on this leaf,
	// and resolveAllowlist still refuses it on its own via policygroup.ResolveStatic.
	const testLiveSource = "shape-test-live-source"
	_ = policygroup.RegisterSource(testLiveSource, func(string, map[string]any) ([]netip.Prefix, error) {
		return []netip.Prefix{netip.MustParsePrefix("198.51.100.0/24")}, nil
	})
	liveLookup := policygroup.FromSection(map[string]any{
		"address-group": map[string]any{
			"live": map[string]any{testLiveSource: "example.com"},
		},
	})
	assert.True(t, policy.DeferAddressValidationToReferenceWalk(allowlistLeaf, []string{"@live"}, liveLookup, false))
	_, err = resolveAllowlist([]string{"@live"}, liveLookup)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "with source "+testLiveSource)
}
