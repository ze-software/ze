// Design: docs/architecture/l2tp/bng-5-pppoe.md -- VPP session composition
// Related: ../../pppoe/dataplane/vpp/factory.go -- VPP session constructor

package pppoevpp

import (
	"context"

	"github.com/ze-software/ze/internal/component/l2tp/pppoe/dataplane"
	vppdataplane "github.com/ze-software/ze/internal/component/l2tp/pppoe/dataplane/vpp"
)

func init() {
	if err := dataplane.RegisterSessionDataplane(vppdataplane.Name, vppdataplane.Prepare, subscribeVPPLifecycle); err != nil {
		panic("BUG: cannot register VPP PPPoE session backend: " + err.Error())
	}
	if err := dataplane.RegisterSessionReconciler(vppdataplane.Name, func(ctx context.Context) error {
		_, err := vppdataplane.Reconcile(ctx)
		return err
	}); err != nil {
		panic("BUG: cannot register VPP PPPoE session reconciler: " + err.Error())
	}
	if err := dataplane.RegisterSessionRateSupport(vppdataplane.Name, false); err != nil {
		panic("BUG: cannot register VPP PPPoE rate capability: " + err.Error())
	}
	registerStartup()
}
