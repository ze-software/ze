// Design: docs/architecture/config/yang-config-design.md -- Management commit lockout guard
// Design: docs/architecture/hub-architecture.md -- management listener resolution and default-listener bind conflicts
// Related: register_listener_lockout.go -- registers judgeSessionListenerCommit with sourceaccess
// Related: listener_resolve.go -- resolveServiceListeners, single source of effective listeners
// Related: listener_migrate.go -- syncs boot CLI flags and ephemeral SSH address

package hub

import (
	"net"
	"net/netip"
	"strings"
	"sync"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

const commitCheckSessionListener = "hub-session-listener"

var lockoutResolveState struct {
	mu     sync.RWMutex
	inputs listenerResolveInputs
}

// setLockoutResolveInputs records the hub's boot CLI flags for the session
// listener commit lockout check and daemon-side doctor checks while preserving
// any recorded ephemeral SSH address. Safe for concurrent use.
func setLockoutResolveInputs(in listenerResolveInputs) {
	lockoutResolveState.mu.Lock()
	in.EphemeralSSHAddr = lockoutResolveState.inputs.EphemeralSSHAddr
	lockoutResolveState.inputs = in
	lockoutResolveState.mu.Unlock()
	zeconfig.SetDaemonManagementResolveInputs(in)
}

// setLockoutEphemeralSSHAddr records the bound ephemeral SSH listener address
// for the session listener commit lockout check and daemon-side doctor checks.
// Safe for concurrent use.
func setLockoutEphemeralSSHAddr(addr string) {
	lockoutResolveState.mu.Lock()
	lockoutResolveState.inputs.EphemeralSSHAddr = addr
	lockoutResolveState.mu.Unlock()
	zeconfig.SetDaemonEphemeralSSHAddr(addr)
}

// resetLockoutResolveInputs clears the hub's recorded boot listener inputs.
// Safe for concurrent use.
func resetLockoutResolveInputs() {
	lockoutResolveState.mu.Lock()
	lockoutResolveState.inputs = listenerResolveInputs{}
	lockoutResolveState.mu.Unlock()
	zeconfig.ResetDaemonManagementResolveInputs()
}

func currentLockoutResolveInputs() listenerResolveInputs {
	lockoutResolveState.mu.RLock()
	in := lockoutResolveState.inputs
	lockoutResolveState.mu.RUnlock()
	in.ReadOnly = true
	return in
}

func commitSurfaceListenerService(surface sourceaccess.CommitSurface) (serviceName, displayLabel string, checked bool) {
	switch surface {
	case sourceaccess.SurfaceSSH:
		return svcSSH, "SSH", true
	case sourceaccess.SurfaceWeb:
		return svcWeb, svcWeb, true
	case sourceaccess.SurfaceREST:
		return svcREST, "REST", true
	case sourceaccess.SurfaceGRPC:
		return svcGRPC, "gRPC", true
	case sourceaccess.SurfaceMCP:
		return svcMCP, "MCP", true
	case sourceaccess.SurfaceGNMI:
		return svcGNMI, "gNMI", true
	case sourceaccess.SurfaceLocalConsole, sourceaccess.SurfaceUnspecified:
		return "", "", false
	default:
		panic("BUG: hub: unknown sourceaccess.CommitSurface in session listener lockout check")
	}
}

// judgeSessionListenerCommit refuses a plain remote commit that closes or moves
// away the last listener accepting the committing session's local address in
// the network instance through which that session arrived (AC-15).
func judgeSessionListenerCommit(origin sourceaccess.CommitOrigin, previous, candidate map[string]any) error {
	if origin.LocalVerified {
		return nil
	}
	if origin.Confirmed && origin.SupportsConfirm {
		return nil
	}
	if !origin.LocalAddr.IsValid() {
		return nil
	}
	serviceName, label, checked := commitSurfaceListenerService(origin.Surface)
	// refuse-by-default: guards sourceaccess.CheckCommitLockout -- surfaces without a network listener (console, unspecified) are outside this check
	if !checked {
		return nil
	}

	in := currentLockoutResolveInputs()
	prevTree, err := treeFromLockoutMap(previous)
	// refuse-by-default: guards sourceaccess.CheckCommitLockout -- an unreadable previous environment cannot prove this address was accepted before the commit, and a commit may be repairing it
	if err != nil {
		return nil //nolint:nilerr // unreadable previous environment cannot prove prior acceptance
	}
	before, err := resolveServiceListeners(serviceName, prevTree, in)
	// refuse-by-default: guards sourceaccess.CheckCommitLockout -- when the previous listeners cannot resolve, the commit is allowed to proceed so the operator can repair the broken setting
	if err != nil {
		return nil //nolint:nilerr // unresolvable previous listeners permit repair commit
	}

	sessionInstance := normalizeSessionInstance(origin.NetworkInstance)
	matchedBefore, acceptedBefore := findAcceptingListener(before, sessionInstance, origin.LocalAddr)
	// refuse-by-default: guards sourceaccess.CheckCommitLockout -- AC-15 permits commits whose session address was not accepted before the commit either
	if !acceptedBefore {
		return nil
	}

	candTree, err := treeFromLockoutMap(candidate)
	if err != nil {
		return opererr.Wrap(err,
			"this commit could not be verified for your "+label+" listener",
			"Ze could not inspect the candidate environment listeners",
			sessionListenerFix(origin, nil, in),
		)
	}
	after, err := resolveServiceListeners(serviceName, candTree, in)
	if err != nil {
		return err
	}
	if _, acceptedAfter := findAcceptingListener(after, sessionInstance, origin.LocalAddr); acceptedAfter {
		return nil
	}

	return sessionListenerRefusal(origin, label, matchedBefore, after, candTree, in)
}

func treeFromLockoutMap(root map[string]any) (*zeconfig.Tree, error) {
	if len(root) == 0 {
		return zeconfig.NewTree(), nil
	}
	if envBlock, hasEnv := root["environment"]; hasEnv && envBlock != nil {
		return zeconfig.TreeFromPluginMap(map[string]any{"environment": envBlock})
	}
	return zeconfig.NewTree(), nil
}

func normalizeSessionInstance(instance string) string {
	instance = strings.TrimSpace(instance)
	if instance == "" {
		return ""
	}
	if instance == networkinstance.DefaultName {
		return ""
	}
	return instance
}

// findAcceptingListener returns the first endpoint in endpoints that accepts a
// session on (sessionInstance, localAddr). Port is ignored so port-only
// changes pass; an unspecified address (0.0.0.0 or ::) matches any address of
// the same IP family in the same network instance.
func findAcceptingListener(endpoints []vrfnet.Endpoint, sessionInstance string, localAddr netip.Addr) (vrfnet.Endpoint, bool) {
	target := localAddr.Unmap().WithZone("")
	for _, ep := range endpoints {
		if ep.Device() != sessionInstance {
			continue
		}
		epAddr, ok := parseEndpointAddr(ep.Address())
		if !ok {
			continue
		}
		if endpointAddrAccepts(epAddr, target) {
			return ep, true
		}
	}
	return vrfnet.Endpoint{}, false
}

func parseEndpointAddr(raw string) (netip.Addr, bool) {
	host := raw
	if h, _, err := net.SplitHostPort(raw); err == nil {
		host = h
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}, false
	}
	return addr.Unmap().WithZone(""), true
}

func endpointAddrAccepts(listenAddr, sessionLocal netip.Addr) bool {
	if listenAddr == sessionLocal {
		return true
	}
	if !listenAddr.IsUnspecified() {
		return false
	}
	if listenAddr.Is4() {
		return sessionLocal.Is4()
	}
	return sessionLocal.Is6()
}

func sessionListenerRefusal(
	origin sourceaccess.CommitOrigin,
	label string,
	matchedBefore vrfnet.Endpoint,
	after []vrfnet.Endpoint,
	candTree *zeconfig.Tree,
	in listenerResolveInputs,
) error {
	var problem textbuf.Buffer
	problem.Str("this commit closes the ").Str(label).Str(" listener ").
		Str(matchedBefore.String()).Str(" that your session uses")

	var why textbuf.Buffer
	if len(after) == 0 {
		why.Str("after it, ").Str(label).Str(" has no listener, so you could not connect again")
	} else {
		why.Str("after it, ").Str(label).Str(" answers at ").
			Str(strings.Join(endpointTexts(after), ", ")).
			Str(" only, so you could not connect again")
	}

	return opererr.New(problem.String(), why.String(), sessionListenerFix(origin, candTree, in))
}

func sessionListenerFix(origin sourceaccess.CommitOrigin, candTree *zeconfig.Tree, in listenerResolveInputs) string {
	if origin.SupportsConfirm {
		return origin.ConfirmFix()
	}
	if hasConfirmableSurface(candTree, in) {
		return origin.ConfirmFix()
	}
	return "add a listener that keeps your access first, or apply this change from the local console"
}

func hasConfirmableSurface(candTree *zeconfig.Tree, in listenerResolveInputs) bool {
	if candTree == nil {
		return false
	}
	if sshEps, err := resolveServiceListeners(svcSSH, candTree, in); err == nil && len(sshEps) > 0 {
		return true
	}
	if webEps, err := resolveServiceListeners(svcWeb, candTree, in); err == nil && len(webEps) > 0 {
		return true
	}
	return false
}
