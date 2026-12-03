// Design: docs/architecture/config/transaction-protocol.md -- daemon-only config projection.
package server

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const projectionTestRoot = "projection-test"

func init() {
	if err := config.RegisterDaemonConfigSubtree(projectionTestRoot + "/private"); err != nil {
		panic("BUG: plugin projection test registration failed: " + err.Error())
	}
}

// VALIDATES: Verify, apply, and operation decomposition use the same daemon-only
// configuration boundary during a reload and its compensation.
// PREVENTS: A section, diff, or ordered-operation snapshot disclosing either
// side of a daemon-only change to a wildcard, ancestor, or exact-root reader.
func TestReloadProjectsDaemonOnlyConfigFromPluginPayloads(t *testing.T) {
	const beforeSecret, afterSecret = "synthetic-private-old", "synthetic-private-new"
	const beforePublic, afterPublic = "public-old", "public-new"
	tree := func(public, private string) map[string]any {
		return map[string]any{projectionTestRoot: map[string]any{
			"public": public,
			"private": map[string]any{
				"value": private,
			},
		}}
	}
	before, after := tree(beforePublic, beforeSecret), tree(afterPublic, afterSecret)
	reactor := &mockReloadReactor{tree: before}
	plugins := []pluginDef{
		{name: "wildcard-reader", roots: []string{"*"}},
		{
			name:  "ancestor-decomposer",
			roots: []string{projectionTestRoot},
			configOps: []rpc.ConfigOperationDecl{{
				Root:       projectionTestRoot,
				Decompose:  true,
				Operations: []rpc.ConfigOperationType{testOpSetProperty},
			}},
		},
		{name: "exact-reader", roots: []string{projectionTestRoot + "/private"}},
	}
	s := newTestReloadServer(t, reactor, plugins)
	ctx, finish := s.DeferReloadAcceptance(t.Context())
	defer finish(false) //nolint:errcheck // The completion outcome is asserted below.

	checkPayloads := func(wantActive, wantCandidate string) {
		t.Helper()
		for _, p := range plugins[:2] {
			m := p.responder
			m.mu.Lock()
			verify := append([]rpc.ConfigSection(nil), m.verifySections...)
			apply := append([]rpc.ConfigDiffSection(nil), m.applySections...)
			decomposed, decompose := m.opDecomposeCalls, m.opDecomposeInput
			m.mu.Unlock()

			require.Len(t, verify, 1, p.name)
			require.Contains(t, verify[0].Data, wantCandidate, p.name)
			require.Len(t, apply, 1, p.name)
			require.Contains(t, apply[0].Changed, wantActive, p.name)
			require.Contains(t, apply[0].Changed, wantCandidate, p.name)
			payload, err := json.Marshal([]any{verify, apply, decompose})
			require.NoError(t, err)
			require.NotContains(t, string(payload), beforeSecret, p.name)
			require.NotContains(t, string(payload), afterSecret, p.name)
			require.NotContains(t, string(payload), projectionTestRoot+"/private", p.name)
			if len(p.configOps) > 0 {
				require.Positive(t, decomposed, p.name)
				require.Contains(t, decompose.Active.Data, wantActive, p.name)
				require.Contains(t, decompose.Candidate.Data, wantCandidate, p.name)
			}
		}
		require.Zero(t, plugins[2].responder.getVerifyCalls(), "exact reader")
		require.Zero(t, plugins[2].responder.getApplyCalls(), "exact reader")
	}
	require.NoError(t, s.ReloadConfig(ctx, after))
	require.Equal(t, after, reactor.setTree)
	require.Equal(t, after, reactor.applyTree)
	checkPayloads(beforePublic, afterPublic)

	require.NoError(t, finish(false))
	require.Equal(t, before, reactor.setTree)
	require.Equal(t, before, reactor.applyTree)
	checkPayloads(afterPublic, beforePublic)
}
