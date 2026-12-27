// Design: docs/architecture/config/syntax.md -- listener conflict detection at config parse time
// Related: server.go -- listenAddr, the socket code whose behavior this registers

package web

import "github.com/ze-software/ze/internal/component/config"

// listenAddr binds a bracketed address with network "tcp6", and Go then sets
// IPV6_V6ONLY on the socket, so the web server's `::` accepts IPv6 alone and
// `0.0.0.0` on the same port binds beside it. Conflict validation must know it,
// or it refuses that pair as a dual-stack overlap.
//
// The web server also opens listeners in named network instances via vrffollow,
// and forces every entry to 127.0.0.1 when `insecure true` is set (AC-13).
func init() {
	config.RegisterListenerV6Only("web")
	config.RegisterListenerInstances("web")
	config.RegisterListenerLoopbackClamp("web", webLoopbackClamp)
}

func webLoopbackClamp(serviceTree *config.Tree) (clamped bool, reason, fix string) {
	if serviceTree == nil {
		return false, "", ""
	}
	if v, ok := serviceTree.Get("insecure"); ok && v == "true" {
		return true, "environment web insecure true serves 127.0.0.1 only", "delete environment web insecure"
	}
	return false, "", ""
}
