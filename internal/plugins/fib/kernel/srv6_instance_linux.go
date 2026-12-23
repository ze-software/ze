//go:build linux

// Design: docs/architecture/fib/fib-depth-4-srv6.md -- an SRv6 route in the table of a network instance
// Related: srv6_instance.go -- the warning that names the refused routes
// Related: nexthop_linux.go -- buildRichRoute, addRichRoute, replaceRichRoute
// Related: backend_replay_linux.go -- reassertRichRoute

package fibkernel

import (
	"fmt"
	"time"

	"github.com/vishvananda/netlink"

	"github.com/ze-software/ze/internal/component/kernelcap"
	"github.com/ze-software/ze/internal/core/iprule"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// srv6ProbeHold is how long an answer other than present is used again. The
// probe itself keeps only a definite answer, and one that fails can take a
// second, so without this a batch of routes would run it once for each of them.
const srv6ProbeHold = 10 * time.Second

// srv6PatchState is the last answer to "does this kernel carry patch 0014". The
// zero value is ready to use. The fibKernel lock guards it, because every route
// install holds that lock.
type srv6PatchState struct {
	// probe asks the kernel. Nil asks kernelcap.SRv6ForwardTTL; a unit test sets it.
	probe  func() kernelcap.Result
	answer kernelcap.Result
	asked  time.Time
}

func (s *srv6PatchState) ask() kernelcap.Result {
	if s.answer.State == kernelcap.StatePresent {
		return s.answer
	}
	if !s.asked.IsZero() && time.Since(s.asked) < srv6ProbeHold {
		return s.answer
	}
	probe := s.probe
	if probe == nil {
		probe = kernelcap.SRv6ForwardTTL
	}
	s.answer = probe()
	s.asked = time.Now()
	return s.answer
}

// buildInstallRoute builds the kernel route of r, and refuses an SRv6 route in the
// table of a network instance on a kernel that does not answer that it carries
// patch 0014. A stock kernel looks for the SID with the ingress device, so its l3mdev
// rule sends that lookup to the table of the instance. Every path that writes a
// route of the system RIB goes through here.
func buildInstallRoute(r RichRoute, patch *srv6PatchState) (*netlink.Route, error) {
	route, err := buildRichRoute(r)
	if err != nil {
		return nil, err
	}
	if !iprule.VRFTables.Contains(r.TableID) {
		return route, nil
	}
	if !routeHasSEG6Encap(route) {
		return route, nil
	}
	answer := patch.ask()
	if answer.State == kernelcap.StatePresent {
		return route, nil
	}
	return nil, srv6InstanceRefusal(r, answer)
}

func srv6InstanceRefusal(r RichRoute, answer kernelcap.Result) error {
	cause := fmt.Errorf("%w (probe: %s)", errSRv6InstanceRoute, answer.State)
	if answer.Reason != nil {
		cause = fmt.Errorf("%w (probe: %s: %w)", errSRv6InstanceRoute, answer.State, answer.Reason)
	}
	var problem, why textbuf.Buffer
	problem.Str("the SRv6 route for ").Prefix(r.Prefix).Str(" in table ").Uint32(r.TableID).Str(" is not installed")
	why.Str("table ").Uint32(r.TableID).
		Str(" belongs to a network instance, and a kernel without that patch looks for the SID in it, where it is not")
	return opererr.Wrap(cause, problem.String(), why.String(), "ze doctor")
}
