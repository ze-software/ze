// Design: docs/architecture/config/yang-config-design.md -- per-server listener-aware source-address check, closed leaves, and network-instance check
// Related: config.go -- parseConfigFromTreeWithListeners, the parser of the same server list
// Related: register.go -- ConfigReads includes environment for L2TP listener lookup

package l2tpauthradius

import "github.com/ze-software/ze/internal/component/config"

// l2tpListenerSourceSpec resolves Option A (source-address listener and
// source-listener <name>) against declared IPv4 environment l2tp server entries.
var l2tpListenerSourceSpec = config.ListenerSourceSpec{
	ServicePath: "environment l2tp",
	Listeners:   l2tpListenerCandidatesFromTree,
	IPv4Only:    true,
}

// Register the shared listener-aware source-address check, startup closed
// leaves (source-address and source-listener), and default-instance
// InterfaceUse check together for every L2TP RADIUS server entry.
func init() {
	if err := config.RegisterSourceAddress(config.SourceAddressRegistration{
		Name:    "l2tp-auth-radius-source-address",
		Path:    "l2tp/auth/radius/server[*]",
		Service: "RADIUS for L2TP sessions",
		Feature: "RADIUS for L2TP sessions",
		Effect:  "the server is kept in the configuration and not contacted",
		Target: func(node *config.Tree, _ string) string {
			addr, _ := node.Get("address")
			return addr
		},
		Listener: &l2tpListenerSourceSpec,
	}); err != nil {
		panic("BUG: " + Name + ": source-address registration: " + err.Error())
	}
}

func l2tpListenerCandidatesFromTree(root *config.Tree) []config.ListenerCandidate {
	if root == nil {
		return nil
	}
	env := root.GetContainer("environment")
	if env == nil {
		return nil
	}
	l2tpEnv := env.GetContainer("l2tp")
	if l2tpEnv == nil {
		return nil
	}
	servers := l2tpEnv.GetListOrdered("server")
	out := make([]config.ListenerCandidate, 0, len(servers))
	for _, srv := range servers {
		ip := "0.0.0.0" // YANG default for environment l2tp server ip
		if v, ok := srv.Value.Get("ip"); ok && v != "" {
			ip = v
		}
		out = append(out, config.ListenerCandidate{Name: srv.Key, IP: ip})
	}
	return out
}
