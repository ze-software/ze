// Design: docs/architecture/rsvpte/mpls-rsvp-te.md -- local reservation authorization.
// Design: docs/architecture/config/yang-config-design.md -- Address group membership.
package rsvpte

import (
	"errors"
	"net/netip"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/slogutil"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

var registerRSVPTELiveSourceOnce sync.Once

const rsvpteTestLiveSourceNode = "rsvpte-test-live-src"

func ensureRSVPTELiveTestSource(t *testing.T) {
	t.Helper()
	var regErr error
	registerRSVPTELiveSourceOnce.Do(func() {
		regErr = policygroup.RegisterSource(rsvpteTestLiveSourceNode, func(string, map[string]any) ([]netip.Prefix, error) {
			return nil, errors.New("static RSVP-TE reader must never invoke a live source")
		})
	})
	require.NoError(t, regErr)
}

func testPolicyLookup(groups map[string]any) policygroup.Lookup {
	return policygroup.FromSection(map[string]any{"address-group": groups})
}

func reservationPolicyTree(rules map[string]any) map[string]any {
	return map[string]any{
		reservationPolicyKey: map[string]any{
			reservationRuleKey: rules,
		},
	}
}

// VALIDATES: AC-13 and Assumption A-4 -- reservation-policy sender-prefix and
// endpoint-prefix refuse prefixes with host bits set (naming the canonical
// network correction instead of masking) and normalize bare IPv4 hosts to /32.
// PREVENTS: silent host-bit masking hiding operator typos or rejecting bare IPv4 hosts.
func TestReservationPolicyRefusesHostBits(t *testing.T) {
	for _, field := range []string{reservationSenderKey, reservationEndpointKey} {
		t.Run("literal "+field, func(t *testing.T) {
			_, err := parseReservationPolicy(reservationPolicyTree(map[string]any{
				"0": map[string]any{
					"action": "permit",
					field:    "192.0.2.129/25",
				},
			}), policygroup.Lookup{})
			require.Error(t, err)
			var opErr *opererr.Error
			require.ErrorAs(t, err, &opErr, "host-bit refusal must be an operator error")
			assert.Contains(t, err.Error(), "rsvp-te reservation-policy rule 0 "+field)
			assert.Contains(t, err.Error(), "host bits")
			assert.Contains(t, err.Error(), "192.0.2.128/25")
		})

		t.Run("group "+field, func(t *testing.T) {
			lookup := testPolicyLookup(map[string]any{
				"bad": map[string]any{"cidr": []string{"192.0.2.129/25"}},
			})
			_, err := parseReservationPolicy(reservationPolicyTree(map[string]any{
				"10": map[string]any{
					"action": "deny",
					field:    "@bad",
				},
			}), lookup)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "host bits")
			assert.Contains(t, err.Error(), "192.0.2.128/25")
		})

		t.Run("bare IPv4 host "+field, func(t *testing.T) {
			pol, err := parseReservationPolicy(reservationPolicyTree(map[string]any{
				"10": map[string]any{"action": "deny", field: "192.0.2.1"},
				"20": map[string]any{"action": "permit"},
			}), policygroup.Lookup{})
			require.NoError(t, err)
			matchAddr := netip.MustParseAddr("192.0.2.1")
			belowAddr := netip.MustParseAddr("192.0.2.0")
			aboveAddr := netip.MustParseAddr("192.0.2.2")
			other := netip.MustParseAddr("198.51.100.1")
			if field == reservationSenderKey {
				assert.False(t, pol.allows(matchAddr, other), "bare IPv4 host must match exact /32 sender")
				assert.True(t, pol.allows(belowAddr, other), "address below /32 must not match")
				assert.True(t, pol.allows(aboveAddr, other), "address above /32 must not match")
			} else {
				assert.False(t, pol.allows(other, matchAddr), "bare IPv4 host must match exact /32 endpoint")
				assert.True(t, pol.allows(other, belowAddr), "address below /32 must not match")
				assert.True(t, pol.allows(other, aboveAddr), "address above /32 must not match")
			}
		})
	}
}

// VALIDATES: AC-6, AC-14, and AC-19 -- reservation-policy rules expand mixed
// IPv4+IPv6 @groups to their IPv4 members, treat literal none, @nobody, and
// IPv4-represented empty complements (`cidr [ 0.0.0.0/0 ]; invert yes;`) as
// never matching (falling through even on deny), and keep omitted sides as
// wildcards matching any address, across sender-prefix, endpoint-prefix, and
// both sides together.
// PREVENTS: explicit nobody becoming a wildcard or IPv6 members breaking mixed groups.
func TestReservationPolicyGroup(t *testing.T) {
	lookup := testPolicyLookup(map[string]any{
		"pe": map[string]any{
			"cidr": []string{"10.0.0.0/30", "2001:db8::/64"},
		},
		"peers": map[string]any{
			"cidr": []string{"10.0.0.0/30", "198.51.100.9", "2001:db8:2::/48"},
		},
		"nobody": map[string]any{
			"cidr": "none",
		},
		"empty-v4": map[string]any{
			"cidr":   []string{"0.0.0.0/0"},
			"invert": "yes",
		},
		"mixed-empty-v4": map[string]any{
			"cidr":   []string{"0.0.0.0/0", "2001:db8::/32"},
			"invert": "yes",
		},
		"not-pe": map[string]any{
			"cidr":   []string{"10.0.0.0/30"},
			"invert": "yes",
		},
	})

	inPE := netip.MustParseAddr("10.0.0.2")
	outPE := netip.MustParseAddr("10.0.0.9")
	peerHost := netip.MustParseAddr("198.51.100.9")
	otherEndpoint := netip.MustParseAddr("203.0.113.5")

	t.Run("mixed group sender-prefix", func(t *testing.T) {
		pol, err := parseReservationPolicy(reservationPolicyTree(map[string]any{
			"10": map[string]any{reservationSenderKey: "@pe", "action": "deny"},
			"20": map[string]any{"action": "permit"},
		}), lookup)
		require.NoError(t, err)
		assert.False(t, pol.allows(inPE, otherEndpoint), "10.0.0.2 in @pe must be denied")
		assert.True(t, pol.allows(outPE, otherEndpoint), "10.0.0.9 outside @pe must be permitted")
	})

	t.Run("mixed group endpoint-prefix", func(t *testing.T) {
		pol, err := parseReservationPolicy(reservationPolicyTree(map[string]any{
			"10": map[string]any{reservationEndpointKey: "@pe", "action": "deny"},
			"20": map[string]any{"action": "permit"},
		}), lookup)
		require.NoError(t, err)
		assert.False(t, pol.allows(otherEndpoint, inPE), "endpoint 10.0.0.2 in @pe must be denied")
		assert.True(t, pol.allows(otherEndpoint, outPE), "endpoint 10.0.0.9 outside @pe must be permitted")
	})

	t.Run("mixed groups on both sides", func(t *testing.T) {
		pol, err := parseReservationPolicy(reservationPolicyTree(map[string]any{
			"10": map[string]any{
				reservationSenderKey:   "@pe",
				reservationEndpointKey: "@peers",
				"action":               "deny",
			},
			"20": map[string]any{"action": "permit"},
		}), lookup)
		require.NoError(t, err)
		assert.False(t, pol.allows(inPE, peerHost), "sender in @pe and bare-host endpoint in @peers must be denied")
		assert.False(t, pol.allows(inPE, inPE), "sender in @pe and subnet endpoint in @peers must be denied")
		assert.True(t, pol.allows(inPE, otherEndpoint), "endpoint outside @peers must be permitted")
		assert.True(t, pol.allows(outPE, peerHost), "sender outside @pe must be permitted")
	})

	t.Run("inverted IPv4 group", func(t *testing.T) {
		pol, err := parseReservationPolicy(reservationPolicyTree(map[string]any{
			"10": map[string]any{reservationSenderKey: "@not-pe", "action": "deny"},
			"20": map[string]any{"action": "permit"},
		}), lookup)
		require.NoError(t, err)
		assert.True(t, pol.allows(inPE, otherEndpoint), "10.0.0.2 is excluded by inverted @not-pe")
		assert.False(t, pol.allows(outPE, otherEndpoint), "10.0.0.9 is matched by inverted @not-pe")
	})

	nobodyTokens := []struct {
		name  string
		token string
	}{
		{"literal none", "none"},
		{"group none", "@nobody"},
		{"IPv4 empty complement", "@empty-v4"},
		{"mixed IPv4 empty complement", "@mixed-empty-v4"},
	}

	for _, tc := range nobodyTokens {
		t.Run("nobody falls through/"+tc.name, func(t *testing.T) {
			// Sender side alone: deny rule matches nobody -> falls through to rule 20 permit.
			senderPol, err := parseReservationPolicy(reservationPolicyTree(map[string]any{
				"10": map[string]any{reservationSenderKey: tc.token, "action": "deny"},
				"20": map[string]any{"action": "permit"},
			}), lookup)
			require.NoError(t, err)
			assert.True(t, senderPol.allows(inPE, otherEndpoint))
			assert.True(t, senderPol.allows(outPE, otherEndpoint))

			// Endpoint side alone: deny rule matches nobody -> falls through to rule 20 permit.
			endpointPol, err := parseReservationPolicy(reservationPolicyTree(map[string]any{
				"10": map[string]any{reservationEndpointKey: tc.token, "action": "deny"},
				"20": map[string]any{"action": "permit"},
			}), lookup)
			require.NoError(t, err)
			assert.True(t, endpointPol.allows(otherEndpoint, inPE))
			assert.True(t, endpointPol.allows(otherEndpoint, outPE))

			// Both sides: one side matching + one side nobody -> still never matches.
			bothPol, err := parseReservationPolicy(reservationPolicyTree(map[string]any{
				"10": map[string]any{
					reservationSenderKey:   "@pe",
					reservationEndpointKey: tc.token,
					"action":               "deny",
				},
				"20": map[string]any{"action": "permit"},
			}), lookup)
			require.NoError(t, err)
			assert.True(t, bothPol.allows(inPE, otherEndpoint))
			assert.True(t, bothPol.allows(outPE, otherEndpoint))
		})
	}

	t.Run("omitted leaf matches any address", func(t *testing.T) {
		pol, err := parseReservationPolicy(reservationPolicyTree(map[string]any{
			"10": map[string]any{"action": "deny"},
			"20": map[string]any{"action": "permit"},
		}), lookup)
		require.NoError(t, err)
		assert.False(t, pol.allows(inPE, otherEndpoint), "omitted leaves on deny rule must deny all")
		assert.False(t, pol.allows(outPE, peerHost), "omitted leaves on deny rule must deny all")
	})
}

// VALIDATES: AC-6, AC-14, and AC-19 -- RSVP-TE refuses any nonempty value or
// group with no IPv4 member (including IPv6 literals, IPv6-only groups, and
// IPv6 empty complements `cidr [ ::/0 ]; invert yes;` checked via
// Contribution.HasIPv4 before EmptyComplements), sole empty groups, unknown
// groups, undelivered policy sections, and live sources on sender-prefix,
// endpoint-prefix, and both sides.
// PREVENTS: an IPv6-only empty complement silently slipping past the IPv4-only rule.
func TestReservationPolicyGroupNoIPv4(t *testing.T) {
	ensureRSVPTELiveTestSource(t)

	lookup := testPolicyLookup(map[string]any{
		"pe": map[string]any{
			"cidr": []string{"10.0.0.0/30"},
		},
		"v6only": map[string]any{
			"cidr": []string{"2001:db8::/64"},
		},
		"v6inv": map[string]any{
			"cidr":   []string{"2001:db8::/64"},
			"invert": "yes",
		},
		"empty-v6": map[string]any{
			"cidr":   []string{"::/0"},
			"invert": "yes",
		},
		"empty": map[string]any{},
		"live": map[string]any{
			rsvpteTestLiveSourceNode: "live-value",
		},
	})

	cases := []struct {
		name        string
		token       string
		lookup      policygroup.Lookup
		wantContain string
	}{
		{"IPv6 literal prefix", "2001:db8::/64", lookup, "IPv4"},
		{"IPv6 literal host", "2001:db8::1", lookup, "IPv4"},
		{"IPv6-only group", "@v6only", lookup, "no IPv4 member"},
		{"IPv6-only inverted group", "@v6inv", lookup, "no IPv4 member"},
		{"IPv6 empty complement", "@empty-v6", lookup, "no IPv4 member"},
		{"sole empty group", "@empty", lookup, "empty"},
		{"unknown group", "@missing", lookup, "no address group missing"},
		{"undelivered policy section", "@pe", policygroup.Lookup{}, "policy section was not delivered"},
		{"live source group", "@live", lookup, rsvpteTestLiveSourceNode},
	}

	for _, tc := range cases {
		for _, mode := range []string{reservationSenderKey, reservationEndpointKey, "both"} {
			t.Run(tc.name+"/"+mode, func(t *testing.T) {
				rule := map[string]any{"action": "deny"}
				switch mode {
				case reservationSenderKey:
					rule[reservationSenderKey] = tc.token
				case reservationEndpointKey:
					rule[reservationEndpointKey] = tc.token
				case "both":
					rule[reservationSenderKey] = "@pe"
					rule[reservationEndpointKey] = tc.token
				}
				_, err := parseReservationPolicy(reservationPolicyTree(map[string]any{"10": rule}), tc.lookup)
				require.Error(t, err, "expected refusal for %s on %s", tc.token, mode)
				var opErr *opererr.Error
				require.ErrorAs(t, err, &opErr, "refusal must be an operator error")
				assert.Contains(t, err.Error(), tc.wantContain)
			})
		}
	}
}

// VALIDATES: AC-14 and AC-15 -- rsvp-te declares ConfigReads=[policy],
// InProcessConfigVerifier, and service block "rsvp-te"; parses [rsvp-te, policy]
// and [policy, rsvp-te] identically; fails closed when policy is missing; ignores
// unrelated policy edits; applies group-only reloads without restarting
// unaffected sessions; cleanly rolls back to the previous policy/config; and
// clears interfaces, tunnels, and policy when the rsvp-te root is deleted.
// PREVENTS: section-order sensitivity, fail-open on missing policy, stale
// group rules after reload, or broken rollback.
func TestRSVPTESectionOrderAndRollback(t *testing.T) {
	reg := registry.Lookup(Namespace)
	require.NotNil(t, reg)
	assert.Contains(t, reg.ConfigReads, policy.RootName)
	assert.NotNil(t, reg.InProcessConfigVerifier)

	blockPath, serviceName, matched := config.MatchServiceBlock("rsvp-te/reservation-policy/rule[10]/sender-prefix")
	require.True(t, matched, "rsvp-te service block must match reservation-policy paths")
	assert.Equal(t, Namespace, blockPath)
	assert.Equal(t, "RSVP-TE", serviceName)

	rsvpSec := sdk.ConfigSection{
		Root: Namespace,
		Data: `{"rsvp-te":{"router-id":"10.0.0.1","interface":{"eth0":{"max-bandwidth":"1e9","max-reservable-bandwidth":"8e8"}},` +
			`"reservation-policy":{"rule":{"10":{"sender-prefix":"@pe","action":"deny"},"20":{"action":"permit"}}}}}`,
	}
	policySecA := sdk.ConfigSection{
		Root: policy.RootName,
		Data: `{"policy":{"address-group":{"pe":{"cidr":["10.0.0.8/30"]}}}}`,
	}
	policySecUnrelated := sdk.ConfigSection{
		Root: policy.RootName,
		Data: `{"policy":{"address-group":{"pe":{"cidr":["10.0.0.8/30","2001:db8::/64"]},"other":{"cidr":["203.0.113.0/24"]}}}}`,
	}
	policySecB := sdk.ConfigSection{
		Root: policy.RootName,
		Data: `{"policy":{"address-group":{"pe":{"cidr":["10.0.0.0/30"]}}}}`,
	}
	policySecBad := sdk.ConfigSection{
		Root: policy.RootName,
		Data: `{"policy":{"address-group":{"pe":{"cidr":["2001:db8::/64"]}}}}`,
	}

	// Both section orders must produce the exact same config.
	cfgForward, presentForward, err := parseConfigSections([]sdk.ConfigSection{rsvpSec, policySecA})
	require.NoError(t, err)
	require.True(t, presentForward)

	cfgReverse, presentReverse, err := parseConfigSections([]sdk.ConfigSection{policySecA, rsvpSec})
	require.NoError(t, err)
	require.True(t, presentReverse)
	assert.Equal(t, cfgForward, cfgReverse)

	// Missing policy section fails closed on @group.
	_, _, err = parseConfigSections([]sdk.ConfigSection{rsvpSec})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "policy section was not delivered")

	// Policy-only delivery reports present=false and no error.
	_, presentOnlyPolicy, err := parseConfigSections([]sdk.ConfigSection{policySecA})
	require.NoError(t, err)
	assert.False(t, presentOnlyPolicy)

	// Exercise the full transaction lifecycle with a live engine.
	log := slogutil.DiscardLogger()
	e, _, _ := testEngine(t, "10.0.0.1", nil)
	tx := newRSVPTETxState(log, e.table, e.admission)
	tx.attachEngine(e, nil)

	require.NoError(t, tx.configure([]sdk.ConfigSection{policySecA, rsvpSec}))
	e.setConfig(tx.currentConfig())

	senderA := netip.MustParseAddr("10.0.0.2")
	senderB := netip.MustParseAddr("10.0.0.99")
	endpoint := netip.MustParseAddr("10.0.0.1")

	// Seed two active egress LSPs: both are permitted under policySecA.
	for i, sender := range []netip.Addr{senderA, senderB} {
		psb := &pathStateBlock{
			Session:        sessionIPv4{TunnelEndpoint: endpoint, TunnelID: uint16(i + 1), ExtTunnelID: 1},
			SenderTemplate: senderTemplateIPv4{SenderAddr: sender, LSPID: 1},
			SenderTSpec:    FlowSpec{TokenRate: 1e6, TokenBucket: 1e6, PeakRate: 1e6},
			LabelRequest:   labelRequest{L3PID: 0x0800},
		}
		e.handlePacket(Packet{Src: sender, Payload: buildPath(psb, sender, 64)})
	}
	keyA := lspKey{TunnelEndpoint: endpoint, TunnelID: 1, ExtTunnelID: 1, SenderAddr: senderA, LSPID: 1}
	keyB := lspKey{TunnelEndpoint: endpoint, TunnelID: 2, ExtTunnelID: 1, SenderAddr: senderB, LSPID: 1}
	require.Equal(t, LSPStateUp, mustLSP(t, e, keyA).State)
	require.Equal(t, LSPStateUp, mustLSP(t, e, keyB).State)
	require.True(t, e.cfg().Policy.allows(senderA, endpoint))
	require.True(t, e.cfg().Policy.allows(senderB, endpoint))

	// Unrelated policy edit (new group + IPv6 member on mixed group): effective
	// config is equal, so apply is a no-op with no session churn.
	require.NoError(t, tx.verify([]sdk.ConfigSection{rsvpSec, policySecUnrelated}))
	require.NoError(t, tx.apply())
	assert.Equal(t, LSPStateUp, mustLSP(t, e, keyA).State)
	assert.Equal(t, LSPStateUp, mustLSP(t, e, keyB).State)
	assert.Nil(t, tx.previousCfg, "unchanged effective config must not record a replacement")

	// Invalid group-only edit fails verify and keeps the running state intact.
	require.Error(t, tx.verify([]sdk.ConfigSection{rsvpSec, policySecBad}))
	assert.ErrorIs(t, tx.apply(), sdk.ErrConfigApplyUnverified)
	assert.True(t, e.cfg().Policy.allows(senderA, endpoint))

	// Group-only reload denies senderA while keeping unaffected senderB and eth0.
	require.NoError(t, tx.verify([]sdk.ConfigSection{policySecB, rsvpSec}))
	require.NoError(t, tx.apply())
	assert.False(t, e.cfg().Policy.allows(senderA, endpoint), "group-only reload must deny 10.0.0.2")
	assert.True(t, e.cfg().Policy.allows(senderB, endpoint), "unaffected sender must stay permitted")
	assert.Equal(t, LSPStateUp, mustLSP(t, e, keyB).State, "unaffected LSP must stay up")
	_, eth0OK := e.admission.GetInterface("eth0")
	assert.True(t, eth0OK, "configured interface must stay intact")

	// Rollback after another participant fails apply restores policySecA cleanly.
	require.NoError(t, tx.rollback())
	assert.True(t, e.cfg().Policy.allows(senderA, endpoint), "rollback must restore previous policy")
	assert.True(t, e.cfg().Policy.allows(senderB, endpoint))
	assert.Equal(t, LSPStateUp, mustLSP(t, e, keyB).State, "unaffected LSP must survive rollback")
	_, eth0OK = e.admission.GetInterface("eth0")
	assert.True(t, eth0OK, "configured interface must survive rollback")

	// Deleting the rsvp-te root (delivered as "{}") clears interfaces and policy.
	deletedRSVP := sdk.ConfigSection{Root: Namespace, Data: "{}"}
	require.NoError(t, tx.verify([]sdk.ConfigSection{deletedRSVP, policySecB}))
	require.NoError(t, tx.apply())
	_, eth0OK = e.admission.GetInterface("eth0")
	assert.False(t, eth0OK, "deleting rsvp-te root must clear configured interfaces")
	assert.Empty(t, e.cfg().Policy.rules, "deleting rsvp-te root must clear reservation policy rules")
	assert.True(t, e.cfg().Policy.allows(senderA, endpoint), "cleared policy restores default permit")
}

// VALIDATES: AC-15 -- rsvp-te's scoped original-tree validator defers shared
// member/reference/definition errors (unknown group, host bits, sole empty
// group, malformed group, live-source group) to referenceFailures so
// excludeInvalidServiceBlocks excludes invalid policy/address-group[*]
// definitions on pass 1 and preserves ExcludedBlock.LeftOut cause propagation on
// pass 2, while enforcing RSVP-TE's IPv4-only family rule once ResolveStatic
// runs. The reservation parser keeps its own refusal of a live-source group.
// PREVENTS: preemptive consumer errors masking ExcludedBlock.LeftOut causes.
func TestRSVPTEScopedValidatorDefersReferenceErrors(t *testing.T) {
	ensureRSVPTELiveTestSource(t)

	buildTree := func(groups map[string]map[string]any, ruleFields map[string]string) *config.Tree {
		tree := config.NewTree()
		if len(groups) > 0 {
			pol := tree.GetOrCreateContainer(policy.RootName)
			for name, body := range groups {
				entry := config.NewTree()
				for k, v := range body {
					switch val := v.(type) {
					case []string:
						entry.SetSlice(k, val)
					case string:
						entry.Set(k, val)
					}
				}
				pol.AddListEntry("address-group", name, entry)
			}
		}
		rule := config.NewTree()
		rule.Set("action", "deny")
		for k, v := range ruleFields {
			rule.Set(k, v)
		}
		tree.GetOrCreateContainer(Namespace).
			GetOrCreateContainer(reservationPolicyKey).
			AddListEntry(reservationRuleKey, "10", rule)
		return tree
	}

	// Shared reference/member/definition errors MUST be deferred (return nil).
	deferredCases := []struct {
		name   string
		groups map[string]map[string]any
		fields map[string]string
	}{
		{
			name:   "unknown group",
			fields: map[string]string{reservationSenderKey: "@missing"},
		},
		{
			name:   "host bits literal",
			fields: map[string]string{reservationSenderKey: "192.0.2.129/25"},
		},
		{
			name:   "sole empty group",
			groups: map[string]map[string]any{"empty": {}},
			fields: map[string]string{reservationSenderKey: "@empty"},
		},
		{
			name:   "malformed group cidr host bits",
			groups: map[string]map[string]any{"broken": {"cidr": []string{"192.0.2.9/24"}}},
			fields: map[string]string{reservationSenderKey: "@broken"},
		},
		{
			name:   "malformed group invalid invert on empty",
			groups: map[string]map[string]any{"badinv": {"invert": "yes"}},
			fields: map[string]string{reservationEndpointKey: "@badinv"},
		},
		{
			name:   "live source group",
			groups: map[string]map[string]any{"live": {rsvpteTestLiveSourceNode: "live-value"}},
			fields: map[string]string{reservationSenderKey: "@live"},
		},
	}
	for _, tc := range deferredCases {
		t.Run("defers/"+tc.name, func(t *testing.T) {
			tree := buildTree(tc.groups, tc.fields)
			assert.NoError(t, validateRSVPTEReservationPolicy(tree),
				"scoped validator must defer shared error so referenceFailures runs")
		})
	}

	// The reservation parser refuses a live-source group on its own.
	liveLookup := policygroup.FromSection(map[string]any{
		"address-group": map[string]any{
			"live": map[string]any{rsvpteTestLiveSourceNode: "live-value"},
		},
	})
	_, liveErr := parseReservationPolicySide(formatReservationPolicyLeaf("10", reservationSenderKey), "@live", liveLookup)
	require.Error(t, liveErr)
	assert.Contains(t, liveErr.Error(), rsvpteTestLiveSourceNode)

	// Consumer-specific errors (IPv6-only, IPv6 empty complement) MUST be
	// enforced by the scoped validator.
	enforcedCases := []struct {
		name        string
		groups      map[string]map[string]any
		fields      map[string]string
		wantContain string
	}{
		{
			name:        "IPv6-only literal",
			fields:      map[string]string{reservationSenderKey: "2001:db8::/64"},
			wantContain: "IPv4",
		},
		{
			name:        "IPv6-only group",
			groups:      map[string]map[string]any{"v6": {"cidr": []string{"2001:db8::/64"}}},
			fields:      map[string]string{reservationSenderKey: "@v6"},
			wantContain: "no IPv4 member",
		},
		{
			name:        "IPv6 empty complement",
			groups:      map[string]map[string]any{"empty-v6": {"cidr": []string{"::/0"}, "invert": "yes"}},
			fields:      map[string]string{reservationEndpointKey: "@empty-v6"},
			wantContain: "no IPv4 member",
		},
	}
	for _, tc := range enforcedCases {
		t.Run("enforces/"+tc.name, func(t *testing.T) {
			tree := buildTree(tc.groups, tc.fields)
			err := validateRSVPTEReservationPolicy(tree)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.wantContain)
		})
	}

	// Valid cases MUST pass the scoped validator.
	validCases := []struct {
		name   string
		groups map[string]map[string]any
		fields map[string]string
	}{
		{
			name:   "mixed IPv4 and IPv6 group",
			groups: map[string]map[string]any{"pe": {"cidr": []string{"10.0.0.0/30", "2001:db8::/64"}}},
			fields: map[string]string{reservationSenderKey: "@pe"},
		},
		{
			name:   "literal none",
			fields: map[string]string{reservationSenderKey: "none"},
		},
		{
			name:   "group none",
			groups: map[string]map[string]any{"nobody": {"cidr": []string{"none"}}},
			fields: map[string]string{reservationEndpointKey: "@nobody"},
		},
		{
			name:   "IPv4 empty complement",
			groups: map[string]map[string]any{"empty-v4": {"cidr": []string{"0.0.0.0/0"}, "invert": "yes"}},
			fields: map[string]string{reservationSenderKey: "@empty-v4"},
		},
	}
	for _, tc := range validCases {
		t.Run("accepts/"+tc.name, func(t *testing.T) {
			tree := buildTree(tc.groups, tc.fields)
			assert.NoError(t, validateRSVPTEReservationPolicy(tree))
		})
	}

	// End-to-end startup exclusion proof: an invalid policy/address-group[*]
	// referenced by rsvp-te is dropped on pass 1 and rsvp-te is dropped on
	// pass 2 with ExcludedBlock.LeftOut pointing to that group definition.
	t.Run("startup exclusion preserves LeftOut cause", func(t *testing.T) {
		cfgText := `
policy {
	address-group broken {
		cidr [ 192.0.2.9/24 ];
	}
	address-group good {
		cidr [ 10.0.0.0/24 ];
	}
}
rsvp-te {
	router-id 10.0.0.1;
	reservation-policy {
		rule 10 {
			sender-prefix @broken;
			action deny;
		}
	}
}
`
		_, strictErr := config.ReadConfig(cfgText, "test.conf", nil)
		require.Error(t, strictErr, "strict load must refuse invalid group referenced by rsvp-te")

		startRes, err := config.ReadConfigForStart(cfgText, "test.conf", nil)
		require.NoError(t, err, "start load must exclude invalid group and rsvp-te instead of aborting boot")
		assert.Nil(t, startRes.Tree.GetContainer(Namespace), "rsvp-te must be excluded from startup tree")
		require.NotNil(t, startRes.Tree.GetContainer(policy.RootName).GetList("address-group")["good"],
			"unrelated valid group must survive startup exclusion")

		var rsvpBlock *config.ExcludedBlock
		for i := range startRes.ExcludedBlocks {
			if startRes.ExcludedBlocks[i].Path == Namespace {
				rsvpBlock = &startRes.ExcludedBlocks[i]
			}
		}
		require.NotNil(t, rsvpBlock, "rsvp-te exclusion must be recorded")
		require.NotNil(t, rsvpBlock.LeftOut, "rsvp-te exclusion must propagate ExcludedBlock.LeftOut")
		assert.Equal(t, "policy/address-group[broken]", rsvpBlock.LeftOut.Path)
	})

	// End-to-end startup exclusion proof for RSVP-TE's own IPv4-only refusal:
	// rsvp-te is excluded while the valid IPv6 group definition survives.
	t.Run("startup exclusion for IPv6 empty complement keeps policy group", func(t *testing.T) {
		cfgText := `
policy {
	address-group empty-v6 {
		cidr [ ::/0 ];
		invert yes;
	}
}
rsvp-te {
	router-id 10.0.0.1;
	reservation-policy {
		rule 10 {
			sender-prefix @empty-v6;
			action deny;
		}
	}
}
`
		_, strictErr := config.ReadConfig(cfgText, "test.conf", nil)
		require.Error(t, strictErr, "strict load must refuse IPv6 empty complement in rsvp-te")

		startRes, err := config.ReadConfigForStart(cfgText, "test.conf", nil)
		require.NoError(t, err, "start load must exclude only rsvp-te")
		assert.Nil(t, startRes.Tree.GetContainer(Namespace), "rsvp-te must be excluded from startup tree")
		require.NotNil(t, startRes.Tree.GetContainer(policy.RootName).GetList("address-group")["empty-v6"],
			"valid IPv6 policy group must remain in startup tree")
		require.Len(t, startRes.ExcludedBlocks, 1)
		assert.Equal(t, Namespace, startRes.ExcludedBlocks[0].Path)
		assert.Contains(t, startRes.ExcludedBlocks[0].Cause.Error(), "no IPv4 member")
	})
}

// VALIDATES: parseConfigSections accepts a multi-rule reservation-policy lowered
// through Tree.ToPluginMap + BuildPluginConfigSections, which emits the synthetic
// configorder "@rule" metadata key beside the "rule" map.
// PREVENTS: regression to `rsvp-te: reservation-policy: unknown setting "@rule"`
// when parsing real lowered configs with two or more reservation-policy rules.
func TestReservationPolicyMultiRulePluginMapOrderKey(t *testing.T) {
	cfgText := `
policy {
	address-group pe {
		cidr [ 10.0.0.0/30 2001:db8::/64 ];
	}
}
rsvp-te {
	router-id 10.0.0.1;
	reservation-policy {
		default-action deny;
		rule 20 {
			action permit;
		}
		rule 10 {
			sender-prefix @pe;
			action deny;
		}
	}
}
`
	tree, err := config.ParseTreeForValidation(cfgText)
	require.NoError(t, err)

	pluginMap := tree.ToPluginMap()
	rsvpMap, ok := pluginMap[Namespace].(map[string]any)
	require.True(t, ok)
	polMap, ok := rsvpMap[reservationPolicyKey].(map[string]any)
	require.True(t, ok)
	require.Contains(t, polMap, "@rule", "ToPluginMap must emit @rule order key for multi-rule list")

	sections, err := config.BuildPluginConfigSections(pluginMap, []string{Namespace, policy.RootName})
	require.NoError(t, err)

	cfg, present, err := parseConfigSections(sections)
	require.NoError(t, err)
	require.True(t, present)
	assert.False(t, cfg.Policy.allows(netip.MustParseAddr("10.0.0.2"), netip.MustParseAddr("10.0.0.1")),
		"rule 10 (numeric order before rule 20) must deny sender in @pe")
	assert.True(t, cfg.Policy.allows(netip.MustParseAddr("10.0.0.9"), netip.MustParseAddr("10.0.0.1")),
		"rule 20 must permit sender outside @pe")
}

// TestRSVPTERouterIDRestartDoctorFinding verifies that the runtime doctor check
// reports doctor-rsvpte-router-id-restart when a live reload changes router-id
// and clears the finding once router-id is restored to the running value.
func TestRSVPTERouterIDRestartDoctorFinding(t *testing.T) {
	log := slogutil.DiscardLogger()
	e, _, _ := testEngine(t, "10.0.0.1", nil)
	tx := newRSVPTETxState(log, e.table, e.admission)
	tx.attachEngine(e, nil)

	secInit := sdk.ConfigSection{Root: Namespace, Data: `{"rsvp-te":{"router-id":"10.0.0.1"}}`}
	secMoved := sdk.ConfigSection{Root: Namespace, Data: `{"rsvp-te":{"router-id":"10.0.0.2"}}`}

	require.NoError(t, tx.configure([]sdk.ConfigSection{secInit}))
	assert.Empty(t, tx.routerIDDoctorFindings())

	require.NoError(t, tx.verify([]sdk.ConfigSection{secMoved}))
	require.NoError(t, tx.apply())
	findings := tx.routerIDDoctorFindings()
	require.Len(t, findings, 1)
	assert.Equal(t, codeDoctorRSVPTERouterIDRestart, findings[0].Code)
	assert.Equal(t, "warning", findings[0].Severity)
	assert.Contains(t, findings[0].Message, "10.0.0.1")
	assert.Contains(t, findings[0].Message, "10.0.0.2")
	assert.Equal(t, "ze request restart", findings[0].Fix)

	// Reverting router-id back to the running value clears the finding.
	require.NoError(t, tx.verify([]sdk.ConfigSection{secInit}))
	require.NoError(t, tx.apply())
	assert.Empty(t, tx.routerIDDoctorFindings())
}
