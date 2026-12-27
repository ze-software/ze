// Design: docs/architecture/bgp/README.md -- BGP redistribute source registration

package redistribute

import (
	"log/slog"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/config/redistribute"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/report"
)

// The redistribute source names this package registers. A source name is what
// an operator writes in `redistribute <source>`, so it is not the consumer name
// (bgpConsumerName) and not the protocol name (protocolName), even where the
// three spell the same word.
const (
	sourceNameBGP  = "bgp"
	sourceNameIBGP = redistevents.SourceNameIBGP
	sourceNameEBGP = redistevents.SourceNameEBGP
)

var bgpSourcesOnce sync.Once

func init() {
	RegisterBGPSources()
}

// RegisterBGPSources registers BGP-specific redistribute sources (bgp, ibgp, ebgp).
// Safe to call multiple times (uses sync.Once).
func RegisterBGPSources() {
	bgpSourcesOnce.Do(func() {
		mustRegister(redistribute.RouteSource{
			Name:           sourceNameBGP,
			Protocol:       protocolName,
			Description:    "all BGP learned routes",
			ConfigRoot:     bgpConfigRoot,
			InstanceRoutes: true,
		})
		mustRegister(redistribute.RouteSource{
			Name:           sourceNameIBGP,
			Protocol:       protocolName,
			Description:    "iBGP learned routes",
			ConfigRoot:     bgpConfigRoot,
			InstanceRoutes: true,
		})
		mustRegister(redistribute.RouteSource{
			Name:           sourceNameEBGP,
			Protocol:       protocolName,
			Description:    "eBGP learned routes",
			ConfigRoot:     bgpConfigRoot,
			InstanceRoutes: true,
		})
	})
}

func mustRegister(src redistribute.RouteSource) {
	if err := redistribute.RegisterSource(src); err != nil {
		report.RaiseErrorFixOnce("bgp", diagnostic.CodeDoctorInternalDefect, "redistribution registration",
			"Ze could not register an internal BGP source for route redistribution.", "ze show errors", time.Minute)
		slog.Error("BUG: failed to register BGP redistribute source", "code", diagnostic.CodeDoctorInternalDefect, "name", src.Name, "err", err)
	}
}
