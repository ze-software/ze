// Design: docs/architecture/config/transaction-protocol.md -- VPP config verify warning contract

package vpp

import (
	"errors"
	"net"
	"testing"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestVerifyWarnsNodesWithoutPerNodeCounters verifies AC-3: selecting nodes
// explicitly in vpp stats groups while per-node-counters is false returns a
// non-blocking info VerifyWarning with fix `set vpp stats per-node-counters true`
// and leaves cfgTx ready to apply.
//
// VALIDATES: AC-3 and AC-7 on the VPP config-verify callback path.
// PREVENTS: missing commit warning when nodes is selected without
// per-node-counters, or spurious warnings on bare default configs.
func TestVerifyWarnsNodesWithoutPerNodeCounters(t *testing.T) {
	newTx := func() (*sdk.ConfigTx[*VPPSettings], sdk.ConfigVerifyWithContextHandler) {
		var installed *VPPSettings
		cfgTx := sdk.NewConfigTx(&VPPSettings{Enabled: false}, parseVPPTransaction, func(s *VPPSettings) error {
			installed = s
			_ = installed
			return nil
		})
		// Exercise real registration wiring on sdk.Plugin as well as the handler.
		c1, c2 := net.Pipe()
		t.Cleanup(func() {
			_ = c1.Close()
			_ = c2.Close()
		})
		p := sdk.NewWithConn(componentVPP, c1)
		cfgTx.Register(p)
		registerVPPVerifyWarnings(p, cfgTx)
		return cfgTx, vppConfigVerifyHandler(cfgTx)
	}

	t.Run("explicit nodes without per-node-counters emits info warning and accepts", func(t *testing.T) {
		cfgTx, verify := newTx()
		sections := []sdk.ConfigSection{{
			Root: componentVPP,
			Data: `{"vpp":{"enabled":"true","stats":{"groups":["interfaces","nodes"]}}}`,
		}}
		warnings, err := verify(sections, nil)
		if err != nil {
			t.Fatalf("verify returned error %v, want non-blocking warning", err)
		}
		if len(warnings) != 1 {
			t.Fatalf("len(warnings) = %d, want 1 (%#v)", len(warnings), warnings)
		}
		w := warnings[0]
		if w.Code != codeDoctorVPPStatsPerNodeCounters {
			t.Errorf("Code = %q, want %q", w.Code, codeDoctorVPPStatsPerNodeCounters)
		}
		if w.Severity != rpc.VerifyWarningSeverityInfo {
			t.Errorf("Severity = %q, want %q", w.Severity, rpc.VerifyWarningSeverityInfo)
		}
		if w.Subject != vppStatsPerNodeCountersSubject {
			t.Errorf("Subject = %q, want %q", w.Subject, vppStatsPerNodeCountersSubject)
		}
		if w.Fix != vppStatsPerNodeCountersFix {
			t.Errorf("Fix = %q, want %q", w.Fix, vppStatsPerNodeCountersFix)
		}
		if err := cfgTx.Apply(); err != nil {
			t.Fatalf("Apply() after warning verify failed: %v", err)
		}
	})

	for _, tc := range []struct {
		name string
		data string
	}{
		{
			name: "nodes with per-node-counters true is silent",
			data: `{"vpp":{"enabled":"true","stats":{"groups":["interfaces","nodes"],"per-node-counters":"true"}}}`,
		},
		{
			name: "omitted groups default is silent",
			data: `{"vpp":{"enabled":"true"}}`,
		},
		{
			name: "explicit groups without nodes is silent",
			data: `{"vpp":{"enabled":"true","stats":{"groups":["interfaces","errors"]}}}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, verify := newTx()
			warnings, err := verify([]sdk.ConfigSection{{Root: componentVPP, Data: tc.data}}, nil)
			if err != nil {
				t.Fatalf("verify(%s) error: %v", tc.name, err)
			}
			if len(warnings) != 0 {
				t.Errorf("verify(%s) warnings = %#v, want none", tc.name, warnings)
			}
		})
	}

	t.Run("disabled vpp with explicit stats still refuses (AC-7)", func(t *testing.T) {
		_, verify := newTx()
		warnings, err := verify([]sdk.ConfigSection{{
			Root: componentVPP,
			Data: `{"vpp":{"enabled":"false","stats":{"groups":["nodes"]}}}`,
		}}, nil)
		if err == nil {
			t.Fatal("verify accepted explicit stats with vpp enabled false")
		}
		if len(warnings) != 0 {
			t.Errorf("expected no warnings on refused verify, got %#v", warnings)
		}
		opErr, ok := errors.AsType[*opererr.Error](err)
		if !ok {
			t.Fatalf("error = %T (%v), want *opererr.Error", err, err)
		}
		if opErr.Fix() != "set vpp enabled true" {
			t.Errorf("Fix() = %q, want %q", opErr.Fix(), "set vpp enabled true")
		}
	})
}
