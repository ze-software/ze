// VALIDATES: spec-commit-verify-risk-protocol AC-7 -- OSPF verify emits structured risk warnings on session-route disruptions and stays silent otherwise
package ospf

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/plugins/ospf/types"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func TestPluginRiskWarnings(t *testing.T) {
	area0, err := types.ParseAreaID("0.0.0.0")
	if err != nil {
		t.Fatalf("parse area0: %v", err)
	}
	area1, err := types.ParseAreaID("0.0.0.1")
	if err != nil {
		t.Fatalf("parse area1: %v", err)
	}
	rid1, err := types.ParseRouterID("192.0.2.1")
	if err != nil {
		t.Fatalf("parse rid1: %v", err)
	}
	rid2, err := types.ParseRouterID("192.0.2.2")
	if err != nil {
		t.Fatalf("parse rid2: %v", err)
	}

	const secretVal = "synthetic-ospf-secret-999" // secret-scan: allow
	baseCfg := func() ospfConfig {
		return ospfConfig{
			present:  true,
			RouterID: rid1,
			Areas: []areaConfig{
				{AreaID: area0, AreaType: types.AreaTypeNormal, AuthKeyChain: "kc-old"},
				{AreaID: area1, AreaType: types.AreaTypeNormal},
			},
			Interfaces: []interfaceConfig{
				{
					Name:           "eth0",
					AreaID:         area0,
					Enabled:        true,
					NetworkType:    types.NetworkPointToPoint,
					HelloInterval:  DefaultHelloInterval,
					DeadInterval:   DefaultDeadInterval,
					Authentication: authConfig{Mode: "md5", KeyChain: "kc-old"},
				},
				{
					Name:        "eth1",
					AreaID:      area1,
					Enabled:     true,
					NetworkType: types.NetworkBroadcast,
				},
			},
			KeyChains: []keyChainConfig{
				{
					Name: "kc-old",
					Keys: []keyConfig{{KeyID: 1, Algorithm: "md5", Secret: secretVal}},
				},
			},
		}
	}

	remoteOSPF := &rpc.VerifyOrigin{
		Surface:    "ssh",
		RemoteAddr: "198.51.100.10:54321",
		SessionRoute: &rpc.SessionRoute{
			EgressInterface: "eth0",
			RoutePrefix:     "198.51.100.0/24",
			RouteProtocol:   "ospf",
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
		cand := ospfConfig{}
		if got := ospfRiskWarnings(&active, &cand, nil); len(got) != 0 {
			t.Fatalf("expected 0 warnings for nil origin, got %+v", got)
		}
	})

	t.Run("local_origin_silent", func(t *testing.T) {
		active := baseCfg()
		cand := ospfConfig{}
		local := &rpc.VerifyOrigin{
			LocalVerified: true,
			SessionRoute:  remoteOSPF.SessionRoute,
		}
		if got := ospfRiskWarnings(&active, &cand, local); len(got) != 0 {
			t.Fatalf("expected 0 warnings for local origin, got %+v", got)
		}
	})

	t.Run("other_protocol_silent", func(t *testing.T) {
		active := baseCfg()
		cand := ospfConfig{}
		bgpOrigin := &rpc.VerifyOrigin{
			RemoteAddr: "198.51.100.10:54321",
			SessionRoute: &rpc.SessionRoute{
				EgressInterface: "eth0",
				RouteProtocol:   "bgp",
			},
		}
		if got := ospfRiskWarnings(&active, &cand, bgpOrigin); len(got) != 0 {
			t.Fatalf("expected 0 warnings for bgp route, got %+v", got)
		}
	})

	t.Run("unrelated_interface_silent", func(t *testing.T) {
		active := baseCfg()
		cand := baseCfg()
		cand.Interfaces[1].Enabled = false
		if got := ospfRiskWarnings(&active, &cand, remoteOSPF); len(got) != 0 {
			t.Fatalf("expected 0 warnings for unrelated interface edit, got %+v", got)
		}
	})

	t.Run("process_removed_warns", func(t *testing.T) {
		active := baseCfg()
		cand := ospfConfig{}
		got := ospfRiskWarnings(&active, &cand, remoteOSPF)
		if len(got) != 1 || got[0].Severity != rpc.VerifyWarningSeverityRisk || got[0].Code != ospfWarnProcess {
			t.Fatalf("expected process risk warning, got %+v", got)
		}
		assertNoSecret(t, got)
	})

	t.Run("router_id_changed_warns", func(t *testing.T) {
		active := baseCfg()
		cand := baseCfg()
		cand.RouterID = rid2
		got := ospfRiskWarnings(&active, &cand, remoteOSPF)
		if len(got) != 1 || got[0].Severity != rpc.VerifyWarningSeverityRisk || got[0].Code != ospfWarnRouterID {
			t.Fatalf("expected router-id risk warning, got %+v", got)
		}
		assertNoSecret(t, got)
	})

	t.Run("egress_interface_disabled_warns", func(t *testing.T) {
		active := baseCfg()
		cand := baseCfg()
		cand.Interfaces[0].Enabled = false
		got := ospfRiskWarnings(&active, &cand, remoteOSPF)
		if len(got) != 1 || got[0].Severity != rpc.VerifyWarningSeverityRisk || got[0].Code != ospfWarnInterface {
			t.Fatalf("expected interface risk warning, got %+v", got)
		}
		assertNoSecret(t, got)
	})

	t.Run("egress_interface_area_change_warns", func(t *testing.T) {
		active := baseCfg()
		cand := baseCfg()
		cand.Interfaces[0].AreaID = area1
		got := ospfRiskWarnings(&active, &cand, remoteOSPF)
		if len(got) != 1 || got[0].Severity != rpc.VerifyWarningSeverityRisk || got[0].Code != ospfWarnArea {
			t.Fatalf("expected area risk warning, got %+v", got)
		}
		assertNoSecret(t, got)
	})

	t.Run("egress_interface_auth_change_warns_without_secret", func(t *testing.T) {
		active := baseCfg()
		cand := baseCfg()
		cand.Interfaces[0].Authentication.KeyChain = "kc-new"
		cand.KeyChains = append(cand.KeyChains, keyChainConfig{
			Name: "kc-new",
			Keys: []keyConfig{{KeyID: 2, Algorithm: "md5", Secret: secretVal}},
		})
		got := ospfRiskWarnings(&active, &cand, remoteOSPF)
		if len(got) != 1 || got[0].Severity != rpc.VerifyWarningSeverityRisk || got[0].Code != ospfWarnInterface {
			t.Fatalf("expected auth change risk warning, got %+v", got)
		}
		assertNoSecret(t, got)
	})

	t.Run("area_type_change_warns", func(t *testing.T) {
		active := baseCfg()
		cand := baseCfg()
		cand.Areas[0].AreaType = types.AreaTypeStub
		got := ospfRiskWarnings(&active, &cand, remoteOSPF)
		if len(got) != 1 || got[0].Severity != rpc.VerifyWarningSeverityRisk || got[0].Code != ospfWarnArea {
			t.Fatalf("expected area type risk warning, got %+v", got)
		}
		assertNoSecret(t, got)
	})
}
