package flowspecfirewall

import (
	"testing"

	"github.com/ze-software/ze/internal/component/firewall"
)

// VALIDATES: AC-6 -- the flowspec firewall table reservation names the living
// show rib command for FlowSpec best paths.
// PREVENTS: a firewall message quoting a retired BGP RIB spelling.
func TestFlowspecTableCommand(t *testing.T) {
	ctrl, ok := firewall.TableControlOf(tableName)
	if !ok {
		t.Fatalf("table %q is not reserved", tableName)
	}
	const want = "show rib bgp | limit family ipv4/flow | best"
	if ctrl.Command != want {
		t.Errorf("TableControlOf(%q).Command = %q, want %q", tableName, ctrl.Command, want)
	}
	if ctrl.Plugin == "" || ctrl.Decides == "" {
		t.Errorf("incomplete TableControl: %+v", ctrl)
	}
}
