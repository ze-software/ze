// Design: ai/rules/repo-maintenance.md -- binary API linux-cp plugin doctor check
// Related: doctor.go -- checkVPPLCPPlugin reading the VPP API message table

package ifacevpp

import (
	"errors"
	"strings"
	"testing"

	"go.fd.io/govpp/api"

	"github.com/ze-software/ze/internal/core/diagnostic"
)

// TestLCPPluginCheckReadsAPITable verifies AC-14: checkVPPLCPPlugin queries the
// VPP binary API message table on the configured socket (or vppSocketPath) with
// no vppctl binary involved.
func TestLCPPluginCheckReadsAPITable(t *testing.T) {
	t.Setenv("PATH", "")

	t.Run("loaded in message table", func(t *testing.T) {
		fake := &fakeLCPProbe{}
		installLCPPluginProbe(t, fake)
		tree := lcpTree("true")
		tree.GetContainer("vpp").Set("api-socket", "/run/custom/vpp-api.sock")

		got := checkVPPLCPPlugin(diagnostic.DoctorCheckContext{Tree: tree})
		if len(got) != 0 {
			t.Fatalf("loaded linux_cp API: diagnostics = %+v, want 0", got)
		}
		if fake.sockPath != "/run/custom/vpp-api.sock" {
			t.Fatalf("sockPath = %q, want configured /run/custom/vpp-api.sock", fake.sockPath)
		}
	})

	t.Run("missing from message table reports error", func(t *testing.T) {
		fake := &fakeLCPProbe{err: &api.CompatibilityError{IncompatibleMessages: []string{"lcp_itf_pair_add_del"}}}
		installLCPPluginProbe(t, fake)

		got := checkVPPLCPPlugin(diagnostic.DoctorCheckContext{Tree: lcpTree("true")})
		if len(got) != 1 {
			t.Fatalf("missing linux_cp API: diagnostics = %+v, want 1", got)
		}
		if got[0].Code != codeDoctorVPPLCPPlugin || got[0].Severity != diagnostic.SeverityError {
			t.Fatalf("got code=%s severity=%s, want error %s", got[0].Code, got[0].Severity, codeDoctorVPPLCPPlugin)
		}
		if !strings.Contains(got[0].Message, lcpPluginSO) {
			t.Fatalf("message = %q, want %s", got[0].Message, lcpPluginSO)
		}
		if fake.sockPath != vppSocketPath {
			t.Fatalf("sockPath = %q, want default %q", fake.sockPath, vppSocketPath)
		}
	})

	t.Run("unreachable socket reports warning", func(t *testing.T) {
		fake := &fakeLCPProbe{err: errors.New("dial unix /run/ze-vpp/api.sock: no such file or directory")}
		installLCPPluginProbe(t, fake)

		got := checkVPPLCPPlugin(diagnostic.DoctorCheckContext{Tree: lcpTree("true")})
		if len(got) != 1 {
			t.Fatalf("unreachable API socket: diagnostics = %+v, want 1", got)
		}
		if got[0].Code != codeDoctorVPPLCPPlugin || got[0].Severity != diagnostic.SeverityWarning {
			t.Fatalf("got code=%s severity=%s, want warning %s", got[0].Code, got[0].Severity, codeDoctorVPPLCPPlugin)
		}
	})
}
