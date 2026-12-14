// Design: docs/features/dns-resolver.md -- where a local `ze resolve` command finds its servers
// Design: docs/architecture/resolve.md -- offline resolve never reads resolv.conf
// Related: cmd_dns.go -- ze resolve dns
// Related: cmd_cymru.go -- ze resolve cymru

package cli

// localServers answers the server named by --server alone: Ze never reads
// /etc/resolv.conf on any platform, so without an explicit server flag the
// offline resolver fails closed with "no DNS server configured".
func localServers(flagServer string) []string {
	if flagServer != "" {
		return []string{flagServer}
	}
	return nil
}
