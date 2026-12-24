// Design: docs/guide/bgp-role.md -- peers that declare no role
// Detail: doctor.go -- checkRolelessPeers and its registration
package role

import (
	"bytes"
	"context"
	"log/slog"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	_ "github.com/ze-software/ze/internal/component/bgp/yang"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// The tests below parse the config text an operator types through the YANG
// the daemon loads: the bgp module (blank import) and this plugin's role
// module (register.go), so the role container reaches the tree.

// parsedRoleTree parses a configuration through the same YANG the daemon loads.
func parsedRoleTree(t *testing.T, text string) *config.Tree {
	t.Helper()
	tree, err := config.ParseTreeWithYANG(text, nil)
	require.NoError(t, err, "fixture config must parse: these tests are about the report, not the schema")
	return tree
}

// doctorContext hands a tree to a check the way the doctor runner does.
func doctorContext(tree *config.Tree) registry.DoctorCheckContext {
	return registry.DoctorCheckContext{Tree: tree}
}

// rolelessPeerConfig carries two eBGP peers with no RFC 9234 role, one with a
// role, and one iBGP peer.
const rolelessPeerConfig = `
bgp {
    router-id 1.2.3.4;
    session {
        asn {
            local 65000
        }
    }
    peer unbound-a {
        connection { remote { ip 10.0.0.1 } local { ip auto } }
        session { asn { remote 65001 } }
    }
    peer unbound-b {
        connection { remote { ip 10.0.0.2 } local { ip auto } }
        session { asn { remote 65002 } }
    }
    peer bound {
        connection { remote { ip 10.0.0.3 } local { ip auto } }
        session { asn { remote 65003 } }
        role {
            import customer
        }
    }
    peer ibgp {
        connection { remote { ip 10.0.0.4 } local { ip auto } }
        session { asn { remote 65000 } }
    }
}
`

// TestDoctorCheckRolelessPeersReportsEveryPeer drives the registered check over
// a config with two roleless eBGP peers.
//
// VALIDATES: AC-35. `ze doctor` enumerates every peer that declares no RFC
// 9234 role, under its own diagnostic code, as one aggregated warning, and the
// set is exactly the one rolelessPeers names (the set the config warning logs).
// PREVENTS: the role gap staying invisible on the operator-facing readiness
// path, and a doctor report naming other peers than the warning does.
func TestDoctorCheckRolelessPeersReportsEveryPeer(t *testing.T) {
	tree := parsedRoleTree(t, rolelessPeerConfig)

	names, err := rolelessPeersFromTree(tree)
	require.NoError(t, err)
	assert.Equal(t, []string{"unbound-a", "unbound-b"}, names,
		"only the eBGP peers that declare no role are reported")

	diags := checkRolelessPeers(doctorContext(tree))
	require.Len(t, diags, 1, "one aggregated diagnostic, never one per peer")
	assert.Equal(t, "doctor-bgp-peer-no-role", diags[0].Code)
	assert.Equal(t, string(diagnostic.SeverityWarning), diags[0].Severity,
		"the config loads and the daemon starts on it, so this is not an error")
	assert.Contains(t, diags[0].Message, "unbound-a, unbound-b")
	assert.NotContains(t, diags[0].Message, "bound,", "a peer that declares a role is not named")
	assert.NotContains(t, diags[0].Message, "ibgp")
}

// TestDoctorCheckRolelessPeersIsRegistered reads the check back from the
// plugin registry the doctor runner reads.
//
// VALIDATES: the check reaches `ze doctor` under the name, phase and code the
// engine table carried before it moved here.
// PREVENTS: a check that exists and is never run.
func TestDoctorCheckRolelessPeersIsRegistered(t *testing.T) {
	for _, check := range registry.PluginDoctorChecks() {
		if check.Name != "bgp-peer-no-role" {
			continue
		}
		assert.Equal(t, rolePluginName, check.PluginName)
		assert.Equal(t, []string{"doctor-bgp-peer-no-role"}, check.Codes)
		require.NotNil(t, check.Check)
		assert.Len(t, check.Check(doctorContext(parsedRoleTree(t, rolelessPeerConfig))), 1)
		return
	}
	t.Fatal("bgp-role registers no bgp-peer-no-role doctor check")
}

// TestDoctorCheckRolelessPeersSilentWhenEveryPeerDeclaresOne is the negative
// half.
//
// VALIDATES: a config whose peers all declare a role produces no diagnostic,
// and so do a tree with no bgp block and no tree at all.
// PREVENTS: a permanent warning that operators learn to ignore.
func TestDoctorCheckRolelessPeersSilentWhenEveryPeerDeclaresOne(t *testing.T) {
	text := `
bgp {
    router-id 1.2.3.4;
    session { asn { local 65000 } }
    peer bound {
        connection { remote { ip 10.0.0.3 } local { ip auto } }
        session { asn { remote 65003 } }
        role { import customer }
    }
}
`
	assert.Empty(t, checkRolelessPeers(doctorContext(parsedRoleTree(t, text))))
	assert.Empty(t, checkRolelessPeers(doctorContext(config.NewTree())))
	assert.Empty(t, checkRolelessPeers(registry.DoctorCheckContext{}))
}

// TestRolelessPeersFromTreeIsSilentWithoutBGP checks the answer for a tree
// that carries no bgp block.
//
// VALIDATES: no names and no error, rather than a panic or an invented peer.
// PREVENTS: `ze doctor` reporting a role gap for a config that has no BGP.
func TestRolelessPeersFromTreeIsSilentWithoutBGP(t *testing.T) {
	names, err := rolelessPeersFromTree(config.NewTree())
	require.NoError(t, err)
	assert.Empty(t, names)
}

// peerConfigWithTwoPeers carries two roleless eBGP peers. A test that wants an
// inactive one marks it after parsing (treeWithInactivePeer): the parser prunes
// an `inactive:` entry itself, so the flag has to be set on the tree the check
// receives for the prune inside the check to have anything to drop.
const peerConfigWithTwoPeers = `
bgp {
	router-id 1.2.3.4;
	session { asn { local 65001; } }
	peer active {
		connection {
			remote { ip 10.0.0.2; }
			local { ip 10.0.0.1; }
		}
		session {
			asn { remote 65002; }
			family { ipv4/unicast { prefix { maximum 10000; } } }
		}
	}
	peer disabled {
		connection {
			remote { ip 10.0.0.3; }
			local { ip 10.0.0.1; }
		}
		session {
			asn { remote 65003; }
			family { ipv4/unicast { prefix { maximum 10000; } } }
		}
	}
}
`

// peerNames lists the peers a tree still carries, inactive ones included.
func peerNames(tree *config.Tree) []string {
	var names []string
	for _, p := range tree.GetContainer("bgp").GetListOrdered("peer") {
		names = append(names, p.Key)
	}
	return names
}

// TestDoctorCheckRolelessPeersDoesNotMutateTree runs the check over a config
// with an inactive roleless peer, then reads the caller's tree.
//
// VALIDATES: the check prunes a CLONE, and the prune is real: the inactive
// peer, which declares no role, is not named.
// PREVENTS: the defect doctorCheckBGPPeerConfig shipped with. The prune works
// in place, and the doctor runner's tree is shared with every later check.
func TestDoctorCheckRolelessPeersDoesNotMutateTree(t *testing.T) {
	tree := parsedRoleTree(t, peerConfigWithTwoPeers)
	for _, p := range tree.GetContainer("bgp").GetListOrdered("peer") {
		if p.Key == "disabled" {
			p.Value.SetInactive(true)
		}
	}
	require.Equal(t, []string{"active", "disabled"}, peerNames(tree))

	diags := checkRolelessPeers(doctorContext(tree))

	assert.Equal(t, []string{"active", "disabled"}, peerNames(tree),
		"the caller's tree must survive the check")
	require.Len(t, diags, 1)
	assert.Contains(t, diags[0].Message, "active")
	assert.NotContains(t, diags[0].Message, "disabled",
		"an inactive peer runs no session, so it is not named")
}

// dynamicGroupRoleConfig builds a config carrying two listen-range groups: one
// that declares no RFC 9234 role and one that declares `rs`. A dynamic group
// states no remote AS, so it is the shape a report keyed on the AS drops.
func dynamicGroupRoleConfig() string {
	return `
bgp {
    router-id 1.2.3.4;
    session {
        asn {
            local 65000
        }
    }
    group ix-unbound {
        connection {
            remote { ip dynamic; connect false; range 10.0.0.0/8; }
            local  { ip 10.0.0.1; accept true; }
        }
    }
    group ix-bound {
        connection {
            remote { ip dynamic; connect false; range 10.1.0.0/16; }
            local  { ip 10.0.0.1; accept true; }
        }
        role {
            import rs
        }
    }
}
`
}

// TestRolelessDynamicGroupIsReported drives a listen-range group that declares
// no role through the set `ze doctor` and the config warning both read.
//
// VALIDATES: a dynamic group with no RFC 9234 role is named. Its remote AS
// arrives in the OPEN (RFC 4271 Section 4.2), so the config holds none and the
// session can still be eBGP.
// PREVENTS: the IXP route-server shape this report exists for being the one
// shape it never reports. A predicate that reads a missing AS as iBGP drops
// every listen range, and neither the warning nor `ze doctor` would say a word.
func TestRolelessDynamicGroupIsReported(t *testing.T) {
	names, err := rolelessPeersFromTree(parsedRoleTree(t, dynamicGroupRoleConfig()))
	require.NoError(t, err)

	assert.Contains(t, names, "ix-unbound",
		"a listen range that declares no role is unbound, and Ze cannot know its AS until the OPEN")
}

// TestDynamicGroupWithRoleIsNotReported is the other half: a group that states
// the relationship owes no report.
//
// VALIDATES: the role a dynamic group declares is read off the group
// (parseRoleFromMap), so declaring one silences the report.
// PREVENTS: a warning naming every listen range whatever its config says, which
// an operator learns to ignore.
func TestDynamicGroupWithRoleIsNotReported(t *testing.T) {
	names, err := rolelessPeersFromTree(parsedRoleTree(t, dynamicGroupRoleConfig()))
	require.NoError(t, err)

	require.NotEmpty(t, names,
		"the roleless group in the same config is reported, so an empty answer is the report being dead rather than the role being read")
	assert.NotContains(t, names, "ix-bound",
		"a group that declares `rs` states its relationship, so nothing is unbound")
}

// recordingRoleIssuePublisher captures transient issues raised through
// issuequeue.Queue in tests.
type recordingRoleIssuePublisher struct {
	mu     sync.Mutex
	raised []sdk.Issue
}

func (p *recordingRoleIssuePublisher) RaiseIssue(_ context.Context, issue sdk.Issue) error {
	p.mu.Lock()
	p.raised = append(p.raised, issue)
	p.mu.Unlock()
	return nil
}

func (p *recordingRoleIssuePublisher) ClearIssue(_ context.Context, _, _ string) error {
	return nil
}

func (p *recordingRoleIssuePublisher) issues() []sdk.Issue {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]sdk.Issue, len(p.raised))
	copy(out, p.raised)
	return out
}

func installRoleIssueRecorder(t *testing.T) (*recordingRoleIssuePublisher, *issuequeue.Queue) {
	t.Helper()
	pub := &recordingRoleIssuePublisher{}
	q := issuequeue.Start(pub)
	prev := testRun.issues.Swap(q)
	t.Cleanup(func() {
		testRun.issues.CompareAndSwap(q, prev)
		q.Stop()
	})
	return pub, q
}

func setRoleClock(t *testing.T, now *time.Time) {
	t.Helper()
	prev := testRun.now
	testRun.now = func() time.Time { return *now }
	t.Cleanup(func() { testRun.now = prev })
}

// TestDoctorRuntimeRoleRoutesDroppedWindow proves AC-58: role/OTC route drops
// are reported as warnings under doctor-bgp-role-routes-dropped with peer,
// reason, and 1-hour count, and expire once 1 hour elapses.
//
// VALIDATES: AC-58 runtime doctor reporting, 1-hour rolling window, Warn code
// tag, and clean state when drops age out.
// PREVENTS: silent role/OTC route drops or stale drop warnings that never clear.
func TestDoctorRuntimeRoleRoutesDroppedWindow(t *testing.T) {
	resetDropWarnedForTest()
	resetRoleMismatchesForTest()
	t.Cleanup(func() {
		resetDropWarnedForTest()
		resetRoleMismatchesForTest()
	})

	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	setRoleClock(t, &now)
	logBuf := captureRoleLog(t)

	// Healthy before any drops.
	diags, err := answerRuntimeDoctorCheck(roleRuntimeDoctorName)
	require.NoError(t, err)
	assert.Empty(t, diags)

	// Unknown check name is refused.
	_, err = answerRuntimeDoctorCheck("bgp-role-unknown")
	require.Error(t, err)

	peer := netip.MustParseAddr("192.0.2.10")
	recordDrop(dropLeak, peer, roleCustomer)
	now = now.Add(10 * time.Minute)
	recordDrop(dropLeak, peer, roleCustomer)
	recordDrop(dropOTCPresent, peer, roleProvider)

	assert.Contains(t, logBuf.String(), "code="+codeDoctorBGPRoleRoutesDropped)

	// 49 minutes after first drop: both reasons active (leak=2, otc-present=1).
	now = now.Add(39 * time.Minute)
	diags, err = answerRuntimeDoctorCheck(roleRuntimeDoctorName)
	require.NoError(t, err)
	require.Len(t, diags, 2)

	for _, d := range diags {
		assert.Equal(t, codeDoctorBGPRoleRoutesDropped, d.Code)
		assert.NotNil(t, diagnostic.Lookup(d.Code), "code must be registered")
		assert.Equal(t, string(diagnostic.SeverityWarning), d.Severity)
		assert.Contains(t, d.Message, "192.0.2.10")
		assert.Equal(t, "ze show bgp peer | limit ip 192.0.2.10", d.Fix)
		assert.NotContains(t, d.Fix, "\n")
	}
	assert.Contains(t, diags[0].Message, reasonLabelLeak)
	assert.Contains(t, diags[0].Message, "dropped 2 routes")
	assert.Contains(t, diags[1].Message, reasonLabelOTCPresent)
	assert.Contains(t, diags[1].Message, "dropped 1 route ")

	// Advance past first drop's 1-hour mark (12:00 + 61m = 13:01): second drop
	// at 12:10 is still within 1h so leak drops to 1.
	now = time.Date(2026, 6, 1, 13, 1, 0, 0, time.UTC)
	diags, err = answerRuntimeDoctorCheck(roleRuntimeDoctorName)
	require.NoError(t, err)
	require.Len(t, diags, 2)
	assert.Contains(t, diags[0].Message, "dropped 1 route ")

	// Advance past all drops' 1-hour window (13:11): check is clean again.
	now = time.Date(2026, 6, 1, 13, 11, 0, 0, time.UTC)
	diags, err = answerRuntimeDoctorCheck(roleRuntimeDoctorName)
	require.NoError(t, err)
	assert.Empty(t, diags, "drops older than 1 hour must not be reported")
}

// TestDoctorRuntimeRoleMismatchLifecycle proves AC-59: Role Mismatch OPEN
// refusals are recorded per peer, reported as SeverityError with local/received
// roles and a single-command Fix naming the peer's role leaf, and cleared when
// the peer validates cleanly or is removed.
//
// VALIDATES: AC-59 recording, Warn code tag, provisional isolation, clean OPEN
// clearing, and peer-removal clearing.
// PREVENTS: hidden Role Mismatch refusals or stale errors after recovery.
func TestDoctorRuntimeRoleMismatchLifecycle(t *testing.T) {
	resetRoleState(t)
	resetDropWarnedForTest()
	resetRoleMismatchesForTest()
	t.Cleanup(func() {
		resetDropWarnedForTest()
		resetRoleMismatchesForTest()
	})

	configs := map[string]*peerRoleConfig{
		"192.0.2.1": {role: roleProvider},
		"192.0.2.2": {role: roleCustomer},
	}
	nameToIP := map[string]string{
		"cust-a": "192.0.2.1",
		"prov-b": "192.0.2.2",
	}
	setFilterState(configs, nameToIP)
	logBuf := captureRoleLog(t)

	// Provisional mismatch must not record active state.
	provInput := &sdk.ValidateOpenInput{
		Peer:        "cust-a",
		Provisional: true,
		Remote: sdk.ValidateOpenMessage{
			Capabilities: []sdk.ValidateOpenCapability{{Code: roleCapCode, Hex: "00"}},
		},
	}
	provOut := applyValidateOpen(configs, nameToIP, provInput)
	require.False(t, provOut.Accept)
	diags, err := answerRuntimeDoctorCheck(roleRuntimeDoctorName)
	require.NoError(t, err)
	assert.Empty(t, diags, "provisional OPEN refusal must not record a runtime mismatch")

	// Selected mismatch (local=provider, remote=provider).
	mismatchInput := &sdk.ValidateOpenInput{
		Peer:       "cust-a",
		Generation: 5,
		Remote: sdk.ValidateOpenMessage{
			Capabilities: []sdk.ValidateOpenCapability{{Code: roleCapCode, Hex: "00"}},
		},
	}
	out := applyValidateOpen(configs, nameToIP, mismatchInput)
	require.False(t, out.Accept)
	assert.Contains(t, logBuf.String(), "code="+codeDoctorBGPRoleMismatch)

	diags, err = answerRuntimeDoctorCheck(roleRuntimeDoctorName)
	require.NoError(t, err)
	require.Len(t, diags, 1)
	assert.Equal(t, codeDoctorBGPRoleMismatch, diags[0].Code)
	assert.NotNil(t, diagnostic.Lookup(diags[0].Code))
	assert.Equal(t, string(diagnostic.SeverityError), diags[0].Severity)
	assert.Contains(t, diags[0].Message, "cust-a")
	assert.Contains(t, diags[0].Message, roleProvider)
	assert.Contains(t, diags[0].Message, "received role: provider")
	assert.Equal(t, "set bgp peer cust-a role import <role>", diags[0].Fix)
	assert.NotContains(t, diags[0].Fix, "\n")

	// Valid OPEN for cust-a (remote=customer, 0x03) clears its mismatch.
	validInput := &sdk.ValidateOpenInput{
		Peer:       "cust-a",
		Generation: 6,
		Remote: sdk.ValidateOpenMessage{
			Capabilities: []sdk.ValidateOpenCapability{{Code: roleCapCode, Hex: "03"}},
		},
	}
	out = applyValidateOpen(configs, nameToIP, validInput)
	require.True(t, out.Accept)
	diags, err = answerRuntimeDoctorCheck(roleRuntimeDoctorName)
	require.NoError(t, err)
	assert.Empty(t, diags, "clean OPEN must clear the peer's recorded mismatch")

	// Mismatch on prov-b, then peer removed from reactor clears it.
	mismatchB := &sdk.ValidateOpenInput{
		Peer:       "prov-b",
		Generation: 7,
		Remote: sdk.ValidateOpenMessage{
			Capabilities: []sdk.ValidateOpenCapability{{Code: roleCapCode, Hex: "03"}},
		},
	}
	require.False(t, applyValidateOpen(configs, nameToIP, mismatchB).Accept)
	diags, err = answerRuntimeDoctorCheck(roleRuntimeDoctorName)
	require.NoError(t, err)
	require.Len(t, diags, 1)

	forgetRemovedPeer(filterapi.PeerFilterInfo{Name: "prov-b", Address: netip.MustParseAddr("192.0.2.2")}, 8)
	diags, err = answerRuntimeDoctorCheck(roleRuntimeDoctorName)
	require.NoError(t, err)
	assert.Empty(t, diags, "removing peer must clear its recorded mismatch")
}

// TestDoctorCheckRoleConfigUnappliedAddressAndGroupPlaceholder proves AC-60:
// bgp-role-config reports SeverityError for a role-configured peer without a
// usable static remote IP and skips dynamic group templates.
//
// VALIDATES: AC-60 registration, error reporting, dynamic group template
// exemption, and clean healthy config.
// PREVENTS: silent inert role config on peers with no usable remote IP.
func TestDoctorCheckRoleConfigUnappliedAddressAndGroupPlaceholder(t *testing.T) {
	foundCheck := false
	for _, check := range registry.PluginDoctorChecks() {
		if check.Name == "bgp-role-config" {
			foundCheck = true
			assert.Equal(t, rolePluginName, check.PluginName)
			assert.Equal(t, rpc.DoctorPhasePostConfig, check.Phase)
			assert.Equal(t, []string{codeDoctorBGPRoleConfigUnapplied}, check.Codes)
		}
	}
	require.True(t, foundCheck, "bgp-role must register bgp-role-config post-config check")
	assert.NotNil(t, diagnostic.Lookup(codeDoctorBGPRoleConfigUnapplied))

	// Healthy config including a dynamic group template: no diagnostics.
	healthyTree := parsedRoleTree(t, `
bgp {
    router-id 1.2.3.4;
    session { asn { local 65000 } }
    peer good {
        connection { remote { ip 10.0.0.1 } local { ip auto } }
        session { asn { remote 65001 } }
        role { import customer }
    }
    group ix {
        connection {
            remote { ip dynamic; connect false; range 10.1.0.0/24; }
            local  { ip 10.0.0.1; accept true; }
        }
        role { import rs }
    }
}
`)
	assert.Empty(t, checkRoleConfigUnapplied(doctorContext(healthyTree)),
		"dynamic group template and static peer with remote IP must produce no error")

	// Unusable remote IP: peer named "my-upstream" without connection remote ip,
	// and a named peer inside a dynamic group inheriting "dynamic".
	badTree := config.NewTree()
	bgpNode := badTree.GetOrCreateContainer("bgp")
	p1 := config.NewTree()
	p1.GetOrCreateContainer("role").Set("import", "provider")
	bgpNode.AddListEntry("peer", "my-upstream", p1)

	grp := config.NewTree()
	grp.GetOrCreateContainer("connection").GetOrCreateContainer("remote").Set("ip", "dynamic")
	grp.GetOrCreateContainer("role").Set("import", "rs")
	p2 := config.NewTree()
	p2.GetOrCreateContainer("role").Set("import", "customer")
	grp.AddListEntry("peer", "dyn-named", p2)
	bgpNode.AddListEntry("group", "ix", grp)

	diags := checkRoleConfigUnapplied(doctorContext(badTree))
	require.Len(t, diags, 2, "both named peers without static IP reported; dynamic group template skipped")
	for _, d := range diags {
		assert.Equal(t, codeDoctorBGPRoleConfigUnapplied, d.Code)
		assert.Equal(t, string(diagnostic.SeverityError), d.Severity)
		assert.NotEmpty(t, d.Fix)
		assert.NotContains(t, d.Fix, "\n")
	}
	assert.Contains(t, diags[0].Message, "dyn-named")
	assert.Contains(t, diags[0].Fix, "set bgp group ix peer dyn-named connection remote ip <ip>")
	assert.Contains(t, diags[1].Message, "my-upstream")
	assert.Contains(t, diags[1].Fix, "set bgp peer my-upstream connection remote ip <ip>")
}

// TestRoleVerifyAndDoctorRefuseInvalidRoleAndExportTokens proves AC-66:
// verifyRoleConfig refuses invalid role values and unrecognized or non-string
// export tokens naming the value and valid forms, and checkRoleConfigUnapplied
// reports the same conditions as SeverityError.
//
// VALIDATES: AC-66 exact-or-reject commit refusal and local doctor check.
// PREVENTS: typos in role or export tokens being silently accepted.
func TestRoleVerifyAndDoctorRefuseInvalidRoleAndExportTokens(t *testing.T) {
	cases := []struct {
		name      string
		data      string
		wantValue string
		wantValid string
	}{
		{
			name:      "invalid_role_import",
			data:      `{"bgp":{"peer":{"edge":{"connection":{"remote":{"ip":"192.0.2.1"}},"role":{"import":"transit"}}}}}`,
			wantValue: "transit",
			wantValid: validRolesList,
		},
		{
			name:      "unrecognized_export_string",
			data:      `{"bgp":{"peer":{"edge":{"connection":{"remote":{"ip":"192.0.2.1"}},"role":{"import":"provider","export":"all"}}}}}`,
			wantValue: "all",
			wantValid: validExportTokensList,
		},
		{
			name:      "unrecognized_export_array_item",
			data:      `{"bgp":{"peer":{"edge":{"connection":{"remote":{"ip":"192.0.2.1"}},"role":{"import":"provider","export":["default","bogus"]}}}}}`,
			wantValue: "bogus",
			wantValid: validExportTokensList,
		},
		{
			name:      "non_string_export_item",
			data:      `{"bgp":{"peer":{"edge":{"connection":{"remote":{"ip":"192.0.2.1"}},"role":{"import":"provider","export":["default",42]}}}}}`,
			wantValue: "42",
			wantValid: validExportTokensList,
		},
		{
			name:      "non_string_export_scalar",
			data:      `{"bgp":{"peer":{"edge":{"connection":{"remote":{"ip":"192.0.2.1"}},"role":{"import":"provider","export":true}}}}}`,
			wantValue: "true",
			wantValid: validExportTokensList,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := verifyRoleConfig([]sdk.ConfigSection{{Root: configRootBGP, Data: tc.data}})
			require.Error(t, err, "verifyRoleConfig must refuse invalid role/export config")
			assert.Contains(t, err.Error(), tc.wantValue)
			assert.Contains(t, err.Error(), tc.wantValid)
		})
	}

	// Verify local doctor check on a tree holding invalid role & export values.
	badTree := config.NewTree()
	p := config.NewTree()
	p.GetOrCreateContainer("connection").GetOrCreateContainer("remote").Set("ip", "192.0.2.1")
	r := p.GetOrCreateContainer("role")
	r.Set("import", "bogus-role")
	r.Set("export", "bogus-export")
	badTree.GetOrCreateContainer("bgp").AddListEntry("peer", "edge", p)

	diags := checkRoleConfigUnapplied(doctorContext(badTree))
	require.Len(t, diags, 2)
	for _, d := range diags {
		assert.Equal(t, codeDoctorBGPRoleConfigUnapplied, d.Code)
		assert.Equal(t, string(diagnostic.SeverityError), d.Severity)
		assert.NotContains(t, d.Fix, "\n")
	}
	joined := diags[0].Message + " " + diags[1].Message
	assert.Contains(t, joined, "bogus-role")
	assert.Contains(t, joined, validRolesList)
	assert.Contains(t, joined, "bogus-export")
	assert.Contains(t, joined, validExportTokensList)
}

// TestRolelessWarnCarriesDoctorCode proves AC-72 on role/roleless.go.
//
// VALIDATES: warnPeersWithoutRole tags its Warn line with doctor-bgp-peer-no-role.
// PREVENTS: doctor-coverage reporting roleless.go as an untagged Warn site.
func TestRolelessWarnCarriesDoctorCode(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn}))
	warnPeersWithoutRole(log, []string{"edge-a"})
	assert.Contains(t, buf.String(), "code="+doctorPeerNoRoleCode)
}

// TestRoleInternalDefectRaisesTransientEvent proves AC-80: engine-contract
// invariant warnings in bgp-role carry doctor-internal-defect and raise a
// transient error event through issuequeue.
//
// VALIDATES: AC-80 log tagging and RaiseIssue delivery.
// PREVENTS: engine-contract invariant failures staying hidden from show doctor.
func TestRoleInternalDefectRaisesTransientEvent(t *testing.T) {
	pub, q := installRoleIssueRecorder(t)
	logBuf := captureRoleLog(t)

	_ = resolveSrcRole(map[string]any{"src-role": 12345}, &peerRoleConfig{role: roleProvider})
	q.Flush()

	assert.Contains(t, logBuf.String(), "code="+diagnostic.CodeDoctorInternalDefect)
	raised := pub.issues()
	require.Len(t, raised, 1)
	assert.Equal(t, rpc.ReportError, raised[0].Severity)
	assert.Equal(t, diagnostic.CodeDoctorInternalDefect, raised[0].Code)
	assert.NotEmpty(t, raised[0].Fix)
	assert.False(t, strings.Contains(raised[0].Fix, "\n"))
}
