// Design: docs/architecture/ddos/cp-survival-5-detect-0-umbrella.md -- address-group policy rules, collision checks, JSON delivery, rollback, and scoped start
// Related: config.go -- parseDetectSections, parsePolicyWithGroups, validateDetectTree
// Related: policy.go -- longest-prefix evaluation and match source semantics
// Related: register.go -- runEngine, service block and scoped tree validator registration

package detect

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	_ "github.com/ze-software/ze/internal/component/policy/yang"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/ze"
)

var registerKernelIfaceOnce sync.Once

// ensureKernelIfaceBackend registers a stub "kernel" name in iface's backend
// map for config validation tests. ddos/detect transitively imports
// internal/component/iface via trafficstat (registering the primary interface
// backend selector defaulting to "kernel") without linking ifacenetlink.
func ensureKernelIfaceBackend() {
	registerKernelIfaceOnce.Do(func() {
		_ = iface.RegisterBackend("kernel", func() (iface.Backend, error) {
			return nil, errors.New("stub kernel backend for config validation tests")
		})
	})
}

const (
	detectTestTimeout       = 5 * time.Second
	detectCallbackConfigure = "ze-plugin-callback:configure"
	detectCallbackVerify    = "ze-plugin-callback:config-verify"
	detectCallbackApply     = "ze-plugin-callback:config-apply"
	detectCallbackRollback  = "ze-plugin-callback:config-rollback"
	detectCallbackCommitted = "ze-plugin-callback:config-committed"
	detectCallbackShareReg  = "ze-plugin-callback:share-registry"
	detectEngineDeclareCap  = "ze-plugin-engine:declare-capabilities"
	detectEngineReady       = "ze-plugin-engine:ready"
)

type detectHarness struct {
	t      *testing.T
	ctx    context.Context
	cancel context.CancelFunc
	mux    *rpc.MuxConn
	bridge *rpc.DirectBridge
	exitCh chan int
	wg     sync.WaitGroup
}

func startDetectEngine(t *testing.T, bootSections []rpc.ConfigSection) *detectHarness {
	t.Helper()

	var bus ze.EventBus = &nopDetectBus{}
	prevBus := eventBusPtr.Swap(&bus)
	prevDet := loadActiveDetector()
	setActiveDetector(nil)
	t.Cleanup(func() {
		eventBusPtr.Swap(prevBus)
		setActiveDetector(prevDet)
	})

	ctx, cancel := context.WithTimeout(t.Context(), detectTestTimeout)
	clientConn, hostConn := net.Pipe()
	mux := rpc.NewMuxConn(rpc.NewConn(hostConn, hostConn))
	bridge := rpc.NewDirectBridge()
	bridge.SetDispatchRPC(func(_ context.Context, method string, _ json.RawMessage) (json.RawMessage, error) {
		if method == rpc.MethodStateGet {
			return json.RawMessage(`{"found":false}`), nil
		}
		return nil, nil //nolint:nilnil // successful RPC acknowledgement without payload
	})

	h := &detectHarness{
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
	_, err := mux.CallRPC(ctx, detectCallbackConfigure, rpc.ConfigureInput{Sections: bootSections})
	require.NoError(t, err)

	capReq := nextReq(detectEngineDeclareCap)
	require.NoError(t, mux.SendOK(ctx, capReq.ID))
	_, err = mux.CallRPC(ctx, detectCallbackShareReg, &rpc.ShareRegistryInput{})
	require.NoError(t, err)

	readyReq := nextReq(detectEngineReady)
	require.NoError(t, mux.SendOK(ctx, readyReq.ID))
	_, err = bridge.SendCallback(ctx, rpc.MethodRuntimeReady, nil)
	require.NoError(t, err)
	return h
}

func (h *detectHarness) verify(sections []rpc.ConfigSection) rpc.ConfigVerifyOutput {
	h.t.Helper()
	raw, err := json.Marshal(rpc.ConfigVerifyInput{Sections: sections})
	require.NoError(h.t, err)
	resp, err := h.bridge.SendCallback(h.ctx, detectCallbackVerify, raw)
	require.NoError(h.t, err)
	var out rpc.ConfigVerifyOutput
	require.NoError(h.t, json.Unmarshal(resp, &out))
	return out
}

func (h *detectHarness) apply() rpc.ConfigApplyOutput {
	h.t.Helper()
	raw, err := json.Marshal(rpc.ConfigApplyInput{})
	require.NoError(h.t, err)
	resp, err := h.bridge.SendCallback(h.ctx, detectCallbackApply, raw)
	require.NoError(h.t, err)
	var out rpc.ConfigApplyOutput
	require.NoError(h.t, json.Unmarshal(resp, &out))
	return out
}

func (h *detectHarness) rollback(txID string) {
	h.t.Helper()
	raw, err := json.Marshal(struct {
		TransactionID string `json:"transaction-id"`
	}{TransactionID: txID})
	require.NoError(h.t, err)
	_, err = h.bridge.SendCallback(h.ctx, detectCallbackRollback, raw)
	require.NoError(h.t, err)
}

func (h *detectHarness) committed(txID string) {
	h.t.Helper()
	raw, err := json.Marshal(struct {
		TransactionID string `json:"transaction-id"`
	}{TransactionID: txID})
	require.NoError(h.t, err)
	_, err = h.bridge.SendCallback(h.ctx, detectCallbackCommitted, raw)
	require.NoError(h.t, err)
}

// VALIDATES: AC-3 -- a @group key expands to one PolicyRule per resolved member
// carrying action, match, and scope (with defaults); evaluation preserves
// longest-prefix match, deny-wins-tie, and match source per-prefix semantics
// (never matching sources split across disjoint expanded prefixes); @nobody
// contributes no rule while still validating its leaves, and literal none key
// is refused.
// PREVENTS: group keys losing defaults, mis-evaluating split sources, or
// bypassing leaf validation on dormant entries.
func TestPolicyRuleGroupExpands(t *testing.T) {
	sections := []sdk.ConfigSection{
		{
			Root: configRoot,
			Data: `{"ddos":{"detect":{"policy":{"default-action":"deny","rule":{` +
				`"@partners":{"action":"allow","match":"destination","scope":"mitigation"},` +
				`"@defaults":{}` +
				`}}}}}`,
		},
		{
			Root: policy.RootName,
			Data: `{"policy":{"address-group":{` +
				`"partners":{"cidr":["203.0.113.0/24","2001:db8:9::/48","192.0.2.7"]},` +
				`"defaults":{"cidr":"198.51.100.0/24"}` +
				`}}}`,
		},
	}

	cfg, present, err := parseDetectSections(sections)
	require.NoError(t, err)
	require.True(t, present)
	require.NotNil(t, cfg)
	require.NotNil(t, cfg.Policy)
	require.Len(t, cfg.Policy.Rules, 4)

	// Victim inside @partners -> mitigation suppressed, incident still recorded.
	outPartner := cfg.Policy.evaluate(polPfx("203.0.113.5/32"), nil)
	assert.False(t, outPartner.Suppress)
	assert.True(t, outPartner.SuppressMitigation)

	outPartnerV6 := cfg.Policy.evaluate(polPfx("2001:db8:9::1/128"), nil)
	assert.False(t, outPartnerV6.Suppress)
	assert.True(t, outPartnerV6.SuppressMitigation)

	outPartnerHost := cfg.Policy.evaluate(polPfx("192.0.2.7/32"), nil)
	assert.False(t, outPartnerHost.Suppress)
	assert.True(t, outPartnerHost.SuppressMitigation)

	// Victim outside @partners (or in @defaults with default deny/mitigation) -> full handling.
	outOutside := cfg.Policy.evaluate(polPfx("198.51.100.5/32"), nil)
	assert.False(t, outOutside.Suppress)
	assert.False(t, outOutside.SuppressMitigation)

	// match source: all known sources must be within ONE expanded prefix;
	// sources split across two disjoint members must match neither rule.
	srcSections := []sdk.ConfigSection{
		{
			Root: configRoot,
			Data: `{"ddos":{"detect":{"policy":{"default-action":"deny","rule":{` +
				`"@trusted-src":{"action":"allow","match":"source","scope":"detection"}` +
				`}}}}}`,
		},
		{
			Root: policy.RootName,
			Data: `{"policy":{"address-group":{"trusted-src":{"cidr":["203.0.113.0/24","198.51.100.0/24"]}}}}`,
		},
	}
	srcCfg, _, err := parseDetectSections(srcSections)
	require.NoError(t, err)
	srcPol := srcCfg.Policy

	// Fast emit (no sources yet): source-only rule cannot match.
	assert.False(t, srcPol.evaluate(polPfx("192.0.2.1/32"), nil).Suppress)
	// All sources in one expanded member: matches.
	assert.True(t, srcPol.evaluate(polPfx("192.0.2.1/32"), []netip.Addr{polAddr("203.0.113.7"), polAddr("203.0.113.8")}).Suppress)
	// Sources split across two disjoint members of @trusted-src: does NOT match.
	assert.False(t, srcPol.evaluate(polPfx("192.0.2.1/32"), []netip.Addr{polAddr("203.0.113.7"), polAddr("198.51.100.8")}).Suppress)

	// Longest-prefix match and deny-wins-tie across expanded groups.
	lpmSections := []sdk.ConfigSection{
		{
			Root: configRoot,
			Data: `{"ddos":{"detect":{"policy":{"default-action":"allow","rule":{` +
				`"@broad":{"action":"allow","match":"destination","scope":"mitigation"},` +
				`"@narrow":{"action":"deny","match":"destination","scope":"mitigation"},` +
				`"@tie-src":{"action":"deny","match":"source","scope":"mitigation"},` +
				`"@tie-dst":{"action":"allow","match":"destination","scope":"mitigation"}` +
				`}}}}}`,
		},
		{
			Root: policy.RootName,
			Data: `{"policy":{"address-group":{` +
				`"broad":{"cidr":"192.0.0.0/16"},` +
				`"narrow":{"cidr":"192.0.2.0/24"},` +
				`"tie-src":{"cidr":"10.1.0.0/24"},` +
				`"tie-dst":{"cidr":"10.2.0.0/24"}` +
				`}}}`,
		},
	}
	lpmCfg, _, err := parseDetectSections(lpmSections)
	require.NoError(t, err)
	// /24 deny beats /16 allow.
	outNarrow := lpmCfg.Policy.evaluate(polPfx("192.0.2.5/32"), nil)
	assert.False(t, outNarrow.Suppress)
	assert.False(t, outNarrow.SuppressMitigation)
	// /16 allow elsewhere.
	outBroad := lpmCfg.Policy.evaluate(polPfx("192.0.9.9/32"), nil)
	assert.True(t, outBroad.SuppressMitigation)
	// Equal-length tie (/24 source deny vs /24 destination allow): deny wins.
	outTie := lpmCfg.Policy.evaluate(polPfx("10.2.0.5/32"), []netip.Addr{polAddr("10.1.0.5")})
	assert.False(t, outTie.Suppress)
	assert.False(t, outTie.SuppressMitigation)

	// Group holding cidr [ none ] contributes no rule, and still validates its leaves.
	nobodyOK, _, err := parseDetectSections([]sdk.ConfigSection{
		{Root: configRoot, Data: `{"ddos":{"detect":{"policy":{"rule":{"@nobody":{"action":"allow","match":"destination","scope":"mitigation"}}}}}}`},
		{Root: policy.RootName, Data: `{"policy":{"address-group":{"nobody":{"cidr":"none"}}}}`},
	})
	require.NoError(t, err)
	assert.Nil(t, nobodyOK.Policy.Rules)

	_, _, err = parseDetectSections([]sdk.ConfigSection{
		{Root: configRoot, Data: `{"ddos":{"detect":{"policy":{"rule":{"@nobody":{"action":"bogus"}}}}}}`},
		{Root: policy.RootName, Data: `{"policy":{"address-group":{"nobody":{"cidr":"none"}}}}`},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid action")

	// Bare literal `none` is refused as a key.
	_, _, err = parseDetectSections([]sdk.ConfigSection{
		{Root: configRoot, Data: `{"ddos":{"detect":{"policy":{"rule":{"none":{"action":"allow"}}}}}}`},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "cannot use none as a key")
}

// VALIDATES: AC-4 -- colliding prefixes from two keys with different effective
// settings are refused naming BOTH keys, the prefix, and an exact delete fix;
// identical effective settings (across keys or within one group) collapse to
// one rule.
// PREVENTS: ambiguous DDoS policy decisions from silently depending on Go map
// iteration order.
func TestPolicyRuleCollisionRefused(t *testing.T) {
	policySec := sdk.ConfigSection{
		Root: policy.RootName,
		Data: `{"policy":{"address-group":{` +
			`"a":{"cidr":["203.0.113.0/24","203.0.113.0/24"]},` +
			`"b":{"cidr":"203.0.113.0/24"}` +
			`}}}`,
	}

	// Conflicting action: @a allow vs @b deny -> refused naming both keys, prefix, and exact fix.
	_, _, err := parseDetectSections([]sdk.ConfigSection{
		{
			Root: configRoot,
			Data: `{"ddos":{"detect":{"policy":{"rule":{` +
				`"@a":{"action":"allow"},` +
				`"@b":{"action":"deny"}` +
				`}}}}}`,
		},
		policySec,
	})
	require.Error(t, err)
	var opErr *opererr.Error
	require.ErrorAs(t, err, &opErr)
	assert.Contains(t, opErr.Problem(), "@a")
	assert.Contains(t, opErr.Problem(), "@b")
	assert.Contains(t, opErr.Problem(), "203.0.113.0/24")
	assert.Contains(t, opErr.Fix(), "delete "+policyRuleList)

	// Conflicting match or scope also refuses.
	_, _, err = parseDetectSections([]sdk.ConfigSection{
		{
			Root: configRoot,
			Data: `{"ddos":{"detect":{"policy":{"rule":{` +
				`"@a":{"action":"allow","match":"source"},` +
				`"@b":{"action":"allow","match":"destination"}` +
				`}}}}}`,
		},
		policySec,
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "@a")
	assert.Contains(t, err.Error(), "@b")
	assert.Contains(t, err.Error(), "203.0.113.0/24")

	// Literal key colliding with @b with different settings refuses naming both keys.
	_, _, err = parseDetectSections([]sdk.ConfigSection{
		{
			Root: configRoot,
			Data: `{"ddos":{"detect":{"policy":{"rule":{` +
				`"203.0.113.0/24":{"action":"allow","scope":"detection"},` +
				`"@b":{"action":"allow","scope":"mitigation"}` +
				`}}}}}`,
		},
		policySec,
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "203.0.113.0/24")
	assert.Contains(t, err.Error(), "@b")

	// Identical effective settings (including defaulted vs explicit and intra-group repeats) collapse to one rule.
	cfg, _, err := parseDetectSections([]sdk.ConfigSection{
		{
			Root: configRoot,
			Data: `{"ddos":{"detect":{"policy":{"rule":{` +
				`"@a":{},` +
				`"@b":{"action":"deny","match":"any","scope":"mitigation"}` +
				`}}}}}`,
		},
		policySec,
	})
	require.NoError(t, err)
	require.Len(t, cfg.Policy.Rules, 1)
	assert.Equal(t, PolicyRule{
		Prefix: polPfx("203.0.113.0/24"),
		Action: actionDeny,
		Match:  matchAny,
		Scope:  scopeMitigation,
	}, cfg.Policy.Rules[0])
}

// VALIDATES: AC-13 -- host bits set on a ddos detect policy rule key are
// refused naming the list path, reason, and rename fix; bare IPv4 and IPv6
// host keys normalize to /32 and /128.
// PREVENTS: silent host-bit masking in DDoS policy rules.
func TestHostBitsRefusedInServiceLeaves(t *testing.T) {
	for _, tc := range []struct {
		name    string
		key     string
		network string
	}{
		{"ipv4 host bits", "203.0.113.5/24", "203.0.113.0/24"},
		{"ipv6 host bits", "2001:db8::1/64", "2001:db8::/64"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseConfig(`{"ddos":{"detect":{"policy":{"rule":{"` + tc.key + `":{"action":"allow"}}}}}}`)
			require.Error(t, err)
			var opErr *opererr.Error
			require.ErrorAs(t, err, &opErr)
			assert.Contains(t, opErr.Problem(), policyRuleList)
			assert.Contains(t, opErr.Problem(), tc.key)
			assert.Contains(t, opErr.Why(), tc.network)
			assert.Contains(t, opErr.Fix(), "rename "+policyRuleList+" "+tc.key+" to "+tc.network)
		})
	}

	cfg, err := ParseConfig(`{"ddos":{"detect":{"policy":{"rule":{"192.0.2.7":{"action":"allow"},"2001:db8::7":{"action":"deny"}}}}}}`)
	require.NoError(t, err)
	require.Len(t, cfg.Policy.Rules, 2)
	assert.Equal(t, polPfx("192.0.2.7/32"), cfg.Policy.Rules[0].Prefix)
	assert.Equal(t, polPfx("2001:db8::7/128"), cfg.Policy.Rules[1].Prefix)
}

// VALIDATES: AC-14 -- an empty @standby rule key beside a real key succeeds
// while preserving the real key's settings; filling @standby activates its
// rules; emptying it again restores only the real key; an all-empty key set or
// unknown group is refused; invalid leaves on @standby are still refused.
// PREVENTS: empty standby keys failing beside real rules or accepting an
// all-empty rule list.
func TestStandbyGroupBesideMember(t *testing.T) {
	detectSec := sdk.ConfigSection{
		Root: configRoot,
		Data: `{"ddos":{"detect":{"policy":{"rule":{` +
			`"@standby":{"action":"deny","match":"destination","scope":"mitigation"},` +
			`"203.0.113.0/24":{"action":"allow","match":"destination","scope":"mitigation"}` +
			`}}}}}`,
	}
	emptyStandby := sdk.ConfigSection{
		Root: policy.RootName,
		Data: `{"policy":{"address-group":{"standby":{}}}}`,
	}
	filledStandby := sdk.ConfigSection{
		Root: policy.RootName,
		Data: `{"policy":{"address-group":{"standby":{"cidr":"198.51.100.0/24"}}}}`,
	}

	cfg, _, err := parseDetectSections([]sdk.ConfigSection{detectSec, emptyStandby})
	require.NoError(t, err)
	require.Len(t, cfg.Policy.Rules, 1)
	assert.Equal(t, polPfx("203.0.113.0/24"), cfg.Policy.Rules[0].Prefix)
	assert.Equal(t, actionAllow, cfg.Policy.Rules[0].Action)

	cfgFilled, _, err := parseDetectSections([]sdk.ConfigSection{detectSec, filledStandby})
	require.NoError(t, err)
	require.Len(t, cfgFilled.Policy.Rules, 2)

	// Sole empty @standby key is refused.
	_, _, err = parseDetectSections([]sdk.ConfigSection{
		{Root: configRoot, Data: `{"ddos":{"detect":{"policy":{"rule":{"@standby":{"action":"deny"}}}}}}`},
		emptyStandby,
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "only empty address groups")

	// Invalid leaf on dormant @standby beside real key is still refused.
	_, _, err = parseDetectSections([]sdk.ConfigSection{
		{Root: configRoot, Data: `{"ddos":{"detect":{"policy":{"rule":{"@standby":{"scope":"bogus"},"203.0.113.0/24":{"action":"allow"}}}}}}`},
		emptyStandby,
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid scope")

	// Unknown group key is refused.
	_, _, err = parseDetectSections([]sdk.ConfigSection{
		{Root: configRoot, Data: `{"ddos":{"detect":{"policy":{"rule":{"@missing":{"action":"allow"},"203.0.113.0/24":{"action":"allow"}}}}}}`},
		emptyStandby,
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no address group missing")
}

// VALIDATES: AC-19 -- inverted full-space groups (@empty-v4, @empty-v6) produce
// no rule matches in DDoS policy keys, still validate their leaves, and reload
// cleanly from nonempty groups.
// PREVENTS: empty complements failing DDoS rule expansion or leaving old rules
// active after reload.
func TestEmptyComplementConsumers(t *testing.T) {
	policySec := sdk.ConfigSection{
		Root: policy.RootName,
		Data: `{"policy":{"address-group":{` +
			`"empty-v4":{"cidr":"0.0.0.0/0","invert":"yes"},` +
			`"empty-v6":{"cidr":"::/0","invert":"yes"}}}}`,
	}
	for _, groupKey := range []string{"@empty-v4", "@empty-v6"} {
		t.Run(groupKey, func(t *testing.T) {
			cfg, _, err := parseDetectSections([]sdk.ConfigSection{
				{Root: configRoot, Data: `{"ddos":{"detect":{"policy":{"rule":{"` + groupKey + `":{"action":"allow","match":"destination","scope":"detection"}}}}}}`},
				policySec,
			})
			require.NoError(t, err)
			assert.Nil(t, cfg.Policy.Rules)
			out := cfg.Policy.evaluate(polPfx("203.0.113.5/32"), nil)
			assert.False(t, out.Suppress)
			assert.False(t, out.SuppressMitigation)

			// Invalid leaf on empty complement key is still refused.
			_, _, err = parseDetectSections([]sdk.ConfigSection{
				{Root: configRoot, Data: `{"ddos":{"detect":{"policy":{"rule":{"` + groupKey + `":{"match":"bogus"}}}}}}`},
				policySec,
			})
			require.Error(t, err)
			assert.Contains(t, err.Error(), "invalid match")
		})
	}
}

// VALIDATES: AC-14, AC-15 -- a group-only policy edit updates ddos-detect's
// policy rules; an unrelated policy edit does NOT restart the detector;
// rollback after apply restores the prior generation cleanly.
// PREVENTS: no-op OnConfigRollback leaving a failed transaction's group edit
// active, or unrelated policy edits restarting the detector and resetting its
// rolling baseline.
func TestGroupOnlyEditAndRollback(t *testing.T) {
	detectSec := rpc.ConfigSection{
		Root: configRoot,
		Data: `{"ddos":{"detect":{"enabled":"false","policy":{"rule":{"@partners":{"action":"allow","match":"destination","scope":"mitigation"}}}}}}`,
	}
	policyV1 := rpc.ConfigSection{
		Root: policy.RootName,
		Data: `{"policy":{"address-group":{"partners":{"cidr":"203.0.113.0/24"},"other":{"cidr":"10.0.0.0/8"}}}}`,
	}
	policyUnrelated := rpc.ConfigSection{
		Root: policy.RootName,
		Data: `{"policy":{"address-group":{"partners":{"cidr":"203.0.113.0/24"},"other":{"cidr":"10.1.0.0/16"}}}}`,
	}
	policyV2 := rpc.ConfigSection{
		Root: policy.RootName,
		Data: `{"policy":{"address-group":{"partners":{"cidr":["203.0.113.0/24","198.51.100.0/24"]},"other":{"cidr":"10.1.0.0/16"}}}}`,
	}

	h := startDetectEngine(t, []rpc.ConfigSection{detectSec, policyV1})
	det1 := loadActiveDetector()
	require.NotNil(t, det1)
	require.Len(t, det1.cfg.Policy.Rules, 1)
	assert.True(t, det1.cfg.Policy.evaluate(polPfx("203.0.113.5/32"), nil).SuppressMitigation)
	assert.False(t, det1.cfg.Policy.evaluate(polPfx("198.51.100.5/32"), nil).SuppressMitigation)

	// Unrelated policy edit must NOT restart the detector (canonical rule sort keeps Config equal).
	vOut := h.verify([]rpc.ConfigSection{policyUnrelated, detectSec})
	require.Equal(t, "ok", vOut.Status, vOut.Error)
	aOut := h.apply()
	require.Equal(t, "ok", aOut.Status, aOut.Error)
	assert.Same(t, det1, loadActiveDetector(), "unrelated policy edit must not restart detector")
	h.committed("tx-unrelated")

	// Group-only edit adds 198.51.100.0/24 to @partners.
	vOut = h.verify([]rpc.ConfigSection{detectSec, policyV2})
	require.Equal(t, "ok", vOut.Status, vOut.Error)
	aOut = h.apply()
	require.Equal(t, "ok", aOut.Status, aOut.Error)
	det2 := loadActiveDetector()
	require.NotNil(t, det2)
	assert.NotSame(t, det1, det2)
	require.Len(t, det2.cfg.Policy.Rules, 2)
	assert.True(t, det2.cfg.Policy.evaluate(polPfx("198.51.100.5/32"), nil).SuppressMitigation)

	// Rollback restores generation 1.
	h.rollback("tx-group-edit")
	detRestored := loadActiveDetector()
	require.NotNil(t, detRestored)
	require.Len(t, detRestored.cfg.Policy.Rules, 1)
	assert.True(t, detRestored.cfg.Policy.evaluate(polPfx("203.0.113.5/32"), nil).SuppressMitigation)
	assert.False(t, detRestored.cfg.Policy.evaluate(polPfx("198.51.100.5/32"), nil).SuppressMitigation)
}

// VALIDATES: AC-15 -- JSON []sdk.ConfigSection delivery for ddos-detect handles
// both section orders, fails closed when policy is missing for @group, clears
// state on root removal ("{}"), activates no detector on policy-only delivery,
// and declares policy in ConfigReads.
// PREVENTS: order-dependent section parsing, silent @group fallback when policy
// is absent, or stale detector state after ddos/detect deletion.
func TestAnomalyAndDDoSJSONSectionDelivery(t *testing.T) {
	assert.Contains(t, registry.ConfigReadsOf(Name), policy.RootName, "ddos-detect must declare policy in ConfigReads")

	detectSec := sdk.ConfigSection{
		Root: configRoot,
		Data: `{"ddos":{"detect":{"enabled":"false","policy":{"rule":{"@partners":{"action":"allow"}}}}}}`,
	}
	policySec := sdk.ConfigSection{
		Root: policy.RootName,
		Data: `{"policy":{"address-group":{"partners":{"cidr":["203.0.113.0/24","198.51.100.0/24"]}}}}`,
	}

	// Both section orders yield identical Config (including canonical rule sort).
	stA, presentA, errA := parseDetectSections([]sdk.ConfigSection{detectSec, policySec})
	require.NoError(t, errA)
	require.True(t, presentA)
	stB, presentB, errB := parseDetectSections([]sdk.ConfigSection{policySec, detectSec})
	require.NoError(t, errB)
	require.True(t, presentB)
	assert.Equal(t, stA, stB)

	// Missing policy fails closed on @group.
	_, _, err := parseDetectSections([]sdk.ConfigSection{detectSec})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "policy section was not delivered")

	// Empty delivered policy ("{}") fails as unknown group.
	_, _, err = parseDetectSections([]sdk.ConfigSection{detectSec, {Root: policy.RootName, Data: "{}"}})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no address group partners")

	// Policy-only delivery activates nothing.
	cfgPolicyOnly, present, err := parseDetectSections([]sdk.ConfigSection{policySec})
	require.NoError(t, err)
	assert.False(t, present)
	assert.Nil(t, cfgPolicyOnly)

	// Root deletion ("{}") clears active detector, and rollback restores it.
	t.Run("root deletion clears state and rollback restores", func(t *testing.T) {
		h := startDetectEngine(t, []rpc.ConfigSection{
			{Root: configRoot, Data: detectSec.Data},
			{Root: policy.RootName, Data: policySec.Data},
		})
		require.NotNil(t, loadActiveDetector())

		vOut := h.verify([]rpc.ConfigSection{{Root: configRoot, Data: "{}"}, {Root: policy.RootName, Data: policySec.Data}})
		require.Equal(t, "ok", vOut.Status, vOut.Error)
		aOut := h.apply()
		require.Equal(t, "ok", aOut.Status, aOut.Error)
		assert.Nil(t, loadActiveDetector(), "deleted ddos/detect root must stop and clear detector")

		h.rollback("tx-delete-detect")
		restored := loadActiveDetector()
		require.NotNil(t, restored, "rollback of root deletion must restore detector")
		require.Len(t, restored.cfg.Policy.Rules, 2)
	})

	// Boot with no ddos/detect section or empty "{}" (e.g. excluded block) activates no detector.
	t.Run("excluded or absent ddos/detect activates no default detector", func(t *testing.T) {
		_ = startDetectEngine(t, []rpc.ConfigSection{{Root: policy.RootName, Data: policySec.Data}})
		assert.Nil(t, loadActiveDetector(), "absent ddos/detect must activate no detector")
	})

	t.Run("empty ddos/detect object activates no default detector", func(t *testing.T) {
		_ = startDetectEngine(t, []rpc.ConfigSection{{Root: configRoot, Data: "{}"}, {Root: policy.RootName, Data: policySec.Data}})
		assert.Nil(t, loadActiveDetector(), "empty ddos/detect object must activate no detector")
	})
}

// VALIDATES: AC-15 -- startup excludes only ddos/detect on an unknown group,
// malformed key, or colliding group rules while preserving unrelated roots;
// strict ReadConfig refuses the same inputs.
// PREVENTS: a broken ddos/detect policy rule halting daemon start or leaving
// detection active without its policy.
func TestScopedStartGroupFailure(t *testing.T) {
	ensureKernelIfaceBackend()
	cfgPath := filepath.Join(t.TempDir(), "ze.conf")

	missingCfg := `policy {
	address-group good { cidr [ 203.0.113.0/24 ]; }
}
ddos {
	detect {
		policy {
			rule @missing { action allow; }
		}
	}
}`
	_, err := config.ReadConfig(missingCfg, cfgPath, nil)
	require.ErrorIs(t, err, config.ErrCustomValidation)
	assert.Contains(t, err.Error(), "@missing")

	res, err := config.ReadConfigForStart(missingCfg, cfgPath, nil)
	require.NoError(t, err)
	require.Len(t, res.ExcludedBlocks, 1)
	assert.Equal(t, configRoot, res.ExcludedBlocks[0].Path)
	assert.Equal(t, "DDoS detection", res.ExcludedBlocks[0].Service)
	assert.Nil(t, res.Tree.GetContainerPath(configRoot))
	assert.Equal(t, []string{"good"}, res.Tree.GetContainer(policy.RootName).ListKeys("address-group"))

	// Consumer-specific collision refusal is scoped to ddos/detect at start and strict at commit.
	collisionCfg := `policy {
	address-group a { cidr [ 203.0.113.0/24 ]; }
	address-group b { cidr [ 203.0.113.0/24 ]; }
}
ddos {
	detect {
		policy {
			rule @a { action allow; }
			rule @b { action deny; }
		}
	}
}`
	_, err = config.ReadConfig(collisionCfg, cfgPath, nil)
	require.ErrorIs(t, err, config.ErrCustomValidation)
	assert.Contains(t, err.Error(), "@a")
	assert.Contains(t, err.Error(), "@b")
	assert.Contains(t, err.Error(), "203.0.113.0/24")

	res, err = config.ReadConfigForStart(collisionCfg, cfgPath, nil)
	require.NoError(t, err)
	require.Len(t, res.ExcludedBlocks, 1)
	assert.Equal(t, configRoot, res.ExcludedBlocks[0].Path)
	assert.Contains(t, res.ExcludedBlocks[0].Cause.Error(), "203.0.113.0/24")
	assert.Nil(t, res.Tree.GetContainerPath(configRoot))
}

// VALIDATES: AC-15 -- validateDetectTree defers shared member, reference, and
// definition failures to referenceFailures so excludeInvalidServiceBlocks
// excludes an invalid policy/address-group[*] definition on pass 1 and attaches
// ExcludedBlock.LeftOut on pass 2.
// PREVENTS: preemptive scoped tree failure masking the broken definition's
// root cause and fix.
func TestScopedValidatorDefersReferenceErrors(t *testing.T) {
	ensureKernelIfaceBackend()
	cfgPath := filepath.Join(t.TempDir(), "ze.conf")
	badGroupCfg := `policy {
	address-group bad { cidr [ 203.0.113.5/24 ]; }
	address-group good { cidr [ 192.0.2.0/24 ]; }
}
ddos {
	detect {
		policy {
			rule @bad { action allow; }
		}
	}
}`
	_, err := config.ReadConfig(badGroupCfg, cfgPath, nil)
	require.ErrorIs(t, err, config.ErrCustomValidation)
	assert.Contains(t, err.Error(), "has host bits set")

	res, err := config.ReadConfigForStart(badGroupCfg, cfgPath, nil)
	require.NoError(t, err)
	require.Len(t, res.ExcludedBlocks, 2)
	defBlock, svcBlock := res.ExcludedBlocks[0], res.ExcludedBlocks[1]
	assert.True(t, defBlock.Definition)
	assert.Equal(t, "policy/address-group[bad]", defBlock.Path)
	assert.Equal(t, configRoot, svcBlock.Path)
	require.NotNil(t, svcBlock.LeftOut, "ddos/detect exclusion must carry LeftOut cause from bad group")
	assert.Equal(t, defBlock.Path, svcBlock.LeftOut.Path)
	assert.Contains(t, svcBlock.Cause.Error(), "has host bits set")
	assert.NotContains(t, svcBlock.Cause.Error(), "no address group")
	assert.Nil(t, res.Tree.GetContainerPath(configRoot))
	assert.Equal(t, []string{"good"}, res.Tree.GetContainer(policy.RootName).ListKeys("address-group"))

	// Direct check: validateDetectTree defers unknown name, host bits, and literal none key to referenceFailures.
	for _, snippet := range []string{
		`ddos { detect { policy { rule @missing { action allow; } } } }`,
		`ddos { detect { policy { rule 203.0.113.5/24 { action allow; } } } }`,
		`ddos { detect { policy { rule none { action allow; } } } }`,
	} {
		tree, parseErr := config.ParseTreeForValidation(snippet)
		require.NoError(t, parseErr, snippet)
		assert.NoError(t, validateDetectTree(tree), snippet)
	}

	// Direct check: a live-source group is deferred too, because the reference walk refuses it on this leaf,
	// and parsePolicyWithGroups still refuses it on its own via policygroup.ResolveStatic.
	const testLiveSource = "detect-test-live-source"
	_ = policygroup.RegisterSource(testLiveSource, func(string, map[string]any) ([]netip.Prefix, error) {
		return []netip.Prefix{netip.MustParsePrefix("203.0.113.0/24")}, nil
	})
	liveLookup := policygroup.FromSection(map[string]any{
		"address-group": map[string]any{
			"live": map[string]any{testLiveSource: "example.com"},
		},
	})
	assert.True(t, policy.DeferAddressValidationToReferenceWalk(policyRuleList, []string{"@live"}, liveLookup, true))
	_, err = parsePolicyWithGroups(map[string]any{
		"rule": map[string]any{"@live": map[string]any{"action": "allow"}},
	}, liveLookup)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "with source "+testLiveSource)
}
