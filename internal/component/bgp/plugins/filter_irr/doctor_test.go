package filter_irr

import (
	"encoding/json"
	"log/slog"
	"net/netip"
	"strings"
	"testing"
	"time"

	_ "github.com/ze-software/ze/internal/component/bgp/yang"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// findingsOf answers the plugin's runtime check and fails the test on an error.
func findingsOf(t *testing.T, plug *irrPlugin) []sdk.DoctorCheckDiagnostic {
	t.Helper()
	findings, err := plug.answerDoctorCheck(storedCopyCheckName)
	if err != nil {
		t.Fatalf("answerDoctorCheck: %v", err)
	}
	return findings
}

// VALIDATES: AC-19 -- a generation the irr plugin raised that the filter has
// not applied is reported with the behind code, both generations and the fix;
// once the notice is applied the finding clears.
// METHOD: read AS-TEST (generation 1), store a new copy without delivering
// its notice (generation 2), ask the check; then deliver it and ask again.
func TestDoctorReportsAGenerationBehind(t *testing.T) {
	state := newFakeConsumerState()
	state.storeList(t, "AS-TEST", "10.0.0.0/24")
	plug := storedPlugin(state, map[uint32]string{65001: "AS-TEST"})
	readStored(plug)
	if findings := findingsOf(t, plug); len(findings) != 0 {
		t.Fatalf("findings with every generation applied = %+v, want none", findings)
	}

	notice := state.storeList(t, "AS-TEST", "10.0.0.0/24 10.0.1.0/24")
	findings := findingsOf(t, plug)
	if len(findings) != 1 || findings[0].Code != codeIRRStoredCopyBehind {
		t.Fatalf("findings with a notice missed = %+v, want one %s", findings, codeIRRStoredCopyBehind)
	}
	if !strings.Contains(findings[0].Message, "generation 1") || !strings.Contains(findings[0].Message, "stored 2") {
		t.Fatalf("message %q, want the applied generation 1 and the stored generation 2", findings[0].Message)
	}
	if findings[0].Fix != "update irr all" {
		t.Fatalf("fix %q, want update irr all", findings[0].Fix)
	}

	deliver(plug, notice)
	if findings := findingsOf(t, plug); len(findings) != 0 {
		t.Fatalf("findings after the notice was applied = %+v, want none", findings)
	}
}

// VALIDATES: AC-19, AC-22 -- a stored copy the filter cannot read is reported
// with the unreadable code, naming the AS number and the set, and the fix
// that fetches the set again; a readable copy clears it.
// METHOD: corrupt the dataset under a new pointer and deliver its notice, ask
// the check; then store a good copy, deliver it and ask again.
func TestDoctorReportsAnUnreadableCopy(t *testing.T) {
	state := newFakeConsumerState()
	state.storeList(t, "AS-TEST", "10.0.0.0/24")
	plug := storedPlugin(state, map[uint32]string{65001: "AS-TEST"})
	readStored(plug)

	notice := state.storeList(t, "AS-TEST", "10.0.0.0/24 10.0.1.0/24")
	state.mu.Lock()
	for key, value := range state.values {
		if strings.HasPrefix(key, "meta/irr-data/") {
			value[len(value)-1] ^= 0xff
		}
	}
	state.mu.Unlock()
	deliver(plug, notice)

	findings := findingsOf(t, plug)
	if len(findings) != 1 || findings[0].Code != codeIRRStoredCopyUnreadable {
		t.Fatalf("findings with an unreadable copy = %+v, want one %s", findings, codeIRRStoredCopyUnreadable)
	}
	if !strings.Contains(findings[0].Message, "AS65001") || !strings.Contains(findings[0].Message, "AS-TEST") {
		t.Fatalf("message %q, want AS65001 and AS-TEST named", findings[0].Message)
	}
	if findings[0].Fix != "update irr as-set AS-TEST" {
		t.Fatalf("fix %q, want update irr as-set AS-TEST", findings[0].Fix)
	}

	deliver(plug, state.storeList(t, "AS-TEST", "10.0.0.0/24 10.0.2.0/24"))
	if findings := findingsOf(t, plug); len(findings) != 0 {
		t.Fatalf("findings after a readable copy = %+v, want none", findings)
	}
}

// VALIDATES: AC-34, AC-36 -- bgp-filter-irr registers its post-config doctor
// check and diagnostic codes in init().
func TestDoctorIRRConfigCheckRegistered(t *testing.T) {
	for _, code := range []string{codeIRRASSetInvalid, codeIRRNoRefresh, codeIRRListMissing, codeIRRReadmitFull} {
		if diagnostic.Lookup(code) == nil {
			t.Fatalf("diagnostic code %s is not registered", code)
		}
	}
	for _, check := range registry.PluginDoctorChecks() {
		if check.Name != irrConfigCheckName {
			continue
		}
		if check.PluginName != pluginName {
			t.Fatalf("plugin name = %q, want %q", check.PluginName, pluginName)
		}
		if check.Phase != rpc.DoctorPhasePostConfig {
			t.Fatalf("phase = %q, want %q", check.Phase, rpc.DoctorPhasePostConfig)
		}
		if check.Check == nil {
			t.Fatal("check function is nil")
		}
		return
	}
	t.Fatalf("plugin %s did not register %s", pluginName, irrConfigCheckName)
}

// VALIDATES: AC-34 -- verify/commit refuses a peer or group session irr as-set
// failing irr.ValidateASSetName, naming the invalid value and the valid form,
// while accepting valid AS-SET names.
func TestIRRASSetRefusedAtVerify(t *testing.T) {
	tx := newTestTx(t)
	if err := tx.Configure(irrSection("AS-VALID")); err != nil {
		t.Fatalf("configure valid as-set: %v", err)
	}

	badPeer := irrSection("AS BAD SPACE")
	err := tx.Verify(badPeer)
	if err == nil {
		t.Fatal("tx.Verify accepted invalid peer as-set; want refusal")
	}
	if !strings.Contains(err.Error(), "AS BAD SPACE") || !strings.Contains(err.Error(), "AS-EXAMPLE") {
		t.Fatalf("verify error %q must name invalid value and valid form", err.Error())
	}
	if err := verifyIRRConfig(badPeer); err == nil {
		t.Fatal("verifyIRRConfig accepted invalid peer as-set; want refusal")
	}
	if got := enrolledASSet(t, tx); got != "AS-VALID" {
		t.Fatalf("refused verify mutated running config: as-set = %q, want AS-VALID", got)
	}

	badGroup := []sdk.ConfigSection{{
		Root: configRootBGP,
		Data: `{"bgp":{"group":{"customers":{"session":{"irr":{"as-set":"AS$BAD"}}}}}}`,
	}}
	if err := verifyIRRConfig(badGroup); err == nil {
		t.Fatal("verifyIRRConfig accepted invalid group as-set; want refusal")
	} else if !strings.Contains(err.Error(), "AS$BAD") || !strings.Contains(err.Error(), "group customers") {
		t.Fatalf("group verify error %q must name group and invalid value", err.Error())
	}

	if err := verifyIRRConfig(irrSection("AS64500:AS-CUSTOMERS")); err != nil {
		t.Fatalf("verifyIRRConfig rejected valid as-set: %v", err)
	}
}

// VALIDATES: AC-34 -- local post-config doctor check emits SeverityError under
// doctor-bgp-irr-as-set-invalid with an exact single-line Fix, and parsePeerIRR
// tags its warning with the same code.
func TestDoctorIRRASSetInvalid(t *testing.T) {
	tree := config.NewTree()
	bgp := tree.GetOrCreateContainer(configRootBGP)
	pBad := config.NewTree()
	pBadSession := pBad.GetOrCreateContainer("session")
	pBadSession.GetOrCreateContainer("asn").Set("remote", "65001")
	pBadSession.GetOrCreateContainer("irr").Set("as-set", "AS BAD SPACE")
	pBadSession.GetOrCreateContainer("capability").Set("route-refresh", "enable")
	bgp.AddListEntry("peer", "10.0.0.1", pBad)

	diags := checkIRRConfig(registry.DoctorCheckContext{Tree: tree})
	if len(diags) != 1 {
		t.Fatalf("diagnostics = %+v, want 1", diags)
	}
	d := diags[0]
	if d.Code != codeIRRASSetInvalid {
		t.Fatalf("code = %q, want %q", d.Code, codeIRRASSetInvalid)
	}
	if d.Severity != string(diagnostic.SeverityError) {
		t.Fatalf("severity = %q, want %q", d.Severity, diagnostic.SeverityError)
	}
	if !strings.Contains(d.Message, "AS BAD SPACE") || !strings.Contains(d.Message, "peer 10.0.0.1") {
		t.Fatalf("message %q must name peer and invalid as-set", d.Message)
	}
	if d.Fix != "set bgp peer 10.0.0.1 session irr as-set <as-set>" {
		t.Fatalf("fix = %q, want exact config command", d.Fix)
	}

	// Clean config produces no findings.
	pBadSession.GetOrCreateContainer("irr").Set("as-set", "AS-GOOD")
	if clean := checkIRRConfig(registry.DoctorCheckContext{Tree: tree}); len(clean) != 0 {
		t.Fatalf("clean config diagnostics = %+v, want none", clean)
	}

	// Defense-in-depth warning in parsePeerIRR carries codeIRRASSetInvalid.
	logs := &irrSyncWriter{}
	testLog := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelWarn}))
	prevLogger := logger
	logger = func() *slog.Logger { return testLog }
	t.Cleanup(func() { logger = prevLogger })

	_ = parseIRRConfig(map[string]any{
		"peer": map[string]any{
			"10.0.0.1": map[string]any{
				"session": map[string]any{
					"asn": map[string]any{"remote": "65001"},
					"irr": map[string]any{"as-set": "AS BAD SPACE"},
				},
			},
		},
	})
	if !strings.Contains(logs.String(), "code="+codeIRRASSetInvalid) {
		t.Fatalf("expected warn log to carry code=%s, got: %s", codeIRRASSetInvalid, logs.String())
	}
}

// VALIDATES: AC-36 -- local post-config doctor check emits SeverityWarning
// under doctor-bgp-irr-no-refresh for IRR-enrolled peers lacking the
// bgp:refresh bus grant or Route Refresh capability, and emits nothing when
// both are configured or the peer is not IRR-enrolled.
func TestDoctorIRRNoRefresh(t *testing.T) {
	bgpSubtree := map[string]any{
		"peer": map[string]any{
			"10.0.0.1": map[string]any{
				"session": map[string]any{
					"asn": map[string]any{"remote": "65001"},
					"irr": map[string]any{"as-set": "AS-ONE"},
				},
				"bus": map[string]any{
					"receive": map[string]any{
						"allow": []any{"bgp:update"},
					},
				},
			},
			"10.0.0.2": map[string]any{
				"session": map[string]any{
					"asn":        map[string]any{"remote": "65002"},
					"irr":        map[string]any{"as-set": "AS-TWO"},
					"capability": map[string]any{"route-refresh": "enable"},
				},
			},
			"10.0.0.3": map[string]any{
				"session": map[string]any{
					"asn": map[string]any{"remote": "65003"},
				},
			},
			"10.0.0.4": map[string]any{
				"session": map[string]any{
					"asn": map[string]any{"remote": "65004"},
					"irr": map[string]any{"as-set": "AS-DISABLED", "enable": "disable"},
				},
			},
		},
	}

	diags := irrConfigFindings(bgpSubtree)
	if len(diags) != 2 {
		t.Fatalf("diagnostics = %+v, want 2 (missing grant and missing route-refresh on 10.0.0.1)", diags)
	}
	var sawGrant, sawCap bool
	for _, d := range diags {
		if d.Code != codeIRRNoRefresh {
			t.Fatalf("code = %q, want %q", d.Code, codeIRRNoRefresh)
		}
		if d.Severity != string(diagnostic.SeverityWarning) {
			t.Fatalf("severity = %q, want %q", d.Severity, diagnostic.SeverityWarning)
		}
		if !strings.Contains(d.Message, "10.0.0.1") {
			t.Fatalf("message %q must name peer 10.0.0.1", d.Message)
		}
		if strings.Contains(d.Message, "bgp:refresh") {
			sawGrant = true
			if d.Fix != "set bgp peer 10.0.0.1 bus receive allow bgp:refresh" {
				t.Fatalf("grant fix = %q, want exact bus receive allow command", d.Fix)
			}
		}
		if strings.Contains(d.Message, "Route Refresh") {
			sawCap = true
			if d.Fix != "set bgp peer 10.0.0.1 session capability route-refresh enable" {
				t.Fatalf("capability fix = %q, want exact route-refresh command", d.Fix)
			}
		}
	}
	if !sawGrant || !sawCap {
		t.Fatalf("expected both grant and route-refresh warnings, got %+v", diags)
	}

	// Clean config: enrolled peer with both grant and route-refresh produces no findings.
	clean := irrConfigFindings(map[string]any{
		"peer": map[string]any{
			"10.0.0.2": map[string]any{
				"session": map[string]any{
					"asn":        map[string]any{"remote": "65002"},
					"irr":        map[string]any{"as-set": "AS-TWO"},
					"capability": map[string]any{"route-refresh": "enable"},
				},
			},
		},
	})
	if len(clean) != 0 {
		t.Fatalf("clean enrolled peer diagnostics = %+v, want none", clean)
	}
}

// VALIDATES: AC-42 -- runtime check reports doctor-bgp-irr-list-missing as
// SeverityError when an enrolled ASN has no IRR list after its first lookup
// attempt (or its lookup failed with no fallback list), naming ASN, last error
// and last success with Fix "ze show bgp irr", while NOT reporting an ASN
// still within its first lookup attempt (permitted survivor), and clearing on
// recovery.
func TestDoctorIRRListMissing(t *testing.T) {
	state := newFakeConsumerState()
	plug := storedPlugin(state, map[uint32]string{65001: "AS-MISSING"})

	// Permitted survivor: freshly enrolled ASN before first lookup attempt.
	if findings := findingsOf(t, plug); len(findings) != 0 {
		t.Fatalf("findings before first lookup attempt = %+v, want none", findings)
	}

	// First lookup completes with nothing stored -> fail-closed error reported.
	readStored(plug)
	findings := findingsOf(t, plug)
	if len(findings) != 1 {
		t.Fatalf("findings after empty lookup = %+v, want 1", findings)
	}
	f := findings[0]
	if f.Code != codeIRRListMissing {
		t.Fatalf("code = %q, want %q", f.Code, codeIRRListMissing)
	}
	if f.Severity != string(diagnostic.SeverityError) {
		t.Fatalf("severity = %q, want %q", f.Severity, diagnostic.SeverityError)
	}
	if !strings.Contains(f.Message, "AS65001") || !strings.Contains(f.Message, "last error:") || !strings.Contains(f.Message, "last success: never") {
		t.Fatalf("message %q must name ASN, last error, and last success", f.Message)
	}
	if f.Fix != fixShowBGPIRR {
		t.Fatalf("fix = %q, want %q", f.Fix, fixShowBGPIRR)
	}

	// Recovery: valid stored list clears the finding and records lastOK.
	notice := state.storeList(t, "AS-MISSING", "10.0.0.0/24")
	deliver(plug, notice)
	if findings := findingsOf(t, plug); len(findings) != 0 {
		t.Fatalf("findings after recovery = %+v, want none", findings)
	}

	// Subsequent clear (notStored) reports lastOK timestamp from the prior success.
	state.mu.Lock()
	for k := range state.values {
		if strings.HasPrefix(k, "meta/irr-set/") || strings.HasPrefix(k, "meta/irr-data/") {
			delete(state.values, k)
		}
	}
	state.mu.Unlock()
	readStored(plug)
	findings = findingsOf(t, plug)
	if len(findings) != 1 || findings[0].Code != codeIRRListMissing {
		t.Fatalf("findings after clear = %+v, want 1 %s", findings, codeIRRListMissing)
	}
	wantOK := time.Unix(1_700_000_600, 0).UTC().Format(time.RFC3339)
	if !strings.Contains(findings[0].Message, wantOK) {
		t.Fatalf("message %q must include prior last success time %s", findings[0].Message, wantOK)
	}

	// Failed read with no fallback list logs codeIRRListMissing and reports the error.
	logs := &irrSyncWriter{}
	testLog := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelWarn}))
	prevLogger := logger
	logger = func() *slog.Logger { return testLog }
	t.Cleanup(func() { logger = prevLogger })

	corruptState := newFakeConsumerState()
	corruptState.storeList(t, "AS-CORRUPT", "10.0.0.0/24")
	corruptState.mu.Lock()
	for key, val := range corruptState.values {
		if strings.HasPrefix(key, "meta/irr-data/") {
			val[len(val)-1] ^= 0xff
		}
	}
	corruptState.mu.Unlock()
	corruptPlug := storedPlugin(corruptState, map[uint32]string{65002: "AS-CORRUPT"})
	readStored(corruptPlug)

	var foundMissing bool
	for _, diag := range findingsOf(t, corruptPlug) {
		if diag.Code == codeIRRListMissing {
			foundMissing = true
			if diag.Severity != string(diagnostic.SeverityError) {
				t.Fatalf("corrupt list severity = %q, want error", diag.Severity)
			}
			if !strings.Contains(diag.Message, "AS65002") || diag.Fix != fixShowBGPIRR {
				t.Fatalf("corrupt list diagnostic = %+v, want AS65002 and fix %q", diag, fixShowBGPIRR)
			}
		}
	}
	if !foundMissing {
		t.Fatal("corrupt first read with no prior list did not emit doctor-bgp-irr-list-missing")
	}
	if !strings.Contains(logs.String(), "code="+codeIRRListMissing) {
		t.Fatalf("expected warn log to carry code=%s, got: %s", codeIRRListMissing, logs.String())
	}
}

// VALIDATES: AC-43 -- runtime check reports doctor-bgp-irr-readmit-full as
// SeverityWarning with held count against heldPrefixMax when readmitter.full
// is set, tags its Warn log with the code, and clears when held drains below
// the cap.
func TestDoctorIRRReadmitFull(t *testing.T) {
	logs := &irrSyncWriter{}
	testLog := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelWarn}))
	prevLogger := logger
	logger = func() *slog.Logger { return testLog }
	t.Cleanup(func() { logger = prevLogger })

	plug := &irrPlugin{
		byASN:   make(map[uint32]*asnState),
		readmit: newReadmitter(newFakeReadmitEngine(), &countingSource{}, time.Minute),
	}
	if findings := findingsOf(t, plug); len(findings) != 0 {
		t.Fatalf("findings when readmitter not full = %+v, want none", findings)
	}

	peer := netip.MustParseAddr("192.0.2.1")
	plug.readmit.mu.Lock()
	for i := range heldPrefixMax {
		addr := netip.AddrFrom4([4]byte{10, byte(i >> 16), byte(i >> 8), byte(i)})
		plug.readmit.held[heldKey{peer: peer, family: "ipv4/unicast", prefix: netip.PrefixFrom(addr, 32)}] = 65001
	}
	overflow := heldKey{peer: peer, family: "ipv4/unicast", prefix: netip.MustParsePrefix("198.51.100.1/32")}
	plug.readmit.insert(overflow, 65001)
	plug.readmit.changed()
	plug.readmit.mu.Unlock()

	findings := findingsOf(t, plug)
	if len(findings) != 1 {
		t.Fatalf("findings when readmitter full = %+v, want 1", findings)
	}
	f := findings[0]
	if f.Code != codeIRRReadmitFull {
		t.Fatalf("code = %q, want %q", f.Code, codeIRRReadmitFull)
	}
	if f.Severity != string(diagnostic.SeverityWarning) {
		t.Fatalf("severity = %q, want %q", f.Severity, diagnostic.SeverityWarning)
	}
	if !strings.Contains(f.Message, "100000 of 100000") {
		t.Fatalf("message %q must report held count against heldPrefixMax", f.Message)
	}
	if f.Fix != fixShowBGPIRR {
		t.Fatalf("fix = %q, want %q", f.Fix, fixShowBGPIRR)
	}
	if !strings.Contains(logs.String(), "code="+codeIRRReadmitFull) {
		t.Fatalf("expected warn log to carry code=%s, got: %s", codeIRRReadmitFull, logs.String())
	}

	// Recovery: forgetting one prefix drains below heldPrefixMax and clears full.
	plug.readmit.forget(peer, "ipv4/unicast", []netip.Prefix{netip.MustParsePrefix("10.0.0.0/32")})
	if findings := findingsOf(t, plug); len(findings) != 0 {
		t.Fatalf("findings after draining below cap = %+v, want none", findings)
	}
}

// VALIDATES: AC-80 -- engine-contract invariant violations in
// handleFilterUpdate log diagnostic.CodeDoctorInternalDefect and raise one
// transient event each on issuequeue without spamming per route.
func TestIRRInternalDefectRaisesAndLogs(t *testing.T) {
	logs := &irrSyncWriter{}
	testLog := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelWarn}))
	prevLogger := logger
	logger = func() *slog.Logger { return testLog }
	t.Cleanup(func() { logger = prevLogger })

	pub := &irrTestPublisher{}
	q := issuequeue.Start(pub)
	t.Cleanup(q.Stop)

	plug := &irrPlugin{
		issues: q,
		byASN:  make(map[uint32]*asnState),
	}

	// Trigger filter-name invariant twice: only one bus raise should occur.
	badName := &sdk.FilterUpdateInput{Filter: "not-an-asn", Peer: "192.0.2.1"}
	plug.handleFilterUpdate(badName)
	plug.handleFilterUpdate(badName)

	// Trigger fields-decode invariant twice: only one bus raise should occur.
	badFields := &sdk.FilterUpdateInput{Filter: "65001", Peer: "192.0.2.1", Fields: json.RawMessage(`{invalid`)}
	plug.handleFilterUpdate(badFields)
	plug.handleFilterUpdate(badFields)

	q.Flush()

	pub.mu.Lock()
	raises := append([]sdk.Issue(nil), pub.raises...)
	pub.mu.Unlock()

	if len(raises) != 2 {
		t.Fatalf("issuequeue raises = %d, want 2 (one per defect site): %+v", len(raises), raises)
	}
	for _, issue := range raises {
		if issue.Code != diagnostic.CodeDoctorInternalDefect {
			t.Errorf("issue code = %q, want %q", issue.Code, diagnostic.CodeDoctorInternalDefect)
		}
		if issue.Fix != exampleShowErrors {
			t.Errorf("issue fix = %q, want %q", issue.Fix, exampleShowErrors)
		}
	}
	if !strings.Contains(logs.String(), "code="+diagnostic.CodeDoctorInternalDefect) {
		t.Fatalf("expected warn logs to carry code=%s, got: %s", diagnostic.CodeDoctorInternalDefect, logs.String())
	}
}
