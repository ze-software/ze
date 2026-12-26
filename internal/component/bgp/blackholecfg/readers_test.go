// Design: docs/architecture/plugin/rib-storage-design.md -- shared RFC 7999 blackhole agreement across all six readers
// RFC: standards/rfc/short/rfc7999.md -- Sections 3.1 and 3.3, bilateral agreement and prefix authorization
// Related: blackholecfg.go -- Parse, the shared config reader all six production sites call

package blackholecfg_test

import (
	"context"
	"encoding/json"
	"net"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/blackholecfg"
	"github.com/ze-software/ze/internal/component/bgp/configjson"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/cmd/announce"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/filter_community"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/rib"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/rpki"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	_ "github.com/ze-software/ze/internal/component/bgp/yang"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

type readerAgreementReactor struct {
	bgptypes.BGPReactor
	plugin.ReactorLifecycle

	peers   []plugin.PeerInfo
	tree    map[string]any
	batches []bgptypes.NLRIBatch
}

func (r *readerAgreementReactor) SelectedPeersCarry(_ *selector.Selector, _ uint16, _ uint8, _ plugin.Sender) error {
	return nil
}

func (r *readerAgreementReactor) AnnounceNLRIBatch(_ context.Context, _ *selector.Selector, batch bgptypes.NLRIBatch, _ plugin.Sender) error {
	r.batches = append(r.batches, batch)
	return nil
}

func (r *readerAgreementReactor) Peers() []plugin.PeerInfo      { return r.peers }
func (r *readerAgreementReactor) GetConfigTree() map[string]any { return r.tree }

func buildBlackholeReaderTree(groups map[string]struct {
	cidr   []string
	invert bool
}, groupPrefixes, peerPrefixes []string) *config.Tree {
	tree := config.NewTree()
	if len(groups) > 0 {
		pol := tree.GetOrCreateContainer(policy.RootName)
		for name, def := range groups {
			entry := config.NewTree()
			if def.cidr != nil {
				entry.SetSlice("cidr", def.cidr)
			}
			if def.invert {
				entry.Set("invert", "yes")
			}
			pol.AddListEntry("address-group", name, entry)
		}
	}

	bgp := tree.GetOrCreateContainer("bgp")
	bgp.GetOrCreateContainer("session").GetOrCreateContainer("asn").Set("local", "65000")
	bgp.GetOrCreateContainer("rpki").GetOrCreateContainer("action").Set("invalid", "reject")

	grp := config.NewTree()
	if groupPrefixes != nil {
		grp.GetOrCreateContainer("blackhole").SetSlice("prefixes", groupPrefixes)
	}
	p1 := config.NewTree()
	p1.GetOrCreateContainer("connection").GetOrCreateContainer("remote").Set("ip", "192.0.2.1")
	p1.GetOrCreateContainer("session").GetOrCreateContainer("asn").Set("remote", "65001")
	p1.GetOrCreateContainer("rpki").Set("blackhole-exempt", "true")
	if peerPrefixes != nil {
		p1.GetOrCreateContainer("blackhole").SetSlice("prefixes", peerPrefixes)
	}
	grp.AddListEntry("peer", "cust-a", p1)
	bgp.AddListEntry("group", "customers", grp)

	unagreed := config.NewTree()
	unagreed.GetOrCreateContainer("connection").GetOrCreateContainer("remote").Set("ip", "192.0.2.2")
	unagreed.GetOrCreateContainer("session").GetOrCreateContainer("asn").Set("remote", "65002")
	bgp.AddListEntry("peer", "transit", unagreed)
	return tree
}

func pluginSectionsForTree(t *testing.T, tree *config.Tree, roots []string) ([]sdk.ConfigSection, map[string]any, *config.Tree) {
	t.Helper()
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	pruned := tree.Clone()
	config.PruneInactive(pruned, schema)
	pluginMap := pruned.ToPluginMap()
	rpcSections, err := config.BuildPluginConfigSections(pluginMap, roots)
	require.NoError(t, err)
	sections := make([]sdk.ConfigSection, len(rpcSections))
	for i, s := range rpcSections {
		sections[i] = sdk.ConfigSection{Root: s.Root, Data: s.Data}
	}
	return sections, pluginMap, pruned
}

func findDoctorCheck(t *testing.T, name string) registry.PluginDoctorCheck {
	t.Helper()
	for _, check := range registry.PluginDoctorChecks() {
		if check.Name == name {
			return check
		}
	}
	t.Fatalf("doctor check %q not registered", name)
	return registry.PluginDoctorCheck{}
}

func findBuiltinRPC(t *testing.T, wireMethod string) plugindispatch.RPCRegistration {
	t.Helper()
	for _, rpcReg := range plugindispatch.AllBuiltinRPCs() {
		if rpcReg.WireMethod == wireMethod {
			return rpcReg
		}
	}
	t.Fatalf("builtin RPC %q not registered", wireMethod)
	return plugindispatch.RPCRegistration{}
}

// runFilterCommunityBlackholeCheck starts the real bgp-filter-community plugin
// over a pipe, delivers Stage 2 sections, and asks blackhole-agreement whether
// 192.0.2.1 may receive a 65535:666-tagged route.
func runFilterCommunityBlackholeCheck(t *testing.T, sections []sdk.ConfigSection) (accepted bool, configErr error) {
	t.Helper()
	reg := registry.Lookup("bgp-filter-community")
	require.NotNil(t, reg)

	engineConn, pluginConn := net.Pipe()
	mux := rpc.NewMuxConn(rpc.NewConn(engineConn, engineConn))
	exited := make(chan int, 1)
	go func() {
		exited <- reg.RunEngine(pluginConn)
	}()
	t.Cleanup(func() {
		_ = mux.Close()
		_ = engineConn.Close()
		_ = pluginConn.Close()
		select {
		case <-exited:
		case <-time.After(5 * time.Second):
			t.Error("bgp-filter-community did not exit on connection close")
		}
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Stage 1: declare-registration.
	req := <-mux.Requests()
	require.Equal(t, rpc.MethodDeclareRegistration, req.Method)
	require.NoError(t, mux.SendResult(ctx, req.ID, &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion}))

	// Stage 2: configure with the candidate bgp and policy sections.
	rpcSections := make([]rpc.ConfigSection, len(sections))
	for i, s := range sections {
		rpcSections[i] = rpc.ConfigSection{Root: s.Root, Data: s.Data}
	}
	if _, err := mux.CallRPC(ctx, "ze-plugin-callback:configure", &rpc.ConfigureInput{Sections: rpcSections}); err != nil {
		return false, err
	}

	// Stage 3: declare-capabilities.
	req = <-mux.Requests()
	require.Equal(t, "ze-plugin-engine:declare-capabilities", req.Method)
	require.NoError(t, mux.SendOK(ctx, req.ID))

	// Stage 4: share-registry.
	_, err := mux.CallRPC(ctx, "ze-plugin-callback:share-registry", &rpc.ShareRegistryInput{})
	require.NoError(t, err)

	// Stage 5: ready.
	req = <-mux.Requests()
	require.Equal(t, "ze-plugin-engine:ready", req.Method)
	require.NoError(t, mux.SendOK(ctx, req.ID))

	// Evaluate blackhole-agreement on an eBGP export carrying 65535:666 to 192.0.2.1.
	raw, err := mux.CallRPC(ctx, "ze-plugin-callback:filter-update", &rpc.FilterUpdateBatchInput{
		Routes: []rpc.FilterUpdateInput{{
			Filter:    "blackhole-agreement",
			Direction: "export",
			Peer:      "192.0.2.1",
			PeerAS:    65001,
			Fields:    json.RawMessage(`{"peer-address":"192.0.2.1","ibgp":false,"rs-client":false,"community":["blackhole"]}`),
		}},
	})
	require.NoError(t, err)
	var out rpc.FilterUpdateBatchOutput
	require.NoError(t, json.Unmarshal(raw, &out))
	require.Len(t, out.Verdicts, 1)
	return out.Verdicts[0].Action == sdk.FilterAccept, nil
}

// TestBlackholeAgreementReaders proves parity across all six production callers
// of blackholecfg.Parse:
//  1. bgp-rib (InProcessConfigVerifier + blackholecfg.Parse)
//  2. bgp-rpki (InProcessConfigVerifier)
//  3. bgp-rpki-config doctor check (rpki/doctor.go)
//  4. bgp-filter-community runtime (filter_community.go)
//  5. bgp-filter-community-blackhole doctor check (filter_community/doctor.go)
//  6. cmd/announce send bgp blackhole gate (cmd/announce/blackhole_agreement.go)
//
// VALIDATES: features/policy-address-group.md -- all six blackhole readers
// agree with inherited + peer-specific @group grants, agree after removing the
// peer grant (inherited grant survives), agree that explicit none and
// EmptyComplements on the last grant without an explicit community leave no
// default agreement, and report parse errors in both diagnostics and refusals.
// PREVENTS: any of the six blackhole readers drifting on @group resolution,
// default-community synthesis, or silent error discarding.
func TestBlackholeAgreementReaders(t *testing.T) {
	ribReg := registry.Lookup("bgp-rib")
	rpkiReg := registry.Lookup("bgp-rpki")
	require.NotNil(t, ribReg)
	require.NotNil(t, rpkiReg)
	require.NotNil(t, ribReg.InProcessConfigVerifier)
	require.NotNil(t, rpkiReg.InProcessConfigVerifier)

	rpkiDoctor := findDoctorCheck(t, "bgp-rpki-config")
	fcDoctor := findDoctorCheck(t, "bgp-filter-community-blackhole")
	announceRPC := findBuiltinRPC(t, "ze-bgp:announce-blackhole")

	type groupDef = struct {
		cidr   []string
		invert bool
	}
	baseGroups := map[string]groupDef{
		"outer":       {cidr: []string{"198.51.100.0/24"}},
		"inner":       {cidr: []string{"203.0.113.0/24"}},
		"quarantine":  {cidr: []string{"none"}},
		"empty-cover": {cidr: []string{"0.0.0.0/0"}, invert: true},
	}

	assertAllSixAgree := func(t *testing.T, tree *config.Tree, wantAgreed bool) {
		t.Helper()
		sections, pluginMap, pruned := pluginSectionsForTree(t, tree, []string{"bgp", policy.RootName})

		// 1. bgp-rib verifier + shared Parse.
		require.NoError(t, ribReg.InProcessConfigVerifier(sections))
		bgpMap, _ := pluginMap["bgp"].(map[string]any)
		rules, err := blackholecfg.Parse(bgpMap, config.PolicyLookup(pruned))
		require.NoError(t, err)
		rule, ok := rules[configjson.PeerConfigKey{ID: "192.0.2.1"}]
		assert.Equal(t, wantAgreed, ok && rule.Agreed(attribute.CommunityBlackhole), "blackholecfg.Parse agreement mismatch")

		// 2. bgp-rpki verifier.
		require.NoError(t, rpkiReg.InProcessConfigVerifier(sections))

		// 3. bgp-rpki-config doctor check: clean when agreed, warns blackhole-exempt without community when not agreed.
		rpkiDiags := rpkiDoctor.Check(registry.DoctorCheckContext{Tree: tree})
		if wantAgreed {
			assert.Empty(t, rpkiDiags, "rpki doctor should be clean when peer agreed via @group")
		} else {
			require.Len(t, rpkiDiags, 1, "rpki doctor should warn when no default agreement remains")
			assert.Contains(t, rpkiDiags[0].Message, "without a blackhole community")
		}

		// 4. bgp-filter-community runtime blackhole-agreement egress filter.
		fcAccepted, fcErr := runFilterCommunityBlackholeCheck(t, sections)
		require.NoError(t, fcErr)
		assert.Equal(t, wantAgreed, fcAccepted, "filter_community runtime agreement mismatch")

		// 5. bgp-filter-community-blackhole doctor check: warns on unagreed transit iff cust-a agreed.
		fcDiags := fcDoctor.Check(registry.DoctorCheckContext{Tree: tree})
		if wantAgreed {
			require.Len(t, fcDiags, 1, "filter_community doctor should warn on unagreed transit when cust-a agreed")
			assert.Contains(t, fcDiags[0].Message, "peer transit")
		} else {
			assert.Empty(t, fcDiags, "filter_community doctor should be clean when no peer agreed")
		}

		// 6. cmd/announce send bgp blackhole gate.
		rctr := &readerAgreementReactor{
			peers: []plugin.PeerInfo{{Address: netip.MustParseAddr("192.0.2.1"), Name: "cust-a"}},
			tree:  pluginMap,
		}
		server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, rctr)
		require.NoError(t, err)
		ctx := &plugindispatch.CommandContext{Server: server, Peer: "192.0.2.1"}
		_, announceErr := announceRPC.Handler(ctx, commandtest.Args("198.51.100.1/32"))
		if wantAgreed {
			require.NoError(t, announceErr, "announce blackhole should succeed when peer agreed")
			assert.Len(t, rctr.batches, 1)
		} else {
			require.Error(t, announceErr, "announce blackhole should refuse when no agreement remains")
			assert.Empty(t, rctr.batches)
		}
	}

	t.Run("inherited and peer grants both active", func(t *testing.T) {
		tree := buildBlackholeReaderTree(baseGroups, []string{"@outer"}, []string{"@inner"})
		assertAllSixAgree(t, tree, true)
	})

	t.Run("peer grant replaced with none preserves inherited outer grant", func(t *testing.T) {
		tree := buildBlackholeReaderTree(baseGroups, []string{"@outer"}, []string{"none"})
		assertAllSixAgree(t, tree, true)
	})

	t.Run("peer grant replaced with EmptyComplements preserves inherited outer grant", func(t *testing.T) {
		tree := buildBlackholeReaderTree(baseGroups, []string{"@outer"}, []string{"@empty-cover"})
		assertAllSixAgree(t, tree, true)
	})

	t.Run("removing outer grant leaves local none with no default agreement", func(t *testing.T) {
		tree := buildBlackholeReaderTree(baseGroups, nil, []string{"none"})
		assertAllSixAgree(t, tree, false)
	})

	t.Run("removing outer grant leaves nobody group with no default agreement", func(t *testing.T) {
		tree := buildBlackholeReaderTree(baseGroups, nil, []string{"@quarantine"})
		assertAllSixAgree(t, tree, false)
	})

	t.Run("removing outer grant leaves EmptyComplements with no default agreement", func(t *testing.T) {
		tree := buildBlackholeReaderTree(baseGroups, nil, []string{"@empty-cover"})
		assertAllSixAgree(t, tree, false)
	})

	t.Run("parse error reaches both doctor diagnostics and all strict readers", func(t *testing.T) {
		for _, badCase := range []struct {
			name     string
			prefixes []string
			needle   string
		}{
			{"unknown group", []string{"@missing"}, "@missing"},
			{"host bits", []string{"198.51.100.7/24"}, "198.51.100.0/24"},
		} {
			t.Run(badCase.name, func(t *testing.T) {
				tree := buildBlackholeReaderTree(baseGroups, nil, badCase.prefixes)
				sections, pluginMap, _ := pluginSectionsForTree(t, tree, []string{"bgp", policy.RootName})

				// 1 & 2. RIB and RPKI verifiers refuse.
				ribErr := ribReg.InProcessConfigVerifier(sections)
				require.Error(t, ribErr)
				assert.Contains(t, ribErr.Error(), badCase.needle)

				rpkiErr := rpkiReg.InProcessConfigVerifier(sections)
				require.Error(t, rpkiErr)
				assert.Contains(t, rpkiErr.Error(), badCase.needle)

				// 3. RPKI doctor reports parse error instead of discarding it.
				rpkiDiags := rpkiDoctor.Check(registry.DoctorCheckContext{Tree: tree})
				require.NotEmpty(t, rpkiDiags)
				var rpkiMsgs []string
				for _, d := range rpkiDiags {
					rpkiMsgs = append(rpkiMsgs, d.Message)
				}
				assert.Contains(t, strings.Join(rpkiMsgs, "\n"), badCase.needle, "rpki doctor must report parse error")

				// 4. filter_community runtime refuses Stage 2 configure.
				_, fcErr := runFilterCommunityBlackholeCheck(t, sections)
				require.Error(t, fcErr)
				assert.Contains(t, fcErr.Error(), badCase.needle)

				// 5. filter_community doctor reports parse error instead of substituting empty agreements.
				fcDiags := fcDoctor.Check(registry.DoctorCheckContext{Tree: tree})
				require.Len(t, fcDiags, 1)
				assert.Contains(t, fcDiags[0].Message, badCase.needle, "filter_community doctor must report parse error")

				// 6. announce blackhole refuses with parse error.
				rctr := &readerAgreementReactor{
					peers: []plugin.PeerInfo{{Address: netip.MustParseAddr("192.0.2.1"), Name: "cust-a"}},
					tree:  pluginMap,
				}
				server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, rctr)
				require.NoError(t, err)
				ctx := &plugindispatch.CommandContext{Server: server, Peer: "192.0.2.1"}
				_, announceErr := announceRPC.Handler(ctx, commandtest.Args("198.51.100.1/32"))
				require.Error(t, announceErr)
				assert.Contains(t, announceErr.Error(), badCase.needle)
			})
		}
	})
}
