// Design: docs/architecture/core-design.md -- external filter chain member network-instance propagation
// Related: external.go -- judgeExternal threading ExternalRoute.NetworkInstance into rpc.FilterUpdateInput

package policychain

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/policyview"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

type captureInstanceCaller struct {
	decl         ExternalDeclaration
	gotRouteInst string
	gotInputInst string
}

func (c *captureInstanceCaller) FilterDeclaration(_, _ string) (ExternalDeclaration, bool) {
	return c.decl, true
}

func (c *captureInstanceCaller) CallFilter(_ string, route *rpc.FilterRoute) (*rpc.FilterUpdateOutput, error) {
	c.gotRouteInst = route.NetworkInstance()
	in, err := route.Input()
	if err != nil {
		return nil, err
	}
	c.gotInputInst = in.NetworkInstance
	return &rpc.FilterUpdateOutput{Action: rpc.FilterAccept}, nil
}

// VALIDATES: AC-3 — judgeExternal threads ExternalRoute.NetworkInstance into
// rpc.FilterRoute.NetworkInstance() and rpc.FilterUpdateInput.NetworkInstance
// for both default ("") and named VRF ("red").
// PREVENTS: policy filter plugins losing network-instance context on filter-update.
func TestExternalFilterThreadsNetworkInstance(t *testing.T) {
	t.Parallel()

	reg, err := policy.NewRegistry()
	require.NoError(t, err)

	chain, err := Compile(
		testAttachment,
		reg,
		[]Member{{Plugin: "test-filter", Name: "f1"}},
		policy.FinalAccept,
		Bases{},
	)
	require.NoError(t, err)

	for _, instance := range []string{"", "red"} {
		t.Run("instance_"+instance, func(t *testing.T) {
			t.Parallel()
			caller := &captureInstanceCaller{
				decl: ExternalDeclaration{
					Reads:   []string{"med"},
					OnError: rpc.OnErrorReject,
				},
			}
			var view policyview.View
			view.Reset(update(t, originIGP()), policyview.Session{})
			defer view.Clear()
			var run RunSets
			run.SetRoute(ExternalRoute{
				Caller:          caller,
				NetworkInstance: instance,
				Direction:       "import",
				Peer:            "192.0.2.2",
				PeerAS:          65002,
			})
			t.Cleanup(func() { run.SetRoute(ExternalRoute{}) })

			res := chain.Run(&view, &run)
			assert.Equal(t, OutcomeAccept, res.Action)
			assert.Equal(t, instance, caller.gotRouteInst)
			assert.Equal(t, instance, caller.gotInputInst)
		})
	}
}
