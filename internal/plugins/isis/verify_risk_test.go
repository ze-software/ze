// VALIDATES: spec-commit-verify-risk-protocol AC-7 -- IS-IS verify emits structured risk warnings on session-route disruptions and stays silent otherwise
package isis

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/plugins/isis/types"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func TestPluginRiskWarnings(t *testing.T) {
	net1, err := types.ParseNET("49.0001.1920.0200.1001.00")
	if err != nil {
		t.Fatalf("parse net1: %v", err)
	}
	net2, err := types.ParseNET("49.0002.1920.0200.1002.00")
	if err != nil {
		t.Fatalf("parse net2: %v", err)
	}
	sys1, err := types.ParseSystemID("1920.0200.1001")
	if err != nil {
		t.Fatalf("parse sys1: %v", err)
	}
	sys2, err := types.ParseSystemID("1920.0200.1002")
	if err != nil {
		t.Fatalf("parse sys2: %v", err)
	}

	const secretVal = "synthetic-isis-secret-999" // secret-scan: allow
	baseCfg := func() Config {
		return Config{
			NETs:               []types.NET{net1},
			SystemID:           sys1,
			Level:              LevelL1L2,
			Level1AuthKeyChain: "kc-old",
			Interfaces: []InterfaceConfig{
				{
					Name:          "eth0",
					Enabled:       true,
					CircuitType:   CircuitPointToPoint,
					Level:         LevelL1L2,
					AddressFamily: []string{"ipv4-unicast"},
				},
				{
					Name:          "eth1",
					Enabled:       true,
					CircuitType:   CircuitBroadcast,
					Level:         LevelL1,
					AddressFamily: []string{"ipv4-unicast"},
				},
			},
			KeyChains: []KeyChainConfig{
				{
					Name: "kc-old",
					Keys: []KeyConfig{{KeyID: 1, Algorithm: "hmac-sha256", Secret: secretVal}},
				},
			},
		}
	}

	remoteISIS := &rpc.VerifyOrigin{
		Surface:    "ssh",
		RemoteAddr: "198.51.100.10:54321",
		SessionRoute: &rpc.SessionRoute{
			EgressInterface: "eth0",
			RoutePrefix:     "198.51.100.0/24",
			RouteProtocol:   "isis",
		},
	}

	assertNoSecret := func(t *testing.T, warnings []rpc.VerifyWarning) {
		t.Helper()
		for _, w := range warnings {
			if strings.Contains(w.Subject, secretVal) || strings.Contains(w.Message, secretVal) || strings.Contains(w.Fix, secretVal) {
				t.Fatalf("warning leaked secret material: %+v", w)
			}
		}
	}

	t.Run("nil_origin_silent", func(t *testing.T) {
		active := baseCfg()
		cand := Config{}
		if got := isisRiskWarnings(&active, &cand, nil); len(got) != 0 {
			t.Fatalf("expected 0 warnings for nil origin, got %+v", got)
		}
	})

	t.Run("local_origin_silent", func(t *testing.T) {
		active := baseCfg()
		cand := Config{}
		local := &rpc.VerifyOrigin{
			LocalVerified: true,
			SessionRoute:  remoteISIS.SessionRoute,
		}
		if got := isisRiskWarnings(&active, &cand, local); len(got) != 0 {
			t.Fatalf("expected 0 warnings for local origin, got %+v", got)
		}
	})

	t.Run("other_protocol_silent", func(t *testing.T) {
		active := baseCfg()
		cand := Config{}
		other := &rpc.VerifyOrigin{
			RemoteAddr: "198.51.100.10:54321",
			SessionRoute: &rpc.SessionRoute{
				EgressInterface: "eth0",
				RouteProtocol:   "ospf",
			},
		}
		if got := isisRiskWarnings(&active, &cand, other); len(got) != 0 {
			t.Fatalf("expected 0 warnings for ospf route, got %+v", got)
		}
	})

	t.Run("unrelated_circuit_silent", func(t *testing.T) {
		active := baseCfg()
		cand := baseCfg()
		cand.Interfaces[1].Enabled = false
		if got := isisRiskWarnings(&active, &cand, remoteISIS); len(got) != 0 {
			t.Fatalf("expected 0 warnings for unrelated circuit edit, got %+v", got)
		}
	})

	t.Run("process_removed_warns", func(t *testing.T) {
		active := baseCfg()
		cand := Config{}
		got := isisRiskWarnings(&active, &cand, remoteISIS)
		if len(got) != 1 || got[0].Severity != rpc.VerifyWarningSeverityRisk || got[0].Code != isisWarnProcess {
			t.Fatalf("expected process risk warning, got %+v", got)
		}
		assertNoSecret(t, got)
	})

	t.Run("system_id_change_warns", func(t *testing.T) {
		active := baseCfg()
		cand := baseCfg()
		cand.SystemID = sys2
		cand.NETs = []types.NET{net2}
		got := isisRiskWarnings(&active, &cand, remoteISIS)
		if len(got) != 1 || got[0].Severity != rpc.VerifyWarningSeverityRisk || got[0].Code != isisWarnProcess {
			t.Fatalf("expected identity risk warning, got %+v", got)
		}
		assertNoSecret(t, got)
	})

	t.Run("instance_level_change_warns", func(t *testing.T) {
		active := baseCfg()
		cand := baseCfg()
		cand.Level = LevelL2
		got := isisRiskWarnings(&active, &cand, remoteISIS)
		if len(got) != 1 || got[0].Severity != rpc.VerifyWarningSeverityRisk || got[0].Code != isisWarnLevel {
			t.Fatalf("expected level risk warning, got %+v", got)
		}
		assertNoSecret(t, got)
	})

	t.Run("circuit_disabled_warns", func(t *testing.T) {
		active := baseCfg()
		cand := baseCfg()
		cand.Interfaces[0].Enabled = false
		got := isisRiskWarnings(&active, &cand, remoteISIS)
		if len(got) != 1 || got[0].Severity != rpc.VerifyWarningSeverityRisk || got[0].Code != isisWarnCircuit {
			t.Fatalf("expected circuit risk warning, got %+v", got)
		}
		assertNoSecret(t, got)
	})

	t.Run("auth_keychain_change_warns_without_secret", func(t *testing.T) {
		active := baseCfg()
		cand := baseCfg()
		cand.Level1AuthKeyChain = "kc-new"
		cand.KeyChains = append(cand.KeyChains, KeyChainConfig{
			Name: "kc-new",
			Keys: []KeyConfig{{KeyID: 2, Algorithm: "hmac-sha256", Secret: secretVal}},
		})
		got := isisRiskWarnings(&active, &cand, remoteISIS)
		if len(got) != 1 || got[0].Severity != rpc.VerifyWarningSeverityRisk || got[0].Code != isisWarnLevel {
			t.Fatalf("expected level auth risk warning, got %+v", got)
		}
		assertNoSecret(t, got)
	})
}
