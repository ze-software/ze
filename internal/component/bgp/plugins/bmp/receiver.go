// Design: docs/guide/bmp.md -- BMP receiver, the `environment bmp` listeners
//
// Overview: bmp.go -- plugin lifecycle, the config callbacks that call in here
// Related: bmp_events.go -- the SENDER half, which shares none of this state
//
// The BMP receiver: the TCP listeners that accept feeds from BMP-enabled
// routers, and the reconcile that keeps them equal to the configuration after
// a reload.

package bmp

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net"
	"slices"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

const (
	listenerPhaseBind   = "bind"
	listenerPhaseAccept = "accept"
	bmpSourceAccessPath = "environment bmp"
	// receiverListPath is the schema path of the receiver's ze:listener list.
	receiverListPath = "environment/bmp/server"
)

// listenerHealthError records a bind failure or unexpected accept-loop exit for
// one configured receiver listen address (AC-25).
type listenerHealthError struct {
	serverName string
	phase      string // listenerPhaseBind or listenerPhaseAccept
	err        string
	fix        string // one command: the repair of a refused bind, or the sessions view
}

// receiverLoad is what one accept loop holds against max-sessions (AC-26).
// refused counts the connections refused since the loop last accepted one. Both
// are atomic so an accept never waits on bp.mu, which a config apply holds.
type receiverLoad struct {
	active  atomic.Int32
	refused atomic.Uint64
}

// listenerBindFailure carries the address, server name, and raw bind error when
// bindReceiverListeners fails.
type listenerBindFailure struct {
	address    string
	serverName string
	err        error
	fix        string
}

// parsePolicyLookup decodes a delivered policy config section into an
// address-group lookup table. An empty section clears all groups.
func parsePolicyLookup(data string) (policygroup.Lookup, error) {
	var root map[string]any
	if err := json.Unmarshal([]byte(data), &root); err != nil {
		return policygroup.Lookup{}, fmt.Errorf("bmp policy config: %w", err)
	}
	sec := configvalue.Section(policy.RootName, root)
	if sec == nil {
		sec = map[string]any{}
	}
	return policygroup.FromSection(sec), nil
}

// openBMPPolicy returns an unrestricted source-access policy for BMP listeners
// without operator allow-from or deny-from lists.
func openBMPPolicy() *sourceaccess.Policy {
	pol, err := sourceaccess.Build(bmpSourceAccessPath, nil, nil, policygroup.Lookup{})
	if err != nil {
		panic("BUG: bmp: open source access policy failed: " + err.Error())
	}
	return pol
}

func receiverAccessPolicy(cfg *receiverConfig) *sourceaccess.Policy {
	if cfg == nil {
		return openBMPPolicy()
	}
	if cfg.access == nil {
		return openBMPPolicy()
	}
	return cfg.access
}

func rebuildReceiverAccess(base *receiverConfig, groups policygroup.Lookup) (*receiverConfig, error) {
	if base == nil {
		return &receiverConfig{access: openBMPPolicy()}, nil
	}
	pol, err := sourceaccess.Build(bmpSourceAccessPath, base.allowRaw, base.denyRaw, groups)
	if err != nil {
		return nil, err
	}
	cloned := *base
	cloned.Servers = maps.Clone(base.Servers)
	cloned.access = pol
	return &cloned, nil
}

// parseReceiverConfig extracts BMP receiver config from the environment section JSON.
// The JSON is {"environment": {"bmp": {...}}} (wrapped by ExtractConfigSubtree).
func parseReceiverConfig(data string, groups policygroup.Lookup) (*receiverConfig, error) {
	var sec environmentSection
	if err := json.Unmarshal([]byte(data), &sec); err != nil {
		return nil, fmt.Errorf("bmp receiver config: %w", err)
	}
	if sec.Environment == nil {
		return &receiverConfig{access: openBMPPolicy()}, nil
	}
	if sec.Environment.BMP == nil {
		return &receiverConfig{access: openBMPPolicy()}, nil
	}
	var root map[string]any
	if err := json.Unmarshal([]byte(data), &root); err != nil {
		return nil, fmt.Errorf("bmp receiver config: %w", err)
	}
	bmpBlock := configvalue.Section(configPathReceiver, root)
	allow := sourceaccess.Members(bmpBlock, "allow-from")
	deny := sourceaccess.Members(bmpBlock, "deny-from")
	pol, err := sourceaccess.Build(bmpSourceAccessPath, allow, deny, groups)
	if err != nil {
		return nil, err
	}
	rcv := sec.Environment.BMP
	rcv.allowRaw = allow
	rcv.denyRaw = deny
	rcv.access = pol
	return rcv, nil
}

// wantedListeners maps each configured endpoint to its server name. The name
// stays with the endpoint so a bind refusal can name the exact config repair.
//
// A receiver that is not enabled wants none, so `enabled false` and a removed
// `server` reach applyReceiverConfig by the one route and close the same way.
//
// An entry that omits ip or port takes the schema default ze-bmp-conf.yang
// refines. Joined without it, an omitted port bound an ephemeral one.
func wantedListeners(cfg *receiverConfig) (map[string]string, error) {
	if cfg == nil {
		return map[string]string{}, nil
	}
	if cfg.Enabled != yangTrue {
		return map[string]string{}, nil
	}
	wanted := make(map[string]string, len(cfg.Servers))
	for name, srv := range cfg.Servers {
		endpoint, err := config.CompleteServerEndpoint(receiverListPath, srv.IP, srv.Port)
		if err != nil {
			return nil, fmt.Errorf("environment bmp server %s: %w", name, err)
		}
		wanted[net.JoinHostPort(endpoint.Host, endpoint.Port)] = name
	}
	return wanted, nil
}

// applyReceiverConfig makes the bound listeners equal to what cfg asks for.
//
// This is the whole receiver rail: Stage-2 configure, a reload's config-apply
// and a rollback all call it, and each one is the same question -- which
// addresses should be bound now. An address already bound is LEFT alone, so a
// commit that adds one listener does not interrupt the routers feeding the
// others. An address no longer wanted is closed, which is how `enabled false`,
// a deleted `server` and a moved port all take effect.
//
// A BMP session already accepted on a closed listener is not torn down here.
// RFC 7854 Section 4.5 gives the receiver no way to refuse a session it has
// accepted other than closing the socket, and the monitored router owns the
// reconnect; what the operator asked for is that ze stop accepting on that
// address, which closing the listener does.
//
// Added sockets are staged before any map, cap or old listener changes. A bind
// failure closes that stage and leaves the complete running set unchanged.
// max-sessions changes only after all binds succeed; acceptLoop reads it per
// accept, so a cap-only change still needs no rebind.
func (bp *bmpPlugin) applyReceiverConfig(cfg *receiverConfig) error {
	wanted, err := wantedListeners(cfg)
	if err != nil {
		return err
	}
	pol := receiverAccessPolicy(cfg)

	bp.mu.Lock()
	defer bp.mu.Unlock()

	if bp.accessCounters.Report == nil {
		bp.accessCounters.Report = incSourceRefusedMetric
	}

	staged, bindFail, err := bindReceiverListeners(wanted, bp.listeners, pol, &bp.accessCounters)
	if err != nil {
		if bindFail != nil {
			if bp.listenerErrors == nil {
				bp.listenerErrors = make(map[string]listenerHealthError)
			}
			bp.listenerErrors[bindFail.address] = listenerHealthError{
				serverName: bindFail.serverName,
				phase:      listenerPhaseBind,
				err:        bindFail.err.Error(),
				fix:        bindFail.fix,
			}
		}
		return err
	}
	// Atomically install the new source-access policy on retained listeners
	// after all new binds succeed so a bind failure leaves the previous policy
	// intact and a list-only reload never rebinds or drops established sessions.
	for addr, ln := range bp.listeners {
		if _, keep := wanted[addr]; !keep {
			continue
		}
		if sa, ok := ln.(*sourceaccess.Listener); ok {
			sa.SetPolicy(pol)
		}
	}
	if cfg != nil {
		newCap := uint32(parseUint16(cfg.MaxSessions, 100))
		if prevCap := bp.maxSessions.Swap(newCap); prevCap > 0 && newCap > prevCap {
			for _, load := range bp.receiverRefused {
				load.refused.Store(0)
			}
		}
	}
	if bp.listeners == nil {
		bp.listeners = make(map[string]net.Listener, len(staged))
	}
	maps.Copy(bp.listeners, staged)
	for addr := range bp.listenerErrors {
		if _, keep := wanted[addr]; !keep {
			delete(bp.listenerErrors, addr)
			continue
		}
		if _, bound := bp.listeners[addr]; bound {
			delete(bp.listenerErrors, addr)
		}
	}
	for addr, ln := range bp.listeners {
		if _, keep := wanted[addr]; keep {
			continue
		}
		// Removed from the map BEFORE the close, because that is what tells
		// acceptLoop the close was deliberate (listenerIsCurrent).
		delete(bp.listeners, addr)
		delete(bp.receiverRefused, addr)
		closeLog(ln, "listener")
		logger().Info("bmp: receiver stopped listening", "address", addr)
	}

	for addr, ln := range staged {
		logger().Info("bmp: receiver listening", "address", addr)
		bp.sessions.Go(func() {
			bp.acceptLoop(addr, ln)
		})
	}
	return nil
}

// bindReceiverListeners stages only new endpoints, in stable address order.
// A failure closes every socket in the stage before returning the refusal;
// none of these sockets has been published or started an accept task.
//
// The caller MUST hold bp.mu while passing its current listener map.
func bindReceiverListeners(wanted map[string]string, current map[string]net.Listener, policy *sourceaccess.Policy, counts *sourceaccess.Counters) (map[string]net.Listener, *listenerBindFailure, error) {
	added := make([]string, 0, len(wanted))
	for addr := range wanted {
		if _, kept := current[addr]; !kept {
			added = append(added, addr)
		}
	}
	slices.Sort(added)
	staged := make(map[string]net.Listener, len(added))
	var lc net.ListenConfig
	for _, addr := range added {
		rawLn, err := lc.Listen(context.Background(), "tcp", addr)
		if err != nil {
			for _, bound := range staged {
				closeLog(bound, "staged-listener")
			}
			fix := "delete environment bmp server " + configtext.QuoteCommandWord(wanted[addr])
			logger().Error("bmp: receiver bind failed",
				"code", codeDoctorBMPReceiverNotListening,
				"server", wanted[addr],
				"address", addr,
				"error", err,
				"fix", fix,
			)
			fail := &listenerBindFailure{
				address:    addr,
				serverName: wanted[addr],
				err:        err,
				fix:        fix,
			}
			bindErr := opererr.Wrap(err,
				fmt.Sprintf("BMP receiver server %q cannot listen on %s", wanted[addr], addr),
				"Every requested listener must bind; the listeners active before this attempt remain unchanged",
				fix)
			return nil, fail, bindErr
		}
		staged[addr] = sourceaccess.NewListener(rawLn, policy, counts)
	}
	return staged, nil, nil
}

// stopListeners closes all receiver listeners.
func (bp *bmpPlugin) stopListeners() {
	bp.mu.Lock()
	defer bp.mu.Unlock()

	for addr, ln := range bp.listeners {
		// refuse-by-default: guards applyReceiverConfig -- shutdown teardown closing active BMP receiver listeners has no recovery
		if err := ln.Close(); err != nil {
			logger().Debug("bmp: listener close", "address", addr, "error", err)
		}
	}
	bp.listeners = nil
	bp.listenerErrors = nil
	bp.receiverRefused = nil
}

// recordAcceptLoopExit records an unexpected accept-loop exit for addr when ln
// is still the current listener for addr, removing the dead listener so a
// subsequent reload can rebind it. Returns false when a reload or shutdown
// already closed ln deliberately.
func (bp *bmpPlugin) recordAcceptLoopExit(addr string, ln net.Listener, err error) bool {
	bp.mu.Lock()
	defer bp.mu.Unlock()
	if bp.listeners[addr] != ln {
		return false
	}
	delete(bp.listeners, addr)
	if bp.listenerErrors == nil {
		bp.listenerErrors = make(map[string]listenerHealthError)
	}
	bp.listenerErrors[addr] = listenerHealthError{
		phase: listenerPhaseAccept,
		err:   err.Error(),
		fix:   fixShowBMPSessions,
	}
	return true
}

// recordReceiverRefused counts a connection refused at max-sessions, publishes
// the load of addr for the runtime doctor check, and returns the count (AC-26).
func (bp *bmpPlugin) recordReceiverRefused(addr string, load *receiverLoad) uint64 {
	bp.mu.Lock()
	defer bp.mu.Unlock()
	if bp.receiverRefused == nil {
		bp.receiverRefused = make(map[string]*receiverLoad)
	}
	bp.receiverRefused[addr] = load
	return load.refused.Add(1)
}

// listenerIsCurrent reports whether ln is still the listener bound at addr.
//
// It is how acceptLoop tells a deliberate close from a failure: a reload and a
// shutdown both drop the entry before closing the socket, so a false answer
// means somebody meant it. Comparing the LISTENER and not just the address
// matters, because a rebind of the same address puts a new listener in the map
// while the old goroutine is still waking up.
func (bp *bmpPlugin) listenerIsCurrent(addr string, ln net.Listener) bool {
	bp.mu.RLock()
	defer bp.mu.RUnlock()
	return bp.listeners[addr] == ln
}

// acceptLoop accepts BMP connections on the listener until it is closed.
//
// The session cap is read from bp.maxSessions on each accept rather than taken
// as a parameter, so a reload that changes `max-sessions` binds no socket.
func (bp *bmpPlugin) acceptLoop(addr string, ln net.Listener) {
	load := &receiverLoad{}
	var retry network.AcceptRetry

	for {
		conn, err := ln.Accept()
		if err != nil {
			if bp.isStopping() {
				return
			}
			if !bp.listenerIsCurrent(addr, ln) {
				// A reload closed this listener on purpose. Reporting it as a
				// failure would write one false warning per listener on every
				// commit that moves a port.
				return
			}
			// A shortage of descriptors passes, and ending the receiver for it
			// would leave every router unheard until the next reload.
			if network.AcceptCanRecover(err) {
				if !retry.Wait(bp.stopCh) {
					return
				}
				continue
			}
			if !bp.recordAcceptLoopExit(addr, ln, err) {
				return
			}
			logger().Warn("bmp: accept failed",
				"code", codeDoctorBMPReceiverNotListening,
				"address", addr,
				"error", err,
				"fix", fixShowBMPSessions,
			)
			closeLog(ln, "accept-failed-listener")
			return
		}

		retry.Accepted()

		// Increment before goroutine spawn to avoid TOCTOU race at the limit.
		capSessions := bp.maxSessions.Load()
		if load.active.Add(1) > int32(capSessions) { //nolint:gosec // max-sessions is a YANG range of 1..1000
			load.active.Add(-1)
			refused := bp.recordReceiverRefused(addr, load)
			logger().Warn("bmp: max sessions reached, rejecting",
				"code", codeDoctorBMPReceiverFull,
				"address", addr,
				"max-sessions", capSessions,
				"refused", refused,
				"remote", conn.RemoteAddr(),
				"fix", fixSetBMPMaxSessions,
			)
			closeLog(conn, "rejected-conn")
			continue
		}

		// This session took a free slot, so the refusals before it are over: a
		// refused router retries by itself.
		load.refused.Store(0)
		bp.sessions.Go(func() {
			defer load.active.Add(-1)
			bp.handleSession(conn)
		})
	}
}
