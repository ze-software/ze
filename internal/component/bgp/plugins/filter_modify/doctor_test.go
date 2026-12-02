// Design: docs/architecture/doctor-and-health-checks.md -- tests for AC-44 modify del { med; } export doctor check
// Detail: doctor.go -- checkModifyMEDOnExport and its registration

package filter_modify

import (
	"bytes"
	"log/slog"
	"strings"
	"sync"
	"testing"

	_ "github.com/ze-software/ze/internal/component/bgp/yang"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	_ "github.com/ze-software/ze/internal/component/policy/yang"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

type modifySyncWriter struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (w *modifySyncWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.Write(p)
}

func (w *modifySyncWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.String()
}

// VALIDATES: AC-44 -- bgp-filter-modify registers its post-config doctor check
// and diagnostic code in init().
func TestDoctorModifyMEDCheckRegistered(t *testing.T) {
	if diagnostic.Lookup(codeDoctorBGPModifyMEDIgnored) == nil {
		t.Fatalf("diagnostic code %s is not registered", codeDoctorBGPModifyMEDIgnored)
	}
	for _, check := range registry.PluginDoctorChecks() {
		if check.Name != modifyMEDExportCheckName {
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
	t.Fatalf("plugin %s did not register %s", pluginName, modifyMEDExportCheckName)
}

// VALIDATES: AC-44 -- referencing a policy modify filter with del { med; }
// from any BGP export chain (global, group, or peer; bare, modify:, or
// bgp-filter-modify: qualified) reports SeverityWarning under
// doctor-bgp-modify-med-ignored naming filter and chain with an exact Fix;
// import chains, export modifiers without del { med; }, and inactive export
// chains produce no findings. Also proves medRemoveFor logs the doctor code.
func TestDoctorModifyMEDIgnored(t *testing.T) {
	text := `
policy {
	modify strip-med {
		del { med; }
	}
	modify set-med {
		set { med 100; }
	}
}
bgp {
	router-id 1.2.3.4;
	session { asn { local 65000 } }
	filter {
		export { filters [ modify:strip-med modify:set-med ]; }
	}
	group peers {
		filter {
			export { filters [ bgp-filter-modify:strip-med ]; }
		}
		peer p1 {
			connection { remote { ip 10.0.0.1 } local { ip 10.0.0.2 } }
			session { asn { remote 65001 } }
			filter {
				export { filters [ strip-med ]; }
			}
		}
	}
	peer p2 {
		connection { remote { ip 10.0.0.3 } local { ip 10.0.0.2 } }
		session { asn { remote 65002 } }
		filter {
			import { filters [ modify:strip-med ]; }
			export { filters [ modify:set-med ]; }
		}
	}
}
`
	tree, err := config.ParseTreeWithYANG(text, nil)
	if err != nil {
		t.Fatalf("ParseTreeWithYANG: %v", err)
	}

	diags := checkModifyMEDOnExport(registry.DoctorCheckContext{Tree: tree})
	if len(diags) != 3 {
		t.Fatalf("diagnostics = %+v, want 3 (bgp, group peers, peer p1)", diags)
	}
	wantChains := []string{"bgp export", "group peers export", "peer p1 (group peers) export"}
	for i, d := range diags {
		if d.Code != codeDoctorBGPModifyMEDIgnored {
			t.Fatalf("diag[%d] code = %q, want %q", i, d.Code, codeDoctorBGPModifyMEDIgnored)
		}
		if d.Severity != string(diagnostic.SeverityWarning) {
			t.Fatalf("diag[%d] severity = %q, want %q", i, d.Severity, diagnostic.SeverityWarning)
		}
		if !strings.Contains(d.Message, "strip-med") || !strings.Contains(d.Message, wantChains[i]) {
			t.Fatalf("diag[%d] message %q must name filter strip-med and chain %q", i, d.Message, wantChains[i])
		}
		if !strings.Contains(d.Message, "RFC 4271 Section 5.1.4") {
			t.Fatalf("diag[%d] message %q must reference RFC 4271 Section 5.1.4", i, d.Message)
		}
		if d.Fix != "delete policy modify strip-med del med" {
			t.Fatalf("diag[%d] fix = %q, want exact delete command", i, d.Fix)
		}
	}

	// Clean config: del { med; } only on import, and set { med 100; } on export.
	cleanText := `
policy {
	modify strip-med {
		del { med; }
	}
	modify set-med {
		set { med 100; }
	}
}
bgp {
	router-id 1.2.3.4;
	session { asn { local 65000 } }
	peer p1 {
		connection { remote { ip 10.0.0.1 } local { ip 10.0.0.2 } }
		session { asn { remote 65001 } }
		filter {
			import { filters [ modify:strip-med ]; }
			export { filters [ modify:set-med ]; }
		}
	}
}
`
	cleanTree, err := config.ParseTreeWithYANG(cleanText, nil)
	if err != nil {
		t.Fatalf("ParseTreeWithYANG clean: %v", err)
	}
	if clean := checkModifyMEDOnExport(registry.DoctorCheckContext{Tree: cleanTree}); len(clean) != 0 {
		t.Fatalf("clean config diagnostics = %+v, want none", clean)
	}
	if empty := checkModifyMEDOnExport(registry.DoctorCheckContext{}); len(empty) != 0 {
		t.Fatalf("empty context diagnostics = %+v, want none", empty)
	}

	// Runtime Warn log in medRemoveFor carries codeDoctorBGPModifyMEDIgnored.
	logs := &modifySyncWriter{}
	testLog := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelWarn}))
	prevLogger := logger
	logger = func() *slog.Logger { return testLog }
	t.Cleanup(func() { logger = prevLogger })

	def, err := parseModifyDef("strip-med", map[string]any{"del": map[string]any{"med": true}})
	if err != nil {
		t.Fatalf("parseModifyDef: %v", err)
	}
	route := modifyRoute("strip-med", directionExport, "")
	medRemoveFor(def, &route)
	if !strings.Contains(logs.String(), "code="+codeDoctorBGPModifyMEDIgnored) {
		t.Fatalf("expected export warn log to carry code=%s, got: %s", codeDoctorBGPModifyMEDIgnored, logs.String())
	}
}
