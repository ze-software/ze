package yang

import (
	"strings"
	"testing"
)

// TestRibPoolStatsSchemaOwnsPoolStats asserts the BGP rib plugin owns
// the "metrics pool" command node (ze-bgp:pool-stats). pool-stats reads the BGP
// RIB attribute pools (bgp/plugins/rib/pool) and lives beside them; the central metrics verb keeps
// only the generic Prometheus-registry commands. This is the owner half of the
// self-containment invariant. See ai/rules/plugins.md.
func TestRibPoolStatsSchemaOwnsPoolStats(t *testing.T) {
	if !strings.Contains(ZeRibPoolStatsCmd.SourceText(), `ze:command "ze-bgp:pool-stats"`) {
		t.Error("ze-rib-poolstats-cmd.yang must declare the ze-bgp:pool-stats command")
	}
	if !strings.Contains(ZeRibPoolStatsCmd.SourceText(), "container metrics") ||
		!strings.Contains(ZeRibPoolStatsCmd.SourceText(), "container pool") {
		t.Error("ze-rib-poolstats-cmd.yang must container-merge metrics > pool")
	}
}
