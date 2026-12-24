// Design: docs/architecture/core-design.md -- Policy Filter Chain, external filter definition change

package role

import (
	"errors"
	"net/netip"
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/filterapi/filterapitest"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	otcEgressRef   = rolePluginName + ":" + otcEgressFilterName
	upstreamASNRef = rolePluginName + ":" + upstreamFilterName
)

// roleNoticeSections is a delivery with peer edge (192.0.2.1, role customer,
// so its remote ASN 64500 is an upstream, with the given strict and export)
// and peer c (192.0.2.3, role provider, transit-asns far), and the policy
// asn-set far holding farASN. export moves only what otc-egress reads, farASN
// only what upstream-asn reads, strict neither.
func roleNoticeSections(strict, export, farASN string) []sdk.ConfigSection {
	bgp := `{"bgp":{"peer":{` +
		`"edge":{"connection":{"remote":{"ip":"192.0.2.1"}},"session":{"asn":{"remote":"64500"}},` +
		`"role":{"import":"customer","strict":` + strict + `,"export":` + export + `}},` +
		`"c":{"connection":{"remote":{"ip":"192.0.2.3"}},"session":{"asn":{"remote":"64600"}},` +
		`"role":{"import":"provider","transit-asns":"far"}}}}}`
	return []sdk.ConfigSection{{Root: configRootBGP, Data: bgp},
		{Root: "policy", Data: `{"policy":{"asn-set":{"far":{"asn":["` + farASN + `"]}}}}`}}
}

// otcExportsToUnrecorded answers OTCEgressFilter's verdict on a unicast route
// from edge to a destination whose role no OPEN recorded: edge's export set
// decides it, by whether it holds "unknown".
func otcExportsToUnrecorded() bool {
	source := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("192.0.2.1")}
	target := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("192.0.2.9")}
	return OTCEgressFilter(source, target, buildTestPayload(buildTestAttrs(0), nil), nil, nil)
}

// upstreamAccepts answers evaluateUpstream's verdict on a route from c whose
// AS path carries asn.
func upstreamAccepts(t *testing.T, asn string) bool {
	t.Helper()
	out, err := evaluateUpstream(upstreamRoute(64600, `{"as-path":[64600,`+asn+`,65000]}`))
	if err != nil {
		t.Fatalf("evaluateUpstream: %v", err)
	}
	return out.Action == sdk.FilterAccept
}

// roleNoticeRun is one transaction under test and the notices it told.
type roleNoticeRun struct {
	t        *testing.T
	tx       *roleConfigTx
	notifier *filterapitest.Notifier
	told     [][]string
}

// apply verifies and applies sections, then requires the notices told so far
// plus want, one notice, or none when want is empty.
func (run *roleNoticeRun) apply(sections []sdk.ConfigSection, want ...string) {
	run.t.Helper()
	if err := run.tx.tx.Verify(sections); err != nil {
		run.t.Fatalf("verify: %v", err)
	}
	if err := run.tx.tx.Apply(); err != nil {
		run.t.Fatalf("apply: %v", err)
	}
	run.require(want...)
}

// rollback rolls the transaction back, then requires the notices as apply.
func (run *roleNoticeRun) rollback(want ...string) {
	run.t.Helper()
	if err := run.tx.tx.Rollback(); err != nil {
		run.t.Fatalf("rollback: %v", err)
	}
	run.require(want...)
}

// require appends want, when not empty, to the notices told and fails unless
// the notifier accepted exactly those.
func (run *roleNoticeRun) require(want ...string) {
	run.t.Helper()
	if len(want) > 0 {
		run.told = append(run.told, want)
	}
	if got := run.notifier.Notices(); !slices.EqualFunc(got, run.told, slices.Equal[[]string]) {
		run.t.Fatalf("notices %q, want %q", got, run.told)
	}
}

// TestRoleReloadSignalsChangedExportDefinitions proves AC-8 for bgp-role:
// apply and rollback of a change to a source's resolved export set tell
// otc-egress alone, a change to the contents of its transit-asns set tells
// upstream-asn alone, and a change to both tells both in one notice; the
// verdicts OTCEgressFilter and evaluateUpstream answer follow each install. A
// reordered or duplicated export set, a strict-only edit and a verify never
// applied tell nothing.
// VALIDATES: AC-8 role half (spec-bgp-refresh-reapplies-export-policy). The
// reactor half, a peer naming bgp-role:otc-egress moving while an unrelated
// peer keeps its watermark, is TestFilterDefinitionEventRaisesWatermark's.
// PREVENTS: a role edit that changes a decision the export watermark never
// sees, and a membership-equivalent edit re-judging every export route.
// Not parallel: the tests share one run (run_fixture_test.go).
func TestRoleReloadSignalsChangedExportDefinitions(t *testing.T) {
	resetRoleState(t)
	t.Cleanup(func() { testRun.upstreamASNs.Store(nil) })
	run := &roleNoticeRun{t: t, notifier: &filterapitest.Notifier{}}
	run.tx = newRoleConfigTx(run.notifier)
	if err := run.tx.configure(roleNoticeSections("false", `["unknown"]`, "64700")); err != nil {
		t.Fatalf("configure: %v", err)
	}
	run.require()
	if !otcExportsToUnrecorded() || !upstreamAccepts(t, "64701") {
		t.Fatal("the boot config does not answer its own verdicts")
	}

	run.apply(roleNoticeSections("false", `["peer"]`, "64700"), otcEgressRef)
	if otcExportsToUnrecorded() {
		t.Fatal("an export set without unknown still exports to an unrecorded destination")
	}
	run.rollback(otcEgressRef)
	if !otcExportsToUnrecorded() {
		t.Fatal("the rollback did not restore the export set")
	}

	run.apply(roleNoticeSections("false", `["unknown"]`, "64701"), upstreamASNRef)
	if upstreamAccepts(t, "64701") {
		t.Fatal("the edited transit-asns set does not reject its new ASN")
	}
	run.rollback(upstreamASNRef)
	if !upstreamAccepts(t, "64701") {
		t.Fatal("the rollback did not restore the upstream set")
	}

	run.apply(roleNoticeSections("false", `["peer"]`, "64701"), otcEgressRef, upstreamASNRef)
	run.rollback(otcEgressRef, upstreamASNRef)

	run.apply(roleNoticeSections("false", `["unknown","peer"]`, "64700"), otcEgressRef)
	run.apply(roleNoticeSections("false", `["peer","unknown"]`, "64700"))
	run.apply(roleNoticeSections("false", `["peer","unknown","peer"]`, "64700"))
	run.apply(roleNoticeSections("true", `["peer","unknown"]`, "64700"))
	if err := run.tx.tx.Verify(roleNoticeSections("true", `["peer"]`, "64702")); err != nil {
		t.Fatalf("verify: %v", err)
	}
	run.require()
}

// TestRoleReloadRestoresOnLostNotice proves the compensation for bgp-role: a
// refused notice puts the replaced upstream set back and refuses the apply;
// when the restoring notice fails too, the apply answers
// sdk.ErrRunningConfigLost, the original verdict still holds, and the native
// repair (the rollback) tells upstream-asn once more.
// VALIDATES: AC-8 compensation for bgp-role.
// PREVENTS: an upstream verdict the reactor was never told about, and a
// repair that reinstalls the running config silently.
// Not parallel: the tests share one run (run_fixture_test.go).
func TestRoleReloadRestoresOnLostNotice(t *testing.T) {
	resetRoleState(t)
	t.Cleanup(func() { testRun.upstreamASNs.Store(nil) })
	run := &roleNoticeRun{t: t, notifier: &filterapitest.Notifier{}}
	run.tx = newRoleConfigTx(run.notifier)
	if err := run.tx.configure(roleNoticeSections("false", `["unknown"]`, "64700")); err != nil {
		t.Fatalf("configure: %v", err)
	}
	edited := roleNoticeSections("false", `["unknown"]`, "64709")

	run.notifier.FailNext(1)
	if err := run.tx.tx.Verify(edited); err != nil {
		t.Fatalf("verify: %v", err)
	}
	err := run.tx.tx.Apply()
	if !errors.Is(err, filterapitest.ErrNoticeRefused) {
		t.Fatalf("apply with a refused notice: %v, want the refusal", err)
	}
	if errors.Is(err, sdk.ErrRunningConfigLost) {
		t.Fatalf("apply with a restored set reported the running config lost: %v", err)
	}
	if !upstreamAccepts(t, "64709") {
		t.Fatal("a refused notice left the new upstream set installed")
	}
	run.require(upstreamASNRef)

	run.notifier.FailNext(2)
	if err := run.tx.tx.Verify(edited); err != nil {
		t.Fatalf("verify: %v", err)
	}
	err = run.tx.tx.Apply()
	if !errors.Is(err, sdk.ErrRunningConfigLost) {
		t.Fatalf("apply with both notices refused: %v, want sdk.ErrRunningConfigLost", err)
	}
	if !errors.Is(err, filterapi.ErrDefinitionNoticeLost) {
		t.Fatalf("apply with both notices refused: %v, want filterapi.ErrDefinitionNoticeLost", err)
	}
	if !upstreamAccepts(t, "64709") {
		t.Fatal("a lost notice left the new upstream set installed")
	}
	run.rollback(upstreamASNRef)
	if !upstreamAccepts(t, "64709") {
		t.Fatal("the repair installed the refused upstream set")
	}
	if run.notifier.Refused() != 3 {
		t.Fatalf("refused %d notices, want 3", run.notifier.Refused())
	}
}
