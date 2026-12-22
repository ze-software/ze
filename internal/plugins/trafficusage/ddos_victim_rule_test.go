package trafficusage

import (
	"encoding/json"
	"testing"

	"github.com/ze-software/ze/internal/core/ddosevent"
)

// TestDDoSVictimRuleMatchesParsedConfig reads each `traffic usage` block both
// ways: as this plugin resolves it, and as the DDoS doctor checks do.
//
// VALIDATES: ddosevent.TrafficUsageNamesVictim answers yes exactly when
// ParseConfig resolves at least one interface that counts addresses.
// PREVENTS: a change to how an interface is resolved here leaving `ze doctor`
// with the old rule.
func TestDDoSVictimRuleMatchesParsedConfig(t *testing.T) {
	blocks := map[string]string{
		"not enabled":                  `{"track-ip":"true","interfaces":{"interface":{"eth0":{}}}}`,
		"no interface listed":          `{"enabled":"true","track-ip":"true"}`,
		"every interface disabled":     `{"enabled":"true","track-ip":"true","interfaces":{"interface":{"eth0":{"enabled":"false"}}}}`,
		"global track-ip inherited":    `{"enabled":"true","track-ip":"true","interfaces":{"interface":{"eth0":{}}}}`,
		"global track-ip turned off":   `{"enabled":"true","track-ip":"true","interfaces":{"interface":{"eth0":{"track-ip":"false"}}}}`,
		"own track-ip":                 `{"enabled":"true","interfaces":{"interface":{"eth0":{"track-ip":"true"},"eth1":{}}}}`,
		"only a disabled one tracks":   `{"enabled":"true","interfaces":{"interface":{"eth0":{"enabled":"false","track-ip":"true"},"eth1":{}}}}`,
		"no interface tracks anything": `{"enabled":"true","interfaces":{"interface":{"eth0":{}}}}`,
	}
	for name, block := range blocks {
		t.Run(name, func(t *testing.T) {
			var usage map[string]any
			if err := json.Unmarshal([]byte(block), &usage); err != nil {
				t.Fatalf("test block: %v", err)
			}
			cfg, err := ParseConfig(`{"traffic":{"usage":` + block + `}}`)
			if err != nil {
				t.Fatalf("ParseConfig: %v", err)
			}
			resolved := false
			if cfg.Enabled {
				for _, ifc := range cfg.Interfaces {
					resolved = resolved || ifc.TrackIP
				}
			}
			if got := ddosevent.TrafficUsageNamesVictim(usage); got != resolved {
				t.Errorf("TrafficUsageNamesVictim = %v, but the plugin resolves %v for %s", got, resolved, block)
			}
		})
	}
}
