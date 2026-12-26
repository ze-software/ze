// Design: docs/architecture/diagnostics/path-mtu.md -- the run in a network instance
// Related: mtu.go -- handleShowMTU, which asks here for the instance of the line
// Related: run.go -- liveDepsIn, the reads that take the instance

package cmd

import (
	"context"
	"errors"
	"fmt"
	"net/netip"

	"github.com/ze-software/ze/internal/component/iface"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/probe"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// fieldNetworkInstance is the payload key that names the instance a run
// measured in. The bare command carries none.
const fieldNetworkInstance = "network-instance"

// requestedInstance answers the instance `show network instance <name> mtu`
// names, and the default one for the bare command and for a caller with no
// command context.
func requestedInstance(cctx *plugindispatch.CommandContext) (networkinstance.Ref, error) {
	if cctx == nil {
		return networkinstance.Ref{}, nil
	}
	return networkinstance.GetRegistry().Ref(cctx.Instance)
}

// refuseTunnelsInInstance refuses a run with no host in a named instance. Such
// a run measures the tunnels and the reference address, which belong to the
// default instance, so its answer would not be about the instance the operator
// named.
func refuseTunnelsInInstance(instance networkinstance.Ref, req *mtuRequest) error {
	if instance.IsDefault() {
		return nil
	}
	if req.host.IsValid() {
		return nil
	}
	var fix textbuf.Buffer
	fix.Str("show network instance ").Str(instance.Name()).Str(" mtu host <address>")
	return opererr.New(
		"show mtu measures the tunnels of the default instance only",
		"the tunnels send their outer packets from the default instance, and the reference address is measured there too, so without a host nothing would be measured in "+instance.Name(),
		fix.String(),
	)
}

// runMTUInInstance measures the host of req in a named instance, or refuses when the
// instance has no route to it.
//
// The device of the instance does not hold a packet in its table: when no route there
// covers the host, not even the unreachable default route, the kernel goes on to the main
// table. So the route is read before the first probe, and again after the last one, because
// a commit can remove it during the run.
func runMTUInInstance(ctx context.Context, instance networkinstance.Ref, req *mtuRequest, base *mtuDeps) (map[string]any, error) {
	deps := base.inInstance(*base, instance)
	_, routeErr := deps.routeInterface(req.host)
	if errors.Is(routeErr, iface.ErrNoRouteInInstance) {
		return nil, routeErr
	}
	if routeErr != nil {
		deps.sendNothing(fmt.Errorf("no probe was sent in network instance %q, because its route to %s could not be read: %w",
			instance.Name(), req.host, routeErr))
	}
	payload := runMTU(ctx, req, &deps)
	if routeErr == nil {
		if _, err := deps.routeInterface(req.host); err != nil {
			return nil, routeLost(instance, req.host, err)
		}
	}
	payload[fieldNetworkInstance] = instance.Name()
	return payload, nil
}

// sendNothing makes every probe and every read of the kernel's estimate answer reason.
func (d *mtuDeps) sendNothing(reason error) {
	d.openProber = func(context.Context, netip.Addr, netip.Addr, probe.DFMode) (targetProber, error) {
		return nil, reason
	}
	d.kernelPathMTU = func(context.Context, netip.Addr) (uint32, error) { return 0, reason }
}

// routeLost refuses the figures of a run whose route was there at the start and could not
// be read at the end.
func routeLost(instance networkinstance.Ref, host netip.Addr, err error) error {
	if errors.Is(err, iface.ErrNoRouteInInstance) {
		return err
	}
	var problem, fix textbuf.Buffer
	problem.Str("the route to ").Str(host.String()).Str(" in network instance ").Quoted(instance.Name()).
		Str(" could not be read after the measurement")
	fix.Str("show network instance ").Str(instance.Name()).Str(" route")
	return opererr.Wrap(err, problem.String(),
		"without its route the probes can leave through another instance, so the figures are not shown", fix.String())
}
