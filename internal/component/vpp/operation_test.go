// VALIDATES: VPP startup reload operation decomposition and pre-interface ordering
// PREVENTS: configure-interfaces calling newly required VPP plugin APIs (such as gre_plugin.so) before VPP restarts with that plugin

package vpp

import (
	"context"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	tx "github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func TestDecomposeVPPOperations(t *testing.T) {
	const testFeatureName = "test-gre-decompose"
	_, err := startupFeatures.register(testFeatureName, StartupFeature{
		Plugin:      "gre_plugin.so",
		ConfigReads: []string{configRootInterface},
		Enabled: func(tree *config.Tree) (bool, error) {
			if tree == nil {
				return false, nil
			}
			ifTree := tree.GetContainer(configRootInterface)
			if ifTree == nil {
				return false, nil
			}
			return len(ifTree.GetList("tunnel")) > 0, nil
		},
	})
	if err != nil {
		t.Fatalf("register test startup feature: %v", err)
	}
	t.Cleanup(func() { startupFeatures.withdraw(testFeatureName) })

	const (
		vppEnabled  = `{"vpp":{"enabled":true}}`
		vppDisabled = `{"vpp":{"enabled":false}}`
		ifaceBase   = `{"interface":{"backend":"vpp"}}`
		ifaceGRE    = `{"interface":{"backend":"vpp","tunnel":{"gretun0":{"enabled":true}}}}`
	)

	t.Run("kernel-only emits nothing", func(t *testing.T) {
		ops, err := decomposeVPPOperations(context.Background(), tx.DecomposeRequest{
			Root:          componentVPP,
			ActiveRoot:    "{}",
			CandidateRoot: "{}",
			Further:       map[string]tx.RootSides{configRootInterface: {Active: "{}", Candidate: ifaceGRE}},
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(ops) != 0 {
			t.Fatalf("got %d ops, want 0", len(ops))
		}
	})

	t.Run("newly enabled VPP emits nothing so auto-loaded VPP is not required as participant", func(t *testing.T) {
		ops, err := decomposeVPPOperations(context.Background(), tx.DecomposeRequest{
			Root:          componentVPP,
			ActiveRoot:    "{}",
			CandidateRoot: vppEnabled,
			Further:       map[string]tx.RootSides{configRootInterface: {Active: "{}", Candidate: ifaceGRE}},
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(ops) != 0 {
			t.Fatalf("got %d ops, want 0", len(ops))
		}
	})

	t.Run("disabling VPP emits nothing", func(t *testing.T) {
		ops, err := decomposeVPPOperations(context.Background(), tx.DecomposeRequest{
			Root:          componentVPP,
			ActiveRoot:    vppEnabled,
			CandidateRoot: vppDisabled,
			Further:       map[string]tx.RootSides{configRootInterface: {Active: ifaceGRE, Candidate: "{}"}},
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(ops) != 0 {
			t.Fatalf("got %d ops, want 0", len(ops))
		}
	})

	t.Run("unchanged VPP startup output emits nothing", func(t *testing.T) {
		ops, err := decomposeVPPOperations(context.Background(), tx.DecomposeRequest{
			Root:          componentVPP,
			ActiveRoot:    vppEnabled,
			CandidateRoot: vppEnabled,
			Further:       map[string]tx.RootSides{configRootInterface: {Active: ifaceBase, Candidate: ifaceBase}},
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(ops) != 0 {
			t.Fatalf("got %d ops, want 0", len(ops))
		}
	})

	t.Run("adding GRE tunnel on running VPP emits apply-vpp-startup ordered before configure-interfaces and firewall", func(t *testing.T) {
		ops, err := decomposeVPPOperations(context.Background(), tx.DecomposeRequest{
			Root:          componentVPP,
			ActiveRoot:    vppEnabled,
			CandidateRoot: vppEnabled,
			Further:       map[string]tx.RootSides{configRootInterface: {Active: ifaceBase, Candidate: ifaceGRE}},
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(ops) != 1 || ops[0].Type != operationApplyVPPStartup {
			t.Fatalf("got ops=%+v, want single %s", ops, operationApplyVPPStartup)
		}

		// Verify the registered constraint rules place vpp-apply-startup before
		// interface operations and before coarse Zone 3 sections (firewall).
		allOps := []tx.ConfigOperation{
			{
				ID:    "iface-configure",
				Root:  configRootInterface,
				Owner: configRootInterface,
				Type:  sdk.ConfigOperationType("configure-interfaces"),
				Verb:  tx.VerbModify,
			},
			tx.SectionApplyNode("firewall", nil),
			ops[0],
		}
		graph, err := tx.BuildOperationGraph(allOps, tx.ConstraintRules())
		if err != nil {
			t.Fatalf("BuildOperationGraph: %v", err)
		}
		sorted, err := tx.TopologicalSort(graph)
		if err != nil {
			t.Fatalf("TopologicalSort: %v", err)
		}
		wantOrder := []string{"vpp-apply-startup", "iface-configure", "section-apply-firewall"}
		if len(sorted) != len(wantOrder) {
			t.Fatalf("sorted len=%d (%+v), want %d", len(sorted), sorted, len(wantOrder))
		}
		for i, want := range wantOrder {
			if sorted[i].ID != want {
				t.Fatalf("sorted[%d].ID = %q, want %q (full order: %+v)", i, sorted[i].ID, want, sorted)
			}
		}
	})
}
