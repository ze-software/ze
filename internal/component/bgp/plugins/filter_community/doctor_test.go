// Design: docs/architecture/doctor-and-health-checks.md -- tests for AC-45 blackhole withholding check and AC-80 handler defects
// Detail: doctor.go -- checkBlackholeWithheld and its registration
// Detail: handler.go -- genericCommunityHandler internal defect reporting

package filter_community

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	_ "github.com/ze-software/ze/internal/component/bgp/yang"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

type communityTestPublisher struct {
	mu     sync.Mutex
	raises []sdk.Issue
}

func (p *communityTestPublisher) RaiseIssue(_ context.Context, issue sdk.Issue) error {
	p.mu.Lock()
	p.raises = append(p.raises, issue)
	p.mu.Unlock()
	return nil
}

func (p *communityTestPublisher) ClearIssue(_ context.Context, _, _ string) error {
	return nil
}

type communitySyncWriter struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (w *communitySyncWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.Write(p)
}

func (w *communitySyncWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.String()
}

// VALIDATES: AC-45 -- bgp-filter-community registers its post-config doctor
// check and diagnostic code in init().
func TestDoctorBlackholeCheckRegistered(t *testing.T) {
	if diagnostic.Lookup(codeDoctorBGPBlackholeWithheld) == nil {
		t.Fatalf("diagnostic code %s is not registered", codeDoctorBGPBlackholeWithheld)
	}
	for _, check := range registry.PluginDoctorChecks() {
		if check.Name != blackholeWithheldCheckName {
			continue
		}
		if check.PluginName != communityPluginName {
			t.Fatalf("plugin name = %q, want %q", check.PluginName, communityPluginName)
		}
		if check.Phase != rpc.DoctorPhasePostConfig {
			t.Fatalf("phase = %q, want %q", check.Phase, rpc.DoctorPhasePostConfig)
		}
		if check.Check == nil {
			t.Fatal("check function is nil")
		}
		return
	}
	t.Fatalf("plugin %s did not register %s", communityPluginName, blackholeWithheldCheckName)
}

// VALIDATES: AC-45 -- bilateral eBGP destination peers without RFC 7999
// BLACKHOLE (65535:666) agreement are reported as SeverityWarning under
// doctor-bgp-blackhole-withheld with the agreement leaf in Fix whenever
// BLACKHOLE-tagged routes can reach them, while agreed peers, iBGP peers,
// route-server clients, guarded sources, and non-blackhole configs stay clean.
func TestDoctorBlackholeWithheld(t *testing.T) {
	// 1. Config with no blackhole usage at all produces no findings.
	plain := map[string]any{
		"session": map[string]any{"asn": map[string]any{"local": "65000"}},
		"peer": map[string]any{
			"transit-a": map[string]any{
				"connection": map[string]any{"remote": map[string]any{"ip": "10.0.0.1"}},
				"session":    map[string]any{"asn": map[string]any{"remote": "65001"}},
			},
			"transit-b": map[string]any{
				"connection": map[string]any{"remote": map[string]any{"ip": "10.0.0.2"}},
				"session":    map[string]any{"asn": map[string]any{"remote": "65002"}},
			},
		},
	}
	if diags := blackholeWithheldFindings(plain, policygroup.Lookup{}); len(diags) != 0 {
		t.Fatalf("non-blackhole config diagnostics = %+v, want none", diags)
	}

	// 2. Unguarded blackhole source + mixed destinations:
	//    - src-cust: agrees to BLACKHOLE via default prefixes (source)
	//    - dest-agreed: explicitly agrees to blackhole -> clean
	//    - dest-ibgp: iBGP (remote == local) -> exempt
	//    - dest-rs: rs-client true -> exempt
	//    - dest-unagreed: bilateral eBGP with no blackhole block -> warned
	//    - dest-custom-only: bilateral eBGP agreeing only to 65001:666 -> warned
	mixed := map[string]any{
		"session": map[string]any{"asn": map[string]any{"local": "65000"}},
		"peer": map[string]any{
			"src-cust": map[string]any{
				"connection": map[string]any{"remote": map[string]any{"ip": "10.0.0.1"}},
				"session":    map[string]any{"asn": map[string]any{"remote": "65001"}},
				"blackhole":  map[string]any{"prefixes": []any{"192.0.2.0/24"}},
			},
			"dest-agreed": map[string]any{
				"connection": map[string]any{"remote": map[string]any{"ip": "10.0.0.2"}},
				"session":    map[string]any{"asn": map[string]any{"remote": "65002"}},
				"blackhole":  map[string]any{"communities": []any{"blackhole"}},
			},
			"dest-ibgp": map[string]any{
				"connection": map[string]any{"remote": map[string]any{"ip": "10.0.0.3"}},
				"session":    map[string]any{"asn": map[string]any{"remote": "65000"}},
			},
			"dest-rs": map[string]any{
				"connection": map[string]any{"remote": map[string]any{"ip": "10.0.0.4"}},
				"session":    map[string]any{"asn": map[string]any{"remote": "65004"}, "rs-client": "true"},
			},
			"dest-unagreed": map[string]any{
				"connection": map[string]any{"remote": map[string]any{"ip": "10.0.0.5"}},
				"session":    map[string]any{"asn": map[string]any{"remote": "65005"}},
			},
			"dest-custom-only": map[string]any{
				"connection": map[string]any{"remote": map[string]any{"ip": "10.0.0.6"}},
				"session":    map[string]any{"asn": map[string]any{"remote": "65006"}},
				"blackhole":  map[string]any{"communities": []any{"65001:666"}},
			},
		},
	}

	diags := blackholeWithheldFindings(mixed, policygroup.Lookup{})
	if len(diags) != 2 {
		t.Fatalf("mixed diagnostics = %+v, want 2 (dest-custom-only, dest-unagreed)", diags)
	}
	wantPeers := []string{"dest-custom-only", "dest-unagreed"}
	for i, d := range diags {
		if d.Code != codeDoctorBGPBlackholeWithheld {
			t.Fatalf("diag[%d] code = %q, want %q", i, d.Code, codeDoctorBGPBlackholeWithheld)
		}
		if d.Severity != string(diagnostic.SeverityWarning) {
			t.Fatalf("diag[%d] severity = %q, want %q", i, d.Severity, diagnostic.SeverityWarning)
		}
		if !strings.Contains(d.Message, "peer "+wantPeers[i]) {
			t.Fatalf("diag[%d] message %q must name peer %s", i, d.Message, wantPeers[i])
		}
		wantFix := "set bgp peer " + wantPeers[i] + " blackhole communities blackhole"
		if d.Fix != wantFix {
			t.Fatalf("diag[%d] fix = %q, want %q", i, d.Fix, wantFix)
		}
	}

	// 3. Guarded source (blackhole-propagation no-export) blocks eBGP propagation -> clean.
	guarded := map[string]any{
		"session": map[string]any{"asn": map[string]any{"local": "65000"}},
		"peer": map[string]any{
			"src-cust": map[string]any{
				"connection": map[string]any{"remote": map[string]any{"ip": "10.0.0.1"}},
				"session":    map[string]any{"asn": map[string]any{"remote": "65001"}},
				"blackhole":  map[string]any{"prefixes": []any{"192.0.2.0/24"}},
				"filter": map[string]any{
					"ingress": map[string]any{
						"community": map[string]any{"blackhole-propagation": "no-export"},
					},
				},
			},
			"dest-unagreed": map[string]any{
				"connection": map[string]any{"remote": map[string]any{"ip": "10.0.0.5"}},
				"session":    map[string]any{"asn": map[string]any{"remote": "65005"}},
			},
		},
	}
	if diags := blackholeWithheldFindings(guarded, policygroup.Lookup{}); len(diags) != 0 {
		t.Fatalf("guarded source diagnostics = %+v, want none", diags)
	}

	// 4. Egress community tag adding 65535:666 to an unagreed bilateral peer -> warned.
	egressTagged := map[string]any{
		"session": map[string]any{"asn": map[string]any{"local": "65000"}},
		"community": map[string]any{
			"standard": map[string]any{
				"rtbh": map[string]any{"value": []any{"65535:666"}},
			},
		},
		"peer": map[string]any{
			"dest-egress": map[string]any{
				"connection": map[string]any{"remote": map[string]any{"ip": "10.0.0.7"}},
				"session":    map[string]any{"asn": map[string]any{"remote": "65007"}},
				"filter": map[string]any{
					"egress": map[string]any{
						"community": map[string]any{"tag": []any{"rtbh"}},
					},
				},
			},
		},
	}
	egressDiags := blackholeWithheldFindings(egressTagged, policygroup.Lookup{})
	if len(egressDiags) != 1 || egressDiags[0].Code != codeDoctorBGPBlackholeWithheld {
		t.Fatalf("egress-tagged diagnostics = %+v, want 1 %s", egressDiags, codeDoctorBGPBlackholeWithheld)
	}

	// 5. End-to-end checkBlackholeWithheld over a *config.Tree.
	tree := config.NewTree()
	bgp := tree.GetOrCreateContainer(configRootBGP)
	bgp.GetOrCreateContainer("session").GetOrCreateContainer("asn").Set("local", "65000")

	src := config.NewTree()
	src.GetOrCreateContainer("connection").GetOrCreateContainer("remote").Set("ip", "10.0.0.1")
	src.GetOrCreateContainer("session").GetOrCreateContainer("asn").Set("remote", "65001")
	src.GetOrCreateContainer("blackhole").SetSlice("prefixes", []string{"192.0.2.0/24"})
	bgp.AddListEntry("peer", "src-peer", src)

	dst := config.NewTree()
	dst.GetOrCreateContainer("connection").GetOrCreateContainer("remote").Set("ip", "10.0.0.2")
	dst.GetOrCreateContainer("session").GetOrCreateContainer("asn").Set("remote", "65002")
	bgp.AddListEntry("peer", "dst-peer", dst)

	treeDiags := checkBlackholeWithheld(registry.DoctorCheckContext{Tree: tree})
	if len(treeDiags) != 1 || treeDiags[0].Code != codeDoctorBGPBlackholeWithheld || treeDiags[0].Fix != "set bgp peer dst-peer blackhole communities blackhole" {
		t.Fatalf("tree diagnostics = %+v, want 1 warning for dst-peer", treeDiags)
	}
	if empty := checkBlackholeWithheld(registry.DoctorCheckContext{}); len(empty) != 0 {
		t.Fatalf("empty context diagnostics = %+v, want none", empty)
	}
}

// VALIDATES: AC-80 -- malformed remove buffers and malformed attribute values
// in genericCommunityHandler log diagnostic.CodeDoctorInternalDefect (while
// preserving buffer-length/value-length attributes) and raise one event each
// on issuequeue.
func TestCommunityHandlerInternalDefectRaisesAndLogs(t *testing.T) {
	logs := &communitySyncWriter{}
	testLog := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelWarn}))
	prevLogger := logger
	logger = func() *slog.Logger { return testLog }
	t.Cleanup(func() { logger = prevLogger })

	pub := &communityTestPublisher{}
	q := issuequeue.Start(pub)
	prevQueue := communityIssues.Swap(q)
	removeBufDefectRaised.Store(false)
	attrValueDefectRaised.Store(false)
	t.Cleanup(func() {
		communityIssues.Store(prevQueue)
		q.Stop()
		removeBufDefectRaised.Store(false)
		attrValueDefectRaised.Store(false)
	})

	// Trigger malformed remove buffer twice -> 1 bus raise.
	for range 2 {
		planAttr(communityAttrModHandler, byte(attribute.AttrCommunity), buildFullCommunityAttr([]byte{0x00, 0x01, 0x00, 0x02}), []filterapi.AttrOp{{
			Code:   byte(attribute.AttrCommunity),
			Action: filterapi.AttrModRemove,
			Buf:    []byte{0x01, 0x02, 0x03},
		}})
	}

	// Trigger malformed attribute value twice -> 1 bus raise.
	for range 2 {
		planAttr(communityAttrModHandler, byte(attribute.AttrCommunity), buildFullCommunityAttr([]byte{0x01, 0x02, 0x03}), []filterapi.AttrOp{{
			Code:   byte(attribute.AttrCommunity),
			Action: filterapi.AttrModAdd,
			Buf:    []byte{0x00, 0x01, 0x00, 0x02},
		}})
	}

	q.Flush()

	pub.mu.Lock()
	raises := append([]sdk.Issue(nil), pub.raises...)
	pub.mu.Unlock()

	if len(raises) != 2 {
		t.Fatalf("issuequeue raises = %d, want 2 (remove buffer + attribute value): %+v", len(raises), raises)
	}
	for _, issue := range raises {
		if issue.Code != diagnostic.CodeDoctorInternalDefect {
			t.Errorf("issue code = %q, want %q", issue.Code, diagnostic.CodeDoctorInternalDefect)
		}
		if issue.Fix != fixShowErrors {
			t.Errorf("issue fix = %q, want %q", issue.Fix, fixShowErrors)
		}
	}
	out := logs.String()
	if !strings.Contains(out, "code="+diagnostic.CodeDoctorInternalDefect) {
		t.Fatalf("expected warn logs to carry code=%s, got: %s", diagnostic.CodeDoctorInternalDefect, out)
	}
	if !strings.Contains(out, "buffer-length=3") || !strings.Contains(out, "value-length=3") {
		t.Fatalf("expected warn logs to preserve buffer-length and value-length, got: %s", out)
	}
}
