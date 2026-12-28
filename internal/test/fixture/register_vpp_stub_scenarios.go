// Design: docs/architecture/testing/ci-format.md -- compiled VPP stub scenario registrations

package fixture

func init() {
	Register("vpp/vpp-iface-loopback", vppIfaceLoopbackStubDriver)
	Register("vpp/vpp-fib-withdraw", vppFibWithdrawStubDriver)
	Register("vpp/vpp-restart", vppRestartStubDriver)
	Register("vpp/vpp-route-dump", vppRouteDumpStubDriver)
	Register("vpp/vpp-fault-injection", vppFaultInjectionStubDriver)
	Register("vpp/vpp-iface-tunnel", vppIfaceTunnelStubDriver)
	Register("vpp/vpp-iface-wireguard", vppIfaceWireguardStubDriver)
	Register("vpp/vpp-iface-mirror-lcp", vppIfaceMirrorLCPStubDriver)
	Register("vpp/vpp-iface-monitor-event", vppIfaceMonitorEventStubDriver)
	Register("vpp/vpp-traffic-apply", vppTrafficApplyStubDriver)
	Register("vpp/vpp-firewall-acl-nat", vppFirewallACLNATStubDriver)
	Register("vpp/vpp-traffic-reply-timeout", vppTrafficReplyTimeoutStubDriver)
	Register("vpp/vpp-vrf-enslave", vppVRFStubEnslaveDriver)
	Register("vpp/vpp-vrf-rebind", vppVRFStubRebindDriver)
	Register("vpp/vpp-vrf-wireguard", vppVRFStubWireguardDriver)
	Register("vpp/vpp-vrf-pipe", vppVRFStubPipeDriver)
	Register("vpp/vpp-cc-vlan", vppVRFStubCCVLANDriver)
	Register("vpp/vpp-cc-bridge-3ni", vppVRFStubBridge3NIDriver)
	Register("vpp/vpp-cc-bgp", vppCCBGPStubDriver)
	Register("vpp/vpp-nat44-multi-ni", vppNATMultiNIStubDriver)
	Register("vpp/ni-vpp-dynamic", vppVRFStubDynamicDriver)
	Register("vpp/vpp-ni-firewall", vppNIFirewallStubDriver)
}
