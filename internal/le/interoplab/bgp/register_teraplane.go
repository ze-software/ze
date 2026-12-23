// Design: docs/architecture/testing/interop.md -- eBGP with Teraplane over IPv4 and over IPv6.
// Related: prepare_teraplane.go -- the peer container.
package bgp

import "time"

const (
	scenarioEBGPTeraplane     = "bgp-ebgp-teraplane"
	scenarioIPv6EBGPTeraplane = "bgp-ipv6-ebgp-teraplane"

	teraplaneWait = 60 * time.Second
)

// teraplaneExchange is what one scenario exchanges. Each side announces a kept
// and a withdrawn prefix: the kept one proves the session and the query still
// answer when the withdrawn one is read as absent.
type teraplaneExchange struct {
	zeAddress, teraplaneAddress       string
	announce, withdraw                string // Ze's update text around the prefix.
	zeKept, zeWithdrawn               string
	teraplaneKept, teraplaneWithdrawn string
}

// operations reads each side's routes in the other side's own table. Teraplane
// prints a received route with its next hop and AS path (cmd/teractl/main.go,
// `show bgp neighbor <ip> received`), and announces its discard routes through
// `redistribute static` (internal/engine/bgp.go, redistributeRoutes).
func (e teraplaneExchange) operations() []operation {
	session := operation{kind: opWaitContains, peer: peerTeraplane, timeout: 90 * time.Second,
		command: teractl("show", "bgp", "neighbor", e.zeAddress), contains: []string{"ESTABLISHED"}}
	received := teractl("show", "bgp", "neighbor", e.zeAddress, "received")
	send := func(update string) operation {
		return operation{kind: opExec, peer: "ze", command: zeCommand("send bgp " + e.teraplaneAddress + " update text " + update)}
	}
	// enumeration: exempt (these are the words of Teraplane's own teractl command, not Ze's CLI verbs)
	return []operation{
		session,
		send(e.announce + e.zeKept),
		send(e.announce + e.zeWithdrawn),
		{kind: opWaitContains, peer: peerTeraplane, command: received, timeout: teraplaneWait,
			contains: []string{e.zeKept, e.zeWithdrawn, e.zeAddress, "65001"}},
		{kind: opWaitContains, peer: "ze", command: zeCommand(zeShowBGPRIB), timeout: teraplaneWait,
			contains: []string{e.teraplaneKept, e.teraplaneWithdrawn, e.teraplaneAddress}},
		send(e.withdraw + e.zeWithdrawn),
		{kind: opWaitAbsent, peer: peerTeraplane, command: received, timeout: teraplaneWait,
			absent: []string{e.zeWithdrawn}, proof: []string{e.zeKept}},
		{kind: opExec, peer: peerTeraplane, command: teractl("delete", "routing", "table", "main", "route", e.teraplaneWithdrawn)},
		{kind: opExec, peer: peerTeraplane, command: teractl("commit")},
		{kind: opWaitAbsent, peer: "ze", command: zeCommand(zeShowBGPRIB), timeout: teraplaneWait,
			absent: []string{e.teraplaneWithdrawn}, proof: []string{e.teraplaneKept}},
		session,
	}
}

func init() {
	scenarioOperations[scenarioEBGPTeraplane] = teraplaneExchange{
		zeAddress: zeLabAddress, teraplaneAddress: "172.30.0.46",
		announce: "origin igp nhop " + zeLabAddress + " nlri add ", withdraw: "nlri del ",
		zeKept: injectPrefixFirst, zeWithdrawn: injectPrefixSecond,
		teraplaneKept: "10.46.0.0/24", teraplaneWithdrawn: "10.46.1.0/24",
	}.operations()
	scenarioOperations[scenarioIPv6EBGPTeraplane] = teraplaneExchange{
		zeAddress: baseIPv6Prefix + "2", teraplaneAddress: baseIPv6Prefix + "2e",
		announce: "origin igp nhop " + baseIPv6Prefix + "2 mp ipv6/unicast add ", withdraw: "mp ipv6/unicast del ",
		zeKept: injectPrefixV6First, zeWithdrawn: injectPrefixV6Second,
		teraplaneKept: "2001:db8:46::/48", teraplaneWithdrawn: "2001:db8:47::/48",
	}.operations()
}
