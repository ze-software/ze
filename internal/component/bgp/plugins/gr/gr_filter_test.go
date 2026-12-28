// Design: docs/guide/graceful-restart.md -- the LLGR procedures this plugin inserts in the peers' filter lists
// Related: gr_filter.go -- the filters, their insertions and the evaluator under test

package gr

import (
	"encoding/json"
	"math/bits"
	"net/netip"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	gryang "github.com/ze-software/ze/internal/component/bgp/plugins/gr/yang"
	"github.com/ze-software/ze/internal/component/bgp/policyview"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// llgrViewRoute is a fast-path route: the engine's view and the body.
type llgrViewRoute struct {
	view *policyview.View
	raw  []byte
}

func (r llgrViewRoute) Fields() ([]byte, error) { return nil, nil }
func (r llgrViewRoute) Raw() []byte             { return r.raw }
func (r llgrViewRoute) Engine() any             { return r.view }

// llgrCase is one route an LLGR filter judges, given once and delivered on
// both transports: the session the view answers from, and the fields
// object a forked call carries for the same session.
type llgrCase struct {
	name    string
	filter  string
	payload []byte
	session policyview.Session
	fields  string
	want    rpc.FilterAction
	sets    []rpc.FilterSet
}

// judgeBoth runs the case through the evaluator on the fast path and forked, and
// asserts both answer the verdict the case names.
func judgeBoth(t *testing.T, tc *llgrCase) {
	t.Helper()
	var view policyview.View
	view.Reset(wireu.NewWireUpdate(tc.payload, 0), tc.session)
	header := rpc.FilterUpdateInput{Filter: tc.filter}
	fast := rpc.ViewFilterRoute(&header, llgrViewRoute{view: &view, raw: tc.payload})
	forked := rpc.InputFilterRoute(&rpc.FilterUpdateInput{Filter: tc.filter, Raw: tc.payload, Fields: []byte(tc.fields)})
	for transport, route := range map[string]*sdk.FilterRoute{"fast path": &fast, "forked": &forked} {
		out, err := evaluateGRFilter(route)
		require.NoError(t, err, "%s: %s", tc.name, transport)
		assert.Equal(t, tc.want, out.Action, "%s: %s", tc.name, transport)
		assert.Equal(t, tc.sets, out.Sets, "%s: %s", tc.name, transport)
	}
}

// TestLLGRProceduresAreRequiredInsertions proves the declaration half of
// AC-13 (spec-filter-wire-6): the ingress step is inserted on the peer whose
// graceful-restart long-lived family makes Ze advertise LLGR, the egress step
// on every peer's export list while one peer sets it (scope any-peer: keyed on
// the route's source), both required with the RFC 9494 Section 4.3 reason, both
// served by the plugin, and only the egress step opts into the stale
// readvertise rail. Method: read the declaration functions both
// registrations use.
func TestLLGRProceduresAreRequiredInsertions(t *testing.T) {
	decls := map[string]sdk.FilterDecl{}
	for _, decl := range grFilterDecls() {
		decls[grPluginName+":"+decl.Name] = decl
	}
	ingress, egress := grPluginName+":"+llgrIngressFilterName, grPluginName+":"+llgrEgressFilterName
	require.Len(t, grInsertions(), 2)
	for _, ins := range grInsertions() {
		_, served := decls[ins.Filter]
		assert.True(t, served, "%s is a filter the plugin declares", ins.Filter)
		assert.True(t, ins.Required, "%s is required", ins.Filter)
		assert.Equal(t, []string{"session", "capability", "graceful-restart", "long-lived", "family"}, ins.Config)
		assert.Empty(t, ins.Values, "the family list present, whatever families it holds")
		assert.True(t, strings.Contains(ins.Reason, `"that has advertised the Long-Lived Graceful Restart Capability to a neighbor MUST perform"`),
			"the reason quotes RFC 9494 Section 4.3: %s", ins.Reason)
		switch ins.Filter {
		case ingress:
			assert.Equal(t, rpc.FilterImport, ins.Direction)
			assert.Equal(t, rpc.FilterScopePeer, ins.Scope, "the ingress step binds on the receiving peer")
		case egress:
			assert.Equal(t, rpc.FilterExport, ins.Direction)
			assert.Equal(t, rpc.FilterScopeAnyPeer, ins.Scope, "the egress step is keyed on the source")
		default:
			t.Errorf("unexpected insertion %s", ins.Filter)
		}
	}
	assert.False(t, decls[ingress].Readvertise, "the ingress step is not on the readvertise rail")
	assert.True(t, decls[egress].Readvertise, "the egress step governs the routes the readvertise rail sends")
	assert.False(t, decls[ingress].JudgesFinal, "the ingress step judges no export body")
	assert.True(t, decls[egress].JudgesFinal, "the egress step answers again for what another member took off")
}

// TestFieldsLLGRSessionParsesCommunitiesWhenGoverned proves a forked call parses its
// community facts only for a route the egress step can decide anything about, as
// viewLLGRSession reads them, and refuses a bad fact on the route it does decide.
//
// PREVENTS: every route through a forked llgr-egress paying a parse per community,
// and a community the filter cannot read answering for a route it never judges.
func TestFieldsLLGRSessionParsesCommunitiesWhenGoverned(t *testing.T) {
	session, err := fieldsLLGRSession([]byte(`{"stale":0,"community":["not-a-community"]}`))
	require.NoError(t, err, "an ungoverned route's communities are not read")
	assert.False(t, session.holdsLLGRStale)

	_, err = fieldsLLGRSession([]byte(`{"stale":2,"community":["not-a-community"]}`))
	require.Error(t, err, "a governed route's unreadable community fails the route")

	session, err = fieldsLLGRSession([]byte(`{"stale":2,"community":["65535:6"]}`))
	require.NoError(t, err)
	assert.True(t, session.holdsLLGRStale)
}

// TestLLGRIngressVerdicts proves the RFC 9494 Section 4.3 ingress step on
// both transports: a route with LLGR_STALE from a session Ze sent LLGR on
// gets stale level 2; without the capability sent, or without the
// community, it is accepted unmarked. Method: one case list, delivered as
// the engine's view and as a forked fields object.
func TestLLGRIngressVerdicts(t *testing.T) {
	llgrPeer := filterapi.PeerFilterInfo{ConnectionID: 55, PeerOwner: 101, Address: ingressTestPeer, LLGRAdvertised: true}
	plainPeer := filterapi.PeerFilterInfo{ConnectionID: 55, PeerOwner: 101, Address: ingressTestPeer}
	stale2 := []rpc.FilterSet{{Field: "stale", Action: rpc.FilterSetActionSet, Value: json.RawMessage("2")}}
	for _, tc := range []llgrCase{
		{"LLGR_STALE from an LLGR session", llgrIngressFilterName, ingressTestUpdate(ingressLLGRStale),
			policyview.ImportSession(llgrPeer), `{"llgr-advertised":true}`, rpc.FilterModify, stale2},
		{"LLGR_STALE, LLGR not sent", llgrIngressFilterName, ingressTestUpdate(ingressLLGRStale),
			policyview.ImportSession(plainPeer), `{"llgr-advertised":false}`, rpc.FilterAccept, nil},
		{"LLGR session, other community", llgrIngressFilterName, ingressTestUpdate(ingressNoExport),
			policyview.ImportSession(llgrPeer), `{"llgr-advertised":true}`, rpc.FilterAccept, nil},
	} {
		judgeBoth(t, &tc)
	}
}

// TestLLGREgressVerdicts proves the RFC 9494 Section 4.3 and 4.6 egress step
// on both transports, with the plugin's own capability state: a long-lived
// stale route is withdrawn toward an eBGP destination that did not send
// LLGR, sent with LLGR_STALE, NO_EXPORT and LOCAL_PREF 0 toward an iBGP one
// with advertise-llgr-stale enable,
// and sent with LLGR_STALE alone toward one that did; a GR-stale (level 1) or
// fresh route is
// accepted; a rebuilt copy carries no level and is judged by its source's
// llgr-advertised and its LLGR_STALE community. Method: one case list,
// delivered as the engine's view and as a forked fields object.
func TestLLGREgressVerdicts(t *testing.T) {
	setEgressState(advertiseStaleTo(newTestEgressState(map[uint64]*llgrPeerCap{109: {connectionID: 55}}), "partial"))
	t.Cleanup(func() { setEgressState(nil) })

	ebgp := filterapi.PeerFilterInfo{Name: "partial", ConnectionID: 55, PeerOwner: 102, Address: netip.MustParseAddr("10.0.0.2"), PeerAS: 65001, LocalAS: 65000}
	ibgp := filterapi.PeerFilterInfo{Name: "partial", ConnectionID: 55, PeerOwner: 103, Address: netip.MustParseAddr("10.0.0.3"), PeerAS: 65000, LocalAS: 65000, IsIBGP: true}
	llgrDest := filterapi.PeerFilterInfo{ConnectionID: 55, PeerOwner: 109, Address: netip.MustParseAddr("10.0.0.9"), PeerAS: 65001, LocalAS: 65000}
	source := filterapi.PeerFilterInfo{ConnectionID: 55, PeerOwner: 101, Address: netip.MustParseAddr("10.0.0.1"), LLGRAdvertised: true}
	silent := filterapi.PeerFilterInfo{ConnectionID: 55, PeerOwner: 101, Address: netip.MustParseAddr("10.0.0.1")}
	stale := func(dest filterapi.PeerFilterInfo, level uint8) policyview.Session {
		return policyview.ExportSession(dest, source, true, filterapi.ExportExplicit).WithExportMetadata(map[string]any{"stale": level})
	}
	rebuilt := func(dest, src filterapi.PeerFilterInfo) policyview.Session {
		return policyview.ExportSession(dest, src, true, filterapi.ExportExplicit).WithExportMetadata(map[string]any{filterapi.MetaKeyRebuilt: true})
	}
	fields := func(dest filterapi.PeerFilterInfo, extra string) string {
		return `{"connection-id":55,"peer-name":"` + dest.Name + `","peer-address":"` + dest.Address.String() + `","peer-owner":` + strconv.FormatUint(dest.PeerOwner, 10) + `,"peer-as":` + strconv.FormatUint(uint64(dest.PeerAS), 10) +
			`,"local-as":` + strconv.FormatUint(uint64(dest.LocalAS), 10) + `,"ibgp":` + strconv.FormatBool(dest.IsIBGP) + extra + `}`
	}
	addStale := rpc.FilterSet{Field: "community", Action: rpc.FilterSetActionAdd, Value: json.RawMessage(`"65535:6"`)}
	depreference := []rpc.FilterSet{
		addStale,
		{Field: "attach-no-export", Action: rpc.FilterSetActionSet, Value: json.RawMessage("true")},
		{Field: "community", Action: rpc.FilterSetActionAdd, Value: json.RawMessage(`"65535:65281"`)},
		{Field: "local-preference", Action: rpc.FilterSetActionSet, Value: json.RawMessage("0")},
	}
	plain, marked := ingressTestPlainUpdate(), ingressTestUpdate(ingressLLGRStale)
	for _, tc := range []llgrCase{
		{"stale toward eBGP non-LLGR", llgrEgressFilterName, plain, stale(ebgp, 2),
			fields(ebgp, `,"stale":2`), rpc.FilterWithdraw, nil},
		{"stale toward iBGP non-LLGR", llgrEgressFilterName, plain, stale(ibgp, 2),
			fields(ibgp, `,"stale":2`), rpc.FilterModify, depreference},
		{"stale toward an LLGR peer", llgrEgressFilterName, plain, stale(llgrDest, 2),
			fields(llgrDest, `,"stale":2`), rpc.FilterModify, []rpc.FilterSet{addStale}},
		{"GR-stale level 1", llgrEgressFilterName, plain, stale(ebgp, 1),
			fields(ebgp, `,"stale":1`), rpc.FilterAccept, nil},
		{"fresh live route", llgrEgressFilterName, marked, policyview.ExportSession(ebgp, source, true, filterapi.ExportExplicit),
			fields(ebgp, ""), rpc.FilterAccept, nil},
		{"rebuilt LLGR_STALE from an LLGR source", llgrEgressFilterName, marked, rebuilt(ebgp, source),
			fields(ebgp, `,"source-llgr-advertised":true`), rpc.FilterWithdraw, nil},
		{"rebuilt LLGR_STALE, source did not send LLGR", llgrEgressFilterName, marked, rebuilt(ebgp, silent),
			fields(ebgp, `,"source-llgr-advertised":false`), rpc.FilterAccept, nil},
		{"rebuilt without LLGR_STALE", llgrEgressFilterName, plain, rebuilt(ebgp, source),
			fields(ebgp, `,"source-llgr-advertised":true`), rpc.FilterAccept, nil},
	} {
		judgeBoth(t, &tc)
	}
}

// TestLLGREgressKeepsLLGRStale proves the egress step's answer over a body a member
// rewrote: a long-lived stale route leaves with LLGR_STALE, put back when a member
// took it off (RFC 9494 Section 4.3) and attached when the route never carried it
// (Section 4.2), and no other route gets it. Method: raw is the route as the chain
// received it and the view or the fields object the body it left, on both
// transports, as the engine's pass over a rewritten body delivers them.
//
// VALIDATES: RFC 9494 Section 4.3 "The LLGR_STALE community MUST NOT be removed when
// the route is further advertised." under its opening condition, that Ze advertised
// the capability to the neighbor the route came from.
// PREVENTS: a member removing the mark, and Ze putting back a community a source it
// sent no capability to chose to send and the operator chose to scrub.
func TestLLGREgressKeepsLLGRStale(t *testing.T) {
	setEgressState(advertiseStaleTo(newTestEgressState(map[uint64]*llgrPeerCap{109: {connectionID: 55}}), "partial"))
	t.Cleanup(func() { setEgressState(nil) })

	ibgp := filterapi.PeerFilterInfo{Name: "partial", ConnectionID: 55, PeerOwner: 103, Address: netip.MustParseAddr("10.0.0.3"), PeerAS: 65000, LocalAS: 65000, IsIBGP: true}
	llgrDest := filterapi.PeerFilterInfo{ConnectionID: 55, PeerOwner: 109, Address: netip.MustParseAddr("10.0.0.9"), PeerAS: 65001, LocalAS: 65000}
	source := filterapi.PeerFilterInfo{ConnectionID: 55, PeerOwner: 101, Address: netip.MustParseAddr("10.0.0.1"), LLGRAdvertised: true}
	silent := filterapi.PeerFilterInfo{ConnectionID: 55, PeerOwner: 101, Address: netip.MustParseAddr("10.0.0.1")}
	marked, plain, noExport := ingressTestUpdate(ingressLLGRStale), ingressTestPlainUpdate(), ingressTestUpdate(ingressNoExport)
	restore := rpc.FilterSet{Field: "community", Action: rpc.FilterSetActionAdd, Value: json.RawMessage(`"65535:6"`)}
	restoreOnly, noRestore := []rpc.FilterSet{restore}, []rpc.FilterSet(nil)
	attachNoExport := rpc.FilterSet{Field: "attach-no-export", Action: rpc.FilterSetActionSet, Value: json.RawMessage("true")}
	addNoExport := rpc.FilterSet{Field: "community", Action: rpc.FilterSetActionAdd, Value: json.RawMessage(`"65535:65281"`)}
	lpZero := rpc.FilterSet{Field: "local-preference", Action: rpc.FilterSetActionSet, Value: json.RawMessage("0")}

	cases := []struct {
		name    string
		raw     []byte // the route as the chain received it
		body    []byte // the route as the chain left it
		dest    filterapi.PeerFilterInfo
		src     filterapi.PeerFilterInfo
		level   uint8
		rebuilt bool
		fields  string
		want    rpc.FilterAction
		sets    []rpc.FilterSet
	}{
		{name: "level 2, stripped, LLGR peer", raw: marked, body: plain, dest: llgrDest, src: source, level: 2,
			fields: `,"stale":2`, want: rpc.FilterModify, sets: restoreOnly},
		{name: "level 2, not stripped, LLGR peer", raw: marked, body: marked, dest: llgrDest, src: source, level: 2,
			fields: `,"stale":2,"community":["llgr-stale"]`, want: rpc.FilterAccept, sets: noRestore},
		{name: "rebuilt from an LLGR source, stripped", raw: marked, body: plain, dest: llgrDest, src: source, rebuilt: true,
			fields: `,"source-llgr-advertised":true`, want: rpc.FilterModify, sets: restoreOnly},
		{name: "rebuilt from a source Ze sent no LLGR, stripped", raw: marked, body: plain, dest: llgrDest, src: silent, rebuilt: true,
			fields: `,"source-llgr-advertised":false`, want: rpc.FilterAccept, sets: noRestore},
		{name: "live from a source Ze sent no LLGR, stripped", raw: marked, body: plain, dest: llgrDest, src: silent,
			want: rpc.FilterAccept, sets: noRestore},
		{name: "level 2 that never carried it", raw: plain, body: plain, dest: llgrDest, src: source, level: 2,
			fields: `,"stale":2`, want: rpc.FilterModify, sets: restoreOnly},
		{name: "level 1", raw: marked, body: plain, dest: llgrDest, src: source, level: 1,
			fields: `,"stale":1`, want: rpc.FilterAccept, sets: noRestore},
		{name: "stripped toward iBGP non-LLGR", raw: marked, body: plain, dest: ibgp, src: source, level: 2,
			fields: `,"stale":2`, want: rpc.FilterModify, sets: []rpc.FilterSet{restore, attachNoExport, addNoExport, lpZero}},
		{name: "own NO_EXPORT on the body, not asked twice", raw: plain, body: noExport, dest: ibgp, src: source, level: 2,
			fields: `,"stale":2,"community":["65535:65281"]`, want: rpc.FilterModify, sets: []rpc.FilterSet{restore, attachNoExport, lpZero}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			session := policyview.ExportSession(tc.dest, tc.src, true, filterapi.ExportExplicit)
			switch {
			case tc.rebuilt:
				session = session.WithExportMetadata(map[string]any{filterapi.MetaKeyRebuilt: true})
			case tc.level > 0:
				session = session.WithExportMetadata(map[string]any{"stale": tc.level})
			}
			var view policyview.View
			view.Reset(wireu.NewWireUpdate(tc.body, 0), session)
			header := rpc.FilterUpdateInput{Filter: llgrEgressFilterName}
			fast := rpc.ViewFilterRoute(&header, llgrViewRoute{view: &view, raw: tc.raw})
			forkedFields := `{"connection-id":55,"peer-name":"` + tc.dest.Name + `","peer-address":"` + tc.dest.Address.String() + `","peer-owner":` + strconv.FormatUint(tc.dest.PeerOwner, 10) + `,"peer-as":` + strconv.FormatUint(uint64(tc.dest.PeerAS), 10) +
				`,"local-as":` + strconv.FormatUint(uint64(tc.dest.LocalAS), 10) + `,"ibgp":` + strconv.FormatBool(tc.dest.IsIBGP) + tc.fields + `}`
			forked := rpc.InputFilterRoute(&rpc.FilterUpdateInput{Filter: llgrEgressFilterName, Raw: tc.raw, Fields: []byte(forkedFields)})
			for transport, route := range map[string]*sdk.FilterRoute{"fast path": &fast, "forked": &forked} {
				out, err := evaluateGRFilter(route)
				require.NoError(t, err, transport)
				assert.Equal(t, tc.want, out.Action, transport)
				assert.Equal(t, tc.sets, out.Sets, transport)
			}
		})
	}
}

// TestLLGREgressSetsAttachNoExportTreatment proves that the egress step sets the
// treatment attach-no-export on each route it sends under RFC 9494 Section 4.6,
// also when the route already holds NO_EXPORT, and on no other route. Method: one
// case list, delivered as the engine's view and as a forked fields object, beside
// the owner and the community bgp-gr registered for the treatment.
//
// RFC 9494 Section 4.6: "The NO_EXPORT community [RFC1997] MUST be attached to the stale routes."
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects-2-llgr-egress AC-5, the filter.
// PREVENTS: a route that brought its own NO_EXPORT losing it to the neighbor's
// send-community, because the step saw nothing to add and asked for nothing.
func TestLLGREgressSetsAttachNoExportTreatment(t *testing.T) {
	treatment, ok := policyview.TreatmentNamed("attach-no-export")
	require.True(t, ok, "bgp-gr registered the treatment")
	assert.Equal(t, grPluginName, treatment.Owner())
	assert.NotZero(t, policyview.AttachingTreatments()&treatment.Bit(), "the treatment attaches a community")
	assert.Equal(t, communityNoExport[:], policyview.TreatmentCommunity(bits.TrailingZeros8(treatment.Bit())))

	setEgressState(advertiseStaleTo(newTestEgressState(map[uint64]*llgrPeerCap{109: {connectionID: 55}}), "partial"))
	t.Cleanup(func() { setEgressState(nil) })
	ibgp := filterapi.PeerFilterInfo{Name: "partial", ConnectionID: 55, PeerOwner: 103, Address: netip.MustParseAddr("10.0.0.3"), PeerAS: 65000, LocalAS: 65000, IsIBGP: true}
	ibgpLLGR := filterapi.PeerFilterInfo{ConnectionID: 55, PeerOwner: 109, Address: netip.MustParseAddr("10.0.0.9"), PeerAS: 65000, LocalAS: 65000, IsIBGP: true}
	session := func(dest filterapi.PeerFilterInfo, level uint8) policyview.Session {
		return policyview.ExportSession(dest, filterapi.PeerFilterInfo{}, false, filterapi.ExportExplicit).WithExportMetadata(map[string]any{"stale": level})
	}
	fields := func(dest filterapi.PeerFilterInfo, extra string) string {
		return `{"connection-id":55,"peer-name":"` + dest.Name + `","peer-address":"` + dest.Address.String() + `","peer-owner":` + strconv.FormatUint(dest.PeerOwner, 10) +
			`,"peer-as":65000,"local-as":65000,"ibgp":true` + extra + `}`
	}
	addStale := rpc.FilterSet{Field: "community", Action: rpc.FilterSetActionAdd, Value: json.RawMessage(`"65535:6"`)}
	attach := rpc.FilterSet{Field: "attach-no-export", Action: rpc.FilterSetActionSet, Value: json.RawMessage("true")}
	addNoExport := rpc.FilterSet{Field: "community", Action: rpc.FilterSetActionAdd, Value: json.RawMessage(`"65535:65281"`)}
	lpZero := rpc.FilterSet{Field: "local-preference", Action: rpc.FilterSetActionSet, Value: json.RawMessage("0")}
	for _, tc := range []llgrCase{
		{"stale toward iBGP without LLGR", llgrEgressFilterName, ingressTestPlainUpdate(), session(ibgp, 2),
			fields(ibgp, `,"stale":2`), rpc.FilterModify, []rpc.FilterSet{addStale, attach, addNoExport, lpZero}},
		{"the route already holds NO_EXPORT", llgrEgressFilterName, ingressTestUpdate(ingressNoExport), session(ibgp, 2),
			fields(ibgp, `,"stale":2,"community":["65535:65281"]`), rpc.FilterModify, []rpc.FilterSet{addStale, attach, lpZero}},
		{"stale toward iBGP with LLGR", llgrEgressFilterName, ingressTestPlainUpdate(), session(ibgpLLGR, 2),
			fields(ibgpLLGR, `,"stale":2`), rpc.FilterModify, []rpc.FilterSet{addStale}},
		{"level 1 toward iBGP without LLGR", llgrEgressFilterName, ingressTestPlainUpdate(), session(ibgp, 1),
			fields(ibgp, `,"stale":1`), rpc.FilterAccept, nil},
	} {
		judgeBoth(t, &tc)
	}
}

// TestLLGRFiltersPassConformance proves the evaluator honors the fast-path
// contract (sdk.CheckFilterConformance) over the forked transport: the same
// answer twice, concurrent calls equal to sequential ones under -race, and
// an unknown filter name refused rather than accepted.
func TestLLGRFiltersPassConformance(t *testing.T) {
	setEgressState(advertiseStaleTo(newTestEgressState(map[uint64]*llgrPeerCap{}), "partial"))
	t.Cleanup(func() { setEgressState(nil) })
	route := func(filter string, payload []byte, fields string) sdk.ConformanceRoute {
		return sdk.ConformanceRoute{Input: rpc.FilterUpdateInput{Filter: filter, Raw: payload, Fields: []byte(fields)}}
	}
	routes := []sdk.ConformanceRoute{
		route(llgrIngressFilterName, ingressTestUpdate(ingressLLGRStale), `{"llgr-advertised":true}`),
		route(llgrEgressFilterName, ingressTestPlainUpdate(), `{"connection-id":55,"peer-address":"10.0.0.2","peer-owner":102,"peer-as":65001,"local-as":65000,"ibgp":false,"stale":2}`),
		route(llgrEgressFilterName, ingressTestPlainUpdate(), `{"connection-id":55,"peer-name":"partial","peer-address":"10.0.0.3","peer-owner":103,"peer-as":65000,"local-as":65000,"ibgp":true,"stale":2}`),
	}
	if !sdk.CheckFilterConformance(t, grPluginName, evaluateGRFilter, routes) {
		t.Fatal("the LLGR evaluator breaks the fast-path contract")
	}
	unknown := rpc.InputFilterRoute(&rpc.FilterUpdateInput{Filter: "nope"})
	_, err := evaluateGRFilter(&unknown)
	assert.ErrorIs(t, err, errNoSuchGRFilter)
}

// TestLLGRInsertionPathsAreGRConfig proves the condition both insertions name
// is a compiled node bgp-gr's own module adds (an augment under bgp's session
// capability), so Stage 1 accepts them and the members land only where
// graceful-restart config is set. Method: the judge the daemon runs at
// Stage 1 and config load, over gr's YANG and declarations.
func TestLLGRInsertionPathsAreGRConfig(t *testing.T) {
	require.NoError(t, config.CheckFilterInsertionPaths(grPluginName, gryang.ZeGracefulRestart.Name, true, grInsertions()))
}
