//go:build linux

// Design: docs/architecture/fib/README.md -- the stale sweep waits until the system RIB passed the selected routes on
// Related: ldp_label_ownership_linux.go -- the BGP labeled-unicast neighbor and the daemon this scenario starts
// Related: kernel_route_watch_linux.go -- the record of what the kernel did with each route
// Related: register_ldp_restart_refresh_linux.go -- the registration
// RFC: standards/rfc/short/rfc4724.md -- Section 4.1, stale routes are removed after route selection

package fixture

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/rtproto"
)

const (
	// restartRefreshRoutes is how many routes come back after the restart. The
	// system RIB needs time to pass them on, and a sweep that does not wait for it
	// removes some of them.
	restartRefreshRoutes = 1000

	// The label of each route before the restart, and after it. The new label in
	// the kernel proves that the route was refreshed.
	restartRefreshOldLabel = 500
	restartRefreshNewLabel = 501
)

func restartRefreshPrefix(n int) netip.Prefix {
	return netip.PrefixFrom(netip.AddrFrom4([4]byte{198, 18, byte(n >> 8), byte(n)}), 32) //nolint:gosec // n is below restartRefreshRoutes
}

// restartRefreshLabels answers the label of each route that Ze installed with one.
func restartRefreshLabels() (map[string]int, error) {
	routes, err := netlink.RouteListFiltered(netlink.FAMILY_V4,
		&netlink.Route{Table: unix.RT_TABLE_MAIN, Protocol: netlink.RouteProtocol(rtproto.FIBKernel)},
		netlink.RT_FILTER_TABLE|netlink.RT_FILTER_PROTOCOL)
	if err != nil {
		return nil, fmt.Errorf("list the kernel routes: %w", err)
	}
	labels := make(map[string]int, len(routes))
	for i := range routes {
		if routes[i].Dst == nil {
			continue
		}
		encap, labeled := routes[i].Encap.(*netlink.MPLSEncap)
		if !labeled {
			continue
		}
		if len(encap.Labels) == 1 {
			labels[routes[i].Dst.String()] = encap.Labels[0]
		}
	}
	return labels, nil
}

// awaitRefreshLabels waits until the kernel holds each of the routes with this label.
func awaitRefreshLabels(ctx context.Context, label int) error {
	var held int
	var readErr error
	const delay, attemptsMin = 100 * time.Millisecond, 300
	reached := Poll(ctx, max(attemptsMin, WaitAttempts(40, delay, attemptsMin)), delay, func() bool {
		var labels map[string]int
		labels, readErr = restartRefreshLabels()
		if readErr != nil {
			return true
		}
		held = 0
		for n := range restartRefreshRoutes {
			if labels[restartRefreshPrefix(n).String()] == label {
				held++
			}
		}
		return held == restartRefreshRoutes
	})
	if readErr != nil {
		return readErr
	}
	if !reached {
		return fmt.Errorf("the kernel holds %d of %d routes with label %d", held, restartRefreshRoutes, label)
	}
	return nil
}

// restartRefreshMarker leaves the record of a planned restart in the store of dir: its
// time, and a window of 120 seconds for the default table. `request restart` also
// records the routes that BGP retains, and this does not. So the next start puts no
// stale candidate in the Loc-RIB, and the scenario judges the labels in the kernel
// without one.
func restartRefreshMarker(dir string) (err error) {
	store, err := storage.Open(dir)
	if err != nil {
		return fmt.Errorf("open the store of the daemon: %w", err)
	}
	defer func() { err = errors.Join(err, store.Close()) }()
	owner, err := storage.RestartMarkerFor(store)
	if err != nil {
		return err
	}
	if err := owner.ReserveRestartMarker(); err != nil {
		return err
	}
	routesFailure, err := owner.PrepareRestartMarkerTables(time.Now(),
		map[uint32]uint32{networkinstance.DefaultTableID: 120}, nil, "")
	return errors.Join(err, routesFailure)
}

func restartRefreshAnnounce(session *bgpluTestSession, label uint32) error {
	for n := range restartRefreshRoutes {
		if err := session.sendLabelUpdate(restartRefreshPrefix(n), ldpNeighborPeerLSR, label); err != nil {
			return fmt.Errorf("announce route %d: %w", n, err)
		}
	}
	return nil
}

// ldpRestartDeletesNoRefreshedRouteDriver restarts Ze over a table of BGP routes that
// the kernel keeps. Its goal is to prove that the kernel never deletes a route that
// BGP learns and selects again.
// Method: the system RIB runs in a process of its own, so a selected route takes two
// messages to reach fib-kernel. A netlink subscription counts every deletion during
// the second run. One route does not come back, and its deletion proves that the
// sweep ran and that the subscription saw it.
func ldpRestartDeletesNoRefreshedRouteDriver(ctx context.Context, args []string) error {
	if _, err := ldpNeighborNamespace(args); err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "restart-refresh-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture scratch dir
	neighbor, err := openBGPLUTestPeer(ctx)
	if err != nil {
		return err
	}
	defer neighbor.close() //nolint:errcheck // best-effort cleanup

	const together, separate = "endpoint rib { internal rib; }", "endpoint rib { internal rib; process separate; }"
	config := buildLDPOwnershipBaseConfig("", false, 30, ldpNeighborZeLink, true, true)
	if strings.Count(config, together) != 1 {
		return errors.New("the base configuration has no system RIB to put in a process of its own")
	}
	config = strings.Replace(config, together, separate, 1)
	port := strconv.Itoa(neighbor.port)

	first, _, err := startLDPFixtureDaemon(ctx, dir, config, "first.log", port)
	if err != nil {
		return err
	}
	defer first.stop()
	if err := restartRefreshFirstRun(ctx, neighbor); err != nil {
		return fmt.Errorf("the first run: %w\n%s", err, first.contents())
	}
	first.stop()
	if err := awaitRefreshLabels(ctx, restartRefreshOldLabel); err != nil {
		return fmt.Errorf("after the first run stopped: %w", err)
	}
	if err := restartRefreshMarker(dir); err != nil {
		return err
	}

	watch, err := watchKernelRoutes()
	if err != nil {
		return err
	}
	defer watch.close()
	second, _, err := startLDPFixtureDaemon(ctx, dir, config, "second.log", port)
	if err != nil {
		return err
	}
	defer second.stop()
	if err := restartRefreshSecondRun(ctx, neighbor, watch); err != nil {
		return fmt.Errorf("the second run: %w\n%s", err, second.contents())
	}
	netnsSay("OK: after a planned restart the kernel deleted the one route BGP did not learn again, and none of the " +
		strconv.Itoa(restartRefreshRoutes) + " it did")
	return nil
}

// restartRefreshFirstRun fills the kernel with the routes, and with one more that the
// second run does not bring back.
func restartRefreshFirstRun(ctx context.Context, neighbor *bgpluTestPeer) error {
	session, err := neighbor.acceptSession(time.Now().Add(ldpFirstDialWait))
	if err != nil {
		return err
	}
	if err := restartRefreshAnnounce(session, restartRefreshOldLabel); err != nil {
		return err
	}
	if err := session.sendLabelUpdate(netip.MustParsePrefix(ldpOwnerPrefixSwept), ldpNeighborPeerLSR, restartRefreshOldLabel); err != nil {
		return err
	}
	if err := session.sendLabelEOR(); err != nil {
		return err
	}
	if err := awaitRefreshLabels(ctx, restartRefreshOldLabel); err != nil {
		return err
	}
	return awaitZeV4KernelRoute(ctx, ldpOwnerPrefixSwept, ldpOwnerEBGPPrio, []int{restartRefreshOldLabel})
}

func restartRefreshSecondRun(ctx context.Context, neighbor *bgpluTestPeer, watch *kernelRouteWatch) error {
	session, err := neighbor.acceptSession(time.Now().Add(ldpFirstDialWait))
	if err != nil {
		return err
	}
	if !session.open.grRestartState {
		return fmt.Errorf("the OPEN of Ze has the Restart State bit clear, so nothing is deferred: %+v", session.open)
	}
	if err := restartRefreshAnnounce(session, restartRefreshNewLabel); err != nil {
		return err
	}
	if err := session.sendLabelEOR(); err != nil {
		return err
	}
	if err := awaitRefreshLabels(ctx, restartRefreshNewLabel); err != nil {
		return err
	}
	if err := awaitZeV4KernelRouteAbsent(ctx, ldpOwnerPrefixSwept); err != nil {
		return err
	}
	if err := watch.fence(ctx, ldpNeighborPeerAddress); err != nil {
		return err
	}
	swept, err := watch.deletions(ldpOwnerPrefixSwept)
	if err != nil {
		return err
	}
	if swept != 1 {
		return fmt.Errorf("the kernel reported %d deletions of %s, want 1", swept, ldpOwnerPrefixSwept)
	}
	var lost []string
	for n := range restartRefreshRoutes {
		prefix := restartRefreshPrefix(n).String()
		deleted, err := watch.deletions(prefix)
		if err != nil {
			return err
		}
		if deleted > 0 {
			lost = append(lost, prefix)
		}
	}
	if len(lost) > 0 {
		return fmt.Errorf("the kernel deleted %d of %d routes that BGP learned again, first %s", len(lost), restartRefreshRoutes, lost[0])
	}
	return nil
}
