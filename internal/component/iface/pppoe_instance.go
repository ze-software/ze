// Design: docs/architecture/iface/management.md -- a PPPoE session in a named network instance
// Related: pppoe_client.go -- runSession, which joins before the device is up
// Related: pppoe_native_write.go -- the default route of the session
// Related: instance_route.go -- where a device is, and the table that goes with it
// Related: pppoe_pending.go -- the reload that goes on without a client, and the start of it later

package iface

import (
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"slices"
	"sync"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

// errNoInstanceBackend is the answer of a backend that holds the default instance only.
var errNoInstanceBackend = errors.New("the interface backend holds no named network instance")

// errNoInstanceRoute is the answer of a session writer that writes the main table only.
var errNoInstanceRoute = errors.New("the PPP session cannot write a route in the table of a network instance")

// pppoeConfigIn is the config of the client that entry declares, in the instance of place.
func pppoeConfigIn(place instancePlace, entry *pppoeClientEntry) PPPoEClientConfig {
	cfg := pppoeClientConfigFrom(entry)
	cfg.Instance, cfg.InstanceTable = place.Instance, place.Table
	return cfg
}

// pppoeNeedsRestart reports whether the running client has to start again for entry, or for
// the instance it is in now. A session cannot move: its device joins before it is up.
func pppoeNeedsRestart(running *PPPoEClientConfig, place instancePlace, entry *pppoeClientEntry) bool {
	if (instancePlace{Instance: running.Instance, Table: running.InstanceTable}) != place {
		return true
	}
	same := *running
	same.Instance, same.InstanceTable = "", mainRouteTable
	return pppoeClientConfigChanged(&same, entry)
}

// stopMovedPPPoEClients ends each session whose network instance is another one in next. It
// MUST run before the placement moves a device: a session cannot move, and its device would
// take the address of one instance into another. reconcilePPPoEClients starts the clients
// again. mu MUST be the mutex that guards active, and the caller MUST NOT hold it.
//
// It also ends the session of a client whose name next gives to a device that it makes.
//
// The device of a session whose cleanup is pending can still be there. It is set down, because
// the kernel holds its address, and pending decides whether the reload goes on: see
// commitHold.onPendingSession. A device whose name next needs is always an error.
func stopMovedPPPoEClients(next *ifaceConfig, active map[string]*PPPoEClient, mu *sync.Mutex, log *slog.Logger, pending func(name string, cause error) error) error {
	var errs []error
	made := next.madeKinds(nil)
	for name, client := range snapshotPPPoEClients(active, mu) {
		client.mu.Lock()
		place := instancePlace{Instance: client.cfg.Instance, Table: client.cfg.InstanceTable}
		client.mu.Unlock()
		_, taken := made[name]
		if !taken && place == next.instanceOf(name) {
			continue
		}
		err := stopPPPoEClient(name, client, active, mu, log)
		if !errors.Is(err, ErrNativePPPPending) {
			continue // Its device is gone. A failure is in the log.
		}
		if taken {
			errs = append(errs, refusePendingName(name, err))
		} else {
			errs = append(errs, pending(name, err))
		}
		if b := GetBackend(); b != nil {
			errs = append(errs, setAdmin(b, name, AdminStateDown, b.SetAdminDown))
		}
	}
	return errors.Join(errs...)
}

func refusePendingName(name string, cause error) error {
	return opererr.New("interface "+name+" cannot be made: the device of the ended session of pppoe-client "+name+" can still be there",
		"two devices cannot have one name", pppoeCleanupRecovery(cause))
}

func refusePendingSession(name string, cause error) error {
	var problem textbuf.Buffer
	problem.Str("pppoe-client ").Str(name).Str(" cannot change its network instance: the device of its ended session can still be there")
	return opererr.New(problem.String(), "the address of the session would be one of another network instance", pppoeCleanupRecovery(cause))
}

// joinInstance puts the session device in the network instance of the client. The caller MUST
// call it before the device is up and before it has an address, and MUST end the session on
// an error: the uplink of one instance never runs in another. In the default instance it
// asks nothing.
//
// The guarded write of the session refuses a master, so the join goes by the name of the
// device, which the dialer has just created.
func (c *PPPoEClient) joinInstance() error {
	if c.cfg.Instance == "" {
		return nil
	}
	b, err := backendOrErr()
	if err == nil {
		kernel, holdsInstances := b.(InstanceBackend)
		if holdsInstances {
			err = kernel.JoinInstance(c.cfg.Name, c.cfg.Instance)
		} else {
			err = errNoInstanceBackend
		}
	}
	if err != nil {
		return fmt.Errorf("pppoe-client: the session device %q could not join network instance %q, so the session ends before it carries a packet: %w",
			c.cfg.Name, c.cfg.Instance, err)
	}
	return nil
}

// instanceWriter answers the writer of routes in the table of the client's instance.
func (c *PPPoEClient) instanceWriter() (NativePPPInstanceWriter, error) {
	writer, writesTables := c.native.(NativePPPInstanceWriter)
	if !writesTables {
		return nil, errNoInstanceRoute
	}
	return writer, nil
}

// recheckPPPoEClients asks each running session to look at its device after a reload. A
// reload that is undone can take the device to another instance and back, which costs it its
// routes and its IPv6 address, and starts no client again. On a router that never had a
// named instance it asks nothing. mu MUST be the mutex that guards active.
func recheckPPPoEClients(active map[string]*PPPoEClient, mu *sync.Mutex) {
	if !vrfnet.InUse() {
		return
	}
	mu.Lock()
	defer mu.Unlock()
	for _, client := range active {
		nonBlockingNotify(client.recheck)
	}
}

// recheckInstance puts back what the session device lost in a move, and answers an error when
// the device is not in the instance of the client: the session then ends, and the next one
// joins again. route is the gateway of the default route it installed, and linkLocal the
// address of IPv6CP; an invalid one is not installed. Called only from runSession's worker.
func (c *PPPoEClient) recheckInstance(route *netip.Addr, linkLocal netip.Addr) error {
	b, err := backendOrErr()
	// refuse-by-default: guards runSession -- with no answer the session keeps what it has
	if err != nil {
		return nil //nolint:nilerr // no backend answers where the device is, so the session keeps what it has
	}
	places, named, err := readPlaces(b)
	// refuse-by-default: guards runSession -- with no answer the session keeps what it has
	if err != nil {
		c.logger.Info("pppoe-client: the network instance of the session device is not known, and the session goes on", "error", err)
		return nil
	}
	// refuse-by-default: guards runSession -- no named instance, so no device moves
	if !named {
		return nil
	}
	if places.tableOf(c.cfg.Name) != c.cfg.InstanceTable {
		return fmt.Errorf("pppoe-client: the session device %q was moved, so the session starts again: %w", c.cfg.Name, errOutsideInstance)
	}
	if linkLocal.IsValid() && !places.holdsAddress(c.cfg.Name, linkLocal) {
		if _, err := c.applyNativeLinkLocal(netip.Addr{}, linkLocal); err != nil {
			return err
		}
	}
	if !route.IsValid() {
		return nil
	}
	if holdsRoute(b, c.cfg.Name, defaultRouteV4, c.cfg.InstanceTable, route.String(), c.cfg.RoutePriority) {
		return nil
	}
	if err := c.addNativeRoute(*route); err != nil {
		c.warnRouteApply(c.cfg.Name, *route, err)
		if pppoeNativeRefused(err) {
			return err
		}
		*route = netip.Addr{}
	}
	return nil
}

func (p *kernelPlaces) holdsAddress(device string, address netip.Addr) bool {
	links := newLinkTable(p.infos)
	link, present := links.byName[device]
	if !present {
		return false
	}
	return slices.ContainsFunc(link.Addresses, func(a AddrInfo) bool {
		held, err := netip.ParseAddr(a.Address)
		return err == nil && held == address
	})
}
